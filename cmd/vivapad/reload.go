package main

import (
	"errors"
	"fmt"

	"github.com/vivaui/viva/gfx"
	"vivapad/internal/document"
)

func (state *model) requestReload() {
	index := state.space.Active
	doc := state.space.Current()
	if doc.Path == "" {
		state.notice = "Save the document before reloading from disk"
		state.requestEditorCommandFocus()
		return
	}
	if doc.Dirty() {
		state.pendingReload = index
		return
	}
	state.reloadDocument(index, false)
	state.requestEditorCommandFocus()
}

func (state *model) cancelReload() {
	state.pendingReload = -1
	state.requestEditorCommandFocus()
}

// reloadedNotice composes the reload notice from the replacement name and the
// change-history observation it already produced. The error is carried verbatim
// so it is never lost behind a bare success message.
func reloadedNotice(name string, historyErr error) string {
	notice := "Reloaded " + name
	if historyErr != nil {
		notice += "; " + historyErr.Error()
	}
	return notice
}

// reloadDocument reloads one tab and reports an unavailable replacement history
// through state.notice. It returns the replacement document, or nil when the
// reload failed.
func (state *model) reloadDocument(index int, discard bool) *document.Document {
	doc, _ := state.reloadDocumentWithHistory(index, discard)
	return doc
}

// reloadDocumentWithHistory is reloadDocument plus the replacement source's
// explicit change-history error. Callers that compose their own notice (the file
// monitor) must carry this returned error instead of re-deriving it: the
// consumer is stateful, so a second ChangeHistory call would sync again rather
// than report the same lifecycle observation.
func (state *model) reloadDocumentWithHistory(index int, discard bool) (*document.Document, error) {
	if state.largeSave != nil {
		state.notice = document.ErrOverlaySaveInProgress.Error()
		return nil, nil
	}
	previous := state.space.Documents[index]
	state.cancelDocumentComposition(previous)
	var oldErr error
	if discard {
		_, oldErr = state.space.ReloadDiscard(index)
	} else {
		_, oldErr = state.space.Reload(index)
	}
	if oldErr != nil {
		var decodeErr *document.DecodeError
		if errors.As(oldErr, &decodeErr) {
			state.notice = fmt.Sprintf("Reload failed: %v (%s)", decodeErr.Err, decodeErr.Path) + state.hexDecodeHint(oldErr)
			state.offerHexForDecodeError(oldErr)
		} else {
			state.notice = "Reload failed: " + oldErr.Error()
		}
		return nil, nil
	}
	current := state.space.Documents[index]
	state.clearHexOfferPath(current.Path)
	state.rebindReloadedDocument(previous, current)
	if current.Lightweight() || current.LargeFile() != nil {
		state.notice = reloadedNotice(current.Name, nil)
		return current, nil
	}
	// Observe the replacement once so a constructor failure is not hidden by
	// an empty marker history or overwritten by the caller's success notice.
	_, historyErr := current.ChangeHistory()
	state.notice = reloadedNotice(current.Name, historyErr)
	return current, historyErr
}

