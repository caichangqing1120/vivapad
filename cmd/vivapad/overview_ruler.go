package main

import (
	"math"
	"sort"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
)

const overviewRulerWidth = float32(8)

var (
	leftOverviewRulerID  = tree.ID(page, "overview-ruler-left")
	rightOverviewRulerID = tree.ID(page, "overview-ruler-right")
)

func (state *model) overviewRulerLines(doc *document.Document, value string) ([]int, int) {
	if doc == nil || doc.Editor == nil {
		return nil, 1
	}
	rev := doc.Editor.TrackEdits()
	s := state.ensureDocSession(doc)
	if s.hasOverviewRuler && s.overviewRuler.revision == rev && len(s.overviewRuler.lineStarts) > 0 {
		return s.overviewRuler.lineStarts, s.overviewRuler.totalLines
	}
	starts := append(s.overviewRuler.lineStarts[:0], 0)
	for i := 0; i < len(value); i++ {
		if value[i] == '\n' {
			starts = append(starts, i+1)
		}
	}
	total := max(1, len(starts))
	s.overviewRuler = overviewRulerCache{
		revision:   rev,
		lineStarts: starts,
		totalLines: total,
	}
	s.hasOverviewRuler = true
	return starts, total
}

func offsetToOverviewLine(lineStarts []int, byteOffset int) int {
	if len(lineStarts) == 0 {
		return 0
	}
	if byteOffset <= 0 {
		return 0
	}
	idx := sort.SearchInts(lineStarts, byteOffset+1) - 1
	if idx < 0 {
		return 0
	}
	if idx >= len(lineStarts) {
		return len(lineStarts) - 1
	}
	return idx
}

func (state *model) paintOverviewRuler(
	canvas *gfx.Canvas,
	bounds gfx.Rect,
	pane int,
	doc *document.Document,
	value string,
	ed *components.CodeEditor,
	snapshot components.CodeEditorSnapshot,
	bookmarks []int,
) {
	if doc == nil || doc.Editor == nil || bounds.Width < 4 || bounds.Height < 20 {
		return
	}
	palette := state.palette()
	id := leftOverviewRulerID
	if pane == 1 {
		id = rightOverviewRulerID
	}
	canvas.Fill(bounds, palette.gutter)
	canvas.Fill(gfx.Rect{X: bounds.X, Y: bounds.Y, Width: 1, Height: bounds.Height}, palette.border)

	// 1. Change history ticks (reuse snapshot decorations in margin/both modes to avoid redundant lookups).
	var changeLines []components.CodeEditorGutterBar
	if state.changeHistoryView != "off" {
		if dec, ok := snapshot.Decorations.(*components.CodeEditorDecorations); ok && dec != nil &&
			(state.changeHistoryView == "margin" || state.changeHistoryView == "both") {
			changeLines = dec.GutterBars
		} else {
			changeLines = state.changeMarginLines(doc)
		}
	}
	var compareBars []components.CodeEditorGutterBar
	if view := state.activeComparison(); view != nil && view.docs[pane] == doc {
		compareBars = view.bars[pane]
	}

	var searchSpans []text.Span
	switch {
	case state.incrementOpen && state.incrementHighlight && doc == state.space.Current():
		searchSpans = state.incrementMatches
	case state.searchOpen && doc == state.space.Current():
		searchSpans = state.searchMarks()
	case state.markedDocument == doc:
		searchSpans = state.markedSpans
	}

	const exactLineScanLimit = 512 * 1024
	totalLines := max(1, doc.LineCount())
	denom := float32(totalLines)
	yForLine := func(line int) float32 {
		if line < 0 {
			line = 0
		}
		if line >= totalLines {
			line = totalLines - 1
		}
		return bounds.Y + (float32(line)/denom)*max(1, bounds.Height-3)
	}

	if len(changeLines) > 0 {
		step := max(1, (len(changeLines)+255)/256)
		for i := 0; i < len(changeLines); i += step {
			cl := changeLines[i]
			y := yForLine(cl.Line)
			canvas.Fill(gfx.Rect{X: bounds.X + 1, Y: y, Width: 2.5, Height: 2.5}, cl.Fill)
		}
	}

	// 2. Compare diff ticks (full inner lane).
	if len(compareBars) > 0 {
		step := max(1, (len(compareBars)+255)/256)
		for i := 0; i < len(compareBars); i += step {
			b := compareBars[i]
			y := yForLine(b.Line)
			canvas.Fill(gfx.Rect{X: bounds.X + 1, Y: y, Width: bounds.Width - 2, Height: 2.5}, b.Fill)
		}
	}

	// 3. Search / Find-Mark ticks (center/right lane).
	if len(searchSpans) > 0 {
		col := palette.accent
		step := max(1, (len(searchSpans)+255)/256)
		if len(value) <= exactLineScanLimit {
			lineStarts, _ := state.overviewRulerLines(doc, value)
			for i := 0; i < len(searchSpans); i += step {
				ln := offsetToOverviewLine(lineStarts, searchSpans[i].Start)
				y := yForLine(ln)
				canvas.Fill(gfx.Rect{X: bounds.X + 3, Y: y, Width: max(2, bounds.Width-4), Height: 2.5}, col)
			}
		} else {
			byteDenom := float32(max(1, len(value)))
			spanH := max(1, bounds.Height-3)
			for i := 0; i < len(searchSpans); i += step {
				off := min(max(0, searchSpans[i].Start), len(value))
				y := bounds.Y + (float32(off)/byteDenom)*spanH
				canvas.Fill(gfx.Rect{X: bounds.X + 3, Y: y, Width: max(2, bounds.Width-4), Height: 2.5}, col)
			}
		}
	}

	// 4. Bookmarks (right bright tick).
	if len(bookmarks) > 0 {
		step := max(1, (len(bookmarks)+255)/256)
		for i := 0; i < len(bookmarks); i += step {
			y := yForLine(bookmarks[i])
			canvas.Fill(gfx.Rect{X: bounds.X + 2, Y: y, Width: bounds.Width - 3, Height: 3}, palette.bookmark)
		}
	}

	// 5. Current caret indicator line (consistent line coordinate model with click-to-jump).
	caretLine, _ := doc.Position()
	caretY := yForLine(caretLine - 1)
	canvas.Fill(gfx.Rect{X: bounds.X + 1, Y: caretY, Width: bounds.Width - 2, Height: 2}, palette.text)

	state.overviewRulerBounds[pane] = bounds
	canvas.HitWithOptions(id, bounds, state.tr("Overview ruler (click to jump)", "概览标尺（点击快速跳转）"), gfx.HitOptions{
		Role:      gfx.RoleSlider,
		Cursor:    gfx.PointerCursorHand,
		SkipFocus: true,
	})
}

