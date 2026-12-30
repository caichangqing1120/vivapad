package main

import (
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"vivapad/internal/document"
)

type markdownPreviewSelectionLine struct {
	start, end int
	text       string
	x, y       float32
	width      float32
	height     float32
}

type markdownPreviewSelection struct {
	doc       *document.Document
	revision  uint64
	text      string
	lines     []markdownPreviewSelectionLine
	anchor    int
	caret     int
	dragging  bool
	moved     bool
	lastWidth float32
}

func (state *model) clearMarkdownPreviewSelection() {
	state.markdownSelection = markdownPreviewSelection{}
}

func (state *model) beginMarkdownPreviewSelection(doc *document.Document, revision uint64, width float32) {
	sel := &state.markdownSelection
	if sel.doc != doc || sel.revision != revision || sel.lastWidth != 0 && sel.lastWidth != width {
		state.clearMarkdownPreviewSelection()
		sel = &state.markdownSelection
	}
	sel.doc, sel.revision, sel.lastWidth = doc, revision, width
	sel.text = ""
	sel.lines = sel.lines[:0]
}

func (state *model) appendMarkdownPreviewSelectionLine(value string, x, y, width, height float32) (int, int) {
	sel := &state.markdownSelection
	if len(sel.lines) > 0 {
		sel.text += "\n"
	}
	start := utf8.RuneCountInString(sel.text)
	sel.text += value
	end := start + utf8.RuneCountInString(value)
	sel.lines = append(sel.lines, markdownPreviewSelectionLine{start: start, end: end, text: value, x: x, y: y, width: width, height: height})
	return start, end
}

func (state *model) markdownPreviewSelectionRange() (int, int, bool) {
	sel := &state.markdownSelection
	if sel.doc == nil || sel.anchor == sel.caret {
		return 0, 0, false
	}
	start, end := sel.anchor, sel.caret
	if start > end {
		start, end = end, start
	}
	maxEnd := utf8.RuneCountInString(sel.text)
	start, end = min(max(0, start), maxEnd), min(max(0, end), maxEnd)
	return start, end, start < end
}

func (state *model) copyMarkdownPreviewSelection() bool {
	start, end, ok := state.markdownPreviewSelectionRange()
	if !ok {
		return false
	}
	runes := []rune(state.markdownSelection.text)
	if start >= len(runes) || end > len(runes) {
		return false
	}
	value := string(runes[start:end])
	if err := app.SetClipboardText(value); err != nil {
		state.notice = err.Error()
		return true
	}
	state.recordClipboardHistory(value)
	state.notice = state.tr("Copied preview text", "已复制预览文本")
	state.showToast(state.notice)
	return true
}

func (state *model) markdownPreviewSelectionOffset(x, y float32) int {
	sel := &state.markdownSelection
	if len(sel.lines) == 0 {
		return 0
	}
	line := sel.lines[0]
	best := float32(1e9)
	for _, candidate := range sel.lines {
		cy := candidate.y + candidate.height/2
		distance := absFloat32(cy - y)
		if distance < best {
			best, line = distance, candidate
		}
	}
	if x <= line.x || line.width <= 0 {
		return line.start
	}
	if x >= line.x+line.width {
		return line.end
	}
	runes := utf8.RuneCountInString(line.text)
	return line.start + min(runes, max(0, int((x-line.x)/line.width*float32(runes)+0.5)))
}

func (state *model) paintMarkdownSelection(canvas *gfx.Canvas, start, end int, x, y, width, height float32) {
	selectedStart, selectedEnd, ok := state.markdownPreviewSelectionRange()
	if !ok || start >= selectedEnd || end <= selectedStart || end <= start {
		return
	}
	left := x + width*float32(max(start, selectedStart)-start)/float32(end-start)
	right := x + width*float32(min(end, selectedEnd)-start)/float32(end-start)
	if right <= left {
		right = left + 2
	}
	canvas.Fill(gfx.Rect{X: left, Y: y, Width: min(width, right-left), Height: height}, state.palette().selection)
}

func absFloat32(value float32) float32 {
	if value < 0 {
		return -value
	}
	return value
}

func (state *model) markdownPreviewPointer(event gfx.PointerEvent) (gfx.EventResult, bool) {
	if event.Target != markdownPreviewID && event.Target.Scope() != markdownLinkScope || event.Button != gfx.PointerButtonPrimary && event.Kind == gfx.PointerDown {
		return gfx.EventResult{}, false
	}
	if event.Kind == gfx.PointerDown && event.Target.Scope() == markdownLinkScope {
		return gfx.EventResult{}, false
	}
	if event.Kind == gfx.PointerDown {
		offset := state.markdownPreviewSelectionOffset(event.X, event.Y)
		anchor, caret := offset, offset
		if event.ClickCount >= 3 {
			if line := state.markdownPreviewSelectionLineAt(event.Y); line != nil {
				anchor, caret = line.start, line.end
			}
		} else if event.ClickCount == 2 {
			if line := state.markdownPreviewSelectionLineAt(event.Y); line != nil {
				anchor, caret = markdownPreviewWordBounds(line.text, offset-line.start)
				anchor += line.start
				caret += line.start
			}
		}
		state.markdownSelection.anchor, state.markdownSelection.caret = anchor, caret
		state.markdownSelection.dragging, state.markdownSelection.moved = true, false
		return gfx.EventResult{Handled: true, Repaint: true, Focus: markdownPreviewID}, true
	}
	if event.Kind == gfx.PointerMove && state.markdownSelection.dragging && event.Captured {
		if state.markdownBody.Height > 0 {
			const edge = float32(28)
			step := float32(0)
			if event.Y < state.markdownBody.Y+edge {
				step = -36
			} else if event.Y > state.markdownBody.Bottom()-edge {
				step = 36
			}
			if step != 0 {
				state.scrollMarkdownPreviewTo(state.markdownScrollY + step)
			}
		}
		offset := state.markdownPreviewSelectionOffset(event.X, event.Y)
		if offset != state.markdownSelection.caret {
			state.markdownSelection.caret = offset
			state.markdownSelection.moved = true
		}
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if event.Kind == gfx.PointerUp && state.markdownSelection.dragging {
		state.markdownSelection.dragging = false
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	return gfx.EventResult{}, false
}

func (state *model) markdownPreviewSelectionLineAt(y float32) *markdownPreviewSelectionLine {
	best := float32(1e9)
	var line *markdownPreviewSelectionLine
	for i := range state.markdownSelection.lines {
		candidate := &state.markdownSelection.lines[i]
		distance := absFloat32(candidate.y + candidate.height/2 - y)
		if distance < best {
			best, line = distance, candidate
		}
	}
	return line
}

func markdownPreviewWordBounds(value string, offset int) (int, int) {
	runes := []rune(value)
	offset = min(max(offset, 0), len(runes))
	if offset == len(runes) && offset > 0 {
		offset--
	}
	if len(runes) == 0 {
		return 0, 0
	}
	isWord := func(r rune) bool {
		return r == '_' || r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= 0x80
	}
	if !isWord(runes[offset]) {
		return offset, min(offset+1, len(runes))
	}
	start, end := offset, offset+1
	for start > 0 && isWord(runes[start-1]) {
		start--
	}
	for end < len(runes) && isWord(runes[end]) {
		end++
	}
	return start, end
}
