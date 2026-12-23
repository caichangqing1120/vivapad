package main

import (
	"slices"
	"strconv"
	"strings"
	"sync"
	"weak"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/syntax"
)

var (
	menuBackID       = tree.ID(page, "menu-submenu-back")
	menuBarDismissID = tree.ID(page, "menu-bar-dismiss")
)

type menuHoverGeometry struct {
	inPaintOpenMenu      bool
	surfaceDepth         int
	hoverOpenedTopMenu   int
	rootPanelRect        gfx.Rect
	openRootTriggerID    gfx.ID
	openRootTriggerRect  gfx.Rect
	parentPanelRect      gfx.Rect
	subPanelRect         gfx.Rect
	subChildPanelRect    gfx.Rect
	openFlyoutCmd        string
	openTriggerID        gfx.ID
	openTriggerRect      gfx.Rect
	openChildTriggerID   gfx.ID
	openChildTriggerRect gfx.Rect
	lastPointer          gfx.Point
	hasPointer           bool
}

var (
	menuHoverMu       sync.Mutex
	menuHoverTrackers = make(map[weak.Pointer[model]]*menuHoverGeometry)
)

func (state *model) menuHoverGeo() *menuHoverGeometry {
	if state == nil {
		return &menuHoverGeometry{}
	}
	key := weak.Make(state)
	menuHoverMu.Lock()
	defer menuHoverMu.Unlock()
	if geo, ok := menuHoverTrackers[key]; ok {
		return geo
	}
	if len(menuHoverTrackers) > 8 {
		for k := range menuHoverTrackers {
			if k.Value() == nil {
				delete(menuHoverTrackers, k)
			}
		}
	}
	geo := &menuHoverGeometry{hoverOpenedTopMenu: -1}
	menuHoverTrackers[key] = geo
	return geo
}

func (state *model) recordMenuSurfaceBounds(bounds gfx.Rect) {
	if state == nil {
		return
	}
	geo := state.menuHoverGeo()
	if !geo.inPaintOpenMenu {
		return
	}
	switch geo.surfaceDepth {
	case 0:
		geo.parentPanelRect = bounds
	case 1:
		geo.subPanelRect = bounds
	case 2:
		geo.subChildPanelRect = bounds
	}
	geo.surfaceDepth++
}

func (state *model) currentOpenFlyoutTriggerY(canvas *gfx.Canvas) (float32, bool) {
	if state == nil || state.menuOpen < 0 {
		return 0, false
	}
	cmd := state.activeFlyoutParentCommand()
	if cmd == "" {
		return 0, false
	}
	id := state.menuParentItemID(state.menuOpen, cmd)
	if id.IsZero() {
		return 0, false
	}
	bounds, ok := canvas.HitBounds(id)
	if !ok || bounds.Width <= 0 {
		return 0, false
	}
	return bounds.Y, true
}

func pointInMenuRect(pt gfx.Point, r gfx.Rect) bool {
	return r.Width > 0 && r.Height > 0 &&
		pt.X >= r.X && pt.X < r.X+r.Width &&
		pt.Y >= r.Y && pt.Y < r.Y+r.Height
}

func inSubmenuAimCorridor(prevPt, pt gfx.Point, hasPrev bool, triggerRect, panelRect gfx.Rect) bool {
	if triggerRect.Width <= 0 || panelRect.Width <= 0 {
		return false
	}
	if !components.SubmenuSafe(triggerRect, panelRect, pt) {
		return false
	}
	if !hasPrev {
		return false
	}
	// Submenu placed to the right of parent trigger row.
	if panelRect.X >= triggerRect.X+triggerRect.Width-10 {
		dx := pt.X - prevPt.X
		if dx <= 0.5 || prevPt.X >= panelRect.X {
			return false
		}
		t := min(1, max(0, dx/(panelRect.X-prevPt.X)))
		minY := prevPt.Y + t*((panelRect.Y-6)-prevPt.Y) - 2
		maxY := prevPt.Y + t*((panelRect.Y+panelRect.Height+6)-prevPt.Y) + 2
		return pt.Y >= minY && pt.Y <= maxY
	}
	// Submenu flipped to the left of parent trigger row.
	panelRight := panelRect.X + panelRect.Width
	if panelRight <= triggerRect.X+10 {
		dx := prevPt.X - pt.X
		if dx <= 0.5 || prevPt.X <= panelRight {
			return false
		}
		t := min(1, max(0, dx/(prevPt.X-panelRight)))
		minY := prevPt.Y + t*((panelRect.Y-6)-prevPt.Y) - 2
		maxY := prevPt.Y + t*((panelRect.Y+panelRect.Height+6)-prevPt.Y) + 2
		return pt.Y >= minY && pt.Y <= maxY
	}
	return false
}

const submenuBackRowHeight float32 = 26

func (state *model) paintSubmenuBackRow(canvas *gfx.Canvas, rect gfx.Rect, parentMenu int) bool {
	palette := state.palette()
	hot := canvas.Hovered() == menuBackID || canvas.FocusVisible() == menuBackID
	if hot {
		canvas.Rounded(rect, 5, palette.hover)
	}
	backLabel := state.tr("← Back", "← 返回")
	parentTitle := ""
	if parentMenu >= 0 && parentMenu < len(menuLabels) {
		parentTitle = state.preferenceText(menuLabels[parentMenu])
	} else if parentMenu < 0 && state.winAppMenuOpen {
		parentTitle = state.tr("Main Menu", "主菜单")
	}
	fontSize := state.interfaceSize(11)
	parentWidth := float32(0)
	if parentTitle != "" {
		parentWidth = canvas.TextWidth(parentTitle, fontSize) + 10
		smallLabel(canvas, parentTitle, gfx.Rect{X: rect.X + rect.Width - parentWidth - 4, Y: rect.Y, Width: parentWidth, Height: rect.Height - 1}, palette.muted, fontSize)
	}
	smallLabel(canvas, backLabel, gfx.Rect{X: rect.X + 8, Y: rect.Y, Width: max(20, rect.Width-parentWidth-16), Height: rect.Height - 1}, palette.accent, fontSize)
	canvas.Fill(gfx.Rect{X: rect.X + 6, Y: rect.Y + rect.Height - 1, Width: max(0, rect.Width-12), Height: 1}, palette.chromeLine)
	hint := state.tr("Back to parent menu", "返回上一级菜单")
	if parentTitle != "" {
		hint = state.tr("Back to "+parentTitle, "返回"+parentTitle)
	}
	canvas.HitWithOptions(menuBackID, rect, backLabel, gfx.HitOptions{Role: gfx.RoleMenuItem, Hint: hint})
	return canvas.Clicked(menuBackID)
}

