package main

import (
	"context"
	"errors"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/largefile"
)

const largeInputLimit = 16 << 20

// Package seams keep menu clipboard operations testable without a host clipboard.
// Native text services also deliver TextPaste directly, using their own clipboard.
var largeClipboardRead = app.ClipboardText
var largeClipboardWrite = app.SetClipboardText

func (state *model) largeInputAllowed(doc *document.Document) bool {
	switch {
	case doc.OverlaySaving() || state.largeSave != nil:
		state.notice = state.tr("Saving large file; editing is unavailable", "正在保存大文件，暂时无法编辑")
	case state.nppImport != nil || len(state.largeRecovery) > 0 || state.overlayEnableDoc != nil || state.largeReplace != nil:
		state.notice = state.tr("Finish importing or recovering before editing", "请先完成导入或恢复，再编辑")
	case !doc.OverlayEditing():
		state.notice = state.tr("Large File (Read-Only): enable large-file editing first", "大文件只读：请先启用大文件编辑")
		if state.canEnableOverlay(doc) {
			sess := state.ensureDocSession(doc)
			sess.largeUnlockBannerShown = true
			sess.largeUnlockBannerDismissed = false
		}
	case state.isReadOnly(doc):
		state.notice = state.tr("Read-only document", "只读文档")
	default:
		return true
	}
	state.cancelLargeComposition(doc)
	return false
}

func (state *model) largeClippedNotice() {
	state.notice = state.tr("This line is too long to edit here", "该行过长，暂不支持在此处编辑")
}

// logicalOffset maps a window byte index, including synthetic LF separators,
// back to the overlay. Never use an index into view.value as a file offset.
func (view *largeView) logicalOffset(index int) int64 {
	row := strings.Count(view.value[:index], "\n")
	return view.lines[row].DisplayOffset + int64(index-view.starts[row])
}

func (state *model) largeEditRange(doc *document.Document) (int64, int64, bool) {
	v := state.largeView(doc, state.activePane)
	if v.selectAll {
		return 0, doc.Overlay().Len(), true
	}
	if v.rangeActive && v.rangeAnchor != v.rangeCaret {
		lo, hi := min(v.rangeAnchor, v.rangeCaret), max(v.rangeAnchor, v.rangeCaret)
		start, err := doc.Overlay().AlignToRune(lo)
		if err != nil {
			state.notice = err.Error()
			return 0, 0, false
		}
		end, err := doc.Overlay().AlignToRune(hi)
		if err != nil {
			state.notice = err.Error()
			return 0, 0, false
		}
		v.rangeActive = false
		return start, end, true
	}
	state.refreshLargeWindow(doc, state.activePane)
	view := state.largeView(doc, state.activePane)
	if len(view.lines) == 0 || view.loadedTop != view.top {
		return 0, 0, false
	}
	a, b := min(view.anchor, view.caret), max(view.anchor, view.caret)
	for i, line := range view.lines {
		if line.Clipped && a <= view.starts[i]+len(line.Text) && b > view.starts[i]+len(line.Text) {
			state.largeClippedNotice()
			return 0, 0, false
		}
	}
	start, err := doc.Overlay().AlignToRune(view.logicalOffset(a))
	if err != nil {
		state.notice = err.Error()
		return 0, 0, false
	}
	end, err := doc.Overlay().AlignToRune(view.logicalOffset(b))
	if err != nil {
		state.notice = err.Error()
		return 0, 0, false
	}
	return start, end, true
}

func (state *model) focusLargeOffset(doc *document.Document, off int64) {
	aligned, err := doc.Overlay().AlignToRune(off)
	if err != nil {
		state.notice = err.Error()
		return
	}
	off = aligned
	line, _, err := doc.Overlay().LineAtOffset(off)
	if err != nil {
		state.notice = err.Error()
		return
	}
	// The window itself computes the UTF-8 column from the displayed prefix.
	state.focusLargePosition(doc, state.activePane, line, off, 1)
	state.refreshLargeWindow(doc, state.activePane)
	view := state.largeView(doc, state.activePane)
	view.columnBase = 1
}

