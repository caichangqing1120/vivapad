package main

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
)

func TestFileMonitorDegradesToPollingWhenWatcherUnavailable(t *testing.T) {
	previous := newFSWatcher
	newFSWatcher = func() (*fsnotify.Watcher, error) { return nil, syscall.EMFILE }
	t.Cleanup(func() { newFSWatcher = previous })

	root := t.TempDir()
	path := filepath.Join(root, "current.log")
	if err := os.WriteFile(path, []byte("start\n"), 0600); err != nil {
		t.Fatal(err)
	}
	wake := make(chan struct{}, 4)
	monitor, err := newFileMonitor(path, func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	}, 20*time.Millisecond)
	if err != nil {
		t.Fatalf("watcher creation failure disabled monitoring: %v", err)
	}
	defer monitor.Close()
	if monitor.watch != nil {
		t.Fatal("monitor kept a watcher that could not be created")
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString("next\n"); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	waitMonitorEvent(t, monitor, wake, false)
}

func TestFileMonitorDegradesWhenDirectoryWatchFails(t *testing.T) {
	previous := addFSWatch
	addFSWatch = func(*fsnotify.Watcher, string) error { return syscall.ENOSPC }
	t.Cleanup(func() { addFSWatch = previous })

	root := t.TempDir()
	path := filepath.Join(root, "current.log")
	if err := os.WriteFile(path, []byte("start\n"), 0600); err != nil {
		t.Fatal(err)
	}
	wake := make(chan struct{}, 4)
	monitor, err := newFileMonitor(path, func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	}, 20*time.Millisecond)
	if err != nil || monitor.watch != nil {
		t.Fatalf("Add failure did not degrade to polling: watch=%v err=%v", monitor.watch, err)
	}
	defer monitor.Close()
	if err := os.WriteFile(path, []byte("replaced contents\n"), 0600); err != nil {
		t.Fatal(err)
	}
	waitMonitorEvent(t, monitor, wake, false)
}

func TestFileMonitorSharesOneWatcherPerDirectory(t *testing.T) {
	previousAdd := addFSWatch
	addFSWatch = func(*fsnotify.Watcher, string) error { return nil }
	t.Cleanup(func() { addFSWatch = previousAdd })

	root := t.TempDir()
	firstPath := filepath.Join(root, "first.log")
	secondPath := filepath.Join(root, "second.log")
	for _, path := range []string{firstPath, secondPath} {
		if err := os.WriteFile(path, []byte("start\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	baseline := sharedWatchCount()
	first, err := newFileMonitor(firstPath, func() {}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	if got := sharedWatchCount(); got != baseline+1 {
		t.Fatalf("first monitor watch count = %d, want %d", got, baseline+1)
	}
	second, err := newFileMonitor(secondPath, func() {}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if got := sharedWatchCount(); got != baseline+1 {
		t.Fatalf("second monitor created a duplicate watch: count=%d", got)
	}
	if first.watch != second.watch {
		t.Fatal("monitors for the same directory did not share the watcher")
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if got := sharedWatchCount(); got != baseline+1 {
		t.Fatalf("closing one monitor released the shared watch: count=%d", got)
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}
	if got := sharedWatchCount(); got != baseline {
		t.Fatalf("all monitors closed but watch count = %d, want %d", got, baseline)
	}
}

func TestFileMonitorRecreatesWatchAfterFailure(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "current.log")
	if err := os.WriteFile(path, []byte("start\n"), 0600); err != nil {
		t.Fatal(err)
	}
	first, err := newFileMonitor(path, func() {}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	watch := first.watch
	if watch == nil {
		t.Skip("native watches unavailable in this environment")
	}
	// Simulate a watcher-level failure: the shared watch retires but monitors
	// keep polling, and a new monitor can establish a fresh watch.
	watch.fail()
	second, err := newFileMonitor(path, func() {}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if second.watch == nil || second.watch == watch {
		t.Fatal("monitor did not recreate a failed shared watch")
	}
	_ = first.Close()
	_ = second.Close()
}
