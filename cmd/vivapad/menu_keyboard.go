package main

import (
	"slices"

	"github.com/vivaui/viva/gfx"
	"vivapad/internal/external"
)

const winAppSideBySideMinWidth float32 = 860

var settingsOrder = [...]int{0, 14, 15, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 16}

// Keep existing command IDs stable while placing Quick Notes beside Open.
func fileVisualIndex(pos int) int {
	notes := slices.Index(menuCommands[menuIndexFile], quickNotesCommand)
	if pos == 2 && notes >= 0 {
		return notes
	}
	if pos > 2 && pos <= notes {
		return pos - 1
	}
	return pos
}

func settingsVisualIndex(pos int) int {
	if pos >= 0 && pos < len(settingsOrder) {
		return settingsOrder[pos]
	}
	return pos
}

func settingsVisualPos(cmdIdx int) int {
	if pos := slices.Index(settingsOrder[:], cmdIdx); pos >= 0 {
		return pos
	}
	return cmdIdx
}

func enabledTopMenuIndices() []int {
	out := make([]int, 0, len(topMenuBarOrder))
	for _, index := range topMenuBarOrder {
		if menuHidden(index) {
			continue
		}
		if index < len(menuCommands) && len(menuCommands[index]) > 0 && menuCommands[index][0] != "" {
			out = append(out, index)
		}
	}
	return out
}

func (state *model) firstEnabledTopMenuID() gfx.ID {
	enabled := enabledTopMenuIndices()
	if len(enabled) == 0 {
		return gfx.ID{}
	}
	return menuScope.At(enabled[0])
}

func (state *model) focusMenuTarget(id gfx.ID) gfx.EventResult {
	if state != nil && !id.IsZero() {
		state.pendingMenuFocus = id
	}
	return gfx.EventResult{
		Handled:      true,
		Repaint:      true,
		Focus:        id,
		FocusVisible: !id.IsZero(),
	}
}

func (state *model) bridgeCommandForSubmenu(submenu int) string {
	switch submenu {
	case menuIndexEncoding:
		return encodingSubmenuCommand
	case menuIndexLanguage:
		return languageSubmenuCommand
	case menuIndexSettings:
		return settingsSubmenuCommand
	case menuIndexMacro:
		return macroSubmenuCommand
	case menuIndexRun:
		return runSubmenuCommand
	case menuIndexWindow:
		return windowSubmenuCommand
	case menuIndexHash:
		return hashToolsMenu
	case menuIndexEcosystem:
		return ecosystemSubmenuCommand
	}
	return ""
}

func (state *model) bridgeParentItemID(submenu int) gfx.ID {
	parent := submenuParentMenu(submenu)
	if parent < 0 {
		return gfx.ID{}
	}
	cmd := state.bridgeCommandForSubmenu(submenu)
	return state.menuParentItemID(parent, cmd)
}

type menuFocusEntry struct {
	id      gfx.ID
	command string
	rowPos  int
}

func (state *model) menuFocusableEntries(menu int) []menuFocusEntry {
	if state == nil || menu < 0 || menu >= len(menuCommands) || menuHidden(menu) {
		return nil
	}
	switch menu {
	case menuIndexWindow:
		entries := []menuFocusEntry{
			{id: menuItemScope.At(0), command: "Sort By", rowPos: -1},
			{id: menuItemScope.At(1), command: "Windows...", rowPos: -1},
		}
		tabs := state.activeViewTabs()
		count := min(40, len(tabs))
		for i := 0; i < count; i++ {
			entries = append(entries, menuFocusEntry{id: windowRecentScope.At(i), rowPos: i})
		}
		return entries
	case menuIndexLanguage:
		_, items := state.filteredLanguageSubmenuItems()
		entries := make([]menuFocusEntry, 0, len(items)+1)
		entries = append(entries, menuFocusEntry{id: udlManagerID, command: udlManagerCommand, rowPos: -1})
		for row, item := range items {
			if item.moreToggle {
				entries = append(entries, menuFocusEntry{id: languageMoreToggleID, rowPos: row})
			} else {
				entries = append(entries, menuFocusEntry{id: menuItemScope.At(item.origIndex), command: item.spec.Label, rowPos: row})
			}
		}
		return entries
	case menuIndexRun:
		entries := make([]menuFocusEntry, 0, len(state.namedRuns)+1)
		entries = append(entries, menuFocusEntry{id: runOpenID, command: "Run...", rowPos: 0})
		for i := range state.namedRuns {
			entries = append(entries, menuFocusEntry{id: runNamedScope.At(i), rowPos: i + 1})
		}
		return entries
	}

	cmds := state.menuCommandsFor(menu)
	count := len(cmds)
	if menu == menuIndexFile {
		count = fileMenuCount()
	}
	entries := make([]menuFocusEntry, 0, count)
	for pos := 0; pos < count; pos++ {
		idx := pos
		if menu == menuIndexFile {
			idx = fileVisualIndex(pos)
		} else if menu == menuIndexSettings {
			idx = settingsVisualIndex(pos)
		}
		if idx < 0 || idx >= len(cmds) {
			continue
		}
		cmd := cmds[idx]
		if cmd == "" || state.isMenuCommandDisabled(menu, cmd) {
			continue
		}
		entries = append(entries, menuFocusEntry{
			id:      menuItemScope.At(idx),
			command: cmd,
			rowPos:  pos,
		})
	}
	return entries
}