func (state *model) submenuBackKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if event.Modifiers != 0 {
		return gfx.EventResult{}, false
	}
	if event.Key != gfx.KeyLeft && event.Key != gfx.KeyBackspace {
		return gfx.EventResult{}, false
	}
	parent := submenuParentMenu(state.menuOpen)
	backToAppRoot := parent < 0 && state.winAppMenuOpen && state.menuOpen >= 0 && state.menuHoverGeo().rootPanelRect.Width == 0
	if parent < 0 && !backToAppRoot {
		return gfx.EventResult{}, false
	}
	if state.menuOpen == menuIndexLanguage && event.Target == languageFilterID {
		return gfx.EventResult{}, false
	}
	if event.Release {
		return gfx.EventResult{Handled: true}, true
	}
	if state.hashMenuOpen {
		state.hashMenuOpen = false
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.charsetMenuOpen {
		state.charsetMenuOpen = false
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.savedMacroMenuOpen {
		state.savedMacroMenuOpen = false
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.windowSortMenuOpen {
		state.windowSortMenuOpen = false
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if backToAppRoot {
		if parentCmd := state.activeFlyoutParentCommand(); parentCmd != "" {
			parentID := state.menuParentItemID(state.menuOpen, parentCmd)
			state.closeFlyoutSubmenusOnly()
			return state.focusMenuTarget(parentID), true
		}
		anchor := menuBarAnchorIndex(state.menuOpen)
		state.closeAllMenuSubmenus()
		state.menuOpen = -1
		state.winAppMenuHadChild = false
		return state.focusMenuTarget(menuScope.At(anchor)), true
	}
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
	return gfx.EventResult{Handled: true, Repaint: true}, true
}

func (state *model) resetLanguageMenuFilter() {
	if state.languageFilter != nil && state.languageFilter.String() != "" {
		state.languageFilter = text.NewEditor("")
	}
	state.languageOffset = 0
}

func (state *model) winAppRootLayer() uint16 {
	return 7
}

func (state *model) openMenuLayers() (dismissLayer, panelLayer, childLayer uint16) {
	if state != nil && !state.usesNativeMenuBar() && state.effectiveWinHeaderScheme() == "A" {
		return 6, 8, 9
	}
	return 7, 8, 9
}

func (state *model) closeFlyoutSubmenusOnly() {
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

func (state *model) closeAllMenuSubmenus() {
	state.resetLanguageMenuFilter()
	state.closeFlyoutSubmenusOnly()
}

func (state *model) closeAllMenus() {
	if state == nil {
		return
	}
	state.closeAllMenuSubmenus()
	state.menuOpen = -1
	state.menuOverflowOpen = false
	state.winAppMenuOpen = false
	state.winAppMenuHadChild = false
	state.pendingMenuFocus = gfx.ID{}
	state.folderContext.state = state.folderContext.state.Close()
	state.menuHoverGeo().hoverOpenedTopMenu = -1
}

func (state *model) activeFlyoutParentCommand() string {
	switch state.menuOpen {
	case menuIndexFile:
		switch {
		case state.recentOpen:
			return recentFilesCommand
		case state.sessionMenuOpen:
			return "Sessions"
		case state.closeMultipleMenuOpen:
			return "Close Multiple Documents"
		case state.containingMenuOpen:
			return "Open Containing Folder"
		case state.charsetMenuOpen:
			return "Open as Encoding..."
		}
	case menuIndexEdit:
		switch {
		case state.pasteSpecialOpen:
			return pasteSpecialCommand
		case state.lineMenuOpen:
			return "Line Operations"
		case state.caseMenuOpen:
			return "Convert Case"
		case state.blankMenuOpen:
			return "Blank Operations"
		case state.copyPathsMenuOpen:
			return "Copy to Clipboard"
		case state.autoMenuOpen:
			return "Auto-Completion"
		case state.commentMenuOpen:
			return "Comment/Uncomment"
		case state.insertDateOpen:
			return "Insert"
		case state.eolMenuOpen:
			return "EOL Conversion"
		case state.onSelectionMenuOpen:
			return "On Selection"
		case state.multiAllMenuOpen:
			return "Multi-select All"
		case state.multiNextMenuOpen:
			return "Multi-select Next"
		case state.readOnlyMenuOpen:
			return "Read-Only in Notepad++"
		}
	case menuIndexSearch:
		return state.searchSubmenuParent()
	case menuIndexView:
		switch {
		case state.productivityMenu == compareMenu:
			return compareMenu
		case state.themeMenuOpen:
			return themeMenuCommand
		case state.symbolMenuOpen:
			return "Show Symbol"
		case state.viewTabMenuOpen:
			return "Tab"
		case state.foldMenuOpen && state.foldMenuUnfold:
			return "Unfold Level"
		case state.foldMenuOpen:
			return "Fold Level"
		case state.namedBrowserMenuOpen:
			return namedBrowserMenuCommand
		}
	case menuIndexEncoding:
		if state.charsetMenuOpen {
			return "Character sets"
		}
	case menuIndexTools:
		if state.productivityMenu != "" {
			return state.productivityMenu
		}
	case menuIndexMacro:
		if state.savedMacroMenuOpen {
			return "Saved Macros"
		}
	case menuIndexWindow:
		if state.windowSortMenuOpen {
			return "Sort By"
		}
	case menuIndexSelection:
		switch {
		case state.multiAllMenuOpen:
			return "Multi-select All"
		case state.multiNextMenuOpen:
			return "Multi-select Next"
		}
	case menuIndexHash:
		if state.hashMenuOpen && state.hashMenuIndex >= 0 && state.hashMenuIndex < len(hashAlgorithmCommands) {
			return hashAlgorithmCommands[state.hashMenuIndex]
		}
	}
	return ""
}

func (state *model) menuParentItemID(menu int, command string) gfx.ID {
	if command == "" || menu < 0 || menu >= len(menuCommands) {
		return gfx.ID{}
	}
	if menu == menuIndexWindow {
		switch command {
		case "Sort By":
			return menuItemScope.At(0)
		case "Windows...":
			return menuItemScope.At(1)
		}
		return gfx.ID{}
	}
	idx := slices.Index(state.menuCommandsFor(menu), command)
	if idx < 0 {
		return gfx.ID{}
	}
	return menuItemScope.At(idx)
}

func (state *model) menuCommandForItemID(id gfx.ID) (string, bool) {
	if id.Scope() != menuItemScope || state.menuOpen < 0 || state.menuOpen >= len(menuCommands) {
		return "", false
	}
	if state.menuOpen == menuIndexLanguage {
		return "", false
	}
	if state.menuOpen == menuIndexWindow {
		for idx, cmd := range []string{"Sort By", "Windows..."} {
			if id == menuItemScope.At(idx) {
				return cmd, true
			}
		}
		return "", false
	}
	cmds := state.menuCommandsFor(state.menuOpen)
	for idx, cmd := range cmds {
		if id == menuItemScope.At(idx) {
			return cmd, cmd != ""
		}
	}
	return "", false
}

func (state *model) isMenuCommandDisabled(menu int, command string) bool {
	return menu == menuIndexWindow && command == "Recent Window" ||
		command == markdownPreviewOnlyCommand && !state.canShowMarkdownPreview(state.space.Current()) ||
		command == enableLargeEditCommand && !state.canEnableOverlay(state.space.Current()) ||
		command == postItCommand && (state.requestDecoration == nil || state.requestAlwaysOnTop == nil || state.postIt.pending)
}

func (state *model) isFlyoutSubmenuCommand(menu int, command string) bool {
	if _, isBridge := submenuBridgeTargets[command]; isBridge {
		return false
	}
	switch menu {
	case menuIndexTools:
		return isToolsProductivityParent(command)
	case menuIndexHash:
		return hashAlgorithmForName(command) != 0
	case menuIndexView:
		switch command {
		case "Show Symbol", "Tab", "Fold Level", "Unfold Level", namedBrowserMenuCommand, themeMenuCommand, compareMenu:
			return true
		}
		return false
	}
	switch command {
	case recentFilesCommand, "Line Operations", "Insert", "Convert Case", "Comment/Uncomment",
		"EOL Conversion", "Sort By", "Blank Operations", "Copy to Clipboard", "On Selection",
		"Multi-select All", "Multi-select Next", "Auto-Completion", "Sessions", "Bookmark",
		"Change History", "Jump Up", "Jump Down", "Style All Occurrences of Token",
		"Style One Token", "Clear Style", "Copy Styled Text", "Close Multiple Documents",
		"Open Containing Folder", "Selected Text Search", "Character sets", "Open as Encoding...",
		"Saved Macros", pasteSpecialCommand, "Read-Only in Notepad++":
		return true
	}
	return false
}

func (state *model) openFlyoutSubmenu(menu int, command string) bool {
	if !state.isFlyoutSubmenuCommand(menu, command) {
		return false
	}
	if state.activeFlyoutParentCommand() == command {
		return false
	}
	state.closeFlyoutSubmenusOnly()
	switch command {
	case recentFilesCommand:
		state.recentOpen = true
	case "Sessions":
		state.sessionMenuOpen = true
	case "Close Multiple Documents":
		state.closeMultipleMenuOpen = true
	case "Open Containing Folder":
		state.containingMenuOpen = true
	case "Open as Encoding...", "Character sets":
		state.charsetMenuOpen, state.charsetOffset = true, 0
	case pasteSpecialCommand:
		state.pasteSpecialOpen = true
	case "Line Operations":
		state.lineMenuOpen, state.lineMenuOffset = true, 0
	case "Convert Case":
		state.caseMenuOpen = true
	case "Blank Operations":
		state.blankMenuOpen = true
	case "Copy to Clipboard":
		state.copyPathsMenuOpen = true
	case "Auto-Completion":
		state.autoMenuOpen = true
	case "Comment/Uncomment":
		state.commentMenuOpen = true
	case "Insert":
		state.insertDateOpen = true
	case "EOL Conversion":
		state.eolMenuOpen = true
	case "On Selection":
		state.onSelectionMenuOpen = true
	case "Multi-select All":
		state.multiAllMenuOpen = true
	case "Multi-select Next":
		state.multiNextMenuOpen = true
	case "Read-Only in Notepad++":
		state.readOnlyMenuOpen = true
	case "Selected Text Search":
		state.selectedSearchMenuOpen = true
	case "Change History":
		state.changeHistoryMenuOpen = true
		if doc := state.space.Current(); doc != nil {
			if reason, bad := changeHistoryUnavailable(doc); bad {
				state.notice = reason
			}
		}
	case "Style All Occurrences of Token", "Style One Token", "Clear Style", "Copy Styled Text":
		state.styleMenuMode = styleMenuCommands[command]
	case "Jump Up", "Jump Down":
		state.markJumpMenuOpen, state.markJumpPrevious = true, command == "Jump Up"
	case "Bookmark":
		state.bookmarkMenuOpen = true
	case "Show Symbol":
		state.symbolMenuOpen = true
	case "Tab":
		state.viewTabMenuOpen, state.viewTabOffset = true, 0
	case "Fold Level", "Unfold Level":
		state.foldMenuOpen, state.foldMenuUnfold = true, command == "Unfold Level"
	case namedBrowserMenuCommand:
		state.namedBrowserMenuOpen = true
	case themeMenuCommand:
		state.themeMenuOpen = true
	case structuredToolsMenu, encodingToolsMenu, compareMenu, hashToolsMenu, ecosystemSubmenuCommand:
		state.productivityMenu = command
	case "Saved Macros":
		state.savedMacroMenuOpen, state.savedMacroOffset = true, 0
	case "Sort By":
		state.windowSortMenuOpen = true
	case "MD5", "SHA-1", "SHA-256", "SHA-512":
		state.hashAlgorithm = hashAlgorithmForName(command)
		state.hashMenuIndex = int(state.hashAlgorithm) - 1
		state.hashMenuOpen = true
	default:
		return false
	}
	return true
}

func (state *model) handleMenuPointerMove(event gfx.PointerEvent) (gfx.EventResult, bool) {
	state.syncWinAppMenuState()
	if state.usesNativeMenuBar() || (state.menuOpen < 0 && !state.winAppMenuOpen) || event.Kind != gfx.PointerMove {
		return gfx.EventResult{}, false
	}
	geo := state.menuHoverGeo()
	pt := gfx.Point{X: event.X, Y: event.Y}
	prevPt, hasPrev := geo.lastPointer, geo.hasPointer
	geo.lastPointer, geo.hasPointer = pt, true

	if state.winAppMenuOpen {
		if geo.rootPanelRect.Width > 0 && !pointInMenuRect(pt, geo.rootPanelRect) {
			geo.hoverOpenedTopMenu = -1
		}
	} else if pt.Y >= menuHeight {
		geo.hoverOpenedTopMenu = -1
	}
	if state.winAppMenuOpen && (state.menuOpen >= 0 || event.Viewport.Width >= winAppSideBySideMinWidth) && event.Target.Scope() == menuScope {
		hoveredTop := -1
		for _, index := range topMenuBarOrder {
			if !menuHidden(index) && event.Target == menuScope.At(index) {
				hoveredTop = index
				break
			}
		}
		if hoveredTop >= 0 {
			if state.menuOpen >= 0 && menuBarAnchorIndex(state.menuOpen) == hoveredTop {
				return gfx.EventResult{}, false
			}
			if state.menuOpen >= 0 && geo.parentPanelRect.Width > 0 &&
				inSubmenuAimCorridor(prevPt, pt, hasPrev, geo.openRootTriggerRect, geo.parentPanelRect) {
				return gfx.EventResult{Repaint: true}, true
			}
			state.selectTopMenu(hoveredTop)
			state.winAppMenuHadChild = true
			geo.hoverOpenedTopMenu = hoveredTop
			return gfx.EventResult{Repaint: true}, true
		}
	}
	if state.menuOpen < 0 {
		return gfx.EventResult{}, false
	}
	if state.menuOpen == menuIndexTools && state.productivityMenu == hashToolsMenu {
		if geo.subChildPanelRect.Width > 0 && pointInMenuRect(pt, geo.subChildPanelRect) {
			return gfx.EventResult{}, false
		}
		if event.Target.Scope() == productivityScope {
			hoveredIdx := -1
			for i := range hashAlgorithmCommands {
				if event.Target == productivityScope.At(i) {
					hoveredIdx = i
					break
				}
			}
			if hoveredIdx >= 0 {
				if state.hashMenuOpen && hoveredIdx == state.hashMenuIndex {
					return gfx.EventResult{}, false
				}
				if state.hashMenuOpen && geo.subChildPanelRect.Width > 0 &&
					inSubmenuAimCorridor(prevPt, pt, hasPrev, geo.openChildTriggerRect, geo.subChildPanelRect) {
					return gfx.EventResult{Repaint: true}, true
				}
				state.hashAlgorithm = hashAlgorithmForName(hashAlgorithmCommands[hoveredIdx])
				state.hashMenuIndex = hoveredIdx
				state.hashMenuOpen = true
				return gfx.EventResult{Repaint: true}, true
			}
		}
	}

	openCmd := state.activeFlyoutParentCommand()
	if openCmd != "" && geo.subPanelRect.Width > 0 {
		if pointInMenuRect(pt, geo.subPanelRect) || (geo.subChildPanelRect.Width > 0 && pointInMenuRect(pt, geo.subChildPanelRect)) {
			return gfx.EventResult{}, false
		}
		if event.Target == geo.openTriggerID || pointInMenuRect(pt, geo.openTriggerRect) {
			return gfx.EventResult{}, false
		}
		if hoveredCmd, ok := state.menuCommandForItemID(event.Target); ok {
			if inSubmenuAimCorridor(prevPt, pt, hasPrev, geo.openTriggerRect, geo.subPanelRect) {
				return gfx.EventResult{Repaint: true}, true
			}
			if !state.isMenuCommandDisabled(state.menuOpen, hoveredCmd) && state.isFlyoutSubmenuCommand(state.menuOpen, hoveredCmd) {
				if state.openFlyoutSubmenu(state.menuOpen, hoveredCmd) {
					return gfx.EventResult{Repaint: true}, true
				}
				return gfx.EventResult{}, false
			}
			state.closeFlyoutSubmenusOnly()
			return gfx.EventResult{Repaint: true}, true
		}
		if !components.SubmenuSafe(geo.openTriggerRect, geo.subPanelRect, pt) && pointInMenuRect(pt, geo.parentPanelRect) {
			state.closeFlyoutSubmenusOnly()
			return gfx.EventResult{Repaint: true}, true
		}
		return gfx.EventResult{}, false
	}

	if hoveredCmd, ok := state.menuCommandForItemID(event.Target); ok {
		if !state.isMenuCommandDisabled(state.menuOpen, hoveredCmd) && state.openFlyoutSubmenu(state.menuOpen, hoveredCmd) {
			return gfx.EventResult{Repaint: true}, true
		}
	}
	return gfx.EventResult{}, false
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
	case menuIndexSettings:
		state.settingsMenuOffset = 0
	case menuIndexTools:
		state.toolsMenuOffset = 0
	case 11:
		state.windowRecentOffset = 0
	}
}

func (state *model) menuDividerBefore(menu, index int) bool {
	if index <= 0 || menu < 0 || menu >= len(menuCommands) {
		return false
	}
	cmds := state.menuCommandsFor(menu)
	if index >= len(cmds) {
		return false
	}
	cmd := cmds[index]
	switch menu {
	case menuIndexFile:
		return cmd == "Save" || cmd == "Reload from Disk" || cmd == "Close All" || cmd == "Open Folder as Workspace..." || cmd == "Print..." || cmd == "Exit"
	case menuIndexEdit:
		return cmd == "Cut" || cmd == "Duplicate Line" || cmd == "Line Operations" || cmd == readOnlyCurrentCommand || cmd == "Comment/Uncomment" || cmd == "On Selection" || cmd == readOnlyAllCommand || cmd == characterPanelCommand
	case menuIndexSearch:
		return cmd == "Replace..." || cmd == "Go to Line..." || cmd == "Mark..." || cmd == "Bookmark"
	case menuIndexView:
		return cmd == "Zoom In" || cmd == "Split View" || cmd == "Folder as Workspace" || cmd == "Fold All" || cmd == "Document Map" || cmd == "Monitoring (tail -f)" || cmd == compareMenu
	case menuIndexEncoding:
		return cmd == "UTF-8" || cmd == batchConvertCommand
	case menuIndexSettings:
		return cmd == "Tab Width: 2" || cmd == "Auto Indent" || cmd == nppImportCommand
	case menuIndexTools:
		return cmd == structuredToolsMenu || cmd == filterLinesCommand || cmd == snippetsCommand || cmd == ecosystemSubmenuCommand
	case menuIndexSelection:
		return cmd == "Multi-select All" || cmd == "Column Editor..."
	}
	return false
}

func menuHidden(index int) bool {
	return index >= 0 && index < len(menuCommands) && len(menuCommands[index]) == 0
}

func toolsCommandHasSubmenu(command string) bool {
	switch command {
	case hashToolsMenu, ecosystemSubmenuCommand, "MD5", "SHA-1", "SHA-256", "SHA-512", structuredToolsMenu, encodingToolsMenu, compareMenu, macroSubmenuCommand, runSubmenuCommand, settingsSubmenuCommand:
		return true
	}
	return false
}

func (state *model) showMenuBarBrand(leading, usableWidth float32) bool {
	return leading == 0 && usableWidth >= 520
}

func (state *model) menuBarItemsStartX(leading, usableWidth float32) float32 {
	x := leading + 10
	if state.showMenuBarBrand(leading, usableWidth) {
		x += 26
	}
	return x
}

func (state *model) menuBarRightZoneLayout(width, usableRight, usableWidth float32) (rightControlsStartX, menuMaxRight float32, viewItems []toolbarToggleItem, showAppButtons bool) {
	const buttonWidth, stride = float32(26), float32(28)
	if usableWidth < 460 {
		return usableRight, usableRight, nil, false
	}
	appStartX := usableRight - 6 - (buttonWidth + stride)
	if usableWidth < 680 {
		return appStartX, appStartX - 6, nil, true
	}
	if ctxBtn := state.activeToolbarContextModeItem(width); ctxBtn != nil {
		viewItems = append(viewItems, *ctxBtn)
	}
	viewItems = append(viewItems,
		toolbarToggleItem{toolbarSidebarID, sidebarIcon, state.tr("Toggle Workspace Panel", "切换工作区面板"), "Folder as Workspace", state.folderVisible},
		toolbarToggleItem{toolbarSplitID, splitIcon, state.tr("Toggle Split View", "切换分屏视图"), "Split View", state.splitEnabled},
		toolbarToggleItem{toolbarWrapID, wrapIcon, state.tr("Toggle Word Wrap", "切换自动换行"), "Word Wrap", state.wrap},
	)
	viewSpan := float32(len(viewItems))*stride - 2
	startX := appStartX - 9 - viewSpan
	return startX, startX - 6, viewItems, true
}

func (state *model) paintMenuBar(canvas *gfx.Canvas, width float32) {
	palette := state.palette()
	surface := state.settingsColors()
	leading, trailing := state.titlebarInsets(canvas)
	usableRight := max(leading, width-trailing)
	usableWidth := max(0, usableRight-leading)
	canvas.Fill(gfx.Rect{Width: width, Height: menuHeight}, palette.menuBar)
	canvas.Fill(gfx.Rect{Y: menuHeight - 1, Width: width, Height: 1}, palette.chromeLine)
	if state.customTitlebar && !state.fullscreen {
		canvas.MoveRegion(gfx.Rect{Y: 0, Width: usableRight, Height: menuHeight})
	}
	if state.showMenuBarBrand(leading, usableWidth) {
		crest := gfx.Rect{X: leading + 10, Y: (menuHeight - 20) / 2, Width: 20, Height: 20}
		canvas.RoundedBorder(crest, 5, 1, surface.accentBorder, surface.accentSoft)
		canvas.DrawIcon(codeIcon, crest.Inset(gfx.All(3.5)), palette.accent)
	}
	rightControlsStartX, menuMaxRight, viewItems, showAppButtons := state.menuBarRightZoneLayout(width, usableRight, usableWidth)
	menuStartX := state.menuBarItemsStartX(leading, usableWidth)
	menusSpan := float32(0)
	fontSize := state.interfaceSize(11)
	for _, index := range topMenuBarOrder {
		if menuHidden(index) {
			continue
		}
		menusSpan += canvas.TextWidth(state.preferenceText(menuLabels[index]), fontSize) + 19
	}
	reserve := float32(0)
	if menuStartX+menusSpan > menuMaxRight-4 {
		reserve = 30
	}
	const itemHeight = float32(26)
	itemY := (menuHeight - itemHeight) / 2
	x := menuStartX
	state.menuFirstHidden = len(topMenuBarOrder)
	hovered := canvas.Hovered()
	for pos, index := range topMenuBarOrder {
		if menuHidden(index) {
			continue
		}
		label := state.preferenceText(menuLabels[index])
		itemWidth := canvas.TextWidth(label, fontSize) + 19
		if x+itemWidth > menuMaxRight-reserve-4 {
			state.menuFirstHidden = pos
			break
		}
		item := gfx.Rect{X: x, Y: itemY, Width: itemWidth, Height: itemHeight}
		id := menuScope.At(index)
		enabled := index < len(menuCommands) && len(menuCommands[index]) > 0 && menuCommands[index][0] != ""
		activeAnchor := state.menuOpen >= 0 && menuBarAnchorIndex(state.menuOpen) == index
		elevateBarButton := state.menuOpen >= 0 || state.menuOverflowOpen
		if elevateBarButton {
			_, panelLayer, _ := state.openMenuLayers()
			canvas.PushLayer(panelLayer)
		}
		if activeAnchor || hovered == id && enabled {
			canvas.Rounded(item.Inset(gfx.All(1)), 5, palette.toolbarHover)
		}
		color := palette.text
		if !enabled {
			color = palette.muted
		}
		smallLabel(canvas, label, gfx.Rect{X: x + 9, Y: itemY, Width: itemWidth - 11, Height: itemHeight}, color, fontSize)
		if enabled {
			canvas.HitWithOptions(id, item, label, gfx.HitOptions{Role: gfx.RoleButton})
			geo := state.menuHoverGeo()
			if canvas.Clicked(id) {
				if activeAnchor {
					if geo.hoverOpenedTopMenu == index {
						geo.hoverOpenedTopMenu = -1
					} else {
						state.closeAllMenuSubmenus()
						state.menuOpen = -1
						geo.hoverOpenedTopMenu = -1
					}
				} else {
					state.selectTopMenu(index)
					geo.hoverOpenedTopMenu = -1
				}
			} else if state.menuOpen >= 0 && !state.menuOverflowOpen && hovered == id && hovered != state.lastMenuHover && !activeAnchor {
				state.selectTopMenu(index)
				geo.hoverOpenedTopMenu = index
			}
		}
		if elevateBarButton {
			canvas.PopLayer()
		}
		x += itemWidth
	}
	state.lastMenuHover = hovered
	menuEndX := x
	if reserve != 0 {
		elevateOverflow := state.menuOpen >= 0 || state.menuOverflowOpen
		if elevateOverflow {
			_, panelLayer, _ := state.openMenuLayers()
			canvas.PushLayer(panelLayer)
		}
		button := gfx.Rect{X: max(leading, menuMaxRight-28), Y: itemY, Width: 25, Height: itemHeight}
		if state.menuOverflowOpen || canvas.Hovered() == menuOverflowID {
			canvas.Rounded(button.Inset(gfx.All(1)), 4, palette.toolbarHover)
		}
		canvas.DrawIcon(rightIcon, button.Inset(gfx.All(5)), palette.text)
		canvas.HitWithOptions(menuOverflowID, button, state.tr("More menus", "更多菜单"), gfx.HitOptions{Role: gfx.RoleButton, Hint: state.tr("Show hidden menus", "显示隐藏菜单")})
		if canvas.Clicked(menuOverflowID) {
			state.menuOpen, state.menuOverflowOpen = -1, !state.menuOverflowOpen
			state.closeAllMenuSubmenus()
		}
		if elevateOverflow {
			canvas.PopLayer()
		}
		menuEndX = max(menuEndX, button.X+button.Width)
	} else {
		state.menuOverflowOpen = false
	}

	if avail := rightControlsStartX - menuEndX; avail >= 150 {
		pad := float32(28)
		if avail < 210 {
			pad = 14
		}
		pillW := min(float32(320), avail-pad)
		minX := menuEndX + pad/2
		maxX := max(minX, rightControlsStartX-pad/2-pillW)
		pillX := min(max((width-pillW)/2, minX), maxX)
		pill := gfx.Rect{X: pillX, Y: itemY, Width: pillW, Height: itemHeight}
		state.paintCommandCenterPill(canvas, pill)
	}

	if showAppButtons {
		const buttonWidth, stride = float32(26), float32(28)
		btnY := (menuHeight - buttonWidth) / 2
		appStartX := usableRight - 6 - (buttonWidth + stride)
		if len(viewItems) > 0 {
			rx := rightControlsStartX
			for _, item := range viewItems {
				b := gfx.Rect{X: rx, Y: btnY, Width: buttonWidth, Height: buttonWidth}
				tint := palette.toolbarInk
				if item.selected {
					tint = palette.accent
				}
				if palette.toolbarButton(canvas, item.id, b, item.icon, item.label, tint, true, item.selected) {
					state.command(item.command)
				}
				if canvas.Hovered() == item.id {
					state.paintToolbarTooltip(canvas, b, item.label, width)
				}
				rx += stride
			}
			canvas.Fill(gfx.Rect{X: appStartX - 5, Y: (menuHeight - 14) / 2, Width: 1, Height: 14}, palette.toolbarSeparator)
		}
		state.paintThemeAndSettingsButtons(canvas, appStartX, btnY, buttonWidth, stride, width)
	}
}

func (state *model) paintWinAppRootMenu(canvas *gfx.Canvas, size gfx.Size, leading float32) (rootPanel gfx.Rect, closed bool) {
	palette := state.palette()
	rootX := leading + 8
	rootW := min(float32(176), max(120, size.Width-rootX-4))
	if rootX+rootW > size.Width-2 {
		rootX = max(2, size.Width-rootW-2)
	}
	const rowH = float32(28)
	visibleCount := 0
	for _, index := range topMenuBarOrder {
		if !menuHidden(index) {
			visibleCount++
		}
	}
	rootH := float32(visibleCount)*rowH + 8
	rootPanel = gfx.Rect{X: rootX, Y: menuHeight, Width: rootW, Height: rootH}
	geo := state.menuHoverGeo()
	geo.rootPanelRect = rootPanel
	geo.openRootTriggerID = gfx.ID{}
	geo.openRootTriggerRect = gfx.Rect{}

	canvas.PushLayer(state.winAppRootLayer())
	canvas.PushOverlayClip(gfx.Rect{Width: size.Width, Height: size.Height})
	state.paintElevatedSurface(canvas, rootPanel, 8)
	canvas.HitWithOptions(winAppMenuPanelID, rootPanel, state.tr("Main Menu", "主菜单"), gfx.HitOptions{Role: gfx.RoleMenu, SkipFocus: true})

	hovered := canvas.Hovered()
	focused := canvas.FocusVisible()
	fontSize := state.interfaceSize(12)
	row := 0
	for _, index := range topMenuBarOrder {
		if menuHidden(index) {
			continue
		}
		item := gfx.Rect{X: rootPanel.X + 4, Y: rootPanel.Y + 4 + float32(row)*rowH, Width: rootPanel.Width - 8, Height: rowH}
		row++
		id := menuScope.At(index)
		enabled := index < len(menuCommands) && len(menuCommands[index]) > 0 && menuCommands[index][0] != ""
		activeAnchor := state.menuOpen >= 0 && menuBarAnchorIndex(state.menuOpen) == index
		hot := hovered == id || focused == id
		if activeAnchor || (hot && enabled) {
			canvas.Rounded(item, 5, palette.hover)
		}
		iconColor := palette.muted
		if !enabled {
			iconColor.Alpha *= 0.45
		} else if activeAnchor {
			iconColor = palette.accent
		} else if hot {
			iconColor = palette.text
		}
		iconY := item.Y + (rowH-14)/2
		canvas.DrawIcon(topMenuIcon(index), gfx.Rect{X: item.X + 8, Y: iconY, Width: 14, Height: 14}, iconColor)
		arrowColor := palette.muted
		if activeAnchor || hot {
			arrowColor = palette.text
		}
		canvas.DrawIcon(rightIcon, gfx.Rect{X: item.X + item.Width - 20, Y: iconY, Width: 14, Height: 14}, arrowColor)
		label := state.preferenceText(menuLabels[index])
		textColor := palette.text
		if !enabled {
			textColor = palette.muted
		}
		smallLabel(canvas, label, gfx.Rect{X: item.X + 30, Y: item.Y, Width: max(20, item.Width-52), Height: item.Height}, textColor, fontSize)
		if activeAnchor {
			geo.openRootTriggerID = id
			geo.openRootTriggerRect = item
		}
		if enabled {
			canvas.HitWithOptions(id, item, label, gfx.HitOptions{Role: gfx.RoleMenuItem, Hint: label})
			if canvas.Clicked(id) {
				if activeAnchor {
					if geo.hoverOpenedTopMenu == index {
						geo.hoverOpenedTopMenu = -1
					} else {
						state.closeAllMenus()
						closed = true
					}
				} else {
					state.selectTopMenu(index)
					state.winAppMenuHadChild = true
					geo.hoverOpenedTopMenu = -1
				}
			}
		}
	}
	canvas.PopOverlayClip()
	canvas.PopLayer()
	return rootPanel, closed
}

func (state *model) paintOpenMenu(canvas *gfx.Canvas, size gfx.Size) {
	state.syncWinAppMenuState()
	palette := state.palette()
	if state.hasBlockingModal() {
		state.closeAllMenus()
		return
	}
	hasOpenSubmenu := state.menuOpen >= 0 && state.menuOpen < len(menuCommands) && !menuHidden(state.menuOpen)
	if !hasOpenSubmenu && !state.winAppMenuOpen {
		geo := state.menuHoverGeo()
		*geo = menuHoverGeometry{hoverOpenedTopMenu: -1}
		return
	}
	dismissLayer, _, _ := state.openMenuLayers()
	leading, trailing := state.titlebarInsets(canvas)
	usableRight := max(leading, size.Width-trailing)
	canvas.SetEscapeTarget(menuDismissID)
	canvas.PushLayer(dismissLayer)
	canvas.HitWithOptions(menuBarDismissID, gfx.Rect{X: leading, Y: 0, Width: max(0, usableRight-leading), Height: menuHeight}, state.preferenceText("Close menu"), gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
	canvas.HitWithOptions(menuDismissID, gfx.Rect{Y: menuHeight, Width: size.Width, Height: max(0, size.Height-menuHeight)}, state.preferenceText("Close menu"), gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
	if canvas.Clicked(menuDismissID) || canvas.Clicked(menuBarDismissID) {
		state.closeAllMenus()
		canvas.PopLayer()
		return
	}
	canvas.PopLayer()

	geo := state.menuHoverGeo()
	geo.inPaintOpenMenu = false
	var rootPanel gfx.Rect
	showSideBySideRoot := state.winAppMenuOpen && (state.menuOpen < 0 || size.Width >= winAppSideBySideMinWidth)
	if showSideBySideRoot {
		var closed bool
		rootPanel, closed = state.paintWinAppRootMenu(canvas, size, leading)
		if closed {
			*geo = menuHoverGeometry{hoverOpenedTopMenu: -1}
			return
		}
	} else {
		geo.rootPanelRect = gfx.Rect{}
		geo.openRootTriggerID = gfx.ID{}
		geo.openRootTriggerRect = gfx.Rect{}
	}
	if state.menuOpen < 0 || state.menuOpen >= len(menuCommands) || menuHidden(state.menuOpen) {
		geo.parentPanelRect = gfx.Rect{}
		geo.subPanelRect = gfx.Rect{}
		geo.subChildPanelRect = gfx.Rect{}
		geo.openFlyoutCmd = ""
		geo.openTriggerID = gfx.ID{}
		geo.openTriggerRect = gfx.Rect{}
		geo.openChildTriggerID = gfx.ID{}
		geo.openChildTriggerRect = gfx.Rect{}
		return
	}
	_, panelLayer, _ := state.openMenuLayers()
	geo.inPaintOpenMenu = true
	geo.surfaceDepth = 0
	geo.parentPanelRect = gfx.Rect{}
	geo.subPanelRect = gfx.Rect{}
	geo.subChildPanelRect = gfx.Rect{}
	geo.openFlyoutCmd = ""
	geo.openTriggerID = gfx.ID{}
	geo.openTriggerRect = gfx.Rect{}
	geo.openChildTriggerID = gfx.ID{}
	geo.openChildTriggerRect = gfx.Rect{}
	defer func() {
		geo.inPaintOpenMenu = false
		if state.menuOpen < 0 {
			return
		}
		if openCmd := state.activeFlyoutParentCommand(); openCmd != "" {
			geo.openFlyoutCmd = openCmd
			geo.openTriggerID = state.menuParentItemID(state.menuOpen, openCmd)
			if rect, ok := canvas.HitBounds(geo.openTriggerID); ok {
				geo.openTriggerRect = rect
			}
			if state.menuOpen == menuIndexTools && openCmd == hashToolsMenu && state.hashMenuOpen {
				algoIdx := min(max(0, state.hashMenuIndex), len(hashAlgorithmCommands)-1)
				geo.openChildTriggerID = productivityScope.At(algoIdx)
				if rect, ok := canvas.HitBounds(geo.openChildTriggerID); ok {
					geo.openChildTriggerRect = rect
				}
			}
		}
	}()
	anchorIndex := menuBarAnchorIndex(state.menuOpen)
	var x float32
	if showSideBySideRoot {
		x = rootPanel.X + rootPanel.Width + 4
	} else if state.effectiveWinHeaderScheme() == "A" {
		x = leading + 8
	} else {
		usableWidth := max(0, usableRight-leading)
		x = state.menuBarItemsStartX(leading, usableWidth)
		for _, index := range topMenuBarOrder {
			if index == anchorIndex {
				break
			}
			if menuHidden(index) {
				continue
			}
			x += canvas.TextWidth(state.preferenceText(menuLabels[index]), state.interfaceSize(11)) + 19
		}
	}
	if state.menuOpen == menuIndexWindow {
		state.paintWindowSubmenu(canvas, size, x)
		return
	}
	if state.menuOpen == menuIndexLanguage {
		state.paintLanguageSubmenu(canvas, size, x)
		return
	}
	if state.menuOpen == menuIndexView {
		state.paintViewMenu(canvas, size, x)
		return
	}
	if state.menuOpen == menuIndexRun {
		state.paintRunSubmenu(canvas, size, x)
		return
	}
	commands := state.menuCommandsFor(state.menuOpen)
	count := 0
	for _, command := range commands {
		if command != "" {
			count++
		}
	}
	parentMenu := submenuParentMenu(state.menuOpen)
	backToAppRoot := parentMenu < 0 && state.winAppMenuOpen && !showSideBySideRoot
	backOffset := float32(0)
	if parentMenu >= 0 || backToAppRoot {
		backOffset = submenuBackRowHeight
	}
	width := float32(218)
	if state.menuOpen == menuIndexFile {
		width = min(310, size.Width-12)
	} else if state.menuOpen == menuIndexEdit {
		width = min(260, size.Width-8)
	} else if state.menuOpen == menuIndexSearch {
		width = 270
	} else if state.menuOpen == menuIndexSelection {
		width = min(280, size.Width-8)
	} else if state.menuOpen == menuIndexEcosystem {
		width = min(260, size.Width-8)
	}
	if x+width > size.Width {
		x = max(2, size.Width-width-2)
	}
	rowHeight := float32(27)
	visible, controls := count, float32(0)
	if state.menuOpen == menuIndexFile {
		rowHeight = fileMenuRowHeight
	}
	available := size.Height - menuHeight - statusHeight - 8 - backOffset
	if state.menuOpen == menuIndexSettings || state.menuOpen == menuIndexTools {
		if (available-8)/float32(count) < 20 {
			available = size.Height - menuHeight - 8 - backOffset
		}
		if (available-8)/float32(count) < 19.5 {
			rowHeight, controls = 21, 44
			visible = min(count, max(1, int((available-controls-8)/rowHeight)))
		} else {
			rowHeight = min(rowHeight, (available-8)/float32(count))
		}
	}
	if state.menuOpen == menuIndexFile && float32(count)*rowHeight+8 > available {
		rowHeight, controls = 20, 44
		visible = min(count, max(1, int((available-controls-8)/rowHeight)))
	}
	if (state.menuOpen == menuIndexEdit || state.menuOpen == menuIndexSearch) && float32(count)*rowHeight+8 > available {
		rowHeight, controls = 24, 44
		visible = min(count, max(1, int((available-controls-8)/rowHeight)))
	}
	if state.menuOpen == menuIndexEdit {
		state.editMenuVisible = visible
		state.editMenuOffset = min(max(0, state.editMenuOffset), count-visible)
	}
	if state.menuOpen == menuIndexFile {
		state.fileMenuVisible = visible
		state.fileMenuOffset = min(max(0, state.fileMenuOffset), count-visible)
	}
	if state.menuOpen == menuIndexSearch {
		state.searchMenuVisible = visible
		state.revealSearchSubmenuParent()
		state.searchMenuOffset = min(max(0, state.searchMenuOffset), count-visible)
	}
	if state.menuOpen == menuIndexSettings {
		state.settingsMenuVisible = visible
		state.settingsMenuOffset = min(max(0, state.settingsMenuOffset), count-visible)
	}
	if state.menuOpen == menuIndexTools {
		state.toolsMenuVisible = visible
		state.toolsMenuOffset = min(max(0, state.toolsMenuOffset), count-visible)
	}
	if state.menuOpen != menuIndexFile && state.menuOpen != menuIndexEdit && state.menuOpen != menuIndexSearch && float32(count)*20 > available {
		available = size.Height - menuHeight - 8 - backOffset
	}
	if state.menuOpen != menuIndexFile && state.menuOpen != menuIndexEdit && state.menuOpen != menuIndexSearch && state.menuOpen != menuIndexSettings && state.menuOpen != menuIndexTools && float32(count)*rowHeight > available {
		minimum := float32(20)
		if state.menuOpen == menuIndexSearch {
			minimum = 16
		}
		rowHeight = max(minimum, available/float32(count))
	}
	canvas.PushLayer(panelLayer)
	canvas.PushOverlayClip(gfx.Rect{Width: size.Width, Height: size.Height})
	height := float32(visible)*rowHeight + controls + backOffset + 8
	panel := gfx.Rect{X: x, Y: menuHeight, Width: width, Height: height}
	state.paintElevatedSurface(canvas, panel, 8)
	if state.menuOpen == menuIndexFile {
		canvas.HitWithOptions(fileMenuPanelID, panel, "File menu", gfx.HitOptions{Role: gfx.RoleMenu})
	} else if state.menuOpen == menuIndexEdit {
		canvas.HitWithOptions(editMenuPanelID, panel, "Edit menu", gfx.HitOptions{Role: gfx.RoleMenu})
	} else if state.menuOpen == menuIndexSearch {
		canvas.HitWithOptions(searchMenuPanelID, panel, "Search menu", gfx.HitOptions{Role: gfx.RoleMenu})
	} else if state.menuOpen == menuIndexSettings {
		canvas.HitWithOptions(settingsMenuPanelID, panel, "Settings menu", gfx.HitOptions{Role: gfx.RoleMenu})
	} else if state.menuOpen == menuIndexTools {
		canvas.HitWithOptions(toolsMenuPanelID, panel, "Tools menu", gfx.HitOptions{Role: gfx.RoleMenu})
	}
	backClicked := false
	if backOffset > 0 {
		backRect := gfx.Rect{X: x + 4, Y: menuHeight + 4, Width: width - 8, Height: submenuBackRowHeight - 2}
		backClicked = state.paintSubmenuBackRow(canvas, backRect, parentMenu)
	}
	if controls > 0 {
		previousID, nextID, noun := editMenuPreviousID, editMenuNextID, "Edit"
		if state.menuOpen == menuIndexFile {
			previousID, nextID, noun = fileMenuPreviousID, fileMenuNextID, "File"
		} else if state.menuOpen == menuIndexSearch {
			previousID, nextID, noun = searchMenuPreviousID, searchMenuNextID, "Search"
		} else if state.menuOpen == menuIndexSettings {
			previousID, nextID, noun = settingsMenuPreviousID, settingsMenuNextID, "Settings"
		} else if state.menuOpen == menuIndexTools {
			previousID, nextID, noun = toolsMenuPreviousID, toolsMenuNextID, "Tools"
		}
		for _, control := range []struct {
			id    gfx.ID
			icon  gfx.Icon
			label string
			y     float32
			step  int
		}{
			{previousID, upIcon, "Previous " + noun + " commands", menuHeight + 4 + backOffset, -1},
			{nextID, downIcon, "Next " + noun + " commands", menuHeight + height - 26, 1},
		} {
			bounds := gfx.Rect{X: x + 4, Y: control.y, Width: width - 8, Height: 22}
			canvas.DrawIcon(control.icon, gfx.Rect{X: bounds.X + bounds.Width/2 - 8, Y: bounds.Y + 3, Width: 16, Height: 16}, palette.muted)
			if hitButton(canvas, control.id, bounds, control.label) {
				switch state.menuOpen {
				case menuIndexFile:
					state.fileMenuOffset = min(max(0, state.fileMenuOffset+control.step), count-visible)
					state.closeFlyoutSubmenusOnly()
				case menuIndexSearch:
					state.searchMenuOffset = min(max(0, state.searchMenuOffset+control.step), count-visible)
					state.closeSearchSubmenus()
					state.closeFlyoutSubmenusOnly()
				case menuIndexSettings:
					state.settingsMenuOffset = min(max(0, state.settingsMenuOffset+control.step), count-visible)
					state.closeFlyoutSubmenusOnly()
				case menuIndexTools:
					state.toolsMenuOffset = min(max(0, state.toolsMenuOffset+control.step), count-visible)
					state.closeFlyoutSubmenusOnly()
				default:
					state.editMenuOffset = min(max(0, state.editMenuOffset+control.step), count-visible)
					state.closeFlyoutSubmenusOnly()
				}
			}
		}
	}
	rows := gfx.Rect{X: x + 4, Y: menuHeight + 4 + backOffset + controls/2, Width: width - 8, Height: float32(visible) * rowHeight}
	if controls > 0 {
		canvas.Clip(rows)
	}
	// Dispatch after declaring rows: closing the menu changes their index basis.
	selected := ""
	menuHot := canvas.Hovered()
	if menuHot.Scope() != menuItemScope {
		menuHot = canvas.FocusVisible()
	}
	activeFlyoutCmd := state.activeFlyoutParentCommand()
	for row := 0; row < visible; row++ {
		index := row
		if state.menuOpen == 0 {
			index = fileVisualIndex(row + state.fileMenuOffset)
		} else if state.menuOpen == 1 {
			index += state.editMenuOffset
		} else if state.menuOpen == 2 {
			index += state.searchMenuOffset
		} else if state.menuOpen == 6 {
			index = settingsVisualIndex(state.settingsMenuOffset + row)
		} else if state.menuOpen == menuIndexTools {
			index += state.toolsMenuOffset
		}
		command := commands[index]
		item := gfx.Rect{X: rows.X, Y: rows.Y + float32(row)*rowHeight, Width: rows.Width, Height: rowHeight}
		id := menuItemScope.At(index)
		if row > 0 && state.menuDividerBefore(state.menuOpen, index) {
			canvas.Fill(gfx.Rect{X: item.X + 8, Y: item.Y, Width: item.Width - 16, Height: 1}, palette.chromeLine)
		}
		rowHighlighted := menuHot == id || (activeFlyoutCmd != "" && command == activeFlyoutCmd)
		if rowHighlighted {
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
		hasSubmenu := ((state.menuOpen == menuIndexTools || state.menuOpen == menuIndexHash) && toolsCommandHasSubmenu(command)) || command == encodingSubmenuCommand || command == languageSubmenuCommand || command == windowSubmenuCommand || command == "Recent Files" || command == "Line Operations" || command == "Insert" || command == "Convert Case" || command == "Comment/Uncomment" || command == "EOL Conversion" || command == "Show Symbol" || command == "Tab" || command == "Fold Level" || command == "Unfold Level" || command == "Sort By" || command == "Blank Operations" || command == "Copy to Clipboard" || command == "On Selection" || command == "Multi-select All" || command == "Multi-select Next" || command == "Auto-Completion" || command == "Sessions" || command == "Bookmark" || command == "Change History" || command == "Jump Up" || command == "Jump Down" || command == "Style All Occurrences of Token" || command == "Style One Token" || command == "Clear Style" || command == "Copy Styled Text" || command == "Close Multiple Documents" || command == "Open Containing Folder" || command == "Selected Text Search" || command == "Character sets" || command == "Open as Encoding..." || command == "Saved Macros" || command == pasteSpecialCommand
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
	if backClicked && parentMenu >= 0 {
		parent := parentMenu
		canvas.AfterPaint(func() {
			state.selectTopMenu(parent)
		})
	} else if backClicked && backToAppRoot {
		anchor := menuBarAnchorIndex(state.menuOpen)
		canvas.AfterPaint(func() {
			state.closeAllMenuSubmenus()
			state.menuOpen = -1
			state.winAppMenuHadChild = false
		})
		canvas.RequestFocus(menuScope.At(anchor))
	} else if selected != "" {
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
		idx := max(0, slices.Index(commands, "Saved Macros"))
		state.paintSavedMacroMenu(canvas, size, x+width, rows.Y+float32(idx)*rowHeight)
	}
	if state.lineMenuOpen && state.menuOpen == 1 {
		state.paintLineMenu(canvas, size, x+width)
	}
	if state.insertDateOpen && state.menuOpen == 1 {
		state.paintInsertDateMenu(canvas, size, x+width)
	}
	if state.hashMenuOpen && (state.menuOpen == menuIndexHash || (state.menuOpen == menuIndexTools && state.productivityMenu == "")) {
		state.paintHashMenu(canvas, size, x, x+width, rows.Y+float32(state.hashMenuIndex)*rowHeight)
	}
	if state.productivityMenu != "" && state.menuOpen == 7 {
		index := slices.Index(commands, state.productivityMenu) - state.toolsMenuOffset
		state.paintProductivityMenu(canvas, size, x, x+width, rows.Y+float32(max(0, index))*rowHeight)
	}
	if state.windowSortMenuOpen && state.menuOpen == 11 {
		state.paintWindowSortMenu(canvas, size, x+width, rows.Y)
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
		targetCmd := "Multi-select Next"
		if state.multiAllMenuOpen {
			targetCmd = "Multi-select All"
		}
		idx := slices.Index(commands, targetCmd)
		if state.menuOpen == menuIndexEdit {
			idx -= state.editMenuOffset
		}
		state.paintMultiSelectMenu(canvas, size, x+width, rows.Y+float32(max(0, idx))*rowHeight)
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
	case logTimelineCommand:
		return state.logTimelineVisible
	case "Monitoring (tail -f)":
		return state.monitors[state.paneDocument(state.activePane)] != nil
	case "Function List":
		return state.functionListVisible
	case "Document List":
		return state.documentListVisible
	case structureOutlineCommand:
		return state.outlineVisible || state.functionListVisible
	case outlinePanelCommand:
		return state.outlineVisible
	case archiveExplorerCommand:
		return state.archiveExplorer.visible
	case markdownPreviewCommand:
		return state.markdownPreviewOpen
	case markdownPreviewOnlyCommand:
		return state.markdownPreviewOnlyActive()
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

func (state *model) paintWindowSubmenu(canvas *gfx.Canvas, size gfx.Size, origin float32) {
	palette := state.palette()
	tabs := state.activeViewTabs()
	count := min(40, len(tabs))
	width := min(float32(300), size.Width-8)
	x := min(origin, size.Width-width-2)
	backOffset := submenuBackRowHeight
	available := size.Height - menuHeight - statusHeight - 8 - backOffset
	fixed := float32(2*25 + 20 + 8)
	visible := count
	controls := float32(0)
	if fixed+float32(count)*23 > available {
		controls = 44
		visible = max(1, int((available-fixed-controls)/23))
	}
	state.windowRecentVisible = visible
	state.windowRecentOffset = min(max(0, state.windowRecentOffset), max(0, count-visible))
	height := fixed + controls + backOffset + float32(visible)*23
	y := menuHeight
	_, panelLayer, _ := state.openMenuLayers()
	canvas.PushLayer(panelLayer)
	canvas.PushOverlayClip(gfx.Rect{Width: size.Width, Height: size.Height})
	state.paintElevatedSurface(canvas, gfx.Rect{X: x, Y: y, Width: width, Height: height}, 8)
	parentMenu := submenuParentMenu(menuIndexWindow)
	backClicked := state.paintSubmenuBackRow(canvas, gfx.Rect{X: x + 4, Y: y + 4, Width: width - 8, Height: submenuBackRowHeight - 2}, parentMenu)
	contentTop := y + 4 + backOffset
	selectedCommand, selectedIndex := "", -1
	for index, command := range []string{"Sort By", "Windows..."} {
		item := gfx.Rect{X: x + 4, Y: contentTop + float32(index)*25, Width: width - 8, Height: 25}
		id := menuItemScope.At(index)
		if canvas.Hovered() == id || canvas.FocusVisible() == id || index == 0 && state.windowSortMenuOpen {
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
	heading := gfx.Rect{X: x + 4, Y: contentTop + 50, Width: width - 8, Height: 20}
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
			{windowRecentPreviousID, upIcon, "Previous windows", contentTop + 70, -1},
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
	rows := gfx.Rect{X: x + 4, Y: contentTop + 70 + controls/2, Width: width - 8, Height: float32(visible) * 23}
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
		if canvas.Hovered() == id || canvas.FocusVisible() == id {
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
	if backClicked && parentMenu >= 0 {
		state.selectTopMenu(parentMenu)
		return
	}
	if selectedCommand != "" {
		state.command(selectedCommand)
	}
	if selectedIndex >= 0 {
		chosen := tabs[selectedIndex]
		state.cancelMacroForCommand()
		state.closeAllMenus()
		state.paneDocs[state.activePane] = chosen
		state.space.Select(state.documentIndex(chosen))
		state.focusEditorOnTabClick(canvas)
	}
	if state.windowSortMenuOpen && state.menuOpen == menuIndexWindow {
		state.paintWindowSortMenu(canvas, size, x+width, contentTop)
	}
}

type indexedLanguageItem struct {
	origIndex  int
	spec       syntax.Language
	moreToggle bool
}

func (state *model) filteredLanguageSubmenuItems() ([]syntax.Language, []indexedLanguageItem) {
	allCommands := state.availableLanguageCommands()
	filterEd := state.ensureLanguageFilter()
	query := strings.ToLower(strings.TrimSpace(filterEd.String()))
	commands := make([]indexedLanguageItem, 0, len(allCommands)+1)
	obscureCount := 0
	for i, spec := range allCommands {
		if query != "" {
			disp := strings.ToLower(state.displayLanguageLabel(spec.Label))
			if !strings.Contains(strings.ToLower(spec.Label), query) &&
				!strings.Contains(disp, query) &&
				!strings.Contains(strings.ToLower(spec.Mode), query) {
				continue
			}
			commands = append(commands, indexedLanguageItem{origIndex: i, spec: spec})
			continue
		}
		if syntax.IsObscureLanguageMode(spec.Mode) && !state.menuSelected(spec.Label) {
			obscureCount++
			if !state.showMoreLanguages {
				continue
			}
		}
		commands = append(commands, indexedLanguageItem{origIndex: i, spec: spec})
	}
	if query == "" && obscureCount > 0 {
		toggleLabel := state.tr("More Languages…", "更多语言…")
		if state.showMoreLanguages {
			toggleLabel = state.tr("Hide Niche Languages", "收起冷门语言")
		}
		commands = append(commands, indexedLanguageItem{
			origIndex:  -1,
			spec:       syntax.Language{Label: toggleLabel},
			moreToggle: true,
		})
	}
	return allCommands, commands
}

func (state *model) languageSubmenuItemCount() int {
	_, items := state.filteredLanguageSubmenuItems()
	return len(items)
}

func (state *model) paintLanguageSubmenu(canvas *gfx.Canvas, size gfx.Size, origin float32) {
	palette := state.palette()
	filterEd := state.ensureLanguageFilter()
	allCommands, commands := state.filteredLanguageSubmenuItems()
	width := min(float32(256), size.Width-8)
	x := min(origin, size.Width-width-4)
	backOffset := submenuBackRowHeight
	const filterH = float32(28)
	available := size.Height - menuHeight - statusHeight - 30 - filterH - backOffset
	rowHeight := float32(22)
	scrolling := float32(len(commands))*rowHeight+8 > available
	visible := len(commands)
	controls := float32(0)
	if scrolling {
		controls = 44
		visible = max(1, int((available-controls-8)/rowHeight))
	}
	state.languageVisible = visible
	if len(commands) == 0 {
		state.languageOffset = 0
	} else {
		state.languageOffset = min(max(0, state.languageOffset), max(0, len(commands)-visible))
	}
	rowsShown := visible
	if len(commands) == 0 {
		rowsShown = 1
	}
	height := float32(rowsShown+1)*rowHeight + controls + filterH + backOffset + 8
	y := menuHeight
	_, panelLayer, _ := state.openMenuLayers()
	canvas.PushLayer(panelLayer)
	canvas.PushOverlayClip(gfx.Rect{Width: size.Width, Height: size.Height})
	panel := gfx.Rect{X: x, Y: y, Width: width, Height: height}
	state.paintElevatedSurface(canvas, panel, 8)
	canvas.HitWithOptions(languagePanelID, panel, state.preferenceText("Languages"), gfx.HitOptions{Role: gfx.RoleMenu})

	parentMenu := submenuParentMenu(menuIndexLanguage)
	backClicked := state.paintSubmenuBackRow(canvas, gfx.Rect{X: x + 4, Y: y + 4, Width: width - 8, Height: submenuBackRowHeight - 2}, parentMenu)
	contentTop := y + 4 + backOffset

	inputTheme := state.uiTheme()
	inputTheme.Metrics.ControlHeight, inputTheme.Metrics.FontSizeM, inputTheme.Metrics.RadiusControl = 24, 11, 5
	inputTheme.Border, inputTheme.Ring = palette.border, palette.accent
	components.PaintInput(canvas, inputTheme, gfx.Rect{X: x + 6, Y: contentTop, Width: width - 12, Height: 24}, components.InputSnapshot{
		ID: languageFilterID, Label: state.tr("Filter languages", "筛选语言"), Placeholder: state.tr("Search language...", "搜索语言…"), Value: filterEd.String(), PlatformEditing: canvas.Focused() == languageFilterID,
	})

	manager := gfx.Rect{X: x + 4, Y: contentTop + filterH, Width: width - 8, Height: rowHeight}
	if canvas.Hovered() == udlManagerID {
		canvas.Rounded(manager, 5, palette.hover)
	}
	managerLabel := state.tr(udlManagerCommand, "用户自定义语言…")
	smallLabel(canvas, managerLabel, manager.Inset(gfx.Insets{Left: 9}), palette.text, 11)
	canvas.HitWithOptions(udlManagerID, manager, managerLabel, gfx.HitOptions{Role: gfx.RoleMenuItem})
	udlClicked := canvas.Clicked(udlManagerID)
	if scrolling {
		for _, control := range []struct {
			id    gfx.ID
			icon  gfx.Icon
			label string
			y     float32
			step  int
		}{
			{languagePrevID, upIcon, state.preferenceText("Previous languages"), contentTop + filterH + rowHeight, -1},
			{languageNextID, downIcon, state.preferenceText("Next languages"), y + height - 26, 1},
		} {
			bounds := gfx.Rect{X: x + 4, Y: control.y, Width: width - 8, Height: 22}
			if canvas.Hovered() == control.id {
				canvas.Fill(bounds, palette.hover)
			}
			canvas.DrawIcon(control.icon, gfx.Rect{X: bounds.X + bounds.Width/2 - 8, Y: bounds.Y + 3, Width: 16, Height: 16}, palette.muted)
			canvas.HitWithOptions(control.id, bounds, control.label, gfx.HitOptions{Role: gfx.RoleMenuItem})
			if canvas.Clicked(control.id) {
				state.languageOffset = min(max(0, state.languageOffset+control.step), max(0, len(commands)-visible))
			}
		}
	}
	selected := -1
	if len(commands) == 0 {
		emptyItem := gfx.Rect{X: x + 4, Y: contentTop + filterH + rowHeight, Width: width - 8, Height: rowHeight}
		smallLabel(canvas, state.tr("No matching languages", "无匹配语言"), emptyItem.Inset(gfx.Insets{Left: 9}), palette.muted, 11)
	} else {
		for row := range visible {
			entry := commands[state.languageOffset+row]
			spec := entry.spec
			item := gfx.Rect{X: x + 4, Y: contentTop + filterH + controls/2 + float32(row+1)*rowHeight, Width: width - 8, Height: rowHeight}
			if entry.moreToggle {
				if canvas.Hovered() == languageMoreToggleID {
					canvas.Rounded(item, 5, palette.hover)
				}
				smallLabel(canvas, spec.Label, gfx.Rect{X: item.X + 26, Y: item.Y, Width: item.Width - 32, Height: item.Height}, palette.muted, 11)
				canvas.HitWithOptions(languageMoreToggleID, item, spec.Label, gfx.HitOptions{Role: gfx.RoleMenuItem})
				if canvas.Clicked(languageMoreToggleID) {
					state.showMoreLanguages = !state.showMoreLanguages
					state.invalidator.Invalidate()
				}
				continue
			}
			id := menuItemScope.At(entry.origIndex)
			if canvas.Hovered() == id {
				canvas.Rounded(item, 5, palette.hover)
			}
			checked := state.menuSelected(spec.Label)
			if checked {
				canvas.DrawIcon(checkIcon, gfx.Rect{X: item.X + 5, Y: item.Y + 4, Width: 14, Height: 14}, palette.accent)
			}
			display := state.displayLanguageLabel(spec.Label)
			label := canvas.FitLine(display, 11, gfx.WeightRegular, item.Width-36)
			smallLabel(canvas, label, gfx.Rect{X: item.X + 26, Y: item.Y, Width: item.Width - 32, Height: item.Height}, palette.text, 11)
			canvas.HitWithOptions(id, item, spec.Label, gfx.HitOptions{Role: gfx.RoleMenuItem, Checked: checked, Hint: display})
			if canvas.Clicked(id) {
				selected = entry.origIndex
			}
		}
	}
	canvas.PopOverlayClip()
	canvas.PopLayer()
	if backClicked && parentMenu >= 0 {
		state.selectTopMenu(parentMenu)
		return
	}
	if udlClicked {
		state.command(udlManagerCommand)
		return
	}
	if selected >= 0 {
		if state.languageFilter != nil {
			state.languageFilter = text.NewEditor("")
		}
		state.command(allCommands[selected].Label)
	}
}

func (state *model) paintRunSubmenu(canvas *gfx.Canvas, size gfx.Size, origin float32) {
	palette := state.palette()
	count := len(state.namedRuns) + 2
	width := min(float32(290), size.Width-8)
	x := min(origin, size.Width-width-2)
	backOffset := submenuBackRowHeight
	available := size.Height - menuHeight - statusHeight - 8 - backOffset
	rowHeight, controls, visible := float32(24), float32(0), count
	if float32(count)*rowHeight+8 > available {
		controls = 44
		visible = max(1, int((available-controls-8)/rowHeight))
	}
	state.runMenuVisible = visible
	state.runMenuOffset = min(max(0, state.runMenuOffset), max(0, count-visible))
	height := float32(visible)*rowHeight + controls + backOffset + 8
	y := menuHeight
	_, panelLayer, _ := state.openMenuLayers()
	canvas.PushLayer(panelLayer)
	canvas.PushOverlayClip(gfx.Rect{Width: size.Width, Height: size.Height})
	panel := gfx.Rect{X: x, Y: y, Width: width, Height: height}
	state.paintElevatedSurface(canvas, panel, 8)
	canvas.HitWithOptions(runMenuPanelID, panel, "Run menu", gfx.HitOptions{Role: gfx.RoleMenu})
	parentMenu := submenuParentMenu(menuIndexRun)
	backClicked := state.paintSubmenuBackRow(canvas, gfx.Rect{X: x + 4, Y: y + 4, Width: width - 8, Height: submenuBackRowHeight - 2}, parentMenu)
	contentTop := y + 4 + backOffset
	if controls > 0 {
		for _, control := range []struct {
			id    gfx.ID
			icon  gfx.Icon
			label string
			y     float32
			step  int
		}{
			{runMenuPreviousID, upIcon, "Previous Run commands", contentTop, -1},
			{runMenuNextID, downIcon, "Next Run commands", y + height - 26, 1},
		} {
			bounds := gfx.Rect{X: x + 4, Y: control.y, Width: width - 8, Height: 22}
			canvas.DrawIcon(control.icon, gfx.Rect{X: bounds.X + bounds.Width/2 - 8, Y: bounds.Y + 3, Width: 16, Height: 16}, palette.muted)
			if hitButton(canvas, control.id, bounds, control.label) {
				state.runMenuOffset = min(max(0, state.runMenuOffset+control.step), count-visible)
			}
		}
	}
	rows := gfx.Rect{X: x + 4, Y: contentTop + controls/2, Width: width - 8, Height: float32(visible) * rowHeight}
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
		} else if canvas.Hovered() == id || canvas.FocusVisible() == id {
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
	if backClicked && parentMenu >= 0 {
		state.selectTopMenu(parentMenu)
		return
	}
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
