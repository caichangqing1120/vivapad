package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"vivapad/internal/crashguard"

	"github.com/vivaui/viva/gfx"
	"vivapad/internal/document"
	"vivapad/internal/largefile"
)

var (
	largeReplaceConfirmID = tree.ID(page, "large-replace-confirm")
	largeReplaceCancelID  = tree.ID(page, "large-replace-cancel")
	largeReplaceBackdrop  = tree.ID(page, "large-replace-backdrop")
)

type largeReplaceRequest struct {
	doc         *document.Document
	query       string
	replacement string
	options     document.SearchOptions
	match       largefile.Match
	one         bool
	indices     []int
	applying    bool
	cancel      context.CancelFunc
	reply       chan largeReplaceReply
}

type largeReplaceReply struct {
	count int
	err   error
}

func (state *model) largeReplaceWritable(doc *document.Document) (bool, error) {
	if doc.OverlayEditing() {
		return false, document.ErrLargeFileReadOnly
	}
	if state.readOnly[doc] || state.monitors[doc] != nil {
		return false, nil
	}
	readonly, err := document.FileReadOnly(doc.Path)
	return !readonly && err == nil, err
}

func (state *model) prepareLargeReplace(one bool) {
	if state.largeReplace != nil {
		return
	}
	doc := state.space.Current()
	if doc.OverlayEditing() {
		if one {
			state.replaceOneInLargeOverlay(doc)
			return
		}
		sess := state.ensureDocSession(doc)
		sess.largeOverlayReplacePrompt = true
		sess.largeOverlayReplaceOne = one
		state.notice = document.ErrLargeFileReadOnly.Error()
		state.invalidator.Invalidate()
		return
	}
	if doc.LargeFile() == nil {
		return
	}
	query := state.query.CommittedString()
	if query == "" {
		state.notice = "Enter text to find"
		return
	}
	writable, err := state.largeReplaceWritable(doc)
	if err != nil {
		state.notice = "File state changed; reload from disk and try again"
		return
	}
	if !writable {
		state.notice = "Turn off read-only or monitoring before replacing this file"
		return
	}
	request := &largeReplaceRequest{doc: doc, query: query, replacement: state.replacement.CommittedString(),
		options: state.searchOptions, one: one}
	for index, opened := range state.space.Documents {
		if opened.Path != doc.Path {
			if sameLargeReplaceFile(opened.Path, doc.Path) {
				state.notice = "Close other paths to this file before replacing it"
				return
			}
			continue
		}
		if opened.OverlayEditing() || opened.Dirty() || state.readOnly[opened] || state.monitors[opened] != nil {
			state.notice = "Save modified tabs and turn off read-only or monitoring before replacing this file"
			return
		}
		request.indices = append(request.indices, index)
	}
	if one {
		view := state.largeView(doc, state.activePane)
		if view.hit.Line != 0 && view.hit.Line >= view.loadedTop && view.hit.Line < view.loadedTop+len(view.lines) {
			line := view.lines[view.hit.Line-view.loadedTop]
			if view.hit.Offset < line.DisplayOffset || view.hit.End > line.DisplayOffset+int64(len(line.Text)) {
				state.notice = "Match extends beyond the visible segment; use Replace All or narrow the search"
				return
			}
		}
		if !largeHitSelected(view) {
			state.find(false)
			return
		}
		request.match = view.hit
	}
	state.cancelLargeSearch()
	state.largeReplace = request
	state.largeReplaceConfirmOpen = true
}