func (state *model) replaceLarge(doc *document.Document, start, end int64, value string) {
	state.replaceLargeKind(doc, start, end, value, false)
}

func (state *model) replaceLargeKind(doc *document.Document, start, end int64, value string, typing bool) {
	state.cancelLargeEnd()
	whole := state.largeView(doc, state.activePane).selectAll
	if start == end && value == "" {
		state.clearLargeSelection(doc)
		return
	}
	// The pending caret must remain representable in the hard-clipped window.
	// Refuse atomically instead of accepting a key then clamping it backwards
	// into the prefix (which would reverse subsequent rapid typing at this edge).
	_, lineStart, err := doc.Overlay().LineAtOffset(start)
	if err != nil {
		state.notice = err.Error()
		return
	}
	column := start - lineStart + int64(len(value))
	if i := strings.LastIndexAny(value, "\r\n"); i >= 0 {
		column = int64(len(value) - i - 1)
	}
	if column > largefile.MaxLineBytes && !whole {
		state.largeClippedNotice()
		return
	}
	if err := doc.Overlay().Replace(start, end, []byte(value)); err != nil {
		if errors.Is(err, largefile.ErrTooManyEdits) {
			state.notice = state.tr("Too many edits; save first or use streaming replacement", "修改过多，请先保存或改用流式替换")
		} else {
			state.notice = err.Error()
		}
		return
	}
	state.recordLargeTypingEdit(doc, start, end, value, typing && !whole)
	state.clearLargeSelection(doc)
	state.focusLargeOffset(doc, start+int64(len(value)))
	if whole && value != "" {
		last := value[strings.LastIndexAny(value, "\r\n")+1:]
		state.revealLargeSelectionTail(doc, utf8.RuneCountInString(last)+1)
	}
	state.invalidator.Invalidate()
}

func (state *model) insertLarge(doc *document.Document, value string, paste bool) {
	if !state.largeInputAllowed(doc) {
		return
	}
	value, ok := state.largeInputValue(doc, value, paste)
	if !ok {
		return
	}
	start, end, ok := state.largeEditRange(doc)
	if ok {
		state.replaceLargeKind(doc, start, end, value, !paste)
	}
}

// Shared by ordinary input and IME results; only the caller chooses the range.
func (state *model) largeInputValue(doc *document.Document, value string, paste bool) (string, bool) {
	if len(value) > largeInputLimit {
		state.notice = state.tr("Input exceeds the 16 MiB limit", "输入内容超过 16 MiB 上限")
		return "", false
	}
	if !utf8.ValidString(value) {
		state.notice = state.tr("Input is not valid UTF-8", "输入内容不是有效的 UTF-8")
		return "", false
	}
	hadText := value != ""
	value = strings.Map(func(r rune) rune {
		if r == '\t' || paste && (r == '\r' || r == '\n') || !unicode.IsControl(r) {
			return r
		}
		return -1
	}, value)
	if paste {
		value = strings.ReplaceAll(strings.ReplaceAll(value, "\r\n", "\n"), "\r", "\n")
		value = strings.ReplaceAll(value, "\n", doc.LargeNewline())
	}
	if len(value) > largeInputLimit {
		state.notice = state.tr("Input exceeds the 16 MiB limit after newline conversion", "换行转换后的输入内容超过 16 MiB 上限")
		return "", false
	}
	// An empty native TextPaste deletes a cut selection. Filtered typing does not.
	if value == "" && (!paste || hadText) {
		return "", false
	}
	return value, true
}

