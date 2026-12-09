package main

import "github.com/vivaui/viva/gfx"

var productivityScope = tree.Sub(page, tree.Name("productivity-menu"))

func isMenuControlKey(key gfx.Key) bool {
	switch key {
	case gfx.KeyEscape, gfx.KeyEnter, gfx.KeySpace,
		gfx.KeyLeft, gfx.KeyRight, gfx.KeyUp, gfx.KeyDown,
		gfx.KeyHome, gfx.KeyEnd, gfx.KeyPageUp, gfx.KeyPageDown,
		gfx.KeyBackspace:
		return true
	}
	return false
}

func isFlyoutChildScope(scope gfx.Scope) bool {
	switch scope {
	case productivityScope, hashScope, bookmarkScope, changeHistoryScope, recentScope,
		lineScope, insertDateScope, caseScope, commentScope, eolScope,
		symbolScope, viewTabScope, namedBrowserScope, foldLevelScope, themeMenuScope,
		sessionScope, markJumpScope, styleMenuScope, closeMultipleScope,
		containingFolderScope, autoCompletionScope, selectedSearchScope,
		blankScope, copyPathsScope, pasteSpecialScope, onSelectionScope,
		multiSelectAllScope, multiSelectNextScope, readOnlyScope,
		charsetScope, savedMacroScope, windowSortScope:
		return true
	}
	return false
}

func isMenuOrSubmenuTarget(id gfx.ID) bool {
	if id.IsZero() {
		return false
	}
	if isFlyoutChildScope(id.Scope()) {
		return true
	}
	switch id.Scope() {
	case menuScope, hiddenMenuScope, menuItemScope, windowRecentScope, runNamedScope:
		return true
	}
	switch id {
	case menuBackID, menuDismissID, menuBarDismissID, menuOverflowID, winAppMenuButtonID, winAppMenuPanelID,
		recentRestoreID, recentDraftTrashID, recentClearID,
		runOpenID, udlManagerID, languageMoreToggleID:
		return true
	}
	return false
}

func productivityCommands(parent string) []string {
	var tools []textTool
	switch parent {
	case structuredToolsMenu:
		tools = structuredTools
	case encodingToolsMenu:
		tools = encodingTools
	case compareMenu:
		return compareCommands
	case hashToolsMenu:
		return hashAlgorithmCommands[:]
	case ecosystemSubmenuCommand:
		return ecosystemCommands[:]
	default:
		return nil
	}
	commands := make([]string, len(tools))
	for index, tool := range tools {
		commands[index] = tool.command
	}
	return commands
}

func isToolsProductivityParent(label string) bool {
	switch label {
	case compareMenu, structuredToolsMenu, encodingToolsMenu, hashToolsMenu, ecosystemSubmenuCommand:
		return true
	}
	return false
}

func (state *model) openProductivityMenu(command string, from int) bool {
	switch command {
	case structuredToolsMenu, encodingToolsMenu, hashToolsMenu, ecosystemSubmenuCommand:
		state.menuOpen = menuIndexTools
	case compareMenu:
		state.menuOpen = menuIndexTools
		if from == menuIndexView {
			state.menuOpen = menuIndexView
		}
	default:
		return false
	}
	state.productivityMenu = command
	return true
}