func (state *model) rebindReloadedDocument(previous, current *document.Document) {
	current.RTL = previous.RTL
	previousValue := previous.Editor.String()
	previousRectangles := state.rectangles
	language, selected := state.languages[previous]
	state.rebindBookmarksOnReload(previous, current)
	if state.readOnly[previous] {
		state.readOnly[current] = true
	}
	current.Editor.MoveTo(min(previous.Editor.Caret(), current.Editor.RuneCount()), false)
	state.replacePaneDocument(previous, current)
	// Reload replaces the document object, but it is still the same tab in a pending batch close.
	for index := range state.batchQueue {
		if state.batchQueue[index].doc == previous {
			state.batchQueue[index].doc = current
		}
	}
	if state.batchKeep == previous {
		state.batchKeep = current
	}
	// Monitoring can reload a tab while window close waits on another tab.
	for index, doc := range state.closingDocs {
		if doc == previous {
			state.closingDocs[index] = current
		}
	}
	if state.closingActive == previous {
		state.closingActive = current
	}
	for pane, doc := range state.closingPaneDocs {
		if doc == previous {
			state.closingPaneDocs[pane] = current
		}
	}
	if owner, ok := state.closingOwners[previous]; ok {
		delete(state.closingOwners, previous)
		state.closingOwners[current] = owner
	}
	if editor := state.editors[previous]; editor != nil {
		state.editors[current] = editor
	}
	if editor := state.secondEditors[previous]; editor != nil {
		state.secondEditors[current] = editor
	}
	for pane, anchor := range state.paneTabAnchor {
		if anchor == previous {
			state.paneTabAnchor[pane] = current
		}
	}
	if watcher := state.monitors[previous]; watcher != nil {
		delete(state.monitors, previous)
		state.monitors[current] = watcher
	}
	if state.monitorPaused[previous] {
		delete(state.monitorPaused, previous)
		if state.monitorPaused == nil {
			state.monitorPaused = make(map[*document.Document]bool)
		}
		state.monitorPaused[current] = true
	}
	if color := state.tabColors[previous]; color > 0 {
		state.tabColors[current] = color
	}
	state.releaseDocument(previous)
	for pane, selection := range previousRectangles {
		if selection.doc != previous || state.paneDocument(pane) != current {
			continue
		}
		if rebased, ok := rebaseRectangleOnReload(selection, previousValue, current.Editor.String()); ok {
			rebased.doc = current
			state.rectangles[pane] = rebased
			if pane == state.activePane && rebased.active && previousValue != current.Editor.String() {
				current.Editor.MoveTo(rebased.caret, false)
			}
		}
	}
	if selected {
		state.languages[current] = language
	}
}

var reloadHeaderCloseID = tree.ID(page, "reload-header-close")

func (state *model) paintReloadDialog(canvas *gfx.Canvas, size gfx.Size) {
	palette := state.palette()
	if state.pendingReload >= len(state.space.Documents) {
		state.pendingReload = -1
		return
	}
	width := min(float32(388), size.Width-32)
	name := state.space.Documents[state.pendingReload].Name
	shell, closeShell, closed := state.beginModalShell(canvas, size, modalShellSpec{
		EscapeID:      reloadCancelID,
		HeaderCloseID: reloadHeaderCloseID,
		BackdropLabel: state.tr("Reload confirmation", "确认重新加载"),
		Title:         fmt.Sprintf(state.tr("Reload %s from disk?", "从磁盘重新加载 %s？"), name),
		Width:         width,
		Height:        158,
		OnClose:       state.cancelReload,
	})
	if closed {
		return
	}
	defer closeShell()
	x, y := shell.X, shell.Y
	smallLabel(canvas, state.tr("Unsaved changes in this tab will be discarded.", "此标签页中未保存的更改将被丢弃。"), gfx.Rect{X: x + 20, Y: y + 56, Width: width - 40, Height: 25}, palette.muted, 12)
	// Secondary action (Cancel) on left, primary action (Reload) on right.
	for _, item := range []struct {
		id      gfx.ID
		label   string
		x       float32
		primary bool
	}{
		{reloadCancelID, state.tr("Cancel", "取消"), x + width - 196, false},
		{reloadConfirmID, state.tr("Reload", "重新加载"), x + width - 104, true},
	} {
		bounds := gfx.Rect{X: item.x, Y: y + 105, Width: 80, Height: 30}
		if state.paintDialogButton(canvas, item.id, bounds, item.label, item.primary, false) {
			index := state.pendingReload
			if item.id == reloadConfirmID {
				state.pendingReload = -1
				state.reloadDocument(index, true)
				state.requestEditorCommandFocus()
			} else {
				state.cancelReload()
			}
		}
	}
}
