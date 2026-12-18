package main

import (
	"errors"
	"os"
	"time"

	"vivapad/internal/document"
	"vivapad/internal/largefile"
)

func (state *model) toggleMonitoring() {
	doc := state.paneDocument(state.activePane)
	if state.monitors[doc] != nil {
		state.stopMonitor(doc)
		state.notice = "Monitoring stopped for " + doc.Name
		return
	}
	if doc.Path == "" {
		state.notice = "Save the document before monitoring it"
		return
	}
	if doc.OverlayEditing() {
		state.notice = document.ErrLargeFileReadOnly.Error()
		return
	}
	if doc.Dirty() {
		state.notice = "Save changes before monitoring " + doc.Name
		return
	}
	if len(state.monitors) >= 64 {
		state.notice = "Too many monitored documents"
		return
	}
	if err := doc.CheckDiskPath(); err != nil {
		state.notice = "Monitoring unavailable: " + err.Error()
		return
	}
	watcher, err := newFileMonitor(doc.Path, state.invalidator.Invalidate, 250*time.Millisecond)
	if err != nil {
		state.notice = "Monitoring unavailable: " + err.Error()
		return
	}
	if state.monitors == nil {
		state.monitors = make(map[*document.Document]*fileMonitor)
	}
	if state.monitorPaused == nil {
		state.monitorPaused = make(map[*document.Document]bool)
	}
	delete(state.monitorPaused, doc)
	state.monitors[doc] = watcher
	state.notice = "Monitoring " + doc.Name
	if doc.LargeFile() != nil {
		state.refreshLargeMonitor(doc)
		if state.documentIndex(doc) >= 0 {
			state.followLargeTail(doc)
		}
	}
	state.invalidator.Invalidate()
}

func (state *model) stopMonitor(doc *document.Document) {
	delete(state.monitorPaused, doc)
	if watcher := state.monitors[doc]; watcher != nil {
		delete(state.monitors, doc)
		closeFileWatcher(func() { _ = watcher.Close() })
	}
}

func (state *model) stopMonitorAfterPathChange(doc *document.Document) {
	if watcher := state.monitors[doc]; watcher != nil && watcher.path != doc.Path {
		state.stopMonitor(doc)
		state.notice += "; monitoring stopped"
	}
}

func (state *model) stopAllMonitors() {
	for doc := range state.monitors {
		state.stopMonitor(doc)
	}
}

// monitoringUpdatedNotice composes the file-monitor success notice from the
// reload observation. historyErr is the error the reload already reported for
// the replacement's change-history source; it is carried verbatim so a caller
// cannot overwrite it with a bare success message. It deliberately does not
// query the document again: the consumer is stateful and a second ChangeHistory
// call would be a new sync, not the same lifecycle observation.
func monitoringUpdatedNotice(name string, historyErr error) string {
	notice := "Monitoring updated " + name
	if historyErr != nil {
		notice += "; " + historyErr.Error()
	}
	return notice
}

