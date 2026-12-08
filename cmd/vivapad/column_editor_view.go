package main

import (
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"vivapad/internal/document"
)

var (
	columnHeaderCloseID = tree.ID(page, "column-header-close")
)

func (state *model) paintColumnDialog(canvas *gfx.Canvas, size gfx.Size) {
	palette := state.palette()
	surface := state.settingsColors()
	targetH := float32(236)
	if state.columnNumber {
		targetH = 340
	}
	width, height := min(float32(520), size.Width-32), min(targetH, size.Height-32)
	shell, closeShell, closed := state.beginModalShell(canvas, size, modalShellSpec{
		EscapeID:      columnCancelID,
		HeaderCloseID: columnHeaderCloseID,
		BackdropLabel: state.tr("Column Editor dialog", "列块编辑器对话框"),
		Title:         state.tr("Column / Multi-Selection Editor", "列块 / 多选区编辑器"),
		Width:         width,
		Height:        height,
		OnClose: func() {
			state.columnDialogOpen = false
			state.requestEditorCommandFocus()
		},
	})
	if closed {
		return
	}
	defer closeShell()
	x, y := shell.X, shell.Y
	for _, mode := range []struct {
		id     gfx.ID
		label  string
		number bool
		offset float32
	}{
		{columnTextModeID, state.tr("Text", "文本"), false, 20},
		{columnNumberModeID, state.tr("Number", "数字"), true, 126},
	} {
		if state.columnSegment(canvas, mode.id, gfx.Rect{X: x + mode.offset, Y: y + 51, Width: 98, Height: 28}, mode.label, state.columnNumber == mode.number) {
			state.columnNumber, state.columnError, state.columnFocus = mode.number, "", true
		}
	}
	canvas.Fill(gfx.Rect{X: x + 1, Y: y + 89, Width: width - 2, Height: 1}, surface.divider)
	theme := state.uiTheme()
	theme.Metrics.ControlHeight, theme.Metrics.FontSizeM, theme.Metrics.RadiusControl = 30, 12, 6
	theme.Border, theme.Ring = surface.btnBorder, palette.accent
	theme.Background = surface.card
	if state.columnNumber {
		state.paintColumnNumbers(canvas, theme, x, y, width)
	} else {
		insertLabel := state.tr("Text to insert", "要插入的文本")
		smallLabel(canvas, insertLabel, gfx.Rect{X: x + 20, Y: y + 103, Width: width - 40, Height: 21}, palette.muted, 11)
		components.PaintInput(canvas, theme, gfx.Rect{X: x + 20, Y: y + 126, Width: width - 40, Height: 29}, components.InputSnapshot{
			ID: columnTextID, Label: insertLabel, Value: state.columnText.String(), PlatformEditing: canvas.Focused() == columnTextID,
		})
	}
	if state.columnFocus {
		focus := columnTextID
		if state.columnNumber {
			focus = columnInitialID
		}
		canvas.RequestFocus(focus)
		state.columnFocus = false
	}
	if state.columnError != "" {
		available := width - 40
		if state.columnNumber && state.columnBase == 16 {
			available -= 155
		}
		message := canvas.FitLine(state.statusMessage(state.columnError), 11, gfx.WeightRegular, available)
		smallLabel(canvas, message, gfx.Rect{X: x + 20, Y: y + height - 68, Width: available, Height: 20}, palette.accent, 11)
	}
	canvas.Fill(gfx.Rect{X: x + 1, Y: y + height - 49, Width: width - 2, Height: 1}, surface.divider)
	// Secondary action (Cancel) on left, primary action (Insert) on right.
	for _, button := range []struct {
		id      gfx.ID
		label   string
		offset  float32
		primary bool
	}{{columnCancelID, state.tr("Cancel", "取消"), 190, false}, {columnApplyID, state.tr("Insert", "插入"), 98, true}} {
		bounds := gfx.Rect{X: x + width - button.offset, Y: y + height - 39, Width: 80, Height: 29}
		if state.paintDialogButton(canvas, button.id, bounds, button.label, button.primary, false) {
			if button.id == columnCancelID {
				state.columnDialogOpen = false
			} else {
				state.applyColumnDialog()
			}
		}
	}
}