func (state *model) productivityMenuKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if state.menuOpen == menuIndexLanguage && event.Target == languageFilterID && event.Key != gfx.KeyEscape {
		return gfx.EventResult{}, false
	}
	if result, handled := state.submenuBackKey(event); handled {
		return result, true
	}
	if event.Modifiers != 0 {
		return gfx.EventResult{}, false
	}
	if event.Release {
		if (state.menuOpen >= 0 || state.menuOverflowOpen || state.winAppMenuOpen || isMenuOrSubmenuTarget(event.Target)) && isMenuControlKey(event.Key) {
			return gfx.EventResult{Handled: true}, true
		}
		return gfx.EventResult{}, false
	}
	// Level-2 Hash actions flyout (Tools -> Hash -> MD5..SHA-512 -> Generate..., or legacy menuIndexHash).
	if state.hashMenuOpen && (state.menuOpen == menuIndexHash || (state.menuOpen == menuIndexTools && state.productivityMenu == hashToolsMenu)) {
		algoIdx := min(max(0, state.hashMenuIndex), len(hashAlgorithmCommands)-1)
		algoFocus := productivityScope.At(algoIdx)
		if state.menuOpen == menuIndexHash {
			algoFocus = menuItemScope.At(algoIdx)
		}
		if event.Key == gfx.KeyEscape || (event.Key == gfx.KeyLeft && (event.Target.Scope() == hashScope || event.Target == algoFocus)) {
			state.hashMenuOpen = false
			return gfx.EventResult{Handled: true, Repaint: true, Focus: algoFocus, FocusVisible: true}, true
		}
		if event.Target.Scope() == hashScope {
			idx := -1
			for i := range hashCommands {
				if event.Target == hashScope.At(i) {
					idx = i
					break
				}
			}
			switch event.Key {
			case gfx.KeyEnter:
				if idx >= 0 {
					state.command(hashCommands[idx])
					var focus gfx.ID
					if !state.editorCommandFocusBlocked() {
						focus = state.commandEditorFocusID()
					}
					return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}, true
				}
			case gfx.KeyUp:
				idx = (max(0, idx) + len(hashCommands) - 1) % len(hashCommands)
				return gfx.EventResult{Handled: true, Repaint: true, Focus: hashScope.At(idx), FocusVisible: true}, true
			case gfx.KeyDown:
				idx = (idx + 1) % len(hashCommands)
				return gfx.EventResult{Handled: true, Repaint: true, Focus: hashScope.At(idx), FocusVisible: true}, true
			case gfx.KeyHome:
				return gfx.EventResult{Handled: true, Repaint: true, Focus: hashScope.At(0), FocusVisible: true}, true
			case gfx.KeyEnd:
				return gfx.EventResult{Handled: true, Repaint: true, Focus: hashScope.At(len(hashCommands) - 1), FocusVisible: true}, true
			}
		}
	}
	if state.menuOpen == menuIndexView || state.menuOpen == menuIndexTools {
		commands := menuCommands[state.menuOpen]
		parent := state.productivityMenu
		var parentID gfx.ID
		for index, label := range commands {
			id := menuItemScope.At(index)
			canOpen := (state.menuOpen == menuIndexTools && isToolsProductivityParent(label)) ||
				(state.menuOpen == menuIndexView && label == compareMenu)
			if event.Target == id && canOpen {
				if event.Key == gfx.KeyRight || event.Key == gfx.KeyEnter {
					state.openFlyoutSubmenu(state.menuOpen, label)
					return gfx.EventResult{Handled: true, Repaint: true, Focus: productivityScope.At(0), FocusVisible: true}, true
				}
			}
			if label == parent {
				parentID = id
			}
		}
		if items := productivityCommands(parent); len(items) > 0 {
			if event.Key == gfx.KeyEscape || event.Key == gfx.KeyLeft && event.Target.Scope() == productivityScope {
				state.productivityMenu = ""
				state.hashMenuOpen = false
				return gfx.EventResult{Handled: true, Repaint: true, Focus: parentID, FocusVisible: true}, true
			}
			if event.Target.Scope() == productivityScope {
				index := -1
				for candidate := range items {
					if event.Target == productivityScope.At(candidate) {
						index = candidate
						break
					}
				}
				if parent == hashToolsMenu && index >= 0 && (event.Key == gfx.KeyRight || event.Key == gfx.KeyEnter) {
					state.hashAlgorithm = hashAlgorithmForName(items[index])
					state.hashMenuIndex = index
					state.hashMenuOpen = true
					return gfx.EventResult{Handled: true, Repaint: true, Focus: hashScope.At(0), FocusVisible: true}, true
				}
				switch event.Key {
				case gfx.KeyEnter:
					if index >= 0 {
						state.command(items[index])
						var focus gfx.ID
						if !state.editorCommandFocusBlocked() {
							focus = state.commandEditorFocusID()
						}
						return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}, true
					}
				case gfx.KeyUp:
					index = (max(0, index) + len(items) - 1) % len(items)
				case gfx.KeyDown:
					index = (index + 1) % len(items)
				case gfx.KeyHome:
					index = 0
				case gfx.KeyEnd:
					index = len(items) - 1
				default:
					return gfx.EventResult{}, false
				}
				nextIdx := max(0, index)
				if parent == hashToolsMenu && state.hashMenuOpen {
					state.hashMenuIndex = nextIdx
					state.hashAlgorithm = hashAlgorithmForName(items[nextIdx])
				}
				return gfx.EventResult{Handled: true, Repaint: true, Focus: productivityScope.At(nextIdx), FocusVisible: true}, true
			}
		}
	}
	if state.menuOpen >= 0 && (event.Key == gfx.KeyEscape || (event.Key == gfx.KeyLeft && (isFlyoutChildScope(event.Target.Scope()) || isRecentMenuItem(event.Target)))) {
		if parentCmd := state.activeFlyoutParentCommand(); parentCmd != "" {
			parentID := state.menuParentItemID(state.menuOpen, parentCmd)
			state.closeFlyoutSubmenusOnly()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: parentID, FocusVisible: true}, true
		}
	}
	return gfx.EventResult{}, false
}