func (state *model) revealMenuVisualRow(menu, rowPos int) {
	if state == nil || rowPos < 0 {
		return
	}
	reveal := func(offset *int, visible, total int) {
		if visible <= 0 || visible >= total {
			*offset = 0
			return
		}
		if rowPos < *offset {
			*offset = rowPos
		} else if rowPos >= *offset+visible {
			*offset = rowPos - visible + 1
		}
		*offset = min(max(0, *offset), max(0, total-visible))
	}
	switch menu {
	case menuIndexFile:
		reveal(&state.fileMenuOffset, state.fileMenuVisible, fileMenuCount())
	case menuIndexEdit:
		reveal(&state.editMenuOffset, state.editMenuVisible, len(state.menuCommandsFor(menuIndexEdit)))
	case menuIndexSearch:
		reveal(&state.searchMenuOffset, state.searchMenuVisible, len(state.menuCommandsFor(menuIndexSearch)))
	case menuIndexView:
		reveal(&state.viewMenuOffset, state.viewMenuVisible, len(state.menuCommandsFor(menuIndexView)))
	case menuIndexSettings:
		reveal(&state.settingsMenuOffset, state.settingsMenuVisible, len(state.menuCommandsFor(menuIndexSettings)))
	case menuIndexTools:
		reveal(&state.toolsMenuOffset, state.toolsMenuVisible, len(state.menuCommandsFor(menuIndexTools)))
	case menuIndexWindow:
		reveal(&state.windowRecentOffset, state.windowRecentVisible, min(40, len(state.activeViewTabs())))
	case menuIndexLanguage:
		reveal(&state.languageOffset, state.languageVisible, state.languageSubmenuItemCount())
	case menuIndexRun:
		reveal(&state.runMenuOffset, state.runMenuVisible, len(state.namedRuns)+2)
	}
}

func (state *model) firstFocusableMenuItemID(menu int) gfx.ID {
	entries := state.menuFocusableEntries(menu)
	if len(entries) == 0 {
		return gfx.ID{}
	}
	state.revealMenuVisualRow(menu, entries[0].rowPos)
	return entries[0].id
}

