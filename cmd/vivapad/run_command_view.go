package main

import (
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

func (state *model) paintRunMenu(canvas *gfx.Canvas, size gfx.Size, origin float32) {
	palette := state.palette()
	count := len(state.namedRuns) + 2
	width := min(float32(290), size.Width-8)
	x := min(origin, size.Width-width-2)
	available := size.Height - menuHeight - statusHeight - 8
	rowHeight, controls, visible := float32(24), float32(0), count
	if float32(count)*rowHeight+8 > available {
		controls = 44
		visible = max(1, int((available-controls-8)/rowHeight))
	}
	state.runMenuVisible = visible
	state.runMenuOffset = min(max(0, state.runMenuOffset), max(0, count-visible))
	height := float32(visible)*rowHeight + controls + 8
	y := menuHeight
	_, panelLayer, _ := state.openMenuLayers()
	canvas.PushLayer(panelLayer)
	canvas.PushOverlayClip(gfx.Rect{Width: size.Width, Height: size.Height})
	panel := gfx.Rect{X: x, Y: y, Width: width, Height: height}
	state.paintElevatedSurface(canvas, panel, 8)
	canvas.HitWithOptions(runMenuPanelID, panel, "Run menu", gfx.HitOptions{Role: gfx.RoleMenu})
	if controls > 0 {
		for _, control := range []struct {
			id    gfx.ID
			icon  gfx.Icon
			label string
			y     float32
			step  int
		}{
			{runMenuPreviousID, upIcon, "Previous Run commands", y + 4, -1},
			{runMenuNextID, downIcon, "Next Run commands", y + height - 26, 1},
		} {
			bounds := gfx.Rect{X: x + 4, Y: control.y, Width: width - 8, Height: 22}
			canvas.DrawIcon(control.icon, gfx.Rect{X: bounds.X + bounds.Width/2 - 8, Y: bounds.Y + 3, Width: 16, Height: 16}, palette.muted)
			if hitButton(canvas, control.id, bounds, control.label) {
				state.runMenuOffset = min(max(0, state.runMenuOffset+control.step), count-visible)
			}
		}
	}
	rows := gfx.Rect{X: x + 4, Y: y + 4 + controls/2, Width: width - 8, Height: float32(visible) * rowHeight}
	canvas.Clip(rows)
	chosen := -1
	for row := 0; row < visible; row++ {
		index := state.runMenuOffset + row
		item := gfx.Rect{X: rows.X, Y: rows.Y + float32(row)*rowHeight, Width: rows.Width, Height: rowHeight}
		id, label, disabled := runOpenID, "Run...", false
		switch {
		case index == count-1:
			id, label, disabled = runNamedScope.At(index-1), "Validate shortcuts.xml", true
		case index > 0:
			id, label = runNamedScope.At(index-1), state.namedRuns[index-1].Name
		}
		color := palette.text
		if disabled {
			color = palette.muted
		} else if canvas.Hovered() == id {
			canvas.Rounded(item, 5, palette.hover)
		}
		icon := terminalIcon
		if index > 0 && !disabled {
			icon = playIcon
		}
		canvas.DrawIcon(icon, gfx.Rect{X: item.X + 6, Y: item.Y + (rowHeight-14)/2, Width: 14, Height: 14}, menuIconColor(palette, label, canvas.Hovered() == id, disabled))
		display := label
		if index == 0 || index == count-1 {
			display = state.preferenceText(label)
		}
		smallLabel(canvas, canvas.FitLine(display, 11, gfx.WeightRegular, item.Width-34), gfx.Rect{X: item.X + 27, Y: item.Y, Width: item.Width - 34, Height: item.Height}, color, 11)
		canvas.HitWithOptions(id, item, label, gfx.HitOptions{Role: gfx.RoleMenuItem, Disabled: disabled, Hint: display})
		if !disabled && canvas.Clicked(id) {
			chosen = index
		}
	}
	canvas.Unclip()
	canvas.PopOverlayClip()
	canvas.PopLayer()
	if chosen == 0 {
		state.command("Run...")
	} else if chosen > 0 {
		state.closeAllMenus()
		if err := state.launchRunTemplate(state.namedRuns[chosen-1].Template); err != nil {
			state.notice = "Run failed: " + err.Error()
		}
		state.requestEditorCommandFocus()
	}
}

var runDialogHeaderCloseID = tree.ID(page, "run-dialog-header-close")

func (state *model) paintRunDialog(canvas *gfx.Canvas, size gfx.Size) {
	palette := state.palette()
	width, height := min(float32(480), size.Width-32), float32(210)
	title := state.tr("Run...", "运行...")
	if state.runSaveMode {
		title = state.tr("Save Run Command", "保存运行命令")
	}
	shell, closeShell, closed := state.beginModalShell(canvas, size, modalShellSpec{
		EscapeID:      runDialogCancelID,
		HeaderCloseID: runDialogHeaderCloseID,
		BackdropLabel: state.tr("Run dialog", "运行命令对话框"),
		Title:         title,
		Width:         width,
		Height:        height,
		OnClose:       state.cancelRunDialog,
	})
	if closed {
		return
	}
	defer closeShell()
	x, y := shell.X, shell.Y
	theme := state.uiTheme()
	theme.Metrics.ControlHeight, theme.Metrics.FontSizeM, theme.Metrics.RadiusControl = 30, 12, 6
	theme.Border, theme.Ring = palette.border, palette.accent
	if state.runSaveMode {
		components.PaintInput(canvas, theme, gfx.Rect{X: x + 20, Y: y + 55, Width: width - 40, Height: 30}, components.InputSnapshot{
			ID: runDialogNameID, Label: state.tr("Run command name", "命令名称"), Value: state.runName.String(), PlatformEditing: canvas.Focused() == runDialogNameID,
		})
		label := canvas.FitLine(state.runInput.String(), 11, gfx.WeightRegular, width-40)
		smallLabel(canvas, label, gfx.Rect{X: x + 20, Y: y + 101, Width: width - 40, Height: 22}, palette.muted, 11)
	} else {
		components.PaintInput(canvas, theme, gfx.Rect{X: x + 20, Y: y + 55, Width: width - 112, Height: 30}, components.InputSnapshot{
			ID: runDialogInputID, Label: state.tr("Program to Run", "要运行的程序或命令"), Value: state.runInput.String(), PlatformEditing: canvas.Focused() == runDialogInputID,
		})
		for _, button := range []struct {
			id    gfx.ID
			icon  gfx.Icon
			label string
			x     float32
		}{
			{runDialogBrowseID, openIcon, state.tr("Choose program", "选择程序"), x + width - 86},
			{runDialogVariablesID, newAccentIcon, state.tr("Insert variable", "插入变量"), x + width - 53},
		} {
			bounds := gfx.Rect{X: button.x, Y: y + 56, Width: 27, Height: 28}
			canvas.RoundedBorder(bounds, 6, 1, palette.border, palette.toolbar)
			canvas.DrawIcon(button.icon, bounds.Inset(gfx.All(5)), palette.text)
			if hitButton(canvas, button.id, bounds, button.label) {
				if button.id == runDialogBrowseID {
					canvas.AfterPaint(state.browseRunExecutable)
				} else {
					state.runVariablesOpen = !state.runVariablesOpen
				}
			}
		}
	}
	if state.runDialogFocus {
		focus := runDialogInputID
		if state.runSaveMode {
			focus = runDialogNameID
		}
		canvas.RequestFocus(focus)
		state.runDialogFocus = false
	}
	if state.runDialogError != "" {
		smallLabel(canvas, canvas.FitLine(state.statusMessage(state.runDialogError), 11, gfx.WeightRegular, width-40), gfx.Rect{X: x + 20, Y: y + 129, Width: width - 40, Height: 20}, palette.accent, 11)
	}
	// Secondary actions on left, primary action on right.
	var buttons []struct {
		id      gfx.ID
		label   string
		x       float32
		primary bool
	}
	if state.runSaveMode {
		buttons = []struct {
			id      gfx.ID
			label   string
			x       float32
			primary bool
		}{
			{runDialogCancelID, state.tr("Back", "返回"), x + width - 188, false},
			{runDialogSaveID, state.tr("Save", "保存"), x + width - 98, true},
		}
	} else {
		buttons = []struct {
			id      gfx.ID
			label   string
			x       float32
			primary bool
		}{
			{runDialogCancelID, state.tr("Cancel", "取消"), x + width - 278, false},
			{runDialogSaveID, state.tr("Save...", "保存..."), x + width - 188, false},
			{runDialogExecuteID, state.tr("Run", "运行"), x + width - 98, true},
		}
	}
	for _, button := range buttons {
		bounds := gfx.Rect{X: button.x, Y: y + height - 45, Width: 80, Height: 28}
		if state.paintDialogButton(canvas, button.id, bounds, button.label, button.primary, false) {
			switch button.id {
			case runDialogCancelID:
				state.cancelRunDialog()
			case runDialogSaveID:
				if state.runSaveMode {
					state.applyRunDialog()
				} else {
					state.runSaveMode, state.runVariablesOpen = true, false
					state.runName, state.runDialogFocus, state.runDialogError = text.NewEditor(""), true, ""
				}
			case runDialogExecuteID:
				state.applyRunDialog()
			}
		}
	}
	if state.runVariablesOpen && !state.runSaveMode {
		state.paintRunVariables(canvas, size, x, y, width)
	}
}

func (state *model) paintRunVariables(canvas *gfx.Canvas, size gfx.Size, x, y, width float32) {
	palette := state.palette()
	menuWidth := min(float32(225), size.Width-16)
	popupHeight := float32(len(runVariableNames))*22 + 8
	menuX := min(x+width-menuWidth, size.Width-menuWidth-4)
	menuY := min(y+93, size.Height-statusHeight-popupHeight-4)
	menuY = max(menuHeight, menuY)
	canvas.PushLayer(5)
	canvas.PushOverlayClip(gfx.Rect{Width: size.Width, Height: size.Height})
	canvas.Border(gfx.Rect{X: menuX, Y: menuY, Width: menuWidth, Height: popupHeight}, 1, palette.border, palette.popup)
	for index, name := range runVariableNames {
		item := gfx.Rect{X: menuX + 4, Y: menuY + 4 + float32(index)*22, Width: menuWidth - 8, Height: 22}
		id := runVariableScope.At(index)
		if canvas.Hovered() == id {
			canvas.Fill(item, palette.hover)
		}
		smallLabel(canvas, name, gfx.Rect{X: item.X + 8, Y: item.Y, Width: item.Width - 16, Height: item.Height}, palette.text, 10)
		canvas.HitWithOptions(id, item, "Insert "+name, gfx.HitOptions{Role: gfx.RoleMenuItem})
		if canvas.Clicked(id) {
			state.runInput.Insert("$(" + name + ")")
			state.runVariablesOpen, state.runDialogFocus, state.runDialogError = false, true, ""
		}
	}
	canvas.PopOverlayClip()
	canvas.PopLayer()
}
