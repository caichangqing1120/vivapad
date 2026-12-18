package main

import (
	"fmt"
	"strconv"
	"strings"

	"vivapad/internal/document"
	"vivapad/internal/largefile"
)

func (state *model) finishClose(discard bool) {
	if state.largeSave != nil {
		return
	}
	index := state.pendingClose
	if index < 0 {
		return
	}
	if !discard && !state.save(index, false) {
		if job := state.largeSave; job != nil && job.doc == state.space.Documents[index] {
			job.closeAfter = true
		}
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
	if discard && closed.Path == "" && closed.LargeFile() == nil && closed.Editor != nil {
		if _, err := state.recordClosedDraftChecked(closed); err != nil {
			return
		}
	}
	if err := state.removeOverlayJournal(closed); err != nil {
		state.notice = state.tr("Cannot discard recovery journal: ", "无法丢弃恢复日志：") + err.Error()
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

func parseLineColInput(value string) (line, col int, ok bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, 0, false
	}
	if left, right, hasCol := strings.Cut(value, ":"); hasCol {
		l, err1 := strconv.Atoi(strings.TrimSpace(left))
		if err1 != nil || l < 1 {
			return 0, 0, false
		}
		right = strings.TrimSpace(right)
		if right == "" {
			return l, 1, true
		}
		c, err2 := strconv.Atoi(right)
		if err2 != nil || c < 1 {
			return 0, 0, false
		}
		return l, c, true
	}
	l, err := strconv.Atoi(value)
	if err != nil || l < 1 {
		return 0, 0, false
	}
	return l, 1, true
}

func (state *model) goToLineCol(doc *document.Document, line, col int) bool {
	if doc == nil || doc.Editor == nil || !doc.GoToLine(line) {
		return false
	}
	if col > 1 {
		start := doc.Editor.Caret()
		doc.Editor.MoveLineBoundary(true, false)
		lineEnd := doc.Editor.Caret()
		target := min(start+col-1, lineEnd)
		doc.Editor.MoveTo(target, false)
	}
	if ed := state.codeEditorForPane(state.activePane); ed != nil {
		ed.Reveal(doc.Editor.ByteOffset(doc.Editor.Caret()))
	}
	return true
}

func (state *model) goToLine() {
	value := strings.TrimSpace(state.goToField.String())
	line, col, ok := parseLineColInput(value)
	doc := state.space.Current()
	if doc.LargeFile() != nil {
		progress := doc.LargeProgress()
		switch strings.ToLower(value) {
		case "first", "start":
			line, col, ok = 1, 1, true
		case "last", "end":
			view := state.largeView(doc, state.activePane)
			view.move(view.bottom(progress.Lines))
			view.end = true
			state.goToOpen, state.notice = false, ""
			return
		}
		if !ok || line < 1 || progress.Done && line > progress.Lines {
			state.notice = fmt.Sprintf(state.tr("Enter a line from 1 to %d", "请输入 1 到 %d 之间的行号"), progress.Lines)
			return
		}
		state.jumpLargeCol(doc, line, col, largefile.Match{})
		state.goToOpen, state.notice = false, ""
		if line > progress.Lines {
			state.notice = fmt.Sprintf(state.tr("Indexing to line %d...", "正在索引至第 %d 行…"), line)
		}
		return
	}
	switch strings.ToLower(value) {
	case "first", "start":
		line, col, ok = 1, 1, true
	case "last", "end":
		line, col, ok = doc.LineCount(), 1, true
	}
	if !ok || !state.goToLineCol(doc, line, col) {
		state.notice = fmt.Sprintf(state.tr("Enter a line from 1 to %d", "请输入 1 到 %d 之间的行号"), doc.LineCount())
		return
	}
	state.goToOpen, state.notice = false, ""
}
