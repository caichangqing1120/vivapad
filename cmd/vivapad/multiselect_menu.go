package main

import (
	"github.com/vivaui/viva/gfx"
	"vivapad/internal/document"
)

const (
	multiSelectNormalLabel    = "Ignore Case & Whole Word"
	multiSelectWholeWordLabel = "Match Whole Word Only"
)

var multiSelectModes = [...]struct {
	label   string
	options document.SearchOptions
}{
	{multiSelectNormalLabel, document.SearchOptions{}},
	{"Match Case Only", document.SearchOptions{MatchCase: true}},
	{multiSelectWholeWordLabel, document.SearchOptions{WholeWord: true}},
	{"Match Case & Whole Word", document.SearchOptions{MatchCase: true, WholeWord: true}},
}

func multiSelectModeForCommand(command string) (all bool, options document.SearchOptions, ok bool) {
	for _, mode := range multiSelectModes {
		if command == "Multi-select All / "+mode.label {
			return true, mode.options, true
		}
		if command == "Multi-select Next / "+mode.label {
			return false, mode.options, true
		}
	}
	return false, document.SearchOptions{}, false
}

func (state *model) paintMultiSelectMenu(canvas *gfx.Canvas, size gfx.Size, parentRight, parentY float32) {
	palette := state.palette()
	all := state.multiAllMenuOpen
	label := "Multi-select Next"
	scope := multiSelectNextScope
	if all {
		label, scope = "Multi-select All", multiSelectAllScope
	}
	x, width := placeSubmenuHorizontal(size.Width, state.submenuParentLeft(parentRight), parentRight, 286)
	height := float32(len(multiSelectModes))*26 + 8
	if parentY <= 0 {
		parentY = menuHeight + 4
	}
	y := max(menuHeight, min(parentY, size.Height-statusHeight-height-4))
	_, _, childLayer := state.openMenuLayers()
	canvas.PushLayer(childLayer)
	panel := gfx.Rect{X: x, Y: y, Width: width, Height: height}
	state.paintElevatedSurface(canvas, panel, 8)
	canvas.HitWithOptions(scope.At(len(multiSelectModes)), panel, label, gfx.HitOptions{Role: gfx.RoleMenu})
	for index, mode := range multiSelectModes {
		item := gfx.Rect{X: x + 4, Y: y + 4 + float32(index)*26, Width: width - 8, Height: 26}
		id := scope.At(index)
		if canvas.Hovered() == id || canvas.FocusVisible() == id {
			canvas.Rounded(item, 5, palette.hover)
		}
		display := state.preferenceText(mode.label)
		smallLabel(canvas, display, item.Inset(gfx.All(8)), palette.text, 11)
		canvas.HitWithOptions(id, item, mode.label, gfx.HitOptions{Role: gfx.RoleMenuItem, Hint: display})
		if canvas.Clicked(id) {
			state.command(label + " / " + mode.label)
		}
	}
	canvas.PopLayer()
}
