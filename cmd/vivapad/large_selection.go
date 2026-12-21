package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
	"vivapad/internal/crashguard"

	"vivapad/internal/document"
	"vivapad/internal/largefile"
)

var largeCopyLimit int64 = 128 << 20

// The worker captures this seam before starting. Tests can stop at an exact
// chunk boundary without polling clocks or touching the system clipboard.
var largeCopyReadAt = func(ctx context.Context, source io.ReaderAt, p []byte, off int64) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	return source.ReadAt(p, off)
}

var errLargeCopyChanged = errors.New("large-file copy source changed")

type largeCopyJob struct {
	doc     *document.Document
	view    *largeView
	pane    int
	overlay *largefile.ObservedOverlay
	base    *largefile.File
	version uint64
	length  int64
	cut     bool
	cancel  context.CancelFunc
	done    chan struct{}
	value   string // published by closing done; clipboard writes belong to UI
	err     error
}

func largeSelectionSize(size int64) string {
	if size >= 1<<20 {
		return fmt.Sprintf("%.1f MiB", float64(size)/(1<<20))
	}
	return fmt.Sprintf("%.1f KiB", float64(size)/(1<<10))
}

func (state *model) largeSelectionNotice(doc *document.Document) string {
	return fmt.Sprintf(state.tr("Selected entire document (%s)", "已选中整个文档（%s）"), largeSelectionSize(doc.LargeContentLen()))
}

func (state *model) selectAllLarge(doc *document.Document) {
	state.cancelLargeComposition(doc)
	state.cancelLargeEnd()
	view := state.largeView(doc, state.activePane)
	view.selectAll = true
	state.notice = state.largeSelectionNotice(doc)
	state.invalidator.Invalidate()
}

func (state *model) clearLargeSelection(doc *document.Document) {
	for _, view := range state.largeViews[doc] {
		if view != nil {
			if view.selectAll {
				view.selectAll = false
				view.anchor = view.caret
				state.clearLargeSelectionNotice()
			}
			view.rangeActive = false
		}
	}
}

func (state *model) largeByteSpan(doc *document.Document, startOff, endOff int64) (string, bool) {
	if startOff < 0 || endOff <= startOff || endOff > doc.LargeContentLen() {
		return "", false
	}
	spanLen := endOff - startOff
	if spanLen > largeCopyLimit {
		state.notice = state.tr("Selection too large to copy (limit 128 MiB)", "选中范围过大，无法复制（上限 128 MiB）")
		return "", false
	}
	if doc.OverlaySaving() || state.largeSave != nil {
		state.notice = state.tr("Saving large file; copy is unavailable", "正在保存大文件，暂时无法复制")
		return "", false
	}
	var source io.ReaderAt = doc.LargeFile()
	if doc.Overlay() != nil {
		source = doc.Overlay()
	}
	buf := make([]byte, spanLen)
	n, err := source.ReadAt(buf, startOff)
	if err != nil && !errors.Is(err, io.EOF) {
		state.notice = err.Error()
		return "", false
	}
	if n != len(buf) {
		state.notice = io.ErrUnexpectedEOF.Error()
		return "", false
	}
	return strings.ToValidUTF8(string(buf), "\uFFFD"), true
}

func (state *model) copyLargeByteSpan(doc *document.Document, startOff, endOff int64) {
	sanitized, ok := state.largeByteSpan(doc, startOff, endOff)
	if !ok {
		return
	}
	n := endOff - startOff
	if err := largeClipboardWrite(sanitized); err != nil {
		state.notice = err.Error()
		return
	}
	state.recordClipboardHistory(sanitized)
	lines := strings.Count(sanitized, "\n") + 1
	state.notice = fmt.Sprintf(state.tr("Copied %d lines (%s)", "已跨屏复制 %d 行（%s）"), lines, largeSelectionSize(int64(n)))
}

func (state *model) clearLargeSelectionNotice() {
	if strings.HasPrefix(state.notice, "Selected entire document (") || strings.HasPrefix(state.notice, "已选中整个文档（") {
		state.notice = ""
	}
}

// Selection collapse and a whole-document paste can target the true EOF past
// a clipped prefix. Keep the shown tail bounded; an unknown rune column is
// filled by the existing cancellable line-end worker after navigation.
func (state *model) revealLargeSelectionTail(doc *document.Document, column int) {
	if !doc.OverlayEditing() {
		return
	}
	view := state.largeView(doc, state.activePane)
	index := len(view.lines) - 1
	if index < 0 || !view.lines[index].Clipped {
		return
	}
	line := &view.lines[index]
	end := doc.Overlay().Len()
	start, err := doc.Overlay().AlignToRune(max(line.Offset, end-largefile.MaxLineBytes))
	if err != nil {
		state.notice = err.Error()
		return
	}
	data := make([]byte, end-start)
	if _, err = doc.Overlay().ReadAt(data, start); err != nil {
		state.notice = err.Error()
		return
	}
	line.DisplayOffset, line.Text = start, string(data)
	view.value = view.value[:view.starts[index]] + line.Text
	view.columnBase = 1
	if column > 0 {
		view.columnBase = column - utf8.RuneCountInString(line.Text)
	}
	view.windowFocus.Line = line.Number
	view.anchor, view.caret = len(view.value), len(view.value)
	state.codeEditor().Reveal(view.caret)
}

