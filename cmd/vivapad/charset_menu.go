package main

import (
	"strconv"

	"github.com/vivaui/viva/gfx"
	"vivapad/internal/document"
)

var charsetCommands = document.LegacyEncodings()

func (state *model) paintCharsetMenu(canvas *gfx.Canvas, size gfx.Size, parentRight float32) {
	palette := state.palette()
	x, width := placeSubmenuHorizontal(size.Width, state.submenuParentLeft(parentRight), parentRight, 294)
	available := size.Height - menuHeight - statusHeight - 8
	rowHeight := float32(22)
	scrolling := float32(len(charsetCommands))*rowHeight+8 > available
	visible := len(charsetCommands)
	controls := float32(0)
	if scrolling {
		controls = 44
		visible = max(1, int((available-controls-8)/rowHeight))
	}
	state.charsetVisible = visible
	state.charsetOffset = min(max(0, state.charsetOffset), len(charsetCommands)-visible)
	height := float32(visible)*rowHeight + controls + 8
	anchorY := menuHeight + 4
	if triggerY, ok := state.currentOpenFlyoutTriggerY(canvas); ok {
		anchorY = triggerY
	}
	y := max(menuHeight, min(anchorY, size.Height-statusHeight-height-4))
	_, _, childLayer := state.openMenuLayers()
	canvas.PushLayer(childLayer)
	panel := gfx.Rect{X: x, Y: y, Width: width, Height: height}
	state.paintElevatedSurface(canvas, panel, 8)
	canvas.HitWithOptions(charsetPanelID, panel, "Character sets", gfx.HitOptions{Role: gfx.RoleMenu})
	if scrolling {
		for _, control := range []struct {
			id    gfx.ID
			icon  gfx.Icon
			label string
			y     float32
			step  int
		}{
			{charsetPrevID, upIcon, "Previous character sets", y + 4, -1},
			{charsetNextID, downIcon, "Next character sets", y + height - 26, 1},
		} {
			bounds := gfx.Rect{X: x + 4, Y: control.y, Width: width - 8, Height: 22}
			if canvas.Hovered() == control.id {
				canvas.Rounded(bounds, 5, palette.hover)
			}
			canvas.DrawIcon(control.icon, gfx.Rect{X: bounds.X + bounds.Width/2 - 8, Y: bounds.Y + 3, Width: 16, Height: 16}, palette.muted)
			canvas.HitWithOptions(control.id, bounds, control.label, gfx.HitOptions{Role: gfx.RoleMenuItem})
			if canvas.Clicked(control.id) {
				state.charsetOffset = min(max(0, state.charsetOffset+control.step), len(charsetCommands)-visible)
			}
		}
	}
	selected := -1
	for row := range visible {
		index := state.charsetOffset + row
		spec := charsetCommands[index]
		item := gfx.Rect{X: x + 4, Y: y + 4 + controls/2 + float32(row)*rowHeight, Width: width - 8, Height: rowHeight}
		id := charsetScope.At(index)
		if canvas.Hovered() == id || canvas.FocusVisible() == id {
			canvas.Rounded(item, 5, palette.hover)
		}
		checked := state.menuOpen == 4 && state.space.Current().Encoding() == spec.Encoding
		if checked {
			canvas.DrawIcon(checkIcon, gfx.Rect{X: item.X + 5, Y: item.Y + 4, Width: 14, Height: 14}, palette.accent)
		}
		label := canvas.FitLine(spec.Group+" / "+spec.Label, 11, gfx.WeightRegular, item.Width-38)
		smallLabel(canvas, label, gfx.Rect{X: item.X + 26, Y: item.Y, Width: item.Width - 35, Height: item.Height}, palette.text, 11)
		canvas.HitWithOptions(id, item, spec.Label, gfx.HitOptions{Role: gfx.RoleMenuItem, Checked: checked, Hint: spec.Group + " code page " + strconv.Itoa(spec.CodePage)})
		if canvas.Clicked(id) {
			selected = index
		}
	}
	canvas.PopLayer()
	if selected < 0 {
		return
	}
	openFile := state.menuOpen == 0
	state.closeAllMenus()
	if openFile {
		encoding := charsetCommands[selected].Encoding
		canvas.AfterPaint(func() {
			state.cancelMacroForCommand()
			state.openFilesWithEncoding(encoding)
		})
	} else {
		label := charsetCommands[selected].Label
		canvas.AfterPaint(func() {
			state.command(label)
		})
	}
}