func (state *model) consumeMonitorChanges() {
	for doc, watcher := range state.monitors {
		changed, missing, err := watcher.Consume()
		if err != nil {
			state.stopMonitor(doc)
			state.notice = "Monitoring stopped: " + err.Error()
			state.invalidator.Invalidate()
			continue
		}
		if !changed {
			continue
		}
		if doc.Dirty() {
			state.stopMonitor(doc)
			state.notice = "Monitoring stopped: unsaved changes"
			state.invalidator.Invalidate()
			continue
		}
		if err := doc.CheckDiskPath(); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				if !missing {
					continue // Let the watcher confirm the absence.
				}
				state.notice = "Monitoring stopped: file missing or renamed"
			} else {
				state.notice = "Monitoring stopped: " + err.Error()
			}
			state.stopMonitor(doc)
			state.invalidator.Invalidate()
			continue
		}
		if doc.LargeFile() != nil {
			state.refreshLargeMonitor(doc)
			continue
		}
		unchanged, err := doc.DiskMatchesSaved()
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			state.notice = "Monitoring read failed: " + err.Error()
			state.invalidator.Invalidate()
			continue
		}
		if unchanged {
			continue
		}
		index := state.documentIndex(doc)
		if index < 0 {
			state.stopMonitor(doc)
			continue
		}
		wasPaused := state.monitorPaused[doc]
		var savedScroll [2]float32
		var savedCaret int
		if wasPaused && doc.LargeFile() == nil && doc.Editor != nil {
			savedCaret = doc.Editor.Caret()
			for pane := range state.paneDocs {
				if state.paneDocs[pane] == doc && (pane == 0 || state.splitEnabled) {
					savedScroll[pane] = state.codeEditorForPane(pane).ScrollY()
				}
			}
		}
		updated, historyErr := state.reloadDocumentWithHistory(index, false)
		if updated == nil {
			state.invalidator.Invalidate()
			continue
		}
		if updated.LargeFile() != nil {
			state.followLargeTail(updated)
			state.notice = monitoringUpdatedNotice(updated.Name, nil)
			state.invalidator.Invalidate()
			continue
		}
		if !state.monitorPaused[updated] {
			updated.Editor.MoveTo(updated.Editor.RuneCount(), false)
			for pane := range state.paneDocs {
				if state.paneDocs[pane] == updated && (pane == 0 || state.splitEnabled) {
					state.codeEditorForPane(pane).Reveal(updated.Editor.ByteOffset(updated.Editor.Caret()))
				}
			}
			state.ensureDocSession(updated).pendingFollowBottom = true
		} else if wasPaused && updated.Editor != nil {
			clampedCaret := min(max(0, savedCaret), updated.Editor.RuneCount())
			updated.Editor.MoveTo(clampedCaret, false)
			for pane := range state.paneDocs {
				if state.paneDocs[pane] == updated && (pane == 0 || state.splitEnabled) {
					ed := state.codeEditorForPane(pane)
					ed.SetScrollY(min(savedScroll[pane], ed.MaxScrollY()))
				}
			}
		}
		// Carry the reload's change-history observation into this notice; do not
		// call ChangeHistory again (the consumer is stateful and a second sync is
		// not the same observation).
		state.notice = monitoringUpdatedNotice(updated.Name, historyErr)
		state.invalidator.Invalidate()
	}
}

func (state *model) followLargeTail(doc *document.Document) {
	if state.monitorPaused[doc] {
		return
	}
	owner := state.paneOwner[doc]
	if !state.splitEnabled {
		owner = 0
	}
	for pane := range state.paneDocs {
		if views := state.largeViews[doc]; views[pane] != nil || pane == owner || state.paneDocument(pane) == doc && (pane == 0 || state.splitEnabled) {
			view := state.largeView(doc, pane)
			view.move(view.bottom(doc.LineCount()))
			view.end = true
		}
	}
}

func (state *model) refreshLargeMonitor(doc *document.Document) {
	changed, err := doc.LargeFile().Refresh()
	if errors.Is(err, largefile.ErrChanged) {
		updated := state.reloadDocument(state.documentIndex(doc), false)
		if updated != nil {
			if updated.LargeFile() != nil {
				state.followLargeTail(updated)
			} else if !state.monitorPaused[updated] {
				updated.Editor.MoveTo(updated.Editor.RuneCount(), false)
				for pane := range state.paneDocs {
					if state.paneDocument(pane) == updated && (pane == 0 || state.splitEnabled) {
						state.codeEditorForPane(pane).Reveal(updated.Editor.ByteOffset(updated.Editor.Caret()))
					}
				}
				state.ensureDocSession(updated).pendingFollowBottom = true
			}
			state.notice = monitoringUpdatedNotice(updated.Name, nil)
		}
	} else if err != nil {
		state.notice = "Monitoring read failed: " + err.Error()
	} else if changed {
		state.followLargeTail(doc)
		state.notice = monitoringUpdatedNotice(doc.Name, nil)
	}
	state.invalidator.Invalidate()
}

func (state *model) resumeMonitoringFollow(doc *document.Document) {
	if doc == nil {
		return
	}
	delete(state.monitorPaused, doc)
	if doc.LargeFile() != nil {
		state.followLargeTail(doc)
	} else if doc.Editor != nil {
		doc.Editor.MoveTo(doc.Editor.RuneCount(), false)
		for pane := range state.paneDocs {
			if state.paneDocument(pane) == doc && (pane == 0 || state.splitEnabled) {
				ed := state.codeEditorForPane(pane)
				ed.Reveal(doc.Editor.ByteOffset(doc.Editor.Caret()))
				ed.SetScrollY(ed.MaxScrollY())
			}
		}
		state.ensureDocSession(doc).pendingFollowBottom = true
	}
	state.invalidator.Invalidate()
}
