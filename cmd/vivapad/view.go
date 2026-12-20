package main

import (
	"runtime"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

var (
	toolbarContextModeID = tree.ID(page, "toolbar-context-mode")
	toolbarCompareID     = tree.ID(page, "toolbar-compare")
	toolbarPipelineID    = tree.ID(page, "toolbar-pipeline")
	winAppMenuButtonID   = tree.ID(page, "win-app-menu-button")
	winAppMenuPanelID    = tree.ID(page, "win-app-menu-panel")
)

var menuLabels = defaultMenuLabels()

// topMenuBarOrder defines the streamlined 7 top-level menus shown in the menu bar:
// File / Edit / Selection / Search / View / Tools / Help.
// Encoding (4), Language (5), Settings (6), Macro (8), Run (9), Window (11),
// Hash (14), and Extensions & Ecosystem (15) remain accessible as nested submenus
// under File, View, and Tools while preserving every existing command ID and user keybinding.
var topMenuBarOrder = [...]int{
	menuIndexFile,
	menuIndexEdit,
	menuIndexSelection,
	menuIndexSearch,
	menuIndexView,
	menuIndexTools,
	menuIndexHelp,
}

var menuCommands = defaultMenuCommands(runtime.GOOS)

func fileMenuCount() int {
	for index, command := range menuCommands[0] {
		if command == "" {
			return index
		}
	}
	return len(menuCommands[0])
}

const (
	menuHeight        float32 = 36
	fileMenuRowHeight float32 = 24
	toolbarHeight     float32 = 38
	tabHeight         float32 = 34
	statusHeight      float32 = 26
	searchHeight      float32 = 90
	goToHeight        float32 = 42
)

func resultPaneHeight(windowHeight float32) float32 {
	return min(180, max(120, windowHeight*0.35))
}

func (state *model) activeResultPaneHeight(windowHeight float32) float32 {
	if state.resultCustomHeight <= 0 {
		if state.searchOpen && state.fileResultsVisible() {
			return min(144, max(108, windowHeight*0.26))
		}
		return resultPaneHeight(windowHeight)
	}
	return min(max(110, state.resultCustomHeight), max(120, windowHeight*0.65))
}

func customTitlebarHeightFor(state *model, nativeLaunch bool) float32 {
	if state != nil && state.usesNativeMenuBar() || (nativeLaunch && runtime.GOOS == "darwin") {
		return tabHeight
	}
	return menuHeight
}

func (state *model) windowControlsStyle() app.WindowControlsStyle {
	palette := state.effectivePalette()
	return app.WindowControlsStyle{
		Foreground:      palette.text,
		Hover:           palette.toolbarHover,
		Pressed:         palette.selectedRow,
		Close:           gfx.Color{Red: 0.91, Green: 0.07, Blue: 0.14, Alpha: 1},
		CloseForeground: gfx.Color{Red: 1, Green: 1, Blue: 1, Alpha: 1},
		Minimize:        state.tr("Minimize", "最小化"),
		Maximize:        state.tr("Maximize", "最大化"),
		Restore:         state.tr("Restore", "还原"),
		CloseName:       state.tr("Close", "关闭"),
	}
}

func (state *model) titlebarInsets(canvas *gfx.Canvas) (leading, trailing float32) {
	if state != nil && state.fullscreen {
		return 0, 0
	}
	if state != nil && state.testTitlebarInsets != nil {
		return state.testTitlebarInsets[0], state.testTitlebarInsets[1]
	}
	return canvas.TitlebarInsets()
}

func (state *model) usesNativeMenuBar() bool {
	return state != nil && state.nativeMenuBar
}

const (
	headerLayoutCompactCommand = "Header Layout: Compact Tabs"
	headerLayoutMinimalCommand = "Header Layout: Minimal Menu"
)

func (state *model) effectiveWinHeaderScheme() string {
	if state != nil && (state.winHeaderScheme == "B" || state.winHeaderScheme == "b") {
		return "B"
	}
	return "A"
}

func (state *model) setWinHeaderScheme(scheme string) {
	if state == nil {
		return
	}
	target := "A"
	if scheme == "B" || scheme == "b" {
		target = "B"
	}
	state.winHeaderScheme = target
	state.closeAllMenus()
	state.tabPicker.open = false
	state.saveGeneralPreferences()
	state.invalidator.Invalidate()
}

func (state *model) headerLayoutCommand(command string) bool {
	var target string
	switch command {
	case headerLayoutCompactCommand:
		target = "A"
	case headerLayoutMinimalCommand:
		target = "B"
	default:
		return false
	}
	state.setWinHeaderScheme(target)
	if !state.preferencesOpen {
		state.requestEditorCommandFocus()
	}
	return true
}

func (state *model) syncWinAppMenuState() {
	if state == nil {
		return
	}
	if state.usesNativeMenuBar() || state.effectiveWinHeaderScheme() != "A" || state.fullscreen || state.distractionFree || state.postIt.active {
		state.winAppMenuOpen = false
		state.winAppMenuHadChild = false
		return
	}
	if state.menuOpen >= 0 && state.winAppMenuOpen {
		state.winAppMenuHadChild = true
	} else if state.winAppMenuOpen && state.winAppMenuHadChild && state.menuOpen < 0 {
		state.winAppMenuOpen = false
		state.winAppMenuHadChild = false
	}
}

func (state *model) winSchemeATitleTabs() bool {
	return state != nil && !state.usesNativeMenuBar() && state.effectiveWinHeaderScheme() == "A" &&
		!state.fullscreen && !state.distractionFree && !state.postIt.active
}

func (state *model) tabsInTitlebar() bool {
	if state == nil || state.fullscreen || state.distractionFree || state.postIt.active {
		return false
	}
	return state.usesNativeMenuBar() || state.effectiveWinHeaderScheme() == "A"
}

func (state *model) tabStripHeight() float32 {
	if state.winSchemeATitleTabs() {
		return menuHeight
	}
	return tabHeight
}

func (state *model) toolbarTopY() float32 {
	if state.tabsInTitlebar() {
		return state.tabStripHeight()
	}
	return state.menuBarHeight()
}

func (state *model) tabBarTopY() float32 {
	if state != nil && (state.fullscreen || state.tabsInTitlebar()) {
		return 0
	}
	if state.usesNativeMenuBar() {
		return state.menuBarHeight() + toolbarHeight
	}
	return state.menuBarHeight()
}

func (state *model) topChromeHeight() float32 {
	if state == nil || state.distractionFree {
		return 0
	}
	if state.fullscreen || state.postIt.active {
		return tabHeight
	}
	if state.usesNativeMenuBar() {
		return tabHeight + toolbarHeight
	}
	if state.effectiveWinHeaderScheme() == "A" {
		return menuHeight + toolbarHeight
	}
	return state.menuBarHeight() + tabHeight
}

func (state *model) menuBarHeight() float32 {
	if state.usesNativeMenuBar() {
		return 0
	}
	return menuHeight
}

func (state *model) paint(canvas *gfx.Canvas, size gfx.Size) {
	state.paintFrame++
	state.pruneBackgroundDocCaches()
	state.syncWinAppMenuState()
	palette := state.palette()
	if job := state.largeEnd; job != nil && (state.space.Current() != job.doc || state.activePane != job.pane) {
		state.cancelLargeEnd()
	}
	window := gfx.Rect{Width: size.Width, Height: size.Height}
	canvas.Fill(window, palette.editorBackground)
	postIt := state.postIt.active
	if !state.distractionFree && !postIt {
		if state.tabsInTitlebar() {
			state.paintTabs(canvas, size.Width)
			if !state.fullscreen {
				state.paintToolbar(canvas, size.Width)
			}
		} else if state.usesNativeMenuBar() {
			if !state.fullscreen {
				state.paintToolbar(canvas, size.Width)
			}
			state.paintTabs(canvas, size.Width)
		} else {
			if !state.fullscreen {
				state.paintMenuBar(canvas, size.Width)
			}
			state.paintTabs(canvas, size.Width)
		}
	}
	if state.incrementOpen && state.space.Current().LargeFile() != nil {
		state.closeIncrementalSearch()
		state.requestIncrementalReturnFocus()
		state.notice = "Incremental search is unavailable for large files; use Find"
	}
	if postIt {
		leading, trailing := state.titlebarInsets(canvas)
		restoreW := min(float32(30), max(0, size.Width-leading-trailing))
		restoreX := max(leading, size.Width-trailing-restoreW)
		canvas.Fill(gfx.Rect{Width: size.Width, Height: tabHeight}, palette.tabs)
		if state.customTitlebar && !state.fullscreen {
			canvas.MoveRegion(gfx.Rect{Y: 0, Width: restoreX, Height: tabHeight})
		}
		bounds := gfx.Rect{X: restoreX, Width: restoreW, Height: tabHeight}
		canvas.Border(bounds, 1, palette.border, palette.tabs)
		canvas.DrawIcon(fullscreenRestoreIcon, bounds.Inset(gfx.All(6)), palette.text)
		hint := state.postIt.failure
		if hint == "" {
			hint = state.tr("Exit Post-It (F12)", "退出便签模式 (F12)")
		}
		canvas.HitWithOptions(postItRestoreID, bounds, state.tr("Exit Post-It", "退出便签模式"), gfx.HitOptions{Role: gfx.RoleButton, Hint: hint, Disabled: state.postIt.pending})
		if !state.postIt.pending && canvas.Clicked(postItRestoreID) {
			state.deferActionOnce(canvas, "cmd:"+postItCommand, func() {
				state.command(postItCommand)
			})
		}
	} else if state.fullscreen {
		bounds := gfx.Rect{X: size.Width - 30, Width: 30, Height: tabHeight}
		canvas.Border(bounds, 1, palette.border, palette.tabs)
		canvas.DrawIcon(fullscreenRestoreIcon, bounds.Inset(gfx.All(6)), palette.text)
		label := state.tr("Exit full screen", "退出全屏")
		if state.distractionFree {
			label = state.tr("Exit Distraction Free Mode", "退出专注模式")
		}
		canvas.HitWithOptions(fullscreenRestoreID, bounds, label, gfx.HitOptions{Role: gfx.RoleButton, Hint: state.tr("Restore window", "恢复窗口")})
		if canvas.Clicked(fullscreenRestoreID) {
			cmd := state.fullscreenExitCommand()
			state.deferActionOnce(canvas, "cmd:"+cmd, func() {
				state.command(cmd)
			})
		}
	}

	status := statusHeight
	if state.distractionFree || postIt {
		status = 0
	}
	crashBannerH := float32(0)
	if state.crashBannerActive(postIt) {
		crashBannerH = crashBannerHeight
	}
	panelWidth := state.folderPanelWidth(size.Width)
	mapWidth := state.documentMapWidth(size.Width)
	top := state.topChromeHeight()
	if state.distractionFree {
		panelWidth, mapWidth = 0, 0
	}
	if doc := state.nextExternalChange(); doc != nil {
		state.paintExternalBar(canvas, gfx.Rect{Y: top, Width: size.Width, Height: externalBarHeight}, doc)
		top += externalBarHeight
	}
	if state.hexOffer != nil {
		state.paintHexOfferBar(canvas, gfx.Rect{Y: top, Width: size.Width, Height: externalBarHeight})
		top += externalBarHeight
	}
	bottom := size.Height - status - crashBannerH
	bottomDocks := state.activeBottomDocks()
	activeDock := state.resolvedBottomDock()
	dockSwitcherH := float32(0)
	if len(bottomDocks) > 1 {
		dockSwitcherH = 26
	}
	dockBodyH := float32(0)
	switch activeDock {
	case "results":
		dockBodyH = state.activeResultPaneHeight(size.Height)
	case "logfilter":
		dockBodyH = state.logFilterPanelHeight(size.Height)
	case "pipeline":
		dockBodyH = state.pipelinePanelHeight(size.Height)
	}
	searchPanelH := float32(0)
	if state.searchOpen {
		searchPanelH = state.searchPanelHeight()
	} else if state.goToOpen {
		searchPanelH = goToHeight
	} else if state.incrementOpen {
		searchPanelH = state.incrementalHeight(size.Width)
	}
	if dockBodyH > 0 {
		maxDockH := bottom - dockSwitcherH - searchPanelH - top - 64
		if maxDockH < dockBodyH {
			dockBodyH = max(56, maxDockH)
		}
	}
	bottom -= dockSwitcherH + dockBodyH + searchPanelH
	if state.incrementOpen {
		current := state.space.Current()
		if state.incrementDocument != current || state.incrementValue != current.Editor.String() {
			state.findIncremental(false, false)
		}
	}
	editorBounds := gfx.Rect{X: panelWidth, Y: top, Width: size.Width - panelWidth - mapWidth, Height: max(0, bottom-top)}
	if panelWidth > 0 {
		leftBounds := gfx.Rect{Y: editorBounds.Y, Width: panelWidth, Height: editorBounds.Height}
		if count := state.leftDockCount(); count > 1 {
			state.paintLeftDockTabs(canvas, gfx.Rect{Y: leftBounds.Y, Width: leftBounds.Width, Height: 32})
			leftBounds.Y, leftBounds.Height = leftBounds.Y+32, leftBounds.Height-32
		}
		switch state.activeDock() {
		case "functions":
			state.paintFunctionPanel(canvas, leftBounds)
		case "documents":
			state.paintDocumentList(canvas, leftBounds)
		case "characters":
			state.paintCharacterPanel(canvas, leftBounds)
		case "projects":
			state.paintProjectPanel(canvas, leftBounds)
		case "outline":
			state.paintOutlinePanel(canvas, leftBounds)
		case "archive":
			state.paintArchivePanel(canvas, leftBounds)
		default:
			state.paintFolderPanel(canvas, leftBounds)
		}
	}
	if state.distractionFree {
		state.clearComparison()
		padding := editorBounds.Width / 4
		editorBounds.X, editorBounds.Width = padding, editorBounds.Width-2*padding
		state.paintPane(canvas, editorBounds, state.activePane, state.paneDocument(state.activePane))
	} else {
		state.paintEditor(canvas, editorBounds)
	}
	if panelWidth > 0 {
		dockSplitter := gfx.Rect{X: panelWidth - 3, Y: editorBounds.Y, Width: 6, Height: editorBounds.Height}
		if canvas.Hovered() == leftDockSplitterID || state.leftDockResizing {
			canvas.Fill(gfx.Rect{X: panelWidth - 1, Y: editorBounds.Y, Width: 2, Height: editorBounds.Height}, palette.accent)
		}
		canvas.HitWithOptions(leftDockSplitterID, dockSplitter, "Resize workspace panel", gfx.HitOptions{Role: gfx.RoleSlider, Cursor: gfx.PointerCursorResizeHorizontal, SkipFocus: true})
	}
	if !state.distractionFree && (state.documentMapVisible || state.logTimelineVisible) {
		state.paintDocumentMap(canvas, gfx.Rect{X: size.Width - mapWidth, Y: editorBounds.Y, Width: mapWidth, Height: editorBounds.Height}, editorBounds.Height)
	}
	if state.searchOpen {
		state.paintSearch(canvas, size.Width, bottom)
	} else if state.goToOpen {
		state.paintGoTo(canvas, size.Width, bottom)
	} else if state.incrementOpen {
		state.paintIncrementalSearch(canvas, size.Width, bottom)
	}
	if dockBodyH > 0 {
		dockTop := size.Height - status - crashBannerH - dockBodyH - dockSwitcherH
		if dockSwitcherH > 0 {
			state.paintBottomDockSwitcher(canvas, size.Width, dockTop, bottomDocks, activeDock)
			dockTop += dockSwitcherH
		}
		switch activeDock {
		case "results":
			state.paintFileResults(canvas, size.Width, dockTop, dockBodyH)
		case "logfilter":
			state.paintLogFilterPanel(canvas, size.Width, dockTop, dockBodyH)
		case "pipeline":
			state.paintPipelinePanel(canvas, size.Width, dockTop, dockBodyH)
		}
	}
	if crashBannerH > 0 {
		state.paintCrashBanner(canvas, size.Width, size.Height-status-crashBannerH)
	}
	if !state.distractionFree && !postIt {
		state.paintStatus(canvas, size.Width, size.Height-statusHeight)
	}
	if state.provisional.doc == nil || state.wordCompletion == nil || state.wordCompletion.doc != state.provisional.doc {
		state.paintWordCompletionPopup(canvas, size)
	}
	state.paintCalltip(canvas, size)
	state.checkMacroSource()
	if state.markDialogOpen {
		state.paintMarkDialog(canvas, size)
	}
	if state.filesDialogOpen {
		state.paintFilesDialog(canvas, size)
	}
	if state.byteRangeOpen {
		state.paintByteRangeDialog(canvas, size)
	}
	state.paintStatusPopup(canvas, size)
	state.paintTabOverflowPicker(canvas, size)
	if state.usesNativeMenuBar() {
		state.closeAllMenus()
		// Tab clicks and numbered shortcuts can switch documents outside command().
		if state.application != nil && state.markdownMenuEnabled != state.canShowMarkdownPreview(state.space.Current()) {
			state.deferActionOnce(canvas, "markdown-preview-menu", state.syncNativeMenuBar)
		}
	} else {
		if !state.fullscreen && !postIt {
			state.paintOpenMenu(canvas, size)
		}
		if !postIt && state.menuOverflowOpen {
			state.paintOverflowMenu(canvas, size)
		}
	}
	if !state.pendingMenuFocus.IsZero() {
		target := state.pendingMenuFocus
		state.pendingMenuFocus = gfx.ID{}
		if _, ok := canvas.HitBounds(target); ok {
			canvas.RequestFocus(target)
		}
	}
	if state.replaceConfirmOpen {
		state.paintReplaceConfirm(canvas, size)
	}
	if state.largeReplaceConfirmOpen {
		state.paintLargeReplaceConfirm(canvas, size)
	}
	if state.pendingClose >= 0 {
		state.paintCloseDialog(canvas, size)
	}
	if state.pendingReload >= 0 {
		state.paintReloadDialog(canvas, size)
	}
	state.paintOverlayDialog(canvas, size)
	if state.renameDoc != nil || state.renamePlan != nil {
		state.paintRenameDialog(canvas, size)
	}
	if state.pendingTrash != nil {
		state.paintTrashDialog(canvas, size)
	}
	if state.dateTimeDialogOpen {
		state.paintDateTimeDialog(canvas, size)
	}
	if state.macroSaveOpen || state.macroRunOpen {
		state.paintMacroDialog(canvas, size)
	}
	if state.hashDialogOpen {
		state.paintHashDialog(canvas, size)
	}
	if state.windowsDialogOpen {
		state.paintWindowsDialog(canvas, size)
	}
	if state.summaryOpen {
		state.paintSummary(canvas, size)
	}
	if state.helpMode != noHelp {
		state.paintHelp(canvas, size)
	}
	if state.feedback.open {
		state.paintFeedbackDialog(canvas, size)
	}
	if state.onboarding.open {
		state.paintOnboardingDialog(canvas, size)
	}
	state.paintLogMergeDialog(canvas, size)
	state.paintSharePackDialog(canvas, size)
	if state.webSearchOpen {
		state.paintWebSearchSettings(canvas, size)
	}
	if state.runDialogOpen {
		state.paintRunDialog(canvas, size)
	}
	if state.preferencesOpen {
		state.paintPreferencesDialog(canvas, size)
	}
	if state.extensions != nil && state.extensions.open {
		state.paintExtensionsDialog(canvas, size)
	}
	if state.localHistoryUI != nil && state.localHistoryUI.open {
		state.paintLocalHistoryDialog(canvas, size)
	}
	if state.draftTrashUI != nil && state.draftTrashUI.open {
		state.paintDraftTrashDialog(canvas, size)
	}
	if state.timeSliceUI != nil && state.timeSliceUI.open {
		state.paintTimeSliceDialog(canvas, size)
	}
	if state.clipboardRingUI != nil && state.clipboardRingUI.open {
		state.paintClipboardRingDialog(canvas, size)
	}
	if state.snippetsUI != nil && state.snippetsUI.open {
		state.paintSnippetsDialog(canvas, size)
	}
	if state.columnDialogOpen {
		state.paintColumnDialog(canvas, size)
	}
	if state.saveSessionOptionsOpen {
		state.paintSaveSessionOptions(canvas, size)
	}
	if state.mapper != nil {
		state.paintShortcutMapper(canvas, size)
	}
	if state.m5 != nil {
		state.paintM5Dialog(canvas, size)
	}
	if state.batchConvert != nil {
		state.paintBatchConvert(canvas, size)
	}
	if state.nppImport != nil {
		state.paintNPPImport(canvas, size)
	}
	if state.hexView != nil {
		state.paintHexView(canvas, size)
	}
	state.paintAutomaticUpdatePrompt(canvas, size)
	state.paintCommandPalette(canvas, size)
	state.paintToast(canvas, size, status)
	state.paintEditorContextMenu(canvas, size)
	state.paintTabContextMenu(canvas, size)
	state.paintFolderContextMenu(canvas, size)
	state.paintSearchAssistOverlay(canvas, size)
	state.paintPendingFocusSettlements(canvas)
}

func smallLabel(canvas *gfx.Canvas, value string, bounds gfx.Rect, color gfx.Color, size float32) {
	canvas.Label(value, bounds, gfx.TextStyle{Size: size, Color: color})
}

func hitButton(canvas *gfx.Canvas, id gfx.ID, bounds gfx.Rect, label string) bool {
	canvas.HitWithOptions(id, bounds, label, gfx.HitOptions{Role: gfx.RoleButton})
	return canvas.Clicked(id)
}

func (palette *themePalette) toolbarButton(canvas *gfx.Canvas, id gfx.ID, bounds gfx.Rect, icon gfx.Icon, name string, tint gfx.Color, enabled, selected bool) bool {
	if selected {
		canvas.Rounded(bounds, 6, palette.toolbarSelected)
	}
	if enabled && canvas.Hovered() == id {
		canvas.Rounded(bounds, 6, palette.toolbarHover)
	}
	if enabled && canvas.Pressed() == id {
		canvas.Rounded(bounds, 6, palette.toolbarPressed)
	}
	if enabled && canvas.FocusVisible() == id {
		canvas.RoundedBorder(bounds, 6, 1, palette.toolbarFocus, gfx.Color{})
	}
	iconBounds := centeredIconBounds(bounds, 15)
	canvas.DrawIcon(icon, iconBounds, tint)
	canvas.HitWithOptions(id, bounds, name, gfx.HitOptions{Role: gfx.RoleButton, Disabled: !enabled, Selected: selected, Hint: name})
	return enabled && canvas.Clicked(id)
}

func (palette *themePalette) toolbarTint(enabled bool) gfx.Color {
	if !enabled {
		return palette.toolbarDisabled
	}
	return palette.toolbarInk
}
