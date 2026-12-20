package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"vivapad/internal/foldertree"
)

// folderWatchDebounce coalesces bursts of directory notifications into one
// full-tree refresh, so log rotation or a build writing many files does not
// re-list the tree on every event.
const folderWatchDebounce = 150 * time.Millisecond

func (state *model) ensureFolderWatch(path string) {
	if !state.folderVisible || state.folderWatchUnavailable || state.folderWatching[path] != nil {
		return
	}
	info, err := folderWatchIdentity(path)
	if err != nil {
		state.notice = "Folder unavailable: " + err.Error()
		return
	}
	if state.folderWatcher == nil {
		watcher, err := foldertree.NewWatcher(state.invalidator.Invalidate)
		if err != nil {
			state.folderWatchUnavailable = true
			state.notice = "Folder updates unavailable: " + err.Error()
			return
		}
		state.folderWatcher = watcher
	}
	if err := state.folderWatcher.Add(path); err != nil {
		state.folderWatchUnavailable = true
		state.notice = "Folder updates unavailable: " + err.Error()
		state.stopFolderWatching()
		return
	}
	state.folderWatching[path] = info
}

func folderWatchIdentity(path string) (os.FileInfo, error) {
	file, err := openFolderWatchDirectory(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	// On Windows a path-based stat can defer looking up the file ID until
	// SameFile is called, by which time the name can refer to another directory.
	info, err := file.Stat()
	if err == nil && !info.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", path)
	}
	return info, err
}

func (state *model) stopFolderBranch(path string) {
	state.folderRowsSnapshot = nil
	for watched := range state.folderWatching {
		relative, err := filepath.Rel(path, watched)
		if err != nil || relative != "." && (relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator))) {
			continue
		}
		_ = state.folderWatcher.Remove(watched)
		delete(state.folderWatching, watched)
	}
	for cached := range state.folderCache {
		relative, err := filepath.Rel(path, cached)
		if err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			delete(state.folderCache, cached)
		}
	}
	if len(state.folderWatching) == 0 {
		state.stopFolderWatching()
	}
}

// folderRefreshDue reports whether a coalesced refresh may run now. A forced
// call still requires a pending notification.
func folderRefreshDue(now, deadline time.Time, dirty, force bool) bool {
	return dirty && (force || !now.Before(deadline))
}

func (state *model) stopFolderWatching() {
	state.folderRowsSnapshot = nil
	state.folderWatchRefreshPending = false
	state.folderWatchDirty = false
	state.folderWatchDeadline = time.Time{}
	watcher := state.folderWatcher
	state.folderWatcher = nil
	clear(state.folderWatching)
	clear(state.folderCache)
	if watcher != nil {
		closeFileWatcher(func() { _ = watcher.Close() })
	}
}

func (state *model) consumeFolderChanges() {
	state.consumeFolderChangesAfter(false)
}

// consumeFolderChangesNow bypasses the debounce for keyboard commands that are
// about to act on the visible rows.
func (state *model) consumeFolderChangesNow() {
	state.consumeFolderChangesAfter(true)
}

func (state *model) consumeFolderChangesAfter(force bool) {
	if state.folderWatcher == nil {
		state.folderWatchDirty = false
		return
	}
	changed, err := state.folderWatcher.Consume()
	if err != nil {
		state.folderWatchUnavailable = true
		state.notice = "Folder updates unavailable: " + err.Error()
		state.stopFolderWatching()
		return
	}
	now := time.Now()
	if changed {
		state.folderWatchDirty = true
		state.folderWatchDeadline = now.Add(folderWatchDebounce)
		if !force {
			// The debounce window can elapse without another filesystem event;
			// this wake guarantees a maintenance pass then.
			time.AfterFunc(folderWatchDebounce, state.invalidator.Invalidate)
		}
	}
	if !folderRefreshDue(now, state.folderWatchDeadline, state.folderWatchDirty, force) {
		return
	}
	state.folderWatchDirty = false
	state.folderRowsSnapshot = nil
	clear(state.folderCache)
	active := make(map[string]struct{}, len(state.folderWatching))
	for _, path := range state.folderWatcher.WatchList() {
		active[path] = struct{}{}
	}
	reset := false
	for path, previous := range state.folderWatching {
		err := foldertree.CheckCanonicalPath(path)
		var current os.FileInfo
		if err == nil {
			current, err = folderWatchIdentity(path)
		}
		if err != nil {
			delete(state.folderExpanded, path)
			state.notice = "Folder unavailable: " + err.Error()
			reset = true
		} else if !os.SameFile(previous, current) {
			// A backend may keep the old handle and report the original name.
			// Closing the watcher releases handles that Remove(path) cannot find.
			reset = true
		} else if _, watched := active[path]; !watched {
			// The OS dropped the old directory watch. Paint can attach to its replacement.
			delete(state.folderWatching, path)
		}
	}
	if reset {
		state.stopFolderWatching()
	}
	state.folderWatchRefreshPending = true
}
