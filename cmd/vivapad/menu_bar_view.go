package main

import (
	"slices"

	"github.com/vivaui/viva/gfx"
	"vivapad/internal/document"
	"vivapad/internal/syntax"
)

func (state *model) closeAllMenuSubmenus() {
	state.pasteSpecialOpen = false
	state.recentOpen, state.lineMenuOpen, state.caseMenuOpen, state.sessionMenuOpen, state.bookmarkMenuOpen, state.changeHistoryMenuOpen, state.closeMultipleMenuOpen, state.containingMenuOpen, state.autoMenuOpen, state.selectedSearchMenuOpen, state.blankMenuOpen, state.copyPathsMenuOpen, state.readOnlyMenuOpen, state.onSelectionMenuOpen, state.multiAllMenuOpen, state.multiNextMenuOpen = false, false, false, false, false, false, false, false, false, false, false, false, false, false, false, false
	state.markJumpMenuOpen = false
	state.styleMenuMode = ""
	state.insertDateOpen = false
	state.hashMenuOpen = false
	state.productivityMenu = ""
	state.symbolMenuOpen = false
	state.viewTabMenuOpen = false
	state.themeMenuOpen = false
	state.namedBrowserMenuOpen = false
	state.foldMenuOpen = false
	state.windowSortMenuOpen = false
	state.commentMenuOpen = false
	state.eolMenuOpen = false
	state.charsetMenuOpen = false
	state.savedMacroMenuOpen = false
}

func (state *model) selectTopMenu(index int) {
	if state.usesNativeMenuBar() {
		state.menuOpen, state.menuOverflowOpen = -1, false
		return
	}
	state.closeAllMenuSubmenus()
	state.menuOverflowOpen = false
	state.menuOpen = index
	switch index {
	case 0:
		state.fileMenuOffset = 0
	case 1:
		state.editMenuOffset = 0
	case 2:
		state.searchMenuOffset = 0
	case 3:
		state.viewMenuOffset = 0
	case 11:
		state.windowRecentOffset = 0
	}
}

func menuDividerBefore(menu, index int) bool {
	if index <= 0 || menu < 0 || menu >= len(menuCommands) || index >= len(menuCommands[menu]) {
		return false
	}
	cmd := menuCommands[menu][index]
	switch menu {
	case 0:
		return cmd == "Save" || cmd == "Reload from Disk" || cmd == "Close All" || cmd == "Open Folder as Workspace..." || cmd == "Print..." || cmd == "Exit"
	case 1:
		return cmd == "Cut" || cmd == "Duplicate Line" || cmd == "Line Operations" || cmd == "Comment/Uncomment" || cmd == "Multi-select All"
	case 2:
		return cmd == "Replace..." || cmd == "Go to Line..." || cmd == "Mark..." || cmd == "Bookmark"
	case 3:
		return cmd == "Zoom In" || cmd == "Split View" || cmd == "Folder as Workspace" || cmd == "Fold All" || cmd == "Document Map" || cmd == "Monitoring (tail -f)" || cmd == compareMenu
	case 4:
		return cmd == "UTF-8" || cmd == batchConvertCommand
	case 6:
		return cmd == "Tab Width: 2" || cmd == "Auto Indent" || cmd == nppImportCommand
	case 7:
		return cmd == structuredToolsMenu || cmd == formatDocumentCommand || cmd == enableLargeEditCommand
	}
	return false
}

func menuHidden(index int) bool {
	return index >= 0 && index < len(menuCommands) && len(menuCommands[index]) == 0
}

func toolsCommandHasSubmenu(command string) bool {
	switch command {
	case "MD5", "SHA-1", "SHA-256", "SHA-512", structuredToolsMenu, encodingToolsMenu, compareMenu, macroSubmenuCommand, runSubmenuCommand, settingsSubmenuCommand:
		return true
	}
	return false
}

