package main

import (
	"fmt"
	"strconv"
	"strings"

	"vivapad/internal/document"
	"vivapad/internal/largefile"
)

func (state *model) finishClose(discard bool) {
	index := state.pendingClose
	if index < 0 {
		return
	}
	if !discard && !state.save(index, false) {
		return
	}
	closed := state.space.Documents[index]
	if state.updates.restarting && state.allowClose != nil {
		state.updates.approved[closed] = true
		allow := state.allowClose
		state.pendingClose, state.allowClose = -1, nil
		state.continueWindowClose(allow)
		return
	}
	if err := state.space.Close(index, true); err != nil {
		state.notice = err.Error()
		return
	}
	if state.allowClose != nil && state.sessionPath != "" && closed.Path != "" {
		if state.closingTabSettings == nil {
			state.closingTabSettings = make(map[*document.Document]sessionTabSettings)
		}
		state.closingTabSettings[closed] = state.sessionSettingsForTab(closed)
	}
	state.recordClosed(closed)
	state.releaseDocument(closed)
	state.rebindClosedDocument(closed)
	state.pendingClose = -1
	if state.allowClose != nil {
		allow := state.allowClose
		state.allowClose = nil
		state.continueWindowClose(allow)
	} else if state.batchActive {
		state.batchClosed++
		state.continueBatchClose()
	}
}

func (state *model) cancelClose() {
	if state.updates.restarting {
		state.updates.restarting, state.updates.approved = false, nil
		state.clearCloseSnapshot()
		state.openUpdatePreferences()
		return
	}
	if state.batchActive {
		state.notice = "Batch close canceled after " + strconv.Itoa(state.batchClosed) + " tab(s)"
		state.batchActive, state.batchQueue, state.batchKeep, state.batchClosed = false, nil, nil, 0
	}
	state.clearCloseSnapshot()
	state.focusViewRequested, state.focusViewArmed = true, false
	state.invalidator.Invalidate()
}

func (state *model) goToLine() {
	value := strings.TrimSpace(state.goToField.String())
	line, err := strconv.Atoi(value)
	if doc := state.space.Current(); doc.LargeFile() != nil {
		progress := doc.LargeFile().Progress()
		switch strings.ToLower(value) {
		case "first", "start":
			line, err = 1, nil
		case "last", "end":
			view := state.largeView(doc, state.activePane)
			view.move(view.bottom(progress.Lines))
			view.end = true
			state.goToOpen, state.notice = false, ""
			return
		}
		if err != nil || line < 1 || progress.Done && line > progress.Lines {
			state.notice = fmt.Sprintf("Enter a line from 1 to %d", progress.Lines)
			return
		}
		state.jumpLarge(doc, line, largefile.Match{})
		state.goToOpen, state.notice = false, ""
		if line > progress.Lines {
			state.notice = fmt.Sprintf("Indexing to line %d...", line)
		}
		return
	}
	if err != nil || !state.space.Current().GoToLine(line) {
		state.notice = "Enter a line from 1 to " + strconv.Itoa(state.space.Current().LineCount())
		return
	}
	state.goToOpen, state.notice = false, ""
}