func (state *model) activeFlyoutFocusableIDs() []gfx.ID {
	if state == nil || state.menuOpen < 0 {
		return nil
	}
	appendRange := func(scope gfx.Scope, n int, disabled func(int) bool) []gfx.ID {
		ids := make([]gfx.ID, 0, n)
		for i := 0; i < n; i++ {
			if disabled != nil && disabled(i) {
				continue
			}
			ids = append(ids, scope.At(i))
		}
		return ids
	}
	switch {
	case state.recentOpen && state.menuOpen == menuIndexFile:
		var ids []gfx.ID
		for i := range state.recentEntries {
			ids = append(ids, recentScope.At(i))
		}
		if len(state.closedHistory) > 0 {
			ids = append(ids, recentRestoreID)
		}
		if state.draftTrashCount() > 0 {
			ids = append(ids, recentDraftTrashID)
		}
		if len(ids) > 0 {
			ids = append(ids, recentClearID)
		}
		return ids
	case state.sessionMenuOpen && state.menuOpen == menuIndexFile:
		return appendRange(sessionScope, len(sessionCommands), nil)
	case state.closeMultipleMenuOpen && state.menuOpen == menuIndexFile:
		return appendRange(closeMultipleScope, len(closeMultipleCommands), nil)
	case state.containingMenuOpen && state.menuOpen == menuIndexFile:
		return appendRange(containingFolderScope, len(containingFolderCommands), nil)
	case state.charsetMenuOpen && (state.menuOpen == menuIndexFile || state.menuOpen == menuIndexEncoding):
		return appendRange(charsetScope, len(charsetCommands), nil)
	case state.pasteSpecialOpen && state.menuOpen == menuIndexEdit:
		return appendRange(pasteSpecialScope, 2, nil)
	case state.lineMenuOpen && state.menuOpen == menuIndexEdit:
		return appendRange(lineScope, len(lineCommands), nil)
	case state.caseMenuOpen && state.menuOpen == menuIndexEdit:
		return appendRange(caseScope, len(caseCommands), nil)
	case state.blankMenuOpen && state.menuOpen == menuIndexEdit:
		return appendRange(blankScope, len(blankCommands), nil)
	case state.copyPathsMenuOpen && state.menuOpen == menuIndexEdit:
		return appendRange(copyPathsScope, len(copyPathsCommands), nil)
	case state.autoMenuOpen && state.menuOpen == menuIndexEdit:
		return appendRange(autoCompletionScope, len(autoCompletionCommands), func(i int) bool {
			cmd := autoCompletionCommands[i]
			return (cmd == previousHintCommand || cmd == nextHintCommand) && (state.calltip == nil || len(state.calltip.call.Overloads) < 2)
		})
	case state.commentMenuOpen && state.menuOpen == menuIndexEdit:
		return appendRange(commentScope, len(commentCommands), nil)
	case state.insertDateOpen && state.menuOpen == menuIndexEdit:
		return appendRange(insertDateScope, len(insertDateCommands), nil)
	case state.eolMenuOpen && state.menuOpen == menuIndexEdit:
		return appendRange(eolScope, len(eolCommands), func(i int) bool {
			return state.menuSelected(eolCommands[i])
		})
	case state.onSelectionMenuOpen && state.menuOpen == menuIndexEdit:
		return []gfx.ID{
			onSelectionScope.At(0),
			onSelectionScope.At(1),
			onSelectionScope.At(2),
			onSelectionScope.At(4),
			onSelectionScope.At(5),
		}
	case state.multiAllMenuOpen && (state.menuOpen == menuIndexEdit || state.menuOpen == menuIndexSelection):
		return appendRange(multiSelectAllScope, len(multiSelectModes), nil)
	case state.multiNextMenuOpen && (state.menuOpen == menuIndexEdit || state.menuOpen == menuIndexSelection):
		return appendRange(multiSelectNextScope, len(multiSelectModes), nil)
	case state.readOnlyMenuOpen && state.menuOpen == menuIndexEdit:
		return appendRange(readOnlyScope, len(readOnlyCommands), nil)
	case state.selectedSearchMenuOpen && state.menuOpen == menuIndexSearch:
		return appendRange(selectedSearchScope, len(selectedSearchCommands), nil)
	case state.bookmarkMenuOpen && state.menuOpen == menuIndexSearch:
		readOnly := state.isReadOnly(state.space.Current())
		return appendRange(bookmarkScope, len(bookmarkCommands), func(i int) bool {
			return readOnly && state.textMutation(bookmarkCommands[i])
		})
	case state.changeHistoryMenuOpen && state.menuOpen == menuIndexSearch:
		unavailable := ""
		if doc := state.space.Current(); doc != nil {
			if reason, bad := changeHistoryUnavailable(doc); bad {
				unavailable = reason
			}
		}
		return appendRange(changeHistoryScope, len(changeHistoryItems), func(i int) bool {
			return unavailable != "" && changeHistoryItems[i].command != "Clear Change History"
		})
	case state.markJumpMenuOpen && state.menuOpen == menuIndexSearch:
		return appendRange(markJumpScope, 6, nil)
	case state.styleMenuMode != "" && state.menuOpen == menuIndexSearch:
		n := 5
		switch state.styleMenuMode {
		case "clear":
			n = 6
		case "copy":
			n = 7
		}
		return appendRange(styleMenuScope, n, nil)
	case state.hashMenuOpen && (state.menuOpen == menuIndexHash || (state.menuOpen == menuIndexTools && state.productivityMenu == hashToolsMenu)):
		return appendRange(hashScope, len(hashCommands), nil)
	case state.productivityMenu != "" && (state.menuOpen == menuIndexTools || state.menuOpen == menuIndexView):
		return appendRange(productivityScope, len(productivityCommands(state.productivityMenu)), nil)
	case state.themeMenuOpen && state.menuOpen == menuIndexView:
		return appendRange(themeMenuScope, len(themeOptions)+len(state.allPortableThemes())+1, nil)
	case state.symbolMenuOpen && state.menuOpen == menuIndexView:
		return appendRange(symbolScope, len(symbolCommands), nil)
	case state.viewTabMenuOpen && state.menuOpen == menuIndexView:
		return appendRange(viewTabScope, len(viewTabCommands), nil)
	case state.foldMenuOpen && state.menuOpen == menuIndexView:
		return appendRange(foldLevelScope, 8, nil)
	case state.namedBrowserMenuOpen && state.menuOpen == menuIndexView:
		return appendRange(namedBrowserScope, len(viewNamedBrowsers), func(i int) bool {
			return !external.NamedBrowserSupported(viewNamedBrowsers[i])
		})
	case state.savedMacroMenuOpen && state.menuOpen == menuIndexMacro:
		return appendRange(savedMacroScope, len(state.namedMacros), nil)
	case state.windowSortMenuOpen && state.menuOpen == menuIndexWindow:
		return appendRange(windowSortScope, len(windowSortCommands), nil)
	}
	return nil
}