func (state *model) paintMenuBar(canvas *gfx.Canvas, width float32) {
	palette := state.palette()
	leading, trailing := state.titlebarInsets(canvas)
	usableRight := max(leading, width-trailing)
	usableWidth := max(0, usableRight-leading)
	canvas.Fill(gfx.Rect{Width: width, Height: menuHeight}, palette.menuBar)
	canvas.Fill(gfx.Rect{Y: menuHeight - 1, Width: width, Height: 1}, palette.chromeLine)
	if state.customTitlebar && !state.fullscreen {
		canvas.MoveRegion(gfx.Rect{Y: 0, Width: usableRight, Height: menuHeight})
	}
	allWidth := float32(8)
	fontSize := state.interfaceSize(11)
	for _, index := range topMenuBarOrder {
		if menuHidden(index) {
			continue
		}
		allWidth += canvas.TextWidth(state.preferenceText(menuLabels[index]), fontSize) + 19
	}
	reserve := float32(0)
	if allWidth > usableWidth-4 {
		reserve = 30
	}
	x := 8 + leading
	state.menuFirstHidden = len(topMenuBarOrder)
	hovered := canvas.Hovered()
	for pos, index := range topMenuBarOrder {
		if menuHidden(index) {
			continue
		}
		label := state.preferenceText(menuLabels[index])
		itemWidth := canvas.TextWidth(label, fontSize) + 19
		if x+itemWidth > usableRight-reserve-4 {
			state.menuFirstHidden = pos
			break
		}
		item := gfx.Rect{X: x, Y: 1, Width: itemWidth, Height: 24}
		id := menuScope.At(index)
		enabled := index < len(menuCommands) && len(menuCommands[index]) > 0 && menuCommands[index][0] != ""
		if state.menuOpen == index || hovered == id && enabled {
			canvas.Rounded(item.Inset(gfx.All(2)), 5, palette.toolbarHover)
		}
		color := palette.text
		if !enabled {
			color = palette.muted
		}
		smallLabel(canvas, label, gfx.Rect{X: x + 9, Y: 1, Width: itemWidth - 11, Height: 24}, color, fontSize)
		if enabled {
			canvas.HitWithOptions(id, item, label, gfx.HitOptions{Role: gfx.RoleButton})
			if canvas.Clicked(id) {
				if state.menuOpen == index {
					state.closeAllMenuSubmenus()
					state.menuOpen = -1
				} else {
					state.selectTopMenu(index)
				}
			} else if state.menuOpen >= 0 && !state.menuOverflowOpen && hovered == id && hovered != state.lastMenuHover && index != state.menuOpen {
				state.selectTopMenu(index)
			}
		}
		x += itemWidth
	}
	state.lastMenuHover = hovered
	if reserve != 0 {
		button := gfx.Rect{X: max(leading, usableRight-28), Y: 1, Width: 25, Height: 24}
		if state.menuOverflowOpen || canvas.Hovered() == menuOverflowID {
			canvas.Rounded(button.Inset(gfx.All(2)), 4, palette.toolbarHover)
		}
		canvas.DrawIcon(rightIcon, button.Inset(gfx.All(5)), palette.text)
		canvas.HitWithOptions(menuOverflowID, button, state.tr("More menus", "更多菜单"), gfx.HitOptions{Role: gfx.RoleButton, Hint: state.tr("Show hidden menus", "显示隐藏菜单")})
		if canvas.Clicked(menuOverflowID) {
			state.menuOpen, state.menuOverflowOpen = -1, !state.menuOverflowOpen
			state.windowSortMenuOpen = false
		}
	} else {
		state.menuOverflowOpen = false
	}
}