func (state *model) deleteLarge(doc *document.Document, backward bool) {
	if !state.largeInputAllowed(doc) {
		return
	}
	start, end, ok := state.largeEditRange(doc)
	if !ok {
		return
	}
	if start != end || state.largeView(doc, state.activePane).selectAll {
		state.replaceLarge(doc, start, end, "")
		return
	}
	o := doc.Overlay()
	if backward && start == 0 || !backward && end == o.Len() {
		return
	}
	view := state.largeView(doc, state.activePane)
	row := strings.Count(view.value[:view.caret], "\n")
	current := view.lines[row]
	if !backward && current.Clipped && start >= current.DisplayOffset+int64(len(current.Text)) {
		state.largeClippedNotice()
		return
	}
	if backward && start == current.Offset && start > 0 {
		// A join may not bring an invisible suffix into the caret's editable range.
		line, _, err := o.LineAtOffset(start - 1)
		if err != nil {
			state.notice = err.Error()
			return
		}
		previous, err := o.Window(context.Background(), line, 1, 0, 0)
		if err != nil {
			state.notice = err.Error()
			return
		}
		if len(previous) > 0 && previous[0].Clipped {
			state.largeClippedNotice()
			return
		}
	}
	start, end, err := largeRuneDeletion(o, start, backward)
	if err != nil {
		state.notice = err.Error()
		return
	}
	state.replaceLargeKind(doc, start, end, "", backward)
}

func largeRuneDeletion(o *largefile.ObservedOverlay, off int64, backward bool) (int64, int64, error) {
	start, end := off, off
	if off < 0 || off > o.Len() {
		return 0, 0, io.ErrUnexpectedEOF
	}
	if backward && off == 0 || !backward && off == o.Len() {
		return off, off, nil
	}
	// Read only the neighboring rune and CRLF boundary, including across pieces.
	lo, hi := max(int64(0), start-utf8.UTFMax), min(o.Len(), end+utf8.UTFMax)
	var buf [2 * utf8.UTFMax]byte
	n, err := o.ReadAt(buf[:hi-lo], lo)
	if err != nil && !errors.Is(err, io.EOF) {
		return 0, 0, err
	}
	data, pos := buf[:n], int(start-lo)
	switch {
	case pos > 0 && pos < n && data[pos-1] == '\r' && data[pos] == '\n':
		start--
		end++
	case backward:
		if pos >= 2 && data[pos-2] == '\r' && data[pos-1] == '\n' {
			start -= 2
		} else {
			_, width := utf8.DecodeLastRune(data[:pos])
			start -= int64(width)
		}
	default:
		if pos+1 < n && data[pos] == '\r' && data[pos+1] == '\n' {
			end += 2
		} else {
			_, width := utf8.DecodeRune(data[pos:])
			end += int64(width)
		}
	}
	return start, end, nil
}

func (state *model) historyLarge(doc *document.Document, redo bool) {
	if state.cancelLargeComposition(doc) {
		return
	}
	if !state.largeInputAllowed(doc) {
		return
	}
	off, ok := doc.Overlay().HistoryStart(redo)
	if !ok {
		return
	}
	changed := false
	if redo {
		changed = doc.Overlay().Redo()
	} else {
		changed = doc.Overlay().Undo()
	}
	if changed {
		state.noteRawLargeHistoryStep(doc, redo)
		state.clearLargeSelection(doc)
		state.focusLargeOffset(doc, off)
		state.invalidator.Invalidate()
	}
}

func (state *model) largeEditKey(doc *document.Document, event gfx.KeyEvent) {
	if !state.largeInputAllowed(doc) {
		return
	}
	switch event.Key {
	case gfx.KeyBackspace, gfx.KeyDelete:
		if event.Modifiers&^gfx.ModifierShift == 0 {
			state.deleteLarge(doc, event.Key == gfx.KeyBackspace)
		}
	case gfx.KeyEnter:
		if event.Modifiers&^gfx.ModifierShift == 0 {
			state.insertLarge(doc, doc.LargeNewline(), true)
		}
	case gfx.KeyTab:
		if event.Modifiers == 0 {
			state.insertLarge(doc, "\t", false)
		}
	default:
		if event.Modifiers&(primary()|gfx.ModifierControl) == 0 {
			state.insertLarge(doc, event.Text, false)
		}
	}
}

