package main

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"slices"
)

func (state *model) redactSelection(bullet bool) {
	doc := state.paneDocument(state.activePane)
	if state.isReadOnly(doc) {
		state.notice = "Read-only document"
		return
	}
	selection := state.rectangles[state.activePane]
	activeRectangle := selection.active && selection.doc == doc && selection.value == doc.Editor.String()
	multi := state.multiSelections[state.activePane]
	activeMulti := !activeRectangle && multi.active && multi.doc == doc && multi.value == doc.Editor.String()
	var ranges []text.Range
	if activeRectangle {
		for _, row := range doc.RectangleRows(state.rectangleForPane(state.activePane)) {
			if row.Range.Start < row.Range.End {
				ranges = append(ranges, row.Range)
			}
		}
	} else if activeMulti {
		ranges = append(ranges, multi.ranges...)
		slices.SortFunc(ranges, func(left, right text.Range) int { return left.Start - right.Start })
	} else if selected := doc.Editor.Selection(); selected.Start < selected.End {
		ranges = append(ranges, selected)
	}
	if len(ranges) == 0 {
		return
	}
	before := doc.Editor.String()
	var changed bool
	var err error
	state.editWithBookmarkAnchor(doc, func() { changed, err = doc.RedactRanges(ranges, bullet) })
	if err != nil {
		state.notice = "Redact failed: " + err.Error()
		return
	}
	if !changed {
		return
	}
	if activeRectangle {
		state.rectangles[state.activePane] = rectangleSelection{}
		state.recordRectangleTransition(state.activePane, doc, before, doc.Editor.String(), selection)
	}
	if activeMulti {
		state.multiSelections[state.activePane] = multiSelectionState{}
		state.recordMultiSelectionTransition(state.activePane, doc, before, doc.Editor.String(), multi)
	}
	if state.macroRecording {
		state.cancelMacroUnsupported("redaction")
	}
}

func (state *model) paintOnSelectionMenu(canvas *gfx.Canvas, size gfx.Size, parentRight float32) {
	palette := state.palette()
	x, width := placeSubmenuHorizontal(size.Width, state.submenuParentLeft(parentRight), parentRight, 280)
	height := float32(5*27 + 8)
	anchorY := menuHeight + 4 + 23*24
	if triggerY, ok := state.currentOpenFlyoutTriggerY(canvas); ok {
		anchorY = triggerY
	}
	y := min(anchorY, max(menuHeight, size.Height-statusHeight-height-4))
	_, _, childLayer := state.openMenuLayers()
	canvas.PushLayer(childLayer)
	panel := gfx.Rect{X: x, Y: y, Width: width, Height: height}
	state.paintElevatedSurface(canvas, panel, 8)
	canvas.HitWithOptions(onSelectionScope.At(3), panel, "On Selection", gfx.HitOptions{Role: gfx.RoleMenu})
	for index, item := range []struct {
		label, command string
	}{
		{"Open File", "Open File from Selection"},
		{"Open Containing Folder", "Open Containing Folder from Selection"},
		{"Redact Selection (Shift: ●)", "Redact Selection"},
		{webSearchCommand, webSearchCommand},
		{webSearchSettingsCommand, webSearchSettingsCommand},
	} {
		bounds := gfx.Rect{X: x + 4, Y: y + 4 + float32(index)*27, Width: width - 8, Height: 27}
		hitIndex := index
		if hitIndex >= 3 {
			hitIndex++ // Index 3 is the menu panel itself.
		}
		id := onSelectionScope.At(hitIndex)
		if canvas.Hovered() == id || canvas.FocusVisible() == id {
			canvas.Rounded(bounds, 5, palette.hover)
		}
		display := state.preferenceText(item.label)
		smallLabel(canvas, canvas.FitLine(display, 11, gfx.WeightRegular, bounds.Width-16), bounds.Inset(gfx.All(8)), palette.text, 11)
		canvas.HitWithOptions(id, bounds, item.label, gfx.HitOptions{Role: gfx.RoleMenuItem, Hint: display})
		if canvas.Clicked(id) {
			command := item.command
			if index == 2 && state.menuPointerShift {
				command = "Redact Selection with Bullets"
			}
			state.command(command)
		}
	}
	canvas.PopLayer()
}
