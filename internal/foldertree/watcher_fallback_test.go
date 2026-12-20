package foldertree

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
)

func TestWatcherFallsBackToPollingWhenNativeWatchIsUnavailable(t *testing.T) {
	previous := newNativeWatcher
	newNativeWatcher = func() (*fsnotify.Watcher, error) { return nil, errWatcherUnavailable }
	t.Cleanup(func() { newNativeWatcher = previous })

	woken := make(chan struct{}, 1)
	watcher, err := NewWatcher(func() {
		select {
		case woken <- struct{}{}:
		default:
		}
	})
	if err != nil {
		t.Fatalf("watcher creation failure disabled the tree: %v", err)
	}
	t.Cleanup(func() { _ = watcher.Close() })
	root := t.TempDir()
	if err := watcher.Add(root); err != nil {
		t.Fatalf("Add fell back with an error: %v", err)
	}
	if list := watcher.WatchList(); len(list) != 1 || list[0] != root {
		t.Fatalf("fallback watch list = %q", list)
	}
	if err := os.WriteFile(filepath.Join(root, "created.txt"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	select {
	case <-woken:
	case <-time.After(5 * time.Second):
		t.Fatal("fallback poll never woke the tree")
	}
	changed, err := watcher.Consume()
	if err != nil || !changed {
		t.Fatalf("fallback consume = %v, %v", changed, err)
	}
	if err := watcher.Remove(root); err != nil {
		t.Fatal(err)
	}
	if len(watcher.WatchList()) != 0 {
		t.Fatalf("removed path still tracked: %q", watcher.WatchList())
	}
}

func TestWatcherFallsBackWhenAddFails(t *testing.T) {
	previous := attachWatch
	attachWatch = func(*fsnotify.Watcher, string) error { return errWatcherUnavailable }
	t.Cleanup(func() { attachWatch = previous })

	woken := make(chan struct{}, 1)
	watcher, err := NewWatcher(func() {
		select {
		case woken <- struct{}{}:
		default:
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = watcher.Close() })
	if err := watcher.Add(t.TempDir()); err != nil {
		t.Fatalf("Add failure was not degraded: %v", err)
	}
	select {
	case <-woken:
	case <-time.After(5 * time.Second):
		t.Fatal("Add failure left the watcher permanently idle")
	}
}

type watcherUnavailableError struct{}

func (watcherUnavailableError) Error() string { return "native watcher unavailable" }

var errWatcherUnavailable error = watcherUnavailableError{}