func (state *model) largeInputCommand(doc *document.Document, command string) bool {
	switch command {
	case "Undo", "Redo":
		state.userHistoryLarge(doc, command == "Redo")
	case undoLargeBurstCommand:
		state.undoLargeTypingBurst(doc, false)
	case "Paste":
		if state.largeInputAllowed(doc) {
			value, err := largeClipboardRead()
			if err != nil {
				state.notice = err.Error()
			} else if value != "" {
				state.insertLarge(doc, value, true)
			}
		}
	case "Cut":
		if state.largeInputAllowed(doc) {
			if state.largeView(doc, state.activePane).selectAll {
				state.startLargeCopy(doc, true)
				return true
			}
			start, end, ok := state.largeEditRange(doc)
			if ok && start != end {
				value := state.largeView(doc, state.activePane).selectedText()
				if err := largeClipboardWrite(value); err != nil {
					state.notice = err.Error()
				} else {
					state.recordClipboardHistory(value)
					state.replaceLarge(doc, start, end, "")
				}
			}
		}
	case "Delete":
		state.deleteLarge(doc, false)
	default:
		return false
	}
	return true
}

func (state *model) largeTextState(doc *document.Document, pane int) app.TextState {
	view := state.largeView(doc, pane)
	if view.preedit != nil {
		next := app.TextStateOf(view.preedit.preview)
		next.CompositionIdentity = view.imeOwner.TentativeCompositionIdentity()
		next.Redraw = true
		return next
	}
	start, end := view.selection()
	next := app.TextState{Value: view.value, Selection: app.TextRange{
		Start: utf8.RuneCountInString(view.value[:start]),
		End:   utf8.RuneCountInString(view.value[:end]),
	}, SelectionReversed: !view.selectAll && view.caret < view.anchor, Redraw: true}
	if view.imeOwner != nil {
		next.TentativeComposition = true
		next.CompositionIdentity = view.imeOwner.TentativeCompositionIdentity()
	}
	return next
}

