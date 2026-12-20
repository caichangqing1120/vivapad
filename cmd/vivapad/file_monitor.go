package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fsnotify/fsnotify"
)

const (
	monitorNoUpdate uint32 = iota
	monitorFileChanged
	monitorPathMissing
)

// Test seams for native watch failures. A failure degrades the monitor to
// polling instead of disabling it.
var (
	newFSWatcher = fsnotify.NewWatcher
	addFSWatch   = func(watcher *fsnotify.Watcher, path string) error { return watcher.Add(path) }
)

// sharedDirWatches deduplicates kernel watches: every Live Tail monitor for a
// file in the same directory shares one fsnotify.Watcher instead of holding an
// fd each. Polling remains per monitor and is the fallback.
var sharedDirWatches = struct {
	sync.Mutex
	dirs map[string]*dirWatch
}{dirs: make(map[string]*dirWatch)}

type dirWatch struct {
	key         string
	dir         string
	watcher     *fsnotify.Watcher
	refs        int
	subscribers map[*fileMonitor]struct{}
	failed      bool
	done        chan struct{}
}

func normalizeWatchDir(dir string) string {
	dir = filepath.Clean(dir)
	if runtime.GOOS == "windows" {
		dir = strings.ToLower(dir)
	}
	return dir
}

func acquireDirWatch(dir string) (*dirWatch, error) {
	key := normalizeWatchDir(dir)
	sharedDirWatches.Lock()
	if existing := sharedDirWatches.dirs[key]; existing != nil && !existing.failed {
		existing.refs++
		sharedDirWatches.Unlock()
		return existing, nil
	}
	alert, err := newFSWatcher()
	if err != nil {
		sharedDirWatches.Unlock()
		return nil, err
	}
	if err := addFSWatch(alert, dir); err != nil {
		_ = alert.Close()
		sharedDirWatches.Unlock()
		return nil, err
	}
	watch := &dirWatch{key: key, dir: dir, watcher: alert, refs: 1,
		subscribers: make(map[*fileMonitor]struct{}), done: make(chan struct{})}
	sharedDirWatches.dirs[key] = watch
	sharedDirWatches.Unlock()
	go watch.run()
	return watch, nil
}

// run fans directory events out to every monitor sharing the watch.
func (watch *dirWatch) run() {
	defer close(watch.done)
	for {
		select {
		case event, ok := <-watch.watcher.Events:
			if !ok {
				return
			}
			sharedDirWatches.Lock()
			for monitor := range watch.subscribers {
				monitor.signal(event.Name)
			}
			sharedDirWatches.Unlock()
		case _, ok := <-watch.watcher.Errors:
			if !ok {
				return
			}
			// Watcher-level errors (EMFILE/ENOSPC/network redirectors) must not
			// stop monitoring. Retire this shared watch; every subscriber keeps
			// polling until a later monitor re-creates the watch.
			watch.fail()
			return
		}
	}
}

func (watch *dirWatch) fail() {
	sharedDirWatches.Lock()
	if !watch.failed {
		watch.failed = true
		if sharedDirWatches.dirs[watch.key] == watch {
			delete(sharedDirWatches.dirs, watch.key)
		}
	}
	sharedDirWatches.Unlock()
	_ = watch.watcher.Close()
}

func (watch *dirWatch) release(monitor *fileMonitor) {
	sharedDirWatches.Lock()
	delete(watch.subscribers, monitor)
	if watch.refs > 0 {
		watch.refs--
	}
	last := watch.refs == 0 && !watch.failed
	if last && sharedDirWatches.dirs[watch.key] == watch {
		delete(sharedDirWatches.dirs, watch.key)
	}
	sharedDirWatches.Unlock()
	if last {
		_ = watch.watcher.Close()
		<-watch.done
	}
}

func sharedWatchCount() int {
	sharedDirWatches.Lock()
	defer sharedDirWatches.Unlock()
	return len(sharedDirWatches.dirs)
}

type fileMonitor struct {
	watch     *dirWatch
	path      string
	notify    chan struct{}
	update    atomic.Uint32
	errors    chan error
	stop      chan struct{}
	done      chan struct{}
	wake      func()
	closeOnce sync.Once
	closeErr  error
}

// newFileMonitor always returns a usable monitor. A native watcher that cannot
// be created or attached is a performance loss, not a functional failure: the
// ticker keeps checking the path every interval.
func newFileMonitor(path string, wake func(), interval time.Duration) (*fileMonitor, error) {
	initial, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !initial.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	monitor := &fileMonitor{
		path: filepath.Clean(path), notify: make(chan struct{}, 1),
		errors: make(chan error, 1), stop: make(chan struct{}), done: make(chan struct{}), wake: wake,
	}
	if watch, watchErr := acquireDirWatch(filepath.Dir(monitor.path)); watchErr == nil {
		sharedDirWatches.Lock()
		watch.subscribers[monitor] = struct{}{}
		sharedDirWatches.Unlock()
		monitor.watch = watch
	}
	go monitor.run(initial, interval)
	return monitor, nil
}

func (monitor *fileMonitor) signal(name string) {
	name = filepath.Clean(name)
	if name != monitor.path && !(runtime.GOOS == "windows" && strings.EqualFold(name, monitor.path)) {
		return
	}
	select {
	case monitor.notify <- struct{}{}:
	default:
	}
}

func (monitor *fileMonitor) run(previous os.FileInfo, interval time.Duration) {
	defer close(monitor.done)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	pending, missingTicks := false, 0
	for {
		select {
		case <-monitor.notify:
			pending = true
		case <-ticker.C:
			info, err := os.Lstat(monitor.path)
			if errors.Is(err, os.ErrNotExist) {
				missingTicks = min(missingTicks+1, 2)
				// The editor may have seen the file briefly return after consuming the previous update.
				if missingTicks == 2 && monitor.update.Swap(monitorPathMissing) != monitorPathMissing {
					monitor.wake()
				}
				continue
			}
			if err != nil || !info.Mode().IsRegular() {
				if err == nil {
					err = fmt.Errorf("%s is not a regular file", monitor.path)
				}
				select {
				case monitor.errors <- err:
				default:
				}
				monitor.wake()
				continue
			}
			if missingTicks > 0 {
				pending = true
				missingTicks = 0
			}
			if pending || info.Size() != previous.Size() || !info.ModTime().Equal(previous.ModTime()) || !os.SameFile(info, previous) {
				// A replacement supersedes any missing-path notification the editor has not consumed.
				monitor.update.Store(monitorFileChanged)
				monitor.wake()
			}
			pending, previous = false, info
		case <-monitor.stop:
			return
		}
	}
}

func (monitor *fileMonitor) Consume() (changed, missing bool, err error) {
	update := monitor.update.Swap(monitorNoUpdate)
	select {
	case err = <-monitor.errors:
	default:
	}
	return update != monitorNoUpdate, update == monitorPathMissing, err
}

func (monitor *fileMonitor) Close() error {
	monitor.closeOnce.Do(func() {
		close(monitor.stop)
		if monitor.watch != nil {
			monitor.watch.release(monitor)
			monitor.watch = nil
		}
		<-monitor.done
	})
	return monitor.closeErr
}