func (state *model) paintColumnNumbers(canvas *gfx.Canvas, theme gfx.Theme, x, y, width float32) {
	palette := state.palette()
	fieldWidth := (width - 56) / 3
	for index, field := range []struct {
		id    gfx.ID
		label string
		value string
	}{
		{columnInitialID, state.tr("Initial number", "初始值"), state.columnInitial.String()},
		{columnIncrementID, state.tr("Increase by", "增量"), state.columnIncrement.String()},
		{columnRepeatID, state.tr("Repeat", "重复次数"), state.columnRepeat.String()},
	} {
		fieldX := x + 20 + float32(index)*(fieldWidth+8)
		smallLabel(canvas, field.label, gfx.Rect{X: fieldX, Y: y + 101, Width: fieldWidth, Height: 20}, palette.muted, 11)
		components.PaintInput(canvas, theme, gfx.Rect{X: fieldX, Y: y + 123, Width: fieldWidth, Height: 29}, components.InputSnapshot{
			ID: field.id, Label: field.label, Value: field.value, PlatformEditing: canvas.Focused() == field.id,
		})
	}
	smallLabel(canvas, state.tr("Format", "格式"), gfx.Rect{X: x + 20, Y: y + 165, Width: width - 40, Height: 19}, palette.muted, 11)
	for index, option := range []struct {
		label string
		base  int
	}{{state.tr("Dec", "十进制"), 10}, {state.tr("Hex", "十六进制"), 16}, {state.tr("Oct", "八进制"), 8}, {state.tr("Bin", "二进制"), 2}} {
		bounds := gfx.Rect{X: x + 20 + float32(index)*(width-34)/4, Y: y + 186, Width: (width - 50) / 4, Height: 27}
		if state.columnSegment(canvas, columnBaseScope.At(index), bounds, option.label, state.columnBase == option.base) {
			state.changeColumnBase(option.base)
		}
	}
	smallLabel(canvas, state.tr("Leading", "前导填充"), gfx.Rect{X: x + 20, Y: y + 223, Width: width - 40, Height: 19}, palette.muted, 11)
	for index, label := range []string{state.tr("None", "无"), state.tr("Zeros", "补零"), state.tr("Spaces", "空格")} {
		bounds := gfx.Rect{X: x + 20 + float32(index)*(width-32)/3, Y: y + 244, Width: (width - 48) / 3, Height: 27}
		if state.columnSegment(canvas, columnLeadingScope.At(index), bounds, label, state.columnLeading == document.ColumnLeading(index)) {
			state.columnLeading = document.ColumnLeading(index)
		}
	}
	if state.columnBase == 16 {
		bounds := gfx.Rect{X: x + width - 171, Y: y + 270, Width: 151, Height: 22}
		box := gfx.Rect{X: bounds.X, Y: bounds.Y + 4, Width: 15, Height: 15}
		state.paintModernCheckbox(canvas, palette, box, state.columnUppercase)
		upperLabel := state.tr("Uppercase A-F", "大写字母 A-F")
		smallLabel(canvas, upperLabel, gfx.Rect{X: bounds.X + 24, Y: bounds.Y, Width: 127, Height: 22}, palette.text, 11)
		canvas.HitWithOptions(columnUppercaseID, bounds, upperLabel, gfx.HitOptions{Role: gfx.RoleCheckbox, Checked: state.columnUppercase})
		if canvas.Clicked(columnUppercaseID) {
			state.columnUppercase = !state.columnUppercase
		}
	}
}

func (state *model) columnSegment(canvas *gfx.Canvas, id gfx.ID, bounds gfx.Rect, label string, checked bool) bool {
	palette := state.palette()
	surface := state.settingsColors()
	bg, border, color, weight := surface.card, surface.btnBorder, palette.text, gfx.WeightRegular
	if checked {
		bg, border, color, weight = surface.accentSoft, surface.accentBorder, surface.accent, gfx.WeightMedium
	} else if canvas.Hovered() == id {
		bg = surface.btnHoverBg
	}
	canvas.RoundedBorder(bounds, 6, 1, border, bg)
	canvas.LabelCenter(canvas.FitLine(label, 11, weight, max(0, bounds.Width-8)), bounds, gfx.TextStyle{Size: 11, Weight: weight, Color: color})
	canvas.HitWithOptions(id, bounds, label, gfx.HitOptions{Role: gfx.RoleRadio, Checked: checked})
	return canvas.Clicked(id) && !checked
}
