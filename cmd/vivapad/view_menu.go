package main

import "github.com/vivaui/viva/gfx"

func isViewSubmenu(command string) bool {
	switch command {
	case "Show Symbol", "Tab", "Fold Level", "Unfold Level", namedBrowserMenuCommand, themeMenuCommand, compareMenu, languageSubmenuCommand, windowSubmenuCommand:
		return true
	}
	return false
}

func (state *model) paintViewMenu(canvas *gfx.Canvas, size gfx.Size, origin float32) {
	palette := state.palette()
	commands := menuCommands[3]
	width := min(float32(260), size.Width-8)
	x := min(origin, size.Width-width-2)
	backToAppRoot := state.winAppMenuOpen && size.Width < winAppSideBySideMinWidth
	backOffset := float32(0)
	if backToAppRoot {
		backOffset = submenuBackRowHeight
	}
	available := size.Height - menuHeight - statusHeight - 8 - backOffset
	rowHeight := float32(27)
	visible := len(commands)
	controls := float32(0)
	if float32(visible)*rowHeight+8 > available {
		rowHeight = 24
		if float32(visible)*rowHeight+8 > available {
			rowHeight, controls = 20, 44
			visible = min(len(commands), max(1, int((available-controls-8)/rowHeight)))
		}
	}
	state.viewMenuVisible = visible
	state.viewMenuOffset = min(max(0, state.viewMenuOffset), len(commands)-visible)
	height := float32(visible)*rowHeight + controls + backOffset + 8
	y := menuHeight
	_, panelLayer, _ := state.openMenuLayers()
	canvas.PushLayer(panelLayer)
	canvas.PushOverlayClip(gfx.Rect{Width: size.Width, Height: size.Height})
	panel := gfx.Rect{X: x, Y: y, Width: width, Height: height}
	state.paintElevatedSurface(canvas, panel, 8)
	canvas.HitWithOptions(viewMenuPanelID, panel, "View menu", gfx.HitOptions{Role: gfx.RoleMenu})
	backClicked := false
	if backToAppRoot {
		backClicked = state.paintSubmenuBackRow(canvas, gfx.Rect{X: x + 4, Y: y + 4, Width: width - 8, Height: submenuBackRowHeight - 2}, -1)
	}
	if controls != 0 {
		for _, control := range []struct {
			id    gfx.ID
			icon  gfx.Icon
			label string
			y     float32
			step  int
		}{
			{viewMenuPreviousID, upIcon, "Previous View commands", y + 4 + backOffset, -1},
			{viewMenuNextID, downIcon, "Next View commands", y + height - 26, 1},
		} {
			bounds := gfx.Rect{X: x + 4, Y: control.y, Width: width - 8, Height: 22}
			canvas.DrawIcon(control.icon, gfx.Rect{X: bounds.X + bounds.Width/2 - 8, Y: bounds.Y + 3, Width: 16, Height: 16}, palette.muted)
			if hitButton(canvas, control.id, bounds, control.label) {
				state.viewMenuOffset = min(max(0, state.viewMenuOffset+control.step), len(commands)-visible)
				state.closeFlyoutSubmenusOnly()
			}
		}
	}
	rows := gfx.Rect{X: x + 4, Y: y + 4 + backOffset + controls/2, Width: width - 8, Height: float32(visible) * rowHeight}
	canvas.Clip(rows)
	chosen := ""
	menuHot := canvas.Hovered()
	if menuHot.Scope() != menuItemScope {
		menuHot = canvas.FocusVisible()
	}
	activeFlyoutCmd := state.activeFlyoutParentCommand()
	browserY, themeY, compareY := rows.Y, float32(-1), float32(-1)
	for row := 0; row < visible; row++ {
		index := state.viewMenuOffset + row
		command := commands[index]
		item := gfx.Rect{X: rows.X, Y: rows.Y + float32(row)*rowHeight, Width: rows.Width, Height: rowHeight}
		id := menuItemScope.At(index)
		if row > 0 && state.menuDividerBefore(3, index) {
			canvas.Fill(gfx.Rect{X: item.X + 8, Y: item.Y, Width: item.Width - 16, Height: 1}, palette.chromeLine)
		}
		if menuHot == id || (activeFlyoutCmd != "" && command == activeFlyoutCmd) {
			canvas.Rounded(item, 5, palette.hover)
		}
		checked := state.menuSelected(command)
		disabled := state.isMenuCommandDisabled(menuIndexView, command)
		if checked {
			canvas.DrawIcon(checkIcon, gfx.Rect{X: item.X + 6, Y: item.Y + (rowHeight-14)/2, Width: 14, Height: 14}, palette.accent)
		} else if icon, ok := menuCommandIcon(command); ok {
			canvas.DrawIcon(icon, gfx.Rect{X: item.X + 6, Y: item.Y + (rowHeight-14)/2, Width: 14, Height: 14}, menuIconColor(palette, command, menuHot == id, disabled))
		}
		switch command {
		case "Show Symbol", "Tab", "Fold Level", "Unfold Level", namedBrowserMenuCommand, themeMenuCommand, compareMenu, languageSubmenuCommand, windowSubmenuCommand:
			canvas.DrawIcon(rightIcon, gfx.Rect{X: item.X + item.Width - 20, Y: item.Y + (rowHeight-14)/2, Width: 14, Height: 14}, palette.muted)
		}
		if command == namedBrowserMenuCommand {
			browserY = item.Y
		}
		if command == themeMenuCommand {
			themeY = item.Y
		}
		if command == compareMenu {
			compareY = item.Y
		}
		shortcut := ""
		if !isViewSubmenu(command) {
			if binding := state.shortcuts.Binding(command); !binding.Empty() {
				shortcut = formatShortcut(binding)
			}
		}
		shortcutWidth := float32(0)
		if shortcut != "" {
			shortcutWidth = canvas.TextWidth(shortcut, 11) + 12
			smallLabel(canvas, shortcut, gfx.Rect{X: item.X + item.Width - shortcutWidth - 4, Y: item.Y, Width: shortcutWidth, Height: item.Height}, palette.muted, 11)
		}
		display := state.preferenceText(command)
		label := canvas.FitLine(display, 11, gfx.WeightRegular, max(20, item.Width-35-shortcutWidth))
		color := palette.text
		if disabled {
			color = palette.muted
		}
		smallLabel(canvas, label, gfx.Rect{X: item.X + 27, Y: item.Y, Width: max(20, item.Width-34-shortcutWidth), Height: item.Height}, color, 11)
		canvas.HitWithOptions(id, item, command, gfx.HitOptions{Role: gfx.RoleMenuItem, Checked: checked, Hint: display, Disabled: disabled})
		if !disabled && canvas.Clicked(id) {
			chosen = command
		}
	}
	canvas.Unclip()
	canvas.PopOverlayClip()
	canvas.PopLayer()
	if backClicked && backToAppRoot {
		state.closeAllMenuSubmenus()
		state.menuOpen = -1
		state.winAppMenuHadChild = false
		canvas.RequestFocus(menuScope.At(menuIndexView))
		return
	}
	if chosen != "" {
		state.command(chosen)
	}
	if state.menuOpen == 3 {
		if state.productivityMenu == compareMenu && compareY >= 0 {
			state.paintProductivityMenu(canvas, size, x, x+width, compareY)
		}
		if state.themeMenuOpen && themeY >= 0 {
			state.paintThemeMenu(canvas, size, x+width, themeY)
		}
		if state.symbolMenuOpen {
			state.paintSymbolMenu(canvas, size, x+width)
		}
		if state.viewTabMenuOpen {
			state.paintViewTabMenu(canvas, size, x+width)
		}
		if state.foldMenuOpen {
			state.paintFoldLevelMenu(canvas, size, x+width)
		}
		if state.namedBrowserMenuOpen {
			state.paintNamedBrowserMenu(canvas, size, x+width, browserY)
		}
	}
}
