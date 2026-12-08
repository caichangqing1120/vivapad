//go:build !windows

package main

import "time"

func closeFileWatcher(close func()) {
	close()
}

func waitPendingFileWatchers(time.Duration) {}
