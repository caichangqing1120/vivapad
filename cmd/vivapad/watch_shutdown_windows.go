package main

import (
	"sync"
	"time"
)

var pendingWatcherCloses sync.WaitGroup

func closeFileWatcher(close func()) {
	pendingWatcherCloses.Add(1)
	go func() {
		defer pendingWatcherCloses.Done()
		close()
	}()
}

func waitPendingFileWatchers(timeout time.Duration) {
	done := make(chan struct{})
	go func() {
		pendingWatcherCloses.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(timeout):
	}
}
