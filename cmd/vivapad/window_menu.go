package main

import (
	"strconv"

	"github.com/vivaui/viva/gfx"
)

func (state *model) paintWindowMenu(canvas *gfx.Canvas, size gfx.Size, origin float32) {
	palette := state.palette()
	tabs := state.activeViewTabs()
	count := min(40, len(tabs))
	width := min(float32(300), size.Width-8)
	x := min(origin, size.Width-width-2)
	available := size.Height - menuHeight - statusHeight - 8
	fixed := float32(2*25 + 20 + 8)
	visible := count
	controls := float32(0)
	if fixed+float32(count)*23 > available {
		controls = 44
		visible = max(1, int((available-fixed-controls)/23))
	}
	state.windowRecentVisible = visible
	state.windowRecentOffset = min(max(0, state.windowRecentOffset), max(0, count-visible))
	height := fixed + controls + float32(visible)*23
	y := menuHeight
	_, panelLayer, _ := state.openMenuLayers()
	canvas.PushLayer(panelLayer)
	canvas.PushOverlayClip(gfx.Rect{Width: size.Width, Height: size.Height})
	state.paintElevatedSurface(canvas, gfx.Rect{X: x, Y: y, Width: width, Height: height}, 8)
	selectedCommand, selectedIndex := "", -1
	for index, command := range []string{"Sort By", "Windows..."} {
		item := gfx.Rect{X: x + 4, Y: y + 4 + float32(index)*25, Width: width - 8, Height: 25}
		id := menuItemScope.At(index)
		if canvas.Hovered() == id || index == 0 && state.windowSortMenuOpen {
			canvas.Rounded(item, 5, palette.hover)
		}
		if icon, ok := menuCommandIcon(command); ok {
			canvas.DrawIcon(icon, gfx.Rect{X: item.X + 6, Y: item.Y + 5, Width: 14, Height: 14}, menuIconColor(palette, command, canvas.Hovered() == id || index == 0 && state.windowSortMenuOpen, false))
		}
		if index == 0 {
			canvas.DrawIcon(rightIcon, gfx.Rect{X: item.X + item.Width - 21, Y: item.Y + 5, Width: 16, Height: 16}, palette.muted)
		}
		display := state.preferenceText(command)
		smallLabel(canvas, display, gfx.Rect{X: item.X + 26, Y: item.Y, Width: item.Width - 48, Height: item.Height}, palette.text, 12)
		canvas.HitWithOptions(id, item, command, gfx.HitOptions{Role: gfx.RoleMenuItem, Hint: display})
		if canvas.Clicked(id) {
			selectedCommand = command
		}
	}
	heading := gfx.Rect{X: x + 4, Y: y + 54, Width: width - 8, Height: 20}
	canvas.Fill(gfx.Rect{X: heading.X, Y: heading.Y, Width: heading.Width, Height: 1}, palette.border)
	smallLabel(canvas, state.preferenceText("Recent Window"), gfx.Rect{X: heading.X + 9, Y: heading.Y + 1, Width: heading.Width - 18, Height: 19}, palette.muted, 10)
	if controls != 0 {
		for _, control := range []struct {
			id    gfx.ID
			icon  gfx.Icon
			label string
			y     float32
			step  int
		}{
			{windowRecentPreviousID, upIcon, "Previous windows", y + 74, -1},
			{windowRecentNextID, downIcon, "Next windows", y + height - 26, 1},
		} {
			bounds := gfx.Rect{X: x + 4, Y: control.y, Width: width - 8, Height: 22}
			canvas.DrawIcon(control.icon, gfx.Rect{X: bounds.X + bounds.Width/2 - 8, Y: bounds.Y + 3, Width: 16, Height: 16}, palette.muted)
			canvas.HitWithOptions(control.id, bounds, control.label, gfx.HitOptions{Role: gfx.RoleMenuItem})
			if canvas.Clicked(control.id) {
				state.windowRecentOffset = min(max(0, state.windowRecentOffset+control.step), count-visible)
			}
		}
	}
	rows := gfx.Rect{X: x + 4, Y: y + 74 + controls/2, Width: width - 8, Height: float32(visible) * 23}
	canvas.HitWithOptions(windowRecentPanelID, rows, "Recent windows", gfx.HitOptions{Role: gfx.RoleMenu})
	current := state.paneDocument(state.activePane)
	for row := range visible {
		index := state.windowRecentOffset + row
		if index >= count {
			break
		}
		doc := tabs[index]
		item := gfx.Rect{X: rows.X, Y: rows.Y + float32(row)*23, Width: rows.Width, Height: 23}
		id := windowRecentScope.At(index)
		if canvas.Hovered() == id {
			canvas.Rounded(item, 5, palette.hover)
		}
		checked := doc == current
		if checked {
			canvas.DrawIcon(checkIcon, gfx.Rect{X: item.X + 5, Y: item.Y + 4, Width: 14, Height: 14}, palette.accent)
		} else {
			canvas.DrawIcon(fileIcon, gfx.Rect{X: item.X + 5, Y: item.Y + 4, Width: 14, Height: 14}, menuIconColor(palette, "", canvas.Hovered() == id, false))
		}
		label := strconv.Itoa(index+1) + "  " + doc.Name
		if doc.Dirty() {
			label += "*"
		}
		fit := canvas.FitLine(label, 11, gfx.WeightRegular, item.Width-40)
		smallLabel(canvas, fit, gfx.Rect{X: item.X + 26, Y: item.Y, Width: item.Width - 34, Height: item.Height}, palette.text, 11)
		canvas.HitWithOptions(id, item, label, gfx.HitOptions{Role: gfx.RoleMenuItem, Checked: checked, Hint: doc.Path})
		if canvas.Clicked(id) {
			selectedIndex = index
		}
	}
	canvas.PopOverlayClip()
	canvas.PopLayer()
	if selectedCommand != "" {
		state.command(selectedCommand)
	}
	if selectedIndex >= 0 {
		chosen := tabs[selectedIndex]
		state.cancelMacroForCommand()
		state.menuOpen, state.windowSortMenuOpen = -1, false
		state.paneDocs[state.activePane] = chosen
		state.space.Select(state.documentIndex(chosen))
		state.focusEditorOnTabClick(canvas)
	}
	if state.windowSortMenuOpen && state.menuOpen == 11 {
		state.paintWindowSortMenu(canvas, size, x+width, y+4)
	}
}