func (state *model) revealFlyoutItem(target gfx.ID) {
	reveal := func(offset *int, visible, total, idx int) {
		if visible <= 0 || visible >= total || idx < 0 {
			return
		}
		if idx < *offset {
			*offset = idx
		} else if idx >= *offset+visible {
			*offset = idx - visible + 1
		}
		*offset = min(max(0, *offset), max(0, total-visible))
	}
	switch target.Scope() {
	case charsetScope:
		for i := range charsetCommands {
			if target == charsetScope.At(i) {
				reveal(&state.charsetOffset, state.charsetVisible, len(charsetCommands), i)
				return
			}
		}
	case lineScope:
		for i := range lineCommands {
			if target == lineScope.At(i) {
				reveal(&state.lineMenuOffset, state.lineMenuVisible, len(lineCommands), i)
				return
			}
		}
	case viewTabScope:
		for i := range viewTabCommands {
			if target == viewTabScope.At(i) {
				reveal(&state.viewTabOffset, state.viewTabVisible, len(viewTabCommands), i)
				return
			}
		}
	case savedMacroScope:
		for i := range state.namedMacros {
			if target == savedMacroScope.At(i) {
				reveal(&state.savedMacroOffset, state.savedMacroVisible, len(state.namedMacros), i)
				return
			}
		}
	}
}

func (state *model) stepAdjacentTopMenu(currentMenu, step int) (gfx.EventResult, bool) {
	enabled := enabledTopMenuIndices()
	if len(enabled) == 0 {
		return gfx.EventResult{}, false
	}
	anchor := menuBarAnchorIndex(currentMenu)
	pos := slices.Index(enabled, anchor)
	if pos < 0 {
		pos = 0
	} else {
		pos = (pos + step + len(enabled)) % len(enabled)
	}
	nextTop := enabled[pos]
	state.selectTopMenu(nextTop)
	return state.focusMenuTarget(state.firstFocusableMenuItemID(nextTop)), true
}