func (state *model) replaceOneInLargeOverlay(doc *document.Document) {
	query := state.query.CommittedString()
	if query == "" {
		state.notice = "Enter text to find"
		return
	}
	if state.isReadOnly(doc) || state.monitors[doc] != nil {
		state.notice = "Turn off read-only or monitoring before replacing this file"
		return
	}
	view := state.largeView(doc, state.activePane)
	ov := doc.Overlay()
	if ov == nil || !largeHitSelected(view) {
		state.find(false)
		return
	}
	if view.hitHasIdentity && (view.hitQuery != query || view.hitOptions != state.searchOptions || view.hitOverlayVersion != ov.Version()) {
		view.hit = largefile.Match{}
		view.hitHasIdentity = false
		state.find(false)
		return
	}
	if view.hit.End <= view.hit.Offset || view.hit.End-view.hit.Offset > 1<<20 {
		state.notice = "Match extends beyond the visible segment; use Replace All or narrow the search"
		return
	}
	const ctxPad = int64(4096)
	ctxStart := max(int64(0), view.hit.Offset-ctxPad)
	ctxEnd := min(ov.Len(), view.hit.End+ctxPad)
	buf := make([]byte, ctxEnd-ctxStart)
	n, err := ov.ReadAt(buf, ctxStart)
	if err != nil && n == 0 {
		state.notice = err.Error()
		return
	}
	ctxText := string(buf[:n])
	relStart := int(view.hit.Offset - ctxStart)
	relEnd := int(view.hit.End - ctxStart)
	if relStart < 0 || relEnd > len(ctxText) || relStart >= relEnd {
		view.hit = largefile.Match{}
		view.hitHasIdentity = false
		state.find(false)
		return
	}
	if nl := strings.LastIndexByte(ctxText[:relStart], '\n'); nl >= 0 {
		ctxText = ctxText[nl+1:]
		relStart -= nl + 1
		relEnd -= nl + 1
	}
	if nl := strings.IndexByte(ctxText[relEnd:], '\n'); nl >= 0 {
		ctxText = ctxText[:relEnd+nl]
	}
	edits, err := document.ReplacementEditsInText(ctxText, query, state.replacement.CommittedString(), state.searchOptions)
	if err != nil {
		state.notice = err.Error()
		return
	}
	var matchedEdit *document.ReplacementEdit
	for i := range edits {
		if edits[i].Start == relStart && edits[i].End == relEnd {
			matchedEdit = &edits[i]
			break
		}
	}
	if matchedEdit == nil {
		view.hit = largefile.Match{}
		view.hitHasIdentity = false
		state.find(false)
		return
	}
	if !state.replaceLarge(doc, view.hit.Offset, view.hit.End, matchedEdit.Text) {
		return
	}
	view.hit = largefile.Match{}
	view.hitHasIdentity = false
	state.find(false)
}

func largeHitSelected(view *largeView) bool {
	if view.hit.Line == 0 || view.loadedTop != view.top || view.anchor == view.caret {
		return false
	}
	index := view.hit.Line - view.loadedTop
	if index < 0 || index >= len(view.lines) || index >= len(view.starts) {
		return false
	}
	line := view.lines[index]
	visibleEnd := line.DisplayOffset + int64(len(line.Text))
	if view.hit.Offset < line.DisplayOffset || view.hit.Offset >= visibleEnd || view.hit.End > visibleEnd || view.hit.End <= view.hit.Offset {
		return false
	}
	start := view.starts[index]
	return min(view.anchor, view.caret) == start+int(view.hit.Offset-line.DisplayOffset) &&
		max(view.anchor, view.caret) == start+int(min(view.hit.End, visibleEnd)-line.DisplayOffset)
}

func (state *model) startLargeReplaceApply() {
	request := state.largeReplace
	if request == nil || request.applying || !state.largeReplaceConfirmOpen {
		return
	}
	if state.documentIndex(request.doc) < 0 || state.space.Current() != request.doc {
		state.notice = "File state changed; cancel and try again"
		return
	}
	for _, index := range request.indices {
		if index >= len(state.space.Documents) {
			state.notice = "File state changed; cancel and try again"
			return
		}
		opened := state.space.Documents[index]
		if opened.Path != request.doc.Path || opened.OverlayEditing() || opened.Dirty() || state.readOnly[opened] || state.monitors[opened] != nil {
			state.notice = "File state changed; cancel and try again"
			return
		}
	}
	for _, opened := range state.space.Documents {
		if opened.Path != request.doc.Path && sameLargeReplaceFile(opened.Path, request.doc.Path) {
			state.notice = "Close other paths to this file before replacing it"
			return
		}
	}
	state.cancelLargeSearch()
	ctx, cancel := context.WithCancel(context.Background())
	request.cancel, request.reply, request.applying = cancel, make(chan largeReplaceReply, 1), true
	state.notice = "Replacing large file..."
	wake := state.invalidator.Invalidate
	crashguard.Go(func() {
		var reply largeReplaceReply
		file := request.doc.LargeFile()
		if request.one {
			var changed bool
			changed, reply.err = file.ReplaceOne(ctx, request.query, request.replacement, largefile.SearchOptions(request.options), request.match)
			if changed {
				reply.count = 1
			}
		} else {
			reply.count, reply.err = file.ReplaceAll(ctx, request.query, request.replacement, largefile.SearchOptions(request.options))
		}
		request.reply <- reply
		wake()
	})
}

func sameLargeReplaceFile(openedPath, plannedPath string) bool {
	if matchesReplacePath(openedPath, plannedPath) {
		return true
	}
	if openedPath == "" {
		return false
	}
	opened, err := os.Stat(openedPath)
	if err != nil {
		return false
	}
	planned, err := os.Stat(plannedPath)
	return err == nil && os.SameFile(opened, planned)
}

func (state *model) cancelLargeReplace() {
	request := state.largeReplace
	if request == nil {
		return
	}
	if request.applying {
		request.cancel()
		state.notice = "Canceling large file replacement..."
		return
	}
	state.largeReplace, state.largeReplaceConfirmOpen = nil, false
	state.requestEditorCommandFocus()
}