// Called before changing the active tab/pane, including paths which already
// changed Workspace.Current. The old pane binding remains the reliable owner.
func (state *model) leaveLargeDocument(next *document.Document) {
	if job := state.csvStats; job != nil && job.source.doc != next {
		state.cancelCSVStats()
	}
	for doc := range state.largeViews {
		if doc != next {
			state.cancelLargeComposition(doc)
			state.clearLargeSelection(doc)
		}
	}
	if job := state.largeCopy; job != nil && job.doc != next {
		state.cancelLargeCopy()
	}
}

func (state *model) cancelLargeCopy() {
	if job := state.largeCopy; job != nil {
		state.largeCopy = nil
		job.cancel()
		state.notice = state.tr("Copy canceled", "已取消复制")
	}
}

func (state *model) startLargeCopy(doc *document.Document, cut bool) {
	if state.largeCopy != nil {
		return
	}
	if cut && !state.largeInputAllowed(doc) {
		return
	}
	length := doc.LargeContentLen()
	if length > largeCopyLimit {
		state.notice = state.tr("Document too large to copy entirely (limit 128 MiB)", "文档过大，无法整体复制（上限 128 MiB）")
		return
	}
	// Save owns the engine lock until completion. Never wait on it from UI.
	if doc.OverlaySaving() || state.largeSave != nil {
		state.notice = state.tr("Saving large file; copy is unavailable", "正在保存大文件，暂时无法复制")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	job := &largeCopyJob{doc: doc, view: state.largeView(doc, state.activePane), pane: state.activePane,
		overlay: doc.Overlay(), base: doc.LargeFile(), length: length, cut: cut, cancel: cancel, done: make(chan struct{})}
	var source io.ReaderAt = job.base
	version := func() uint64 { return job.base.Progress().Revision }
	if job.overlay != nil {
		source = job.overlay
		version = job.overlay.Version
	}
	job.version = version()
	state.largeCopy = job
	state.notice = state.tr("Copying... (Esc to cancel)", "正在复制…（Esc 取消）")
	readAt, wake := largeCopyReadAt, state.invalidator.Invalidate
	crashguard.Go(func() {
		defer func() { close(job.done); wake() }()
		if job.err = ctx.Err(); job.err != nil {
			return
		}
		var value strings.Builder
		value.Grow(int(length)) // one bounded backing buffer; String adds no copy
		buf := make([]byte, min(int64(1<<20), length))
		for off := int64(0); off < length; {
			if job.err = ctx.Err(); job.err != nil {
				return
			}
			if version() != job.version {
				job.err = errLargeCopyChanged
				return
			}
			chunk := buf[:min(int64(len(buf)), length-off)]
			n, err := readAt(ctx, source, chunk, off)
			if err != nil || n != len(chunk) {
				job.err = err
				if job.err == nil {
					job.err = io.ErrUnexpectedEOF
				}
				return
			}
			value.Write(chunk)
			off += int64(n)
		}
		if version() != job.version {
			job.err = errLargeCopyChanged
		} else if job.err = ctx.Err(); job.err == nil {
			job.value = value.String()
		}
	})
}

func (state *model) consumeLargeCopy() {
	job := state.largeCopy
	if job == nil {
		return
	}
	select {
	case <-job.done:
	default:
		return
	}
	state.largeCopy = nil
	defer job.cancel()
	if state.documentIndex(job.doc) < 0 || state.paneDocument(job.pane) != job.doc || state.activePane != job.pane {
		return
	}
	changed := job.doc.Overlay() != job.overlay || job.doc.LargeFile() != job.base
	if job.overlay != nil {
		changed = changed || job.overlay.Version() != job.version
	} else {
		p := job.base.Progress()
		changed = changed || p.Revision != job.version || p.Size != job.length
	}
	if changed || errors.Is(job.err, errLargeCopyChanged) {
		state.notice = state.tr("Document changed; please retry", "文档已变化，请重试")
		return
	}
	if job.err != nil {
		state.notice = job.err.Error()
		return
	}
	if job.cut && (!job.view.selectAll || !state.largeInputAllowed(job.doc)) {
		return
	}
	if err := largeClipboardWrite(job.value); err != nil {
		state.notice = err.Error()
		return
	}
	state.notice = fmt.Sprintf(state.tr("Copied entire document (%s)", "已复制整个文档（%s）"), largeSelectionSize(job.length))
	if job.cut {
		state.replaceLarge(job.doc, 0, job.length, "")
	}
	state.invalidator.Invalidate()
}
