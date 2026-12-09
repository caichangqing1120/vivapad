package main

import (
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
)

var byteRangeHeaderCloseID = tree.ID(page, "byte-range-header-close")

func (state *model) paintByteRangeDialog(canvas *gfx.Canvas, size gfx.Size) {
	palette := state.palette()
	surface := state.settingsColors()
	canvas.SetEscapeTarget(byteRangeCloseID)
	canvas.PushLayer(3)
	width, height := min(float32(470), size.Width-32), float32(270)
	topFloor := max(state.topChromeHeight()+4, state.customTitlebarTopClearance(canvas, 8))
	x := size.Width - width - 16
	y := max(topFloor, min(max(float32(100), topFloor), size.Height-height-statusHeight-4))
	panel := gfx.Rect{X: x, Y: y, Width: width, Height: height}
	state.paintDialogSurface(canvas, panel)
	canvas.HitWithOptions(byteRangePanelID, panel, state.tr("Find characters in range", "按字节范围查找字符"), gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})
	state.settingsLabel(canvas, state.tr("Find Characters in Range", "查找字符范围"), gfx.Rect{X: x + 20, Y: y + 13, Width: width - 72, Height: 27}, palette.text, 15, gfx.WeightSemibold)
	if state.paintDialogHeaderClose(canvas, byteRangeHeaderCloseID, gfx.Rect{X: x + width - 42, Y: y + 12, Width: 26, Height: 26}, state.tr("Close", "关闭")) {
		state.byteRangeOpen = false
		state.requestEditorCommandFocus()
		canvas.PopLayer()
		return
	}
	canvas.Fill(gfx.Rect{X: x + 1, Y: y + 48, Width: width - 2, Height: 1}, surface.divider)
	for index, label := range []string{state.tr("Non-ASCII", "非 ASCII"), "ASCII", state.tr("Custom range", "自定义范围")} {
		bounds := gfx.Rect{X: x + 20 + float32(index)*(width-32)/3, Y: y + 65, Width: (width - 48) / 3, Height: 29}
		id := byteRangeModeScope.At(index)
		if state.columnSegment(canvas, id, bounds, label, state.byteRangeMode == index) {
			state.byteRangeMode, state.byteRangeError = index, ""
			state.byteRangeFocus = index == 2
		}
	}
	start, end := "128", "255"
	if state.byteRangeMode == 1 {
		start, end = "0", "127"
	} else if state.byteRangeMode == 2 {
		start, end = state.byteRangeStart.String(), state.byteRangeEnd.String()
	}
	smallLabel(canvas, state.tr("Byte range", "字节范围"), gfx.Rect{X: x + 20, Y: y + 103, Width: 100, Height: 20}, palette.muted, 11)
	theme := state.uiTheme()
	theme.Metrics.ControlHeight, theme.Metrics.FontSizeM, theme.Metrics.RadiusControl = 30, 12, 6
	theme.Border, theme.Ring = surface.btnBorder, palette.accent
	theme.Background = surface.card
	for _, field := range []struct {
		id    gfx.ID
		label string
		value string
		x     float32
	}{{byteRangeStartID, state.tr("From", "起始"), start, x + 113}, {byteRangeEndID, state.tr("To", "结束"), end, x + 225}} {
		components.PaintInput(canvas, theme, gfx.Rect{X: field.x, Y: y + 103, Width: 97, Height: 30}, components.InputSnapshot{
			ID: field.id, Label: field.label, Value: field.value, Disabled: state.byteRangeMode != 2,
			PlatformEditing: state.byteRangeMode == 2 && canvas.Focused() == field.id,
		})
	}
	if state.byteRangeFocus {
		canvas.RequestFocus(byteRangeStartID)
		state.byteRangeFocus = false
	}
	smallLabel(canvas, state.tr("Direction", "方向"), gfx.Rect{X: x + 20, Y: y + 148, Width: 85, Height: 22}, palette.muted, 11)
	for _, option := range []struct {
		id     gfx.ID
		label  string
		up     bool
		offset float32
	}{{byteRangeDownID, state.tr("Down", "向下"), false, 112}, {byteRangeUpID, state.tr("Up", "向上"), true, 219}} {
		if state.columnSegment(canvas, option.id, gfx.Rect{X: x + option.offset, Y: y + 146, Width: 96, Height: 27}, option.label, state.byteRangeUp == option.up) {
			state.byteRangeUp = option.up
		}
	}
	box := gfx.Rect{X: x + 20, Y: y + 188, Width: 15, Height: 15}
	state.paintModernCheckbox(canvas, palette, box, state.byteRangeWrap)
	wrap := gfx.Rect{X: x + 19, Y: y + 182, Width: 180, Height: 28}
	wrapLabel := state.tr("Wrap around", "循环查找")
	smallLabel(canvas, wrapLabel, gfx.Rect{X: x + 42, Y: wrap.Y, Width: 145, Height: wrap.Height}, palette.text, 11)
	canvas.HitWithOptions(byteRangeWrapID, wrap, wrapLabel, gfx.HitOptions{Role: gfx.RoleCheckbox, Checked: state.byteRangeWrap})
	if canvas.Clicked(byteRangeWrapID) {
		state.byteRangeWrap = !state.byteRangeWrap
	}
	if state.byteRangeError != "" {
		message := canvas.FitLine(state.statusMessage(state.byteRangeError), 11, gfx.WeightRegular, width-40)
		smallLabel(canvas, message, gfx.Rect{X: x + 20, Y: y + 211, Width: width - 40, Height: 18}, palette.accent, 11)
	}
	for _, button := range []struct {
		id      gfx.ID
		label   string
		offset  float32
		primary bool
	}{{byteRangeFindID, state.tr("Find", "查找"), 185, true}, {byteRangeCloseID, state.tr("Close", "关闭"), 95, false}} {
		bounds := gfx.Rect{X: x + width - button.offset, Y: y + height - 40, Width: 80, Height: 29}
		if state.paintDialogButton(canvas, button.id, bounds, button.label, button.primary, false) {
			if button.id == byteRangeCloseID {
				state.byteRangeOpen = false
			} else {
				state.findByteRange()
			}
		}
	}
	canvas.PopLayer()
}
