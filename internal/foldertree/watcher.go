package foldertree

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/fsnotify/fsnotify"
)

// A native watch is an accelerator, not a requirement. If the kernel refuses a
// watcher or directory handle (EMFILE, ENOSPC, network mounts) the watcher keeps
// a lightweight poll so the tree still refreshes instead of freezing forever.

const fallbackPollInterval = 2 * time.Second

// Test seams; production uses the fsnotify implementations.
var (
	newNativeWatcher = fsnotify.NewWatcher
	attachWatch      = func(watcher *fsnotify.Watcher, path string) error { return watcher.Add(path) }
)

type Watcher struct {
	source *fsnotify.Watcher
	wake   func()

	mu      sync.Mutex
	paths   map[string]struct{}
	polling bool

	changed   atomic.Bool
	errors    chan error
	stop      chan struct{}
	done      chan struct{}
	closeOnce sync.Once
	closeErr  error
}

// NewWatcher always returns a usable watcher. When no native watcher can be
// created, changes are detected by the fallback poll.
func NewWatcher(wake func()) (*Watcher, error) {
	watcher := &Watcher{
		wake: wake, paths: make(map[string]struct{}),
		errors: make(chan error, 1), stop: make(chan struct{}), done: make(chan struct{}),
	}
	source, err := newNativeWatcher()
	if err != nil {
		watcher.polling = true
	} else {
		watcher.source = source
	}
	go watcher.run()
	return watcher, nil
}

func (watcher *Watcher) run() {
	defer close(watcher.done)
	ticker := time.NewTicker(fallbackPollInterval)
	defer ticker.Stop()
	for {
		watcher.mu.Lock()
		source := watcher.source
		watcher.mu.Unlock()
		var events <-chan fsnotify.Event
		var failures <-chan error
		if source != nil {
			events, failures = source.Events, source.Errors
		}
		select {
		case event, ok := <-events:
			if !ok {
				watcher.dropSource()
				continue
			}
			if event.Op&(fsnotify.Create|fsnotify.Remove|fsnotify.Rename) != 0 {
				watcher.notify()
			}
		case _, ok := <-failures:
			if !ok {
				watcher.dropSource()
				continue
			}
			// Watcher-level errors degrade to polling; they must not stop the
			// folder tree from ever refreshing again.
			watcher.dropSource()
		case <-ticker.C:
			watcher.mu.Lock()
			polling := watcher.polling
			watcher.mu.Unlock()
			if polling {
				watcher.notify()
			}
		case <-watcher.stop:
			return
		}
	}
}

func (watcher *Watcher) notify() {
	watcher.changed.Store(true)
	if watcher.wake != nil {
		watcher.wake()
	}
}

// dropSource closes a failed native watcher and switches to polling.
func (watcher *Watcher) dropSource() {
	watcher.mu.Lock()
	source := watcher.source
	watcher.source = nil
	watcher.polling = true
	watcher.mu.Unlock()
	if source != nil {
		_ = source.Close()
	}
}

func (watcher *Watcher) Add(path string) error {
	watcher.mu.Lock()
	watcher.paths[path] = struct{}{}
	source := watcher.source
	watcher.mu.Unlock()
	if source == nil {
		return nil
	}
	if err := attachWatch(source, path); err != nil {
		// Keep the tracked path and let polling cover this directory.
		watcher.dropSource()
	}
	return nil
}

func (watcher *Watcher) Remove(path string) error {
	watcher.mu.Lock()
	delete(watcher.paths, path)
	source := watcher.source
	watcher.mu.Unlock()
	if source == nil {
		return nil
	}
	if err := source.Remove(path); err != nil {
		// A path the backend already forgot is not an error worth propagating.
		return nil
	}
	return nil
}

func (watcher *Watcher) WatchList() []string {
	watcher.mu.Lock()
	defer watcher.mu.Unlock()
	if watcher.source != nil {
		return watcher.source.WatchList()
	}
	paths := make([]string, 0, len(watcher.paths))
	for path := range watcher.paths {
		paths = append(paths, path)
	}
	return paths
}

func (watcher *Watcher) Consume() (bool, error) {
	changed := watcher.changed.Swap(false)
	select {
	case err := <-watcher.errors:
		return changed, err
	default:
		return changed, nil
	}
}

func (watcher *Watcher) Close() error {
	watcher.closeOnce.Do(func() {
		close(watcher.stop)
		watcher.mu.Lock()
		source := watcher.source
		watcher.source = nil
		// A closed watcher exposes no paths, including on the polling fallback
		// where the tracked set would otherwise outlive the backend.
		clear(watcher.paths)
		watcher.mu.Unlock()
		if source != nil {
			watcher.closeErr = source.Close()
		}
		<-watcher.done
	})
	return watcher.closeErr
}