func (state *model) consumeLargeReplace() {
	request := state.largeReplace
	if request == nil || !request.applying {
		return
	}
	select {
	case reply := <-request.reply:
		request.cancel()
		state.largeReplace, state.largeReplaceConfirmOpen = nil, false
		if reply.err != nil {
			if errors.Is(reply.err, largefile.ErrChanged) {
				state.notice = "Large file changed on disk; reload from disk and try again"
			} else {
				state.notice = reply.err.Error()
			}
			state.requestEditorCommandFocus()
			return
		}
		if reply.count == 0 {
			state.notice = "No changes to replace"
			state.requestEditorCommandFocus()
			return
		}
		state.discardFileResults()
		for _, index := range request.indices {
			if state.reloadDocument(index, false) == nil {
				state.notice = "File replaced on disk, but a tab failed to reload: " + state.notice
				return
			}
		}
		state.notice = fmt.Sprintf("Replaced %d occurrence(s) on disk", reply.count)
		state.requestEditorCommandFocus()
	default:
	}
}

var largeReplaceHeaderCloseID = tree.ID(page, "large-replace-header-close")

func (state *model) paintLargeReplaceConfirm(canvas *gfx.Canvas, size gfx.Size) {
	request := state.largeReplace
	if request == nil || !state.largeReplaceConfirmOpen {
		return
	}
	palette := state.palette()
	width, height := min(float32(510), size.Width-32), float32(308)
	verb := state.tr("Replace all in", "全部替换")
	if request.one {
		verb = state.tr("Replace match in", "替换一处匹配")
	}
	shell, closeShell, closed := state.beginModalShell(canvas, size, modalShellSpec{
		EscapeID:      largeReplaceCancelID,
		HeaderCloseID: largeReplaceHeaderCloseID,
		BackdropLabel: state.tr("Large file replacement confirmation", "大文件替换确认"),
		Title:         fmt.Sprintf("%s %s?", verb, filepath.Base(request.doc.Path)),
		Width:         width,
		Height:        height,
		OnClose:       state.cancelLargeReplace,
	})
	if closed {
		return
	}
	defer closeShell()
	x, y := shell.X, shell.Y
	preview := canvas.FitLine(request.query+" -> "+request.replacement, 12, gfx.WeightRegular, width-40)
	state.interfaceLabel(canvas, preview, gfx.Rect{X: x + 20, Y: y + 53, Width: width - 40, Height: 26}, palette.text, 12)
	warning := state.tr("Changes are written directly to disk and cannot be undone.", "修改将直接写入磁盘，无法撤销。")
	state.interfaceLabel(canvas, warning, gfx.Rect{X: x + 20, Y: y + 87, Width: width - 40, Height: 28}, palette.muted, 12)
	lineScope := state.tr("Large-file search/replacement matches within a line only", "大文件查找和替换仅匹配同一行内的内容")
	state.interfaceLabel(canvas, lineScope, gfx.Rect{X: x + 20, Y: y + 118, Width: width - 40, Height: 28}, palette.muted, 12)
	metadata := state.tr("File ACLs and extended attributes may be lost.", "文件 ACL 和扩展属性可能丢失。")
	state.interfaceLabel(canvas, metadata, gfx.Rect{X: x + 20, Y: y + 149, Width: width - 40, Height: 28}, palette.muted, 12)
	links := state.tr("Hard links and special permission bits may be lost.", "硬链接关系和特殊权限位可能丢失。")
	state.interfaceLabel(canvas, links, gfx.Rect{X: x + 20, Y: y + 180, Width: width - 40, Height: 28}, palette.muted, 12)
	if request.applying {
		message := state.tr("Writing replacement...", "正在写入替换结果…")
		state.interfaceLabel(canvas, message, gfx.Rect{X: x + 20, Y: y + 211, Width: width - 40, Height: 24}, palette.muted, 12)
	}
	cancelLabel := state.tr("Cancel", "取消")
	replaceLabel := state.tr("Replace", "替换")
	cancelW := max(float32(84), state.settingsButtonWidth(canvas, cancelLabel))
	replaceW := max(float32(84), state.settingsButtonWidth(canvas, replaceLabel))
	replaceX := x + width - 20 - replaceW
	cancelX := replaceX - 8 - cancelW
	if state.paintDialogButton(canvas, largeReplaceCancelID, gfx.Rect{X: cancelX, Y: y + height - 48, Width: cancelW, Height: 30}, cancelLabel, false, false) {
		state.cancelLargeReplace()
	}
	if !request.applying {
		if state.paintDialogButton(canvas, largeReplaceConfirmID, gfx.Rect{X: replaceX, Y: y + height - 48, Width: replaceW, Height: 30}, replaceLabel, true, false) {
			state.startLargeReplaceApply()
		}
	}
}