// No document Editor is attached. Windows TSF and Linux IBus/fcitx use Viva's
// existing bridge; their real input methods remain unverified.
func (state *model) largeTextInput(doc *document.Document, pane int) *app.TextInput {
	view := state.largeView(doc, pane)
	// Resolving a provider must not turn a routine repaint into a gate notice.
	notice := state.notice
	var hadBanner, hadDismissed bool
	if sess := state.docSession(doc); sess != nil {
		hadBanner, hadDismissed = sess.largeUnlockBannerShown, sess.largeUnlockBannerDismissed
	}
	allowed := state.largeInputAllowed(doc)
	state.notice = notice
	if sess := state.docSession(doc); sess != nil {
		sess.largeUnlockBannerShown, sess.largeUnlockBannerDismissed = hadBanner, hadDismissed
	}
	if !allowed {
		view.imeOwner = nil
	}
	if allowed && view.imeOwner == nil {
		view.imeOwner = text.NewEditor("")
		view.imeOwner.EnableTentativeComposition()
	}
	owner := view.imeOwner
	// The native surface is geometry/event ingress only, just like Viva's
	// CodeEditor. Keep palette RGB but suppress its duplicate single-line text;
	// our pane paints all glyphs and the semantic-color preedit underline.
	color := state.palette().editorForeground
	color.Alpha = 0
	return &app.TextInput{DisableIME: !allowed, NavigationKeys: true,
		Bounds: view.imeBounds(), FontSize: view.fontSize, Color: color, MonoFace: view.monoFace,
		HideNativeOverlays: true,
		State:              state.largeTextState(doc, pane), OnEvent: func(event app.TextEvent) (app.TextState, error) {
			if state.paneDocument(pane) != doc {
				return app.TextState{}, nil
			}
			if largeCompositionEvent(event) {
				if !state.largeInputAllowed(doc) {
					return state.largeTextState(doc, pane), nil
				}
				if owner == nil || view.imeOwner != owner {
					return state.largeTextState(doc, pane), nil
				}
				state.activatePane(pane)
				state.applyLargeComposition(doc, pane, event)
				return state.largeTextState(doc, pane), nil
			}
			if view.preedit != nil {
				if !state.largeInputAllowed(doc) {
					return state.largeTextState(doc, pane), nil
				}
				if owner != view.imeOwner {
					return state.largeTextState(doc, pane), nil
				}
				switch {
				case event.Kind == app.TextInsert:
					event.CompositionPhase = text.CompositionResult
					state.applyLargeComposition(doc, pane, event)
				case event.Kind == app.TextCommandEvent && (event.Command == app.TextUndo || event.Command == app.TextRedo):
					state.cancelLargeComposition(doc)
				case event.Kind == app.TextCommandEvent && event.Command == app.TextSelectAll:
					state.selectAllLarge(doc)
				}
				return state.largeTextState(doc, pane), nil
			}
			state.activatePane(pane)
			switch event.Kind {
			case app.TextInsert:
				state.insertLarge(doc, event.Text, false)
			case app.TextPaste:
				state.insertLarge(doc, event.Text, true)
			case app.TextSetSelection:
				view := state.largeView(doc, pane)
				view.selectAll = false
				state.clearLargeSelectionNotice()
				state.cancelLargeCopy()
				offset := func(index int) int {
					i := 0
					for range max(0, index) {
						if i == len(view.value) {
							break
						}
						_, w := utf8.DecodeRuneInString(view.value[i:])
						i += w
					}
					return i
				}
				view.anchor, view.caret = offset(event.Selection.Start), offset(event.Selection.End)
			case app.TextCommandEvent:
				var key gfx.Key
				var modifiers gfx.Modifiers
				switch event.Command {
				case app.TextUndo:
					state.userHistoryLarge(doc, false)
				case app.TextRedo:
					state.userHistoryLarge(doc, true)
				case app.TextSelectAll:
					state.selectAllLarge(doc)
				case app.TextDeleteBackward:
					key = gfx.KeyBackspace
				case app.TextDeleteForward:
					key = gfx.KeyDelete
				case app.TextInsertNewline, app.TextInsertLineBreak:
					key = gfx.KeyEnter
				case app.TextInsertTab:
					key = gfx.KeyTab
				case app.TextMoveLeft, app.TextMoveLeftAndModifySelection:
					key = gfx.KeyLeft
				case app.TextMoveRight, app.TextMoveRightAndModifySelection:
					key = gfx.KeyRight
				case app.TextMoveLineStart, app.TextMoveLineStartAndModifySelection:
					key = gfx.KeyHome
				case app.TextMoveLineEnd, app.TextMoveLineEndAndModifySelection:
					key = gfx.KeyEnd
				case app.TextMoveDocumentStart:
					key, modifiers = gfx.KeyHome, primary()
				case app.TextMoveDocumentEnd:
					key, modifiers = gfx.KeyEnd, primary()
				default:
					state.notice = state.tr("This command is unavailable in large-file editing", "大文件编辑暂不支持此命令")
				}
				switch event.Command {
				case app.TextMoveLeftAndModifySelection, app.TextMoveRightAndModifySelection, app.TextMoveLineStartAndModifySelection, app.TextMoveLineEndAndModifySelection:
					modifiers |= gfx.ModifierShift
				}
				if key != gfx.KeyUnknown {
					state.largeKey(doc, gfx.KeyEvent{Key: key, Modifiers: modifiers})
				}
			}
			return state.largeTextState(doc, pane), nil
		}}
}

// Modals consume keys before largeKey. Preserve an explicit refusal there too.
func (state *model) refuseLargeModalKey(event gfx.KeyEvent) {
	if event.Release || event.Target != editorID && event.Target != rightEditorID {
		return
	}
	if doc := state.paneDocument(paneForTarget(event.Target)); doc != nil && doc.LargeFile() != nil {
		state.largeInputAllowed(doc)
	}
}