func (state *model) paintProductivityMenu(canvas *gfx.Canvas, size gfx.Size, parentLeft, parentRight, parentY float32) {
	parent := state.productivityMenu
	items := productivityCommands(parent)
	if len(items) == 0 {
		return
	}
	palette := state.palette()
	targetW := float32(232)
	switch parent {
	case hashToolsMenu:
		targetW = 168
	case ecosystemSubmenuCommand:
		targetW = 252
	}
	width := min(targetW, size.Width-8)
	rowHeight := min(float32(27), max(1, (size.Height-menuHeight-statusHeight-12)/float32(len(items))))
	height := float32(len(items))*rowHeight + 8
	x := parentRight
	if x+width > size.Width-2 {
		x = max(2, parentLeft-width)
	}
	y := min(parentY, max(menuHeight, size.Height-statusHeight-height-4))
	_, _, childLayer := state.openMenuLayers()
	canvas.PushLayer(childLayer)
	panel := gfx.Rect{X: x, Y: y, Width: width, Height: height}
	state.paintElevatedSurface(canvas, panel, 8)
	hot := canvas.Hovered()
	if focus := canvas.FocusVisible(); focus.Scope() == productivityScope {
		hot = focus
	}
	selected := ""
	selectedIndex := -1
	showIcons := parent == ecosystemSubmenuCommand
	hasChildSubmenu := parent == hashToolsMenu
	for index, label := range items {
		item := gfx.Rect{X: x + 4, Y: y + 4 + float32(index)*rowHeight, Width: width - 8, Height: rowHeight}
		id := productivityScope.At(index)
		activeRow := hot == id || (hasChildSubmenu && state.hashMenuOpen && index == state.hashMenuIndex)
		if activeRow {
			canvas.Rounded(item, 5, palette.hover)
		}
		textX := item.X + 9
		rightPad := float32(18)
		if showIcons {
			textX = item.X + 26
			rightPad = 32
			if icon, ok := menuCommandIcon(label); ok {
				iconY := item.Y + (rowHeight-14)/2
				canvas.DrawIcon(icon, gfx.Rect{X: item.X + 6, Y: iconY, Width: 14, Height: 14}, menuIconColor(palette, label, activeRow, false))
			}
		}
		if hasChildSubmenu {
			rightPad += 16
			iconY := item.Y + (rowHeight-14)/2
			canvas.DrawIcon(rightIcon, gfx.Rect{X: item.X + item.Width - 20, Y: iconY, Width: 14, Height: 14}, palette.muted)
		}
		labelWidth := max(0, item.Width-rightPad)
		smallLabel(canvas, canvas.FitLine(state.preferenceText(label), 11, gfx.WeightRegular, labelWidth), gfx.Rect{X: textX, Y: item.Y, Width: labelWidth, Height: item.Height}, palette.text, 11)
		canvas.HitWithOptions(id, item, label, gfx.HitOptions{Role: gfx.RoleMenuItem})
		if canvas.Clicked(id) {
			selected = label
			selectedIndex = index
		}
	}
	canvas.PopLayer()
	if selected != "" {
		if hasChildSubmenu {
			state.hashAlgorithm = hashAlgorithmForName(selected)
			state.hashMenuIndex = selectedIndex
			state.hashMenuOpen = true
		} else {
			state.command(selected)
			return
		}
	}
	if hasChildSubmenu && state.hashMenuOpen {
		idx := min(max(0, state.hashMenuIndex), len(items)-1)
		state.paintHashMenu(canvas, size, x, x+width, y+4+float32(idx)*rowHeight)
	}
}
