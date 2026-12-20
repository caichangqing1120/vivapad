package main

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"vivapad/internal/document"
	"vivapad/internal/foldertree"
)

func blockedMonitorClose(t *testing.T) (*fileMonitor, func()) {
	t.Helper()
	done := make(chan struct{})
	// A manually constructed monitor with no shared watch blocks in Close only
	// on its done channel, which release closes; this exercises the UI paths
	// without depending on a real backend.
	monitor := &fileMonitor{notify: make(chan struct{}, 1), stop: make(chan struct{}), done: done}
	var once sync.Once
	release := func() { once.Do(func() { close(done) }) }
	t.Cleanup(func() {
		release()
		_ = monitor.Close()
	})
	return monitor, release
}

func assertUIStopReturns(t *testing.T, stop, release func()) {
	t.Helper()
	finished := make(chan struct{})
	go func() {
		stop()
		close(finished)
	}()
	select {
	case <-finished:
	case <-time.After(500 * time.Millisecond):
		release()
		<-finished
		t.Fatal("UI stop waited for the watcher backend to close")
	}
}

func awaitMonitorCloseStart(t *testing.T, monitor *fileMonitor) {
	t.Helper()
	select {
	case <-monitor.stop:
	case <-time.After(time.Second):
		t.Fatal("detached monitor was never closed")
	}
}

func TestMonitoringCommandDoesNotWaitForMonitorClose(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows monitor teardown must not block the UI")
	}
	state := newModel()
	doc := state.space.Current()
	monitor, release := blockedMonitorClose(t)
	state.monitors = map[*document.Document]*fileMonitor{doc: monitor}

	assertUIStopReturns(t, func() { state.command("Monitoring (tail -f)") }, release)
	if state.monitors[doc] != nil || state.notice != "Monitoring stopped for "+doc.Name {
		t.Fatalf("monitoring command did not clear its state: %q", state.notice)
	}
	awaitMonitorCloseStart(t, monitor)
	release()
	if err := monitor.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestWindowCloseDoesNotWaitForAllMonitorCloses(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows monitor teardown must not block the UI")
	}
	state := newModel()
	first, second := state.space.Current(), state.space.NewDocument()
	firstMonitor, releaseFirst := blockedMonitorClose(t)
	secondMonitor, releaseSecond := blockedMonitorClose(t)
	state.monitors = map[*document.Document]*fileMonitor{first: firstMonitor, second: secondMonitor}
	release := func() { releaseFirst(); releaseSecond() }

	assertUIStopReturns(t, newConfig(state).OnClosed, release)
	if len(state.monitors) != 0 {
		t.Fatal("window close retained monitors")
	}
	awaitMonitorCloseStart(t, firstMonitor)
	awaitMonitorCloseStart(t, secondMonitor)
	release()
	if err := firstMonitor.Close(); err != nil {
		t.Fatal(err)
	}
	if err := secondMonitor.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestUnixMonitoringStopWaitsForMonitorClose(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows monitor teardown is asynchronous")
	}
	state := newModel()
	doc := state.space.Current()
	monitor, release := blockedMonitorClose(t)
	state.monitors = map[*document.Document]*fileMonitor{doc: monitor}
	finished := make(chan struct{})
	go func() {
		state.stopMonitor(doc)
		close(finished)
	}()
	awaitMonitorCloseStart(t, monitor)
	select {
	case <-finished:
		release()
		t.Fatal("monitor stop returned before its watcher closed")
	default:
	}
	release()
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("monitor stop did not finish after watcher closed")
	}
}

func TestUnixFolderDockCloseWaitsForWatcherClose(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows folder watcher teardown is asynchronous")
	}
	root := t.TempDir()
	entered := make(chan struct{}, 1)
	done := make(chan struct{})
	var once sync.Once
	release := func() { once.Do(func() { close(done) }) }
	watcher, err := foldertree.NewWatcher(func() {
		select {
		case entered <- struct{}{}:
		default:
		}
		<-done
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		release()
		_ = watcher.Close()
	})
	if err := watcher.Add(root); err != nil {
		t.Fatal(err)
	}
	state := newModel()
	state.folderVisible = true
	state.folderWatcher = watcher
	info, err := os.Stat(root)
	if err != nil {
		t.Fatal(err)
	}
	state.folderWatching[root] = info
	if err := os.WriteFile(filepath.Join(root, "changed.txt"), []byte("change"), 0600); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("folder watcher did not receive the filesystem event")
	}

	finished := make(chan struct{})
	go func() {
		state.command("Folder as Workspace")
		close(finished)
	}()
	deadline := time.Now().Add(time.Second)
	for len(watcher.WatchList()) != 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if len(watcher.WatchList()) != 0 {
		release()
		<-finished
		t.Fatal("folder watcher shutdown did not start")
	}
	select {
	case <-finished:
		release()
		t.Fatal("folder dock closed before its watcher stopped")
	default:
	}
	release()
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("folder dock did not close after its watcher stopped")
	}
	if state.folderVisible || state.folderWatcher != nil || len(state.folderWatching) != 0 {
		t.Fatal("hiding the dock retained the old folder watch")
	}
	state.command("Folder as Workspace")
	state.ensureFolderWatch(root)
	if state.folderWatcher == nil || state.folderWatcher == watcher || state.folderWatching[root] == nil {
		t.Fatal("reopened dock failed to attach a fresh folder watch")
	}
	fresh := state.folderWatcher
	state.stopFolderWatching()
	release()
	if err := watcher.Close(); err != nil {
		t.Fatal(err)
	}
	if err := fresh.Close(); err != nil {
		t.Fatal(err)
	}
}