func (state *model) paintOverflowMenu(canvas *gfx.Canvas, size gfx.Size) {
	if state.hasBlockingModal() {
		state.menuOverflowOpen = false
		return
	}
	palette := state.palette()
	dismissLayer, panelLayer, _ := state.openMenuLayers()
	leading, trailing := state.titlebarInsets(canvas)
	usableRight := max(leading, size.Width-trailing)
	canvas.SetEscapeTarget(menuDismissID)
	canvas.PushLayer(dismissLayer)
	canvas.HitWithOptions(menuBarDismissID, gfx.Rect{X: leading, Y: 0, Width: max(0, usableRight-leading), Height: menuHeight}, "Close hidden menus", gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
	canvas.HitWithOptions(menuDismissID, gfx.Rect{Y: menuHeight, Width: size.Width, Height: max(0, size.Height-menuHeight)}, "Close hidden menus", gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
	if canvas.Clicked(menuDismissID) || canvas.Clicked(menuBarDismissID) {
		state.menuOverflowOpen = false
		canvas.PopLayer()
		return
	}
	canvas.PopLayer()
	usableWidth := max(0, usableRight-leading)
	_, menuMaxRight, _, _ := state.menuBarRightZoneLayout(size.Width, usableRight, usableWidth)
	width := min(float32(180), max(80, size.Width-8))
	x := max(4, min(menuMaxRight-width-4, size.Width-width-4))
	count := 0
	for pos := state.menuFirstHidden; pos < len(topMenuBarOrder); pos++ {
		index := topMenuBarOrder[pos]
		if !menuHidden(index) {
			count++
		}
	}
	if count == 0 {
		return
	}
	height := float32(count)*25 + 8
	canvas.PushLayer(panelLayer)
	state.paintElevatedSurface(canvas, gfx.Rect{X: x, Y: menuHeight, Width: width, Height: height}, 8)
	row := 0
	for pos := state.menuFirstHidden; pos < len(topMenuBarOrder); pos++ {
		index := topMenuBarOrder[pos]
		if menuHidden(index) {
			continue
		}
		label := state.preferenceText(menuLabels[index])
		item := gfx.Rect{X: x + 4, Y: menuHeight + 4 + float32(row)*25, Width: width - 8, Height: 25}
		row++
		id := hiddenMenuScope.At(index)
		enabled := index < len(menuCommands) && len(menuCommands[index]) > 0 && menuCommands[index][0] != ""
		color := palette.text
		if !enabled {
			color = palette.muted
		} else if canvas.Hovered() == id {
			canvas.Rounded(item, 5, palette.hover)
		}
		smallLabel(canvas, label, gfx.Rect{X: item.X + 9, Y: item.Y, Width: item.Width - 18, Height: item.Height}, color, 11)
		canvas.HitWithOptions(id, item, label, gfx.HitOptions{Role: gfx.RoleMenuItem, Disabled: !enabled})
		if enabled && canvas.Clicked(id) {
			state.closeAllMenuSubmenus()
			state.menuOpen, state.menuOverflowOpen = index, false
			if index == 11 {
				state.windowRecentOffset = 0
			}
		}
	}
	canvas.PopLayer()
}

func (state *model) paintWindowSortMenu(canvas *gfx.Canvas, size gfx.Size, parentRight, parentY float32) {
	palette := state.palette()
	width := min(float32(252), size.Width-8)
	x := parentRight
	if x+width > size.Width-4 {
		parentLeft := max(0, parentRight-300)
		if parentLeft >= width+4 {
			x = parentLeft - width
		} else if parentLeft < size.Width-parentRight {
			x = max(4, size.Width-width-4)
		} else {
			x = 4
		}
	}
	height := float32(len(windowSortCommands))*24 + 8
	if parentY <= 0 {
		parentY = menuHeight + 4 + submenuBackRowHeight
	}
	y := max(menuHeight, min(parentY, size.Height-statusHeight-height-4))
	_, _, childLayer := state.openMenuLayers()
	canvas.PushLayer(childLayer)
	panel := gfx.Rect{X: x, Y: y, Width: width, Height: height}
	state.paintElevatedSurface(canvas, panel, 8)
	canvas.HitWithOptions(windowSortPanelID, panel, "Sort windows", gfx.HitOptions{Role: gfx.RoleMenu})
	selected := -1
	for index, command := range windowSortCommands {
		item := gfx.Rect{X: x + 4, Y: y + 4 + float32(index)*24, Width: width - 8, Height: 24}
		id := windowSortScope.At(index)
		if canvas.Hovered() == id {
			canvas.Rounded(item, 5, palette.hover)
		}
		display := state.preferenceText(command.label)
		label := canvas.FitLine(display, 11, gfx.WeightRegular, item.Width-18)
		smallLabel(canvas, label, gfx.Rect{X: item.X + 9, Y: item.Y, Width: item.Width - 18, Height: item.Height}, palette.text, 11)
		canvas.HitWithOptions(id, item, command.label, gfx.HitOptions{Role: gfx.RoleMenuItem, Hint: display})
		if canvas.Clicked(id) {
			selected = index
		}
	}
	canvas.PopLayer()
	if selected >= 0 {
		state.command(windowSortCommands[selected].label)
	}
}