func (state *model) menuNavigationKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if event.Modifiers != 0 || state.usesNativeMenuBar() {
		return gfx.EventResult{}, false
	}
	if state.menuOpen == menuIndexLanguage && event.Target == languageFilterID && event.Key != gfx.KeyEscape {
		return gfx.EventResult{}, false
	}

	// Closed Scheme A ☰ button: Down / Right opens root menu card and focuses first root row.
	if !state.winAppMenuOpen && state.menuOpen < 0 && !state.menuOverflowOpen {
		if state.winSchemeATitleTabs() && event.Target == winAppMenuButtonID &&
			(event.Key == gfx.KeyDown || event.Key == gfx.KeyRight) {
			state.closeAllMenus()
			state.winAppMenuOpen = true
			return state.focusMenuTarget(state.firstEnabledTopMenuID()), true
		}
		// Scheme B top bar button focused while menu is closed: Down / Left / Right navigates bar.
		if !state.winSchemeATitleTabs() && event.Target.Scope() == menuScope {
			enabled := enabledTopMenuIndices()
			for i, topIdx := range enabled {
				if event.Target == menuScope.At(topIdx) {
					switch event.Key {
					case gfx.KeyDown, gfx.KeyEnter, gfx.KeySpace:
						state.selectTopMenu(topIdx)
						return state.focusMenuTarget(state.firstFocusableMenuItemID(topIdx)), true
					case gfx.KeyLeft:
						prev := enabled[(i-1+len(enabled))%len(enabled)]
						return state.focusMenuTarget(menuScope.At(prev)), true
					case gfx.KeyRight:
						next := enabled[(i+1)%len(enabled)]
						return state.focusMenuTarget(menuScope.At(next)), true
					}
					break
				}
			}
		}
		return gfx.EventResult{}, false
	}

	// Overflow menu (Scheme B narrow viewport ">>" hidden top menus).
	if state.menuOverflowOpen {
		var hidden []int
		for pos := state.menuFirstHidden; pos < len(topMenuBarOrder); pos++ {
			idx := topMenuBarOrder[pos]
			if !menuHidden(idx) && idx < len(menuCommands) && len(menuCommands[idx]) > 0 && menuCommands[idx][0] != "" {
				hidden = append(hidden, idx)
			}
		}
		if len(hidden) == 0 {
			return gfx.EventResult{}, false
		}
		cur := -1
		for i, idx := range hidden {
			if event.Target == hiddenMenuScope.At(idx) {
				cur = i
				break
			}
		}
		switch event.Key {
		case gfx.KeyDown:
			next := (cur + 1) % len(hidden)
			return state.focusMenuTarget(hiddenMenuScope.At(hidden[next])), true
		case gfx.KeyUp:
			prev := (max(0, cur) - 1 + len(hidden)) % len(hidden)
			return state.focusMenuTarget(hiddenMenuScope.At(hidden[prev])), true
		case gfx.KeyHome:
			return state.focusMenuTarget(hiddenMenuScope.At(hidden[0])), true
		case gfx.KeyEnd:
			return state.focusMenuTarget(hiddenMenuScope.At(hidden[len(hidden)-1])), true
		case gfx.KeyEnter, gfx.KeySpace, gfx.KeyRight:
			pick := hidden[max(0, cur)]
			state.selectTopMenu(pick)
			return state.focusMenuTarget(state.firstFocusableMenuItemID(pick)), true
		}
		return gfx.EventResult{}, false
	}

	// Level-2/3 flyout submenu navigation when focus is inside a flyout child scope.
	if state.menuOpen >= 0 && isFlyoutChildScope(event.Target.Scope()) {
		ids := state.activeFlyoutFocusableIDs()
		if len(ids) == 0 {
			return gfx.EventResult{}, false
		}
		idx := slices.Index(ids, event.Target)
		switch event.Key {
		case gfx.KeyDown:
			next := ids[(idx+1)%len(ids)]
			state.revealFlyoutItem(next)
			return state.focusMenuTarget(next), true
		case gfx.KeyUp:
			prev := ids[(max(0, idx)-1+len(ids))%len(ids)]
			state.revealFlyoutItem(prev)
			return state.focusMenuTarget(prev), true
		case gfx.KeyHome, gfx.KeyPageUp:
			state.revealFlyoutItem(ids[0])
			return state.focusMenuTarget(ids[0]), true
		case gfx.KeyEnd, gfx.KeyPageDown:
			last := ids[len(ids)-1]
			state.revealFlyoutItem(last)
			return state.focusMenuTarget(last), true
		case gfx.KeyEnter, gfx.KeySpace:
			if idx >= 0 {
				return gfx.EventResult{Handled: true, Repaint: true, Activate: ids[idx]}, true
			}
		case gfx.KeyRight:
			return gfx.EventResult{Handled: true}, true
		}
		return gfx.EventResult{}, false
	}

	// Scheme A ☰ root menu card navigation when no child menu is open OR when focus is on winAppMenuButtonID / menuScope.
	if state.winAppMenuOpen && (state.menuOpen < 0 || event.Target == winAppMenuButtonID || event.Target.Scope() == menuScope) {
		enabled := enabledTopMenuIndices()
		if len(enabled) == 0 {
			return gfx.EventResult{}, false
		}
		cur := -1
		for i, idx := range enabled {
			if event.Target == menuScope.At(idx) {
				cur = i
				break
			}
		}
		switch event.Key {
		case gfx.KeyDown:
			next := 0
			if cur >= 0 {
				next = (cur + 1) % len(enabled)
			}
			state.closeAllMenuSubmenus()
			state.menuOpen = -1
			state.winAppMenuHadChild = false
			return state.focusMenuTarget(menuScope.At(enabled[next])), true
		case gfx.KeyUp:
			prev := len(enabled) - 1
			if cur >= 0 {
				prev = (cur - 1 + len(enabled)) % len(enabled)
			}
			state.closeAllMenuSubmenus()
			state.menuOpen = -1
			state.winAppMenuHadChild = false
			return state.focusMenuTarget(menuScope.At(enabled[prev])), true
		case gfx.KeyHome:
			state.closeAllMenuSubmenus()
			state.menuOpen = -1
			state.winAppMenuHadChild = false
			return state.focusMenuTarget(menuScope.At(enabled[0])), true
		case gfx.KeyEnd:
			state.closeAllMenuSubmenus()
			state.menuOpen = -1
			state.winAppMenuHadChild = false
			return state.focusMenuTarget(menuScope.At(enabled[len(enabled)-1])), true
		case gfx.KeyRight, gfx.KeyEnter, gfx.KeySpace:
			if cur < 0 && event.Target == winAppMenuButtonID && event.Key == gfx.KeyRight {
				return state.focusMenuTarget(menuScope.At(enabled[0])), true
			}
			targetTop := enabled[max(0, cur)]
			state.selectTopMenu(targetTop)
			state.winAppMenuHadChild = true
			return state.focusMenuTarget(state.firstFocusableMenuItemID(targetTop)), true
		case gfx.KeyLeft:
			if state.menuOpen >= 0 {
				anchor := menuBarAnchorIndex(state.menuOpen)
				state.closeAllMenuSubmenus()
				state.menuOpen = -1
				state.winAppMenuHadChild = false
				return state.focusMenuTarget(menuScope.At(anchor)), true
			}
			return gfx.EventResult{Handled: true}, true
		}
		return gfx.EventResult{}, false
	}

	// Open Level-1 menu panel navigation (state.menuOpen >= 0).
	if state.menuOpen < 0 {
		return gfx.EventResult{}, false
	}
	entries := state.menuFocusableEntries(state.menuOpen)
	cur := -1
	for i, entry := range entries {
		if entry.id == event.Target {
			cur = i
			break
		}
	}

	switch event.Key {
	case gfx.KeyDown:
		if len(entries) == 0 {
			return gfx.EventResult{Handled: true}, true
		}
		next := entries[(cur+1)%len(entries)]
		state.closeFlyoutSubmenusOnly()
		state.revealMenuVisualRow(state.menuOpen, next.rowPos)
		return state.focusMenuTarget(next.id), true
	case gfx.KeyUp:
		if len(entries) == 0 {
			return gfx.EventResult{Handled: true}, true
		}
		idx := len(entries) - 1
		if cur >= 0 {
			idx = (cur - 1 + len(entries)) % len(entries)
		}
		prev := entries[idx]
		state.closeFlyoutSubmenusOnly()
		state.revealMenuVisualRow(state.menuOpen, prev.rowPos)
		return state.focusMenuTarget(prev.id), true
	case gfx.KeyHome, gfx.KeyPageUp:
		if len(entries) == 0 {
			return gfx.EventResult{Handled: true}, true
		}
		first := entries[0]
		state.closeFlyoutSubmenusOnly()
		state.revealMenuVisualRow(state.menuOpen, first.rowPos)
		return state.focusMenuTarget(first.id), true
	case gfx.KeyEnd, gfx.KeyPageDown:
		if len(entries) == 0 {
			return gfx.EventResult{Handled: true}, true
		}
		last := entries[len(entries)-1]
		state.closeFlyoutSubmenusOnly()
		state.revealMenuVisualRow(state.menuOpen, last.rowPos)
		return state.focusMenuTarget(last.id), true
	case gfx.KeyLeft:
		if parent := submenuParentMenu(state.menuOpen); parent >= 0 {
			prevMenu := state.menuOpen
			parentRow := state.bridgeParentItemID(prevMenu)
			state.selectTopMenu(parent)
			if !parentRow.IsZero() {
				for _, e := range state.menuFocusableEntries(parent) {
					if e.id == parentRow {
						state.revealMenuVisualRow(parent, e.rowPos)
						break
					}
				}
				return state.focusMenuTarget(parentRow), true
			}
			return state.focusMenuTarget(state.firstFocusableMenuItemID(parent)), true
		}
		if state.winAppMenuOpen {
			anchor := menuBarAnchorIndex(state.menuOpen)
			state.closeAllMenuSubmenus()
			state.menuOpen = -1
			state.winAppMenuHadChild = false
			return state.focusMenuTarget(menuScope.At(anchor)), true
		}
		return state.stepAdjacentTopMenu(state.menuOpen, -1)
	case gfx.KeyRight:
		if cur >= 0 {
			cmd := entries[cur].command
			if targetMenu, isBridge := submenuBridgeTargets[cmd]; isBridge {
				state.selectTopMenu(targetMenu)
				return state.focusMenuTarget(state.firstFocusableMenuItemID(targetMenu)), true
			}
			if cmd != "" && state.isFlyoutSubmenuCommand(state.menuOpen, cmd) {
				state.openFlyoutSubmenu(state.menuOpen, cmd)
				if flyoutIDs := state.activeFlyoutFocusableIDs(); len(flyoutIDs) > 0 {
					state.revealFlyoutItem(flyoutIDs[0])
					return state.focusMenuTarget(flyoutIDs[0]), true
				}
				return gfx.EventResult{Handled: true, Repaint: true}, true
			}
		}
		if !state.winAppMenuOpen {
			return state.stepAdjacentTopMenu(state.menuOpen, 1)
		}
		return gfx.EventResult{Handled: true}, true
	case gfx.KeyEnter, gfx.KeySpace:
		if event.Target == menuBackID {
			if parent := submenuParentMenu(state.menuOpen); parent >= 0 {
				prevMenu := state.menuOpen
				parentRow := state.bridgeParentItemID(prevMenu)
				state.selectTopMenu(parent)
				if !parentRow.IsZero() {
					return state.focusMenuTarget(parentRow), true
				}
				return state.focusMenuTarget(state.firstFocusableMenuItemID(parent)), true
			}
			if state.winAppMenuOpen {
				anchor := menuBarAnchorIndex(state.menuOpen)
				state.closeAllMenuSubmenus()
				state.menuOpen = -1
				state.winAppMenuHadChild = false
				return state.focusMenuTarget(menuScope.At(anchor)), true
			}
		}
		if cur >= 0 {
			entry := entries[cur]
			if targetMenu, isBridge := submenuBridgeTargets[entry.command]; isBridge {
				state.selectTopMenu(targetMenu)
				return state.focusMenuTarget(state.firstFocusableMenuItemID(targetMenu)), true
			}
			if entry.command != "" && state.isFlyoutSubmenuCommand(state.menuOpen, entry.command) {
				state.openFlyoutSubmenu(state.menuOpen, entry.command)
				if flyoutIDs := state.activeFlyoutFocusableIDs(); len(flyoutIDs) > 0 {
					state.revealFlyoutItem(flyoutIDs[0])
					return state.focusMenuTarget(flyoutIDs[0]), true
				}
				return gfx.EventResult{Handled: true, Repaint: true}, true
			}
			if entry.command != "" {
				state.command(entry.command)
				var focus gfx.ID
				if !state.editorCommandFocusBlocked() {
					focus = state.commandEditorFocusID()
				}
				return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}, true
			}
			return gfx.EventResult{Handled: true, Repaint: true, Activate: entry.id}, true
		}
	}
	return gfx.EventResult{}, false
}