func (state *model) paintOpenMenu(canvas *gfx.Canvas, size gfx.Size) {
	palette := state.palette()
	if state.menuOpen < 0 || state.menuOpen >= len(menuCommands) || menuHidden(state.menuOpen) {
		return
	}
	canvas.SetEscapeTarget(menuDismissID)
	canvas.PushLayer(1)
	canvas.HitWithOptions(menuDismissID, gfx.Rect{Y: menuHeight, Width: size.Width, Height: size.Height - menuHeight}, state.preferenceText("Close menu"), gfx.HitOptions{Role: gfx.RoleButton})
	if canvas.Clicked(menuDismissID) {
		state.pasteSpecialOpen = false
		state.menuOpen, state.recentOpen, state.lineMenuOpen, state.caseMenuOpen, state.sessionMenuOpen, state.bookmarkMenuOpen, state.changeHistoryMenuOpen, state.closeMultipleMenuOpen, state.containingMenuOpen, state.autoMenuOpen, state.selectedSearchMenuOpen, state.blankMenuOpen, state.copyPathsMenuOpen, state.readOnlyMenuOpen, state.onSelectionMenuOpen, state.multiAllMenuOpen, state.multiNextMenuOpen = -1, false, false, false, false, false, false, false, false, false, false, false, false, false, false, false, false
		state.insertDateOpen = false
		state.markJumpMenuOpen = false
		state.styleMenuMode = ""
		state.hashMenuOpen = false
		state.productivityMenu = ""
		state.symbolMenuOpen = false
		state.viewTabMenuOpen = false
		state.themeMenuOpen = false
		state.namedBrowserMenuOpen = false
		state.foldMenuOpen = false
		state.windowSortMenuOpen = false
		state.commentMenuOpen = false
		state.eolMenuOpen = false
		state.charsetMenuOpen = false
		state.savedMacroMenuOpen = false
		canvas.PopLayer()
		return
	}
	canvas.PopLayer()
	anchorIndex := state.menuOpen
	switch state.menuOpen {
	case 4:
		anchorIndex = 0 // Encoding anchored under File
	case 5, 11:
		anchorIndex = 3 // Language & Window anchored under View
	case 6, 8, 9:
		anchorIndex = 7 // Settings, Macro, Run anchored under Tools
	}
	leading, _ := state.titlebarInsets(canvas)
	x := 8 + leading
	for _, index := range topMenuBarOrder {
		if index == anchorIndex {
			break
		}
		if menuHidden(index) {
			continue
		}
		x += canvas.TextWidth(state.preferenceText(menuLabels[index]), state.interfaceSize(11)) + 19
	}
	if state.menuOpen == 11 {
		state.paintWindowMenu(canvas, size, x)
		return
	}
	if state.menuOpen == 5 {
		state.paintLanguageMenu(canvas, size, x)
		return
	}
	if state.menuOpen == 3 {
		state.paintViewMenu(canvas, size, x)
		return
	}
	if state.menuOpen == 9 {
		state.paintRunMenu(canvas, size, x)
		return
	}
	commands := menuCommands[state.menuOpen]
	count := 0
	for _, command := range commands {
		if command != "" {
			count++
		}
	}
	width := float32(218)
	if state.menuOpen == 0 {
		width = min(310, size.Width-12)
	} else if state.menuOpen == 1 {
		width = min(260, size.Width-8)
	} else if state.menuOpen == 2 {
		width = 270
	}
	if x+width > size.Width {
		x = max(2, size.Width-width-2)
	}
	rowHeight := float32(27)
	visible, controls := count, float32(0)
	if state.menuOpen == 0 {
		rowHeight = fileMenuRowHeight
	}
	available := size.Height - menuHeight - statusHeight - 8
	if state.menuOpen == 6 || state.menuOpen == 7 {
		rowHeight = min(rowHeight, (available-8)/float32(count))
	}
	if state.menuOpen == 0 && float32(count)*rowHeight+8 > available {
		rowHeight, controls = 20, 44
		visible = min(count, max(1, int((available-controls-8)/rowHeight)))
	}
	if (state.menuOpen == 1 || state.menuOpen == 2) && float32(count)*rowHeight+8 > available {
		rowHeight, controls = 24, 44
		visible = min(count, max(1, int((available-controls-8)/rowHeight)))
	}
	if state.menuOpen == 1 {
		state.editMenuVisible = visible
		state.editMenuOffset = min(max(0, state.editMenuOffset), count-visible)
	}
	if state.menuOpen == 0 {
		state.fileMenuVisible = visible
		state.fileMenuOffset = min(max(0, state.fileMenuOffset), count-visible)
	}
	if state.menuOpen == 2 {
		state.searchMenuVisible = visible
		state.revealSearchSubmenuParent()
		state.searchMenuOffset = min(max(0, state.searchMenuOffset), count-visible)
	}
	if state.menuOpen != 0 && state.menuOpen != 1 && state.menuOpen != 2 && float32(count)*20 > available {
		available = size.Height - menuHeight - 8
	}
	if state.menuOpen != 0 && state.menuOpen != 1 && state.menuOpen != 2 && state.menuOpen != 6 && state.menuOpen != 7 && float32(count)*rowHeight > available {
		minimum := float32(20)
		if state.menuOpen == 2 {
			minimum = 16
		}
		rowHeight = max(minimum, available/float32(count))
	}
	canvas.PushLayer(2)
	canvas.PushOverlayClip(gfx.Rect{Width: size.Width, Height: size.Height})
	height := float32(visible)*rowHeight + controls + 8
	panel := gfx.Rect{X: x, Y: menuHeight, Width: width, Height: height}
	state.paintElevatedSurface(canvas, panel, 8)
	if state.menuOpen == 0 {
		canvas.HitWithOptions(fileMenuPanelID, panel, "File menu", gfx.HitOptions{Role: gfx.RoleMenu})
	} else if state.menuOpen == 1 {
		canvas.HitWithOptions(editMenuPanelID, panel, "Edit menu", gfx.HitOptions{Role: gfx.RoleMenu})
	} else if state.menuOpen == 2 {
		canvas.HitWithOptions(searchMenuPanelID, panel, "Search menu", gfx.HitOptions{Role: gfx.RoleMenu})
	}
	if controls > 0 {
		previousID, nextID, noun := editMenuPreviousID, editMenuNextID, "Edit"
		if state.menuOpen == 0 {
			previousID, nextID, noun = fileMenuPreviousID, fileMenuNextID, "File"
		} else if state.menuOpen == 2 {
			previousID, nextID, noun = searchMenuPreviousID, searchMenuNextID, "Search"
		}
		for _, control := range []struct {
			id    gfx.ID
			icon  gfx.Icon
			label string
			y     float32
			step  int
		}{
			{previousID, upIcon, "Previous " + noun + " commands", menuHeight + 4, -1},
			{nextID, downIcon, "Next " + noun + " commands", menuHeight + height - 26, 1},
		} {
			bounds := gfx.Rect{X: x + 4, Y: control.y, Width: width - 8, Height: 22}
			canvas.DrawIcon(control.icon, gfx.Rect{X: bounds.X + bounds.Width/2 - 8, Y: bounds.Y + 3, Width: 16, Height: 16}, palette.muted)
			if hitButton(canvas, control.id, bounds, control.label) {
				if state.menuOpen == 0 {
					state.fileMenuOffset = min(max(0, state.fileMenuOffset+control.step), count-visible)
				} else if state.menuOpen == 2 {
					state.searchMenuOffset = min(max(0, state.searchMenuOffset+control.step), count-visible)
					state.closeSearchSubmenus()
				} else {
					state.editMenuOffset = min(max(0, state.editMenuOffset+control.step), count-visible)
				}
			}
		}
	}
	rows := gfx.Rect{X: x + 4, Y: menuHeight + 4 + controls/2, Width: width - 8, Height: float32(visible) * rowHeight}
	if controls > 0 {
		canvas.Clip(rows)
	}
	// Dispatch after declaring rows: closing the menu changes their index basis.
	selected := ""
	menuHot := canvas.Hovered()
	if menuHot.Scope() != menuItemScope {
		menuHot = canvas.FocusVisible()
	}
	settingsOrder := [...]int{0, 14, 15, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 16}
	for row := 0; row < visible; row++ {
		index := row
		if state.menuOpen == 0 {
			index += state.fileMenuOffset
		} else if state.menuOpen == 1 {
			index += state.editMenuOffset
		} else if state.menuOpen == 2 {
			index += state.searchMenuOffset
		} else if state.menuOpen == 6 && row < len(settingsOrder) {
			index = settingsOrder[row]
		}
		command := commands[index]
		item := gfx.Rect{X: rows.X, Y: rows.Y + float32(row)*rowHeight, Width: rows.Width, Height: rowHeight}
		id := menuItemScope.At(index)
		if row > 0 && menuDividerBefore(state.menuOpen, index) {
			canvas.Fill(gfx.Rect{X: item.X + 8, Y: item.Y, Width: item.Width - 16, Height: 1}, palette.chromeLine)
		}
		if menuHot == id {
			canvas.Rounded(item, 5, palette.hover)
		}
		checked := state.menuSelected(command)
		iconSize := float32(14)
		iconY := item.Y + (rowHeight-iconSize)/2
		if rowHeight < 18 {
			iconSize = 11
			iconY = item.Y + (rowHeight-iconSize)/2
		}
		disabled := state.menuOpen == 11 && command == "Recent Window" ||
			command == enableLargeEditCommand && !state.canEnableOverlay(state.space.Current()) ||
			command == postItCommand && (state.requestDecoration == nil || state.requestAlwaysOnTop == nil || state.postIt.pending)
		if checked {
			canvas.DrawIcon(checkIcon, gfx.Rect{X: item.X + 6, Y: iconY, Width: iconSize, Height: iconSize}, palette.accent)
		} else if icon, ok := menuCommandIcon(command); ok {
			canvas.DrawIcon(icon, gfx.Rect{X: item.X + 6, Y: iconY, Width: iconSize, Height: iconSize}, menuIconColor(palette, command, menuHot == id, disabled))
		}
		hasSubmenu := (state.menuOpen == 7 && toolsCommandHasSubmenu(command)) || command == encodingSubmenuCommand || command == languageSubmenuCommand || command == windowSubmenuCommand || command == "Recent Files" || command == "Line Operations" || command == "Insert" || command == "Convert Case" || command == "Comment/Uncomment" || command == "EOL Conversion" || command == "Show Symbol" || command == "Tab" || command == "Fold Level" || command == "Unfold Level" || command == "Sort By" || command == "Blank Operations" || command == "Copy to Clipboard" || command == "On Selection" || command == "Multi-select All" || command == "Multi-select Next" || command == "Read-Only in Notepad++" || command == "Auto-Completion" || command == "Sessions" || command == "Bookmark" || command == "Change History" || command == "Jump Up" || command == "Jump Down" || command == "Style All Occurrences of Token" || command == "Style One Token" || command == "Clear Style" || command == "Copy Styled Text" || command == "Close Multiple Documents" || command == "Open Containing Folder" || command == "Selected Text Search" || command == "Character sets" || command == "Open as Encoding..." || command == "Saved Macros" || command == pasteSpecialCommand
		if hasSubmenu {
			canvas.DrawIcon(rightIcon, gfx.Rect{X: item.X + item.Width - 21, Y: iconY, Width: iconSize, Height: iconSize}, palette.muted)
		}
		fontSize := float32(12)
		if rowHeight < 18 {
			fontSize = 11
		}
		fontSize = state.interfaceSize(fontSize)
		shortcut := ""
		if !hasSubmenu {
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
		label := canvas.FitLine(display, fontSize, gfx.WeightRegular, max(20, item.Width-30-shortcutWidth))
		color := palette.text
		if disabled {
			color = palette.muted
		}
		smallLabel(canvas, label, gfx.Rect{X: item.X + 27, Y: item.Y, Width: max(20, item.Width-30-shortcutWidth), Height: item.Height}, color, fontSize)
		canvas.HitWithOptions(id, item, display, gfx.HitOptions{Role: gfx.RoleMenuItem, Checked: checked, Hint: display, Disabled: disabled})
		if !disabled && canvas.Clicked(id) {
			selected = command
		}
	}
	if controls > 0 {
		canvas.Unclip()
	}
	if selected != "" {
		command := selected
		canvas.AfterPaint(func() {
			state.command(command)
		})
	}
	searchParentY := func(command string) float32 {
		index := slices.Index(commands, command) - state.searchMenuOffset
		return rows.Y + float32(index)*rowHeight
	}
	if state.recentOpen && state.menuOpen == 0 {
		state.paintRecentMenu(canvas, size, x+width)
	}
	if state.charsetMenuOpen && (state.menuOpen == 0 || state.menuOpen == 4) {
		state.paintCharsetMenu(canvas, size, x+width)
	}
	if state.savedMacroMenuOpen && state.menuOpen == 8 {
		state.paintSavedMacroMenu(canvas, size, x+width)
	}
	if state.lineMenuOpen && state.menuOpen == 1 {
		state.paintLineMenu(canvas, size, x+width)
	}
	if state.insertDateOpen && state.menuOpen == 1 {
		state.paintInsertDateMenu(canvas, size, x+width)
	}
	if state.hashMenuOpen && state.menuOpen == 7 {
		state.paintHashMenu(canvas, size, x, x+width, rows.Y+float32(state.hashMenuIndex)*rowHeight)
	}
	if state.productivityMenu != "" && state.menuOpen == 7 {
		index := slices.Index(commands, state.productivityMenu)
		state.paintProductivityMenu(canvas, size, x, x+width, rows.Y+float32(index)*rowHeight)
	}
	if state.windowSortMenuOpen && state.menuOpen == 11 {
		state.paintWindowSortMenu(canvas, size, x+width)
	}
	if state.sessionMenuOpen && state.menuOpen == 0 {
		state.paintSessionMenu(canvas, size, x+width)
	}
	if state.caseMenuOpen && state.menuOpen == 1 {
		state.paintCaseMenu(canvas, size, x+width)
	}
	if state.commentMenuOpen && state.menuOpen == 1 {
		state.paintCommentMenu(canvas, size, x+width)
	}
	if state.eolMenuOpen && state.menuOpen == 1 {
		state.paintEOLMenu(canvas, size, x+width)
	}
	if state.blankMenuOpen && state.menuOpen == 1 {
		state.paintBlankMenu(canvas, size, x+width)
	}
	if state.copyPathsMenuOpen && state.menuOpen == 1 {
		state.paintCopyPathsMenu(canvas, size, x+width)
	}
	if state.pasteSpecialOpen && state.menuOpen == 1 {
		index := slices.Index(commands, pasteSpecialCommand) - state.editMenuOffset
		state.paintPasteSpecial(canvas, size, x+width, rows.Y+float32(index)*rowHeight)
	}
	if state.onSelectionMenuOpen && state.menuOpen == 1 {
		state.paintOnSelectionMenu(canvas, size, x+width)
	}
	if (state.multiAllMenuOpen || state.multiNextMenuOpen) && (state.menuOpen == 1 || state.menuOpen == 13) {
		state.paintMultiSelectMenu(canvas, size, x+width)
	}
	if state.readOnlyMenuOpen && state.menuOpen == 1 {
		state.paintReadOnlyMenu(canvas, size, x+width)
	}
	if state.bookmarkMenuOpen && state.menuOpen == 2 {
		state.paintBookmarkMenu(canvas, size, x+width, searchParentY("Bookmark"))
	}
	if state.changeHistoryMenuOpen && state.menuOpen == 2 {
		state.paintChangeHistoryMenu(canvas, size, x+width, searchParentY("Change History"))
	}
	if state.markJumpMenuOpen && state.menuOpen == 2 {
		state.paintMarkJumpMenu(canvas, size, x+width, searchParentY(state.searchSubmenuParent()))
	}
	if state.styleMenuMode != "" && state.menuOpen == 2 {
		state.paintStylePopup(canvas, size, x+width, searchParentY(state.searchSubmenuParent()), state.styleMenuMode)
	}
	if state.closeMultipleMenuOpen && state.menuOpen == 0 {
		state.paintCloseMultipleMenu(canvas, size, x+width)
	}
	if state.containingMenuOpen && state.menuOpen == 0 {
		state.paintContainingFolderMenu(canvas, size, x+width)
	}
	if state.autoMenuOpen && state.menuOpen == 1 {
		state.paintAutoCompletionMenu(canvas, size, x+width)
	}
	if state.selectedSearchMenuOpen && state.menuOpen == 2 {
		state.paintSelectedSearchMenu(canvas, size, x+width, searchParentY("Selected Text Search"))
	}
	canvas.PopOverlayClip()
	canvas.PopLayer()
}

func (state *model) menuSelected(command string) bool {
	doc := state.space.Current()
	if language, ok := state.languageForCommand(command); ok {
		current := state.languageFor(doc)
		if current == language || language == "" && current == ".txt" {
			return true
		}
		if spec, ok := syntax.LanguageByMode(current); ok {
			return spec.Mode == language
		}
		return false
	}
	switch command {
	case projectPanelCommand:
		return state.projects.visible
	case "Change History: Margin", "Change History: Indicator", "Change History: Both", "Change History: Off":
		view := state.changeHistoryView
		if view == "" {
			view = "margin"
		}
		want := map[string]string{
			"Change History: Margin":    "margin",
			"Change History: Indicator": "indicator",
			"Change History: Both":      "both",
			"Change History: Off":       "off",
		}[command]
		return view == want
	case "Unix (LF)":
		return doc.LineEnding() == document.LF
	case "Windows (CR LF)":
		return doc.LineEnding() == document.CRLF
	case "Macintosh (CR)":
		return doc.LineEnding() == document.CR
	case "UTF-8":
		return doc.Encoding() == document.UTF8
	case "UTF-8 BOM":
		return doc.UTF8BOM()
	case "UTF-16 LE":
		return doc.Encoding() == document.UTF16LE
	case "UTF-16 BE":
		return doc.Encoding() == document.UTF16BE
	case "GB18030":
		return doc.Encoding() == document.GB18030
	case "Windows-1252":
		return doc.Encoding() == document.Windows1252
	case "Show Line Numbers":
		return state.showLineNumbers
	case "Show Space and Tab":
		return state.showWhitespace
	case "Show End of Line":
		return state.showEOL
	case "Show Indent Guide":
		return state.showIndentGuides
	case "Show Wrap Symbol":
		return state.showWrapSymbol
	case "Show Non-Printing Characters":
		return state.showNonPrinting
	case "Show Control Characters & Unicode EOL":
		return state.showControls
	case "Show All Characters":
		return state.showWhitespace && state.showEOL && state.showNonPrinting && state.showControls
	case "Always on Top":
		return state.alwaysOnTop
	case "Word Wrap":
		return state.wrap
	case "Tab Width: 2":
		return state.tabWidth == 2
	case "Tab Width: 4":
		return state.tabWidth == 4
	case "Tab Width: 8":
		return state.tabWidth == 8
	case "Indent: Language Default":
		return state.indentMode == "language"
	case "Indent: Tabs":
		return state.indentMode == "tabs"
	case "Indent: Spaces":
		return state.indentMode == "spaces"
	case "Auto Indent":
		return state.autoIndent
	case "Pair Brackets":
		return state.autoClose
	case "Record Macro":
		return state.macroRecording
	case "Split View":
		return state.splitEnabled
	case "Toggle Full Screen Mode":
		return state.fullscreen
	case distractionFreeCommand:
		return state.distractionFree
	case postItCommand:
		return state.postIt.active
	case "Synchronize Zoom Across Views":
		return state.zoomSync
	case "Folder as Workspace":
		return state.folderVisible
	case "Document Map":
		return state.documentMapVisible
	case "Monitoring (tail -f)":
		return state.monitors[state.paneDocument(state.activePane)] != nil
	case "Function List":
		return state.functionListVisible
	case "Document List":
		return state.documentListVisible
	case outlinePanelCommand:
		return state.outlineVisible
	case archiveExplorerCommand:
		return state.archiveExplorer.visible
	case markdownPreviewCommand:
		return state.markdownPreviewOpen
	case stickyScrollCommand:
		return state.stickyScroll
	case fontLigaturesCommand:
		return state.fontLigatures
	case smoothWheelCommand:
		return state.smoothWheel
	case csvTableCommand:
		return state.isCSVTableActive(doc)
	case characterPanelCommand:
		return state.characterVisible
	case "Synchronize Vertical Scrolling":
		return state.syncVertical
	case "Synchronize Horizontal Scrolling":
		return state.syncHorizontal
	case textDirectionRTL:
		return doc.RTL
	case textDirectionLTR:
		return !doc.RTL
	case "Begin/End Select":
		return state.selectAnchors[state.activePane].doc == doc
	case "Begin/End Select in Column Mode":
		return state.rectangles[state.activePane].doc == doc && state.rectangles[state.activePane].pending
	case "Read-Only on Current Document":
		return state.readOnly[doc]
	case "Read-Only Attribute in Windows", "File Read-Only Attribute":
		readonly, _ := document.FileReadOnly(doc.Path)
		return readonly
	}
	return false
}

func (state *model) languageLabel(doc *document.Document) string {
	mode := state.languageFor(doc)
	if definition := state.udlForMode(mode); definition != nil {
		return definition.Name
	}
	if mode == ".txt" {
		mode = ""
	}
	if spec, ok := syntax.LanguageByMode(mode); ok {
		return spec.Label
	}
	if modern, ok := syntax.ModernModeDisplayLabel(mode); ok {
		return modern
	}
	return "Normal text file"
}
