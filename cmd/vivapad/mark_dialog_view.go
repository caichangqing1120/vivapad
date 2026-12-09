package main

import (
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
)

var markHeaderCloseID = tree.ID(page, "mark-header-close")

func (state *model) paintMarkDialog(canvas *gfx.Canvas, size gfx.Size) {
	palette := state.palette()
	surface := state.settingsColors()
	canvas.SetEscapeTarget(markCloseID)
	canvas.PushLayer(1)
	width, height := min(float32(560), size.Width-24), float32(314)
	x := (size.Width - width) / 2
	topSafe := max(float32(28), state.customTitlebarTopClearance(canvas, 8))
	idealTop := max(topSafe, state.topChromeHeight()+4)
	y := max(topSafe, min(idealTop, size.Height-statusHeight-height-8))
	panel := gfx.Rect{X: x, Y: y, Width: width, Height: height}
	state.paintDialogSurface(canvas, panel)
	canvas.HitWithOptions(markPanelID, panel, state.preferenceText("Mark"), gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})
	state.settingsLabel(canvas, state.preferenceText("Mark"), gfx.Rect{X: x + 18, Y: y + 9, Width: width - 68, Height: 28}, palette.text, 15, gfx.WeightSemibold)
	if state.paintDialogHeaderClose(canvas, markHeaderCloseID, gfx.Rect{X: x + width - 42, Y: y + 9, Width: 26, Height: 26}, state.tr("Close Mark Dialog", "关闭标记对话框")) {
		state.markDialogOpen = false
		state.requestEditorCommandFocus()
		canvas.PopLayer()
		return
	}
	canvas.Fill(gfx.Rect{X: x + 1, Y: y + 42, Width: width - 2, Height: 1}, surface.divider)

	state.interfaceLabel(canvas, state.preferenceText("Find what"), gfx.Rect{X: x + 18, Y: y + 54, Width: 73, Height: 28}, palette.text, 11)
	theme := state.uiTheme()
	theme.Metrics.ControlHeight, theme.Metrics.FontSizeM, theme.Metrics.RadiusControl = 28, 12, 6
	theme.Border, theme.Ring = surface.btnBorder, palette.accent
	theme.Background = surface.card
	components.PaintInput(canvas, theme, gfx.Rect{X: x + 94, Y: y + 54, Width: width - 112, Height: 28}, components.InputSnapshot{
		ID: queryID, Label: state.preferenceText("Find what"), Value: state.query.String(), PlatformEditing: canvas.Focused() == queryID,
	})
	if state.markFocusPending {
		canvas.RequestFocus(queryID)
		state.markFocusPending = false
	}
	checkbox := func(id gfx.ID, label string, checked *bool, left, top, itemWidth float32) {
		label = state.preferenceText(label)
		bounds := gfx.Rect{X: x + left, Y: y + top, Width: itemWidth, Height: 25}
		box := gfx.Rect{X: bounds.X, Y: bounds.Y + 5, Width: 14, Height: 14}
		state.paintModernCheckbox(canvas, palette, box, *checked)
		state.interfaceLabel(canvas, label, gfx.Rect{X: bounds.X + 20, Y: bounds.Y, Width: itemWidth - 21, Height: bounds.Height}, palette.text, 11)
		canvas.HitWithOptions(id, bounds, label, gfx.HitOptions{Role: gfx.RoleCheckbox, Checked: *checked})
		if canvas.Clicked(id) {
			*checked = !*checked
		}
	}
	checkbox(matchCaseID, "Match case", &state.searchOptions.MatchCase, 18, 96, 116)
	checkbox(wholeWordID, "Whole word", &state.searchOptions.WholeWord, 146, 96, 116)
	checkbox(markBookmarkID, "Bookmark line", &state.markBookmarkLine, 274, 96, 135)
	checkbox(markPurgeID, "Purge", &state.markPurge, 420, 96, 94)
	checkbox(markInSelectionID, "In selection", &state.markInSelection, 18, 128, 135)
	checkbox(markWrapID, "Wrap around", &state.markWrap, 160, 128, 135)
	if state.markMode == "regex" {
		checkbox(markDotAllID, ". matches newline", &state.markDotAll, 300, 128, 190)
	}
	state.interfaceLabel(canvas, state.preferenceText("Search mode"), gfx.Rect{X: x + 18, Y: y + 163, Width: 130, Height: 19}, palette.muted, 11)
	segGap := float32(6)
	segW := (width - 36 - segGap*2) / 3
	for index, mode := range []struct{ value, label string }{
		{"normal", "Normal"}, {"extended", "Extended"}, {"regex", "Regular expression"},
	} {
		bounds := gfx.Rect{X: x + 18 + float32(index)*(segW+segGap), Y: y + 187, Width: segW, Height: 28}
		if state.columnSegment(canvas, markModeScope.At(index), bounds, state.preferenceText(mode.label), state.markMode == mode.value) {
			state.markMode = mode.value
			state.searchOptions.Regex = mode.value == "regex"
		}
	}
	if state.notice != "" {
		message := canvas.FitLine(state.statusMessage(state.notice), 11, gfx.WeightRegular, width-36)
		smallLabel(canvas, message, gfx.Rect{X: x + 18, Y: y + 225, Width: width - 36, Height: 21}, palette.muted, 11)
	}
	canvas.Fill(gfx.Rect{X: x + 1, Y: y + 252, Width: width - 2, Height: 1}, surface.divider)
	for _, button := range []struct {
		id      gfx.ID
		label   string
		left    float32
		width   float32
		primary bool
	}{
		{markAllID, "Mark All", 18, 96, true},
		{markClearID, "Clear all marks", 122, 119, false},
		{markCopyID, "Copy Marked Text", 249, 145, false},
		{markCloseID, "Close", width - 90, 72, false},
	} {
		button.label = state.preferenceText(button.label)
		bounds := gfx.Rect{X: x + button.left, Y: y + 263, Width: button.width, Height: 30}
		if state.paintDialogButton(canvas, button.id, bounds, button.label, button.primary, false) {
			switch button.id {
			case markAllID:
				state.markAll()
			case markClearID:
				state.clearMarkDialog()
			case markCopyID:
				state.copyMarkedText()
			case markCloseID:
				state.markDialogOpen = false
			}
		}
	}
	canvas.PopLayer()
}