func (state *model) handleOverviewRulerPointer(event gfx.PointerEvent) (gfx.EventResult, bool) {
	if state.overviewRulerDragging {
		if event.Kind == gfx.PointerUp || (event.Kind == gfx.PointerExit && !event.Captured) {
			state.overviewRulerDragging = false
			return gfx.EventResult{Handled: true}, true
		}
		if event.Kind == gfx.PointerMove {
			state.jumpOverviewRulerY(state.overviewRulerDragPane, event.Y)
			return gfx.EventResult{Handled: true, Repaint: true}, true
		}
	}
	pane := -1
	if event.Target == leftOverviewRulerID {
		pane = 0
	} else if event.Target == rightOverviewRulerID {
		pane = 1
	}
	if pane < 0 {
		return gfx.EventResult{}, false
	}
	if event.Kind != gfx.PointerDown {
		return gfx.EventResult{Handled: true}, true
	}
	state.overviewRulerDragging = true
	state.overviewRulerDragPane = pane
	state.jumpOverviewRulerY(pane, event.Y)
	return gfx.EventResult{Handled: true, Repaint: true}, true
}

func (state *model) jumpOverviewRulerY(pane int, y float32) {
	doc := state.paneDocument(pane)
	if doc == nil || doc.Editor == nil || doc.LargeFile() != nil {
		return
	}
	bounds := state.overviewRulerBounds[pane]
	if bounds.Height <= 1 {
		return
	}
	ratio := (y - bounds.Y) / bounds.Height
	if ratio < 0 {
		ratio = 0
	} else if ratio > 1 {
		ratio = 1
	}
	totalLines := max(1, doc.LineCount())
	targetIdx := int(math.Round(float64(ratio) * float64(max(0, totalLines-1))))
	if targetIdx < 0 {
		targetIdx = 0
	} else if targetIdx >= totalLines {
		targetIdx = totalLines - 1
	}
	state.activatePane(pane)
	doc.GoToLine(targetIdx + 1)
	if ed := state.codeEditorForPane(pane); ed != nil {
		ed.Reveal(doc.Editor.ByteOffset(doc.Editor.Caret()))
	}
	state.syncScrollFrom(pane)
}
