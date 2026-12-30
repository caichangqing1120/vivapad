package main

import (
	"slices"

	"github.com/vivaui/viva/app"
	"vivapad/internal/crashguard"
	"vivapad/internal/document"
	"vivapad/internal/external"
	"vivapad/internal/macro"
	"vivapad/internal/workbench"
)

// submenuBridgeTargets maps top-level submenu bridge labels to their target
// menu bar index without canceling IME composition or macro focus.
var submenuBridgeTargets = map[string]int{
	encodingSubmenuCommand: menuIndexEncoding,
	languageSubmenuCommand: menuIndexLanguage,
	settingsSubmenuCommand: menuIndexSettings,
	macroSubmenuCommand:    menuIndexMacro,
	runSubmenuCommand:      menuIndexRun,
	windowSubmenuCommand:   menuIndexWindow,
}

// largePreeditCancelCommands cancel an active large-file IME preedit instead of
// mutating the provisional buffer.
var largePreeditCancelCommands = map[string]bool{
	"Undo":  true,
	"Redo":  true,
	"Cut":   true,
	"Paste": true,
}

// changeHistoryNoticeCommands own their status notice so bookmark sync does not
// overwrite success, refusal, or unavailable messages.
var changeHistoryNoticeCommands = map[string]bool{
	"Clear Change History":      true,
	"Next Change":               true,
	"Previous Change":           true,
	"Change History":            true,
	"Change History: Margin":    true,
	"Change History: Indicator": true,
	"Change History: Both":      true,
	"Change History: Off":       true,
}

func (state *model) resolveCommandSpec(command string) (string, workbench.CommandSpec, bool) {
	spec, ok := state.ensureWorkbench().Spec(command)
	if !ok {
		return command, workbench.CommandSpec{}, false
	}
	if spec.Label != "" {
		return spec.Label, spec, true
	}
	return command, spec, true
}

func (state *model) commandMutatesText(dispatchCmd string, spec workbench.CommandSpec, hasSpec bool) bool {
	if hasSpec {
		return spec.Flags.Has(workbench.MutatesText)
	}
	return state.textMutation(dispatchCmd)
}

func (state *model) commandRequiresWritable(dispatchCmd string, spec workbench.CommandSpec, hasSpec bool) bool {
	if hasSpec {
		return spec.Flags.EffectiveRequiresWritable()
	}
	return state.textMutation(dispatchCmd)
}

func (state *model) commandSupportsLargeFile(dispatchCmd string, spec workbench.CommandSpec, hasSpec bool) bool {
	if hasSpec {
		return spec.Flags.Has(workbench.SupportsLargeFile)
	}
	return !state.textMutation(dispatchCmd)
}

func (state *model) commandCancelsIME(dispatchCmd string, spec workbench.CommandSpec, hasSpec bool) bool {
	if hasSpec {
		return spec.Flags.Has(workbench.CancelsIME)
	}
	checksComposition := dispatchCmd == copyRedactedCommand || dispatchCmd == "Replace All in Open Documents" ||
		dispatchCmd == "Next Search Result" || dispatchCmd == "Previous Search Result" ||
		isCompletionCommand(dispatchCmd) || dispatchCmd == "Auto-Completion" ||
		dispatchCmd == webSearchCommand || isCalltipCommand(dispatchCmd) ||
		dispatchCmd == pasteSpecialCommand || isPasteSourceCommand(dispatchCmd) ||
		dispatchCmd == columnModeHelpCommand
	return !checksComposition
}

func (state *model) commandMacroSafe(dispatchCmd string, spec workbench.CommandSpec, hasSpec bool) bool {
	if hasSpec {
		return spec.Flags.Has(workbench.MacroSafe)
	}
	return dispatchCmd == columnModeHelpCommand || dispatchCmd == copyRedactedCommand || macroMenuSupported(dispatchCmd) || isCalltipCommand(dispatchCmd)
}

// These concrete handlers only change view settings or selection. Keep this
// allowlist independent of registry flags: unreviewed commands retain snapshots.
func commandLeavesTextUnchanged(command string) bool {
	switch command {
	case "Document Map", "Select All", "Word Wrap", "Show Line Numbers", "Zoom In", "Zoom Out", "Restore Default Zoom":
		return true
	}
	return false
}

func (state *model) command(command string) {
	crashguard.Log("cmd:%s", command)
	if state.handleDebugCrashCommand(command) {
		return
	}
	// Submenu-bridge entries switch active popup without canceling IME composition or macro focus.
	if targetMenu, ok := submenuBridgeTargets[command]; ok {
		state.selectTopMenu(targetMenu)
		return
	}
	dispatchCmd, spec, hasSpec := state.resolveCommandSpec(command)
	if dispatchCmd == "Preferences..." && state.hasBlockingModal() {
		return
	}
	if doc := state.space.Current(); doc.LargeFile() != nil {
		if view := state.largeView(doc, state.activePane); view.preedit != nil && largePreeditCancelCommands[dispatchCmd] {
			state.cancelLargeComposition(doc)
			return
		}
	}
	if state.overlayModal() {
		if doc := state.space.Current(); doc.LargeFile() != nil && state.commandMutatesText(dispatchCmd, spec, hasSpec) {
			state.largeInputAllowed(doc)
		}
		return
	}
	if state.nativeMenuBar {
		defer state.syncNativeMenuBar()
	}
	if state.themeCommand(dispatchCmd) || state.headerLayoutCommand(dispatchCmd) {
		return
	}
	// Post-It settles editor state only after the native transition is confirmed.
	if dispatchCmd == postItCommand {
		state.togglePostIt()
		return
	}
	if dispatchCmd == textDirectionRTL || dispatchCmd == textDirectionLTR {
		state.setTextDirection(dispatchCmd == textDirectionRTL)
		return
	}
	doc := state.space.Current()
	fromMenu := state.menuOpen
	fromSearchMenu := fromMenu == 2
	tool, wholeDocument := findTextTool(dispatchCmd)
	// Clear refuses a live composition without mutating anything, so its preflight
	// must run before the generic composition cancel below.
	historyNotice := changeHistoryNoticeCommands[dispatchCmd]
	if dispatchCmd == "Clear Change History" {
		if err := doc.ClearChangeHistoryPreflight(); err != nil {
			// A refusal still dismisses the menus and returns focus, so the user can
			// retry after finishing the composition.
			state.closeAllMenus()
			state.notice = err.Error()
			state.restoreEditorCommandFocus(dispatchCmd)
			return
		}
	}
	columnHelp := dispatchCmd == columnModeHelpCommand
	cancelsIME := state.commandCancelsIME(dispatchCmd, spec, hasSpec)
	if cancelsIME {
		state.cancelLiveComposition()
	}
	// Batch replacement and result navigation validate composition before acting.
	// Do not map bookmarks or selection anchors against a provisional buffer.
	trackActiveSource := !columnHelp && !isPasteSourceCommand(dispatchCmd) && (cancelsIME || !doc.Editor.CompositionActive())
	if trackActiveSource {
		state.bookmarkLines(doc)
	}
	// Stale selection anchors still need to catch up with earlier native edits.
	needsSnapshot := !commandLeavesTextUnchanged(dispatchCmd)
	for _, anchor := range state.selectAnchors {
		if anchor.doc == doc {
			needsSnapshot = true
			break
		}
	}
	var before string
	if needsSnapshot {
		before = doc.Editor.String()
	}
	editStart := doc.Editor.Selection().Start
	defer func() {
		if state.menuOpen < 0 {
			state.closeAllMenus()
		}
		notice := state.notice
		if trackActiveSource {
			state.bookmarkLines(doc)
			if needsSnapshot {
				state.relocateSelectAnchors(doc, before, doc.Editor.String(), editStart)
			}
		}
		if historyNotice || tool.transform != nil || dispatchCmd == formatDocumentCommand {
			// Bookmark synchronisation has its own warnings; a change-history command
			// owns its result (success, refusal or unavailable reason).
			state.notice = notice
		}
		state.restoreEditorCommandFocus(dispatchCmd)
		if !state.editorCommandFocusBlocked() {
			if (hasSpec && spec.Flags.Has(workbench.RestoresFocus)) || slices.Contains(menuCommands[menuIndexSelection], dispatchCmd) {
				state.requestEditorCommandFocus()
			}
		}
	}()
	state.menuOpen = -1
	state.menuOverflowOpen = false
	state.closeAllMenuSubmenus()
	if state.openProductivityMenu(dispatchCmd, fromMenu) {
		return
	}
	if !isCompletionCommand(dispatchCmd) {
		state.wordCompletion = nil
		state.wordFocusPending = false
	}
	if doc.LargeFile() != nil {
		switch dispatchCmd {
		case "Copy":
			state.copyLarge(doc)
			return
		case "Select All":
			state.selectAllLarge(doc)
			return
		}
		if state.largeInputCommand(doc, dispatchCmd) {
			return
		}
		if !state.commandSupportsLargeFile(dispatchCmd, spec, hasSpec) {
			if hasSpec {
				state.recordWorkbenchDispatch(spec.ID, workbench.GateLargeFileUnsupported, state.newCommandContext().ActiveDocument())
			}
			state.notice = document.ErrLargeFileReadOnly.Error()
			return
		}
	}
	previewOnly := state.markdownPreviewOnlyActive()
	if (previewOnly || state.isReadOnly(doc)) && state.commandRequiresWritable(dispatchCmd, spec, hasSpec) {
		if hasSpec {
			state.recordWorkbenchDispatch(spec.ID, workbench.GateReadOnly, state.newCommandContext().ActiveDocument())
		}
		state.notice = "Read-only document"
		if previewOnly {
			state.notice = state.tr("Switch to split view to edit Markdown", "切回分栏后即可编辑 Markdown")
		}
		return
	}
	if tool.transform != nil {
		state.cancelMacroForCommand()
		state.applyTextTool(doc, tool, wholeDocument)
		return
	}
	if dispatchCmd == formatDocumentCommand {
		state.cancelMacroForCommand()
		state.applyFormatDocument(doc)
		return
	}
	if state.compareCommand(dispatchCmd) {
		return
	}
	if all, options, ok := multiSelectModeForCommand(dispatchCmd); ok {
		state.multiSelect(options, all)
		step := macro.Step{Kind: macro.SelectionStep, Selection: macro.SelectNextMatch}
		if all {
			step.Selection = macro.SelectAllMatches
		}
		if options.MatchCase {
			step.SelectFlags |= macro.SelectMatchCase
		}
		if options.WholeWord {
			step.SelectFlags |= macro.SelectWholeWord
		}
		state.recordMacro(doc, step)
		state.focusViewRequested, state.focusViewArmed = true, false
		state.invalidator.Invalidate()
		return
	}
	if state.macroRecording && !state.commandMacroSafe(dispatchCmd, spec, hasSpec) {
		state.cancelMacroUnsupported("command")
	}
	if language, ok := state.languageForCommand(dispatchCmd); ok {
		state.languages[doc] = language
		state.configureCode(doc)
		return
	}
	if foldLevelForCommand(dispatchCmd) {
		state.foldCommand(doc, dispatchCmd)
		return
	}
	if sortCommand, ok := windowSortFor(dispatchCmd); ok {
		if err := state.sortWindowTabs(sortCommand); err != nil {
			state.notice = "Window sort failed: " + err.Error()
		} else {
			state.notice = dispatchCmd
		}
		return
	}
	if encoding, ok := document.EncodingFromLabel(dispatchCmd); ok {
		doc.SetEncoding(encoding)
		return
	}
	if operation, ok := blankOperationForCommand(dispatchCmd); ok {
		if state.applyBlankOperation(doc, operation) {
			state.notice = dispatchCmd
		} else {
			state.notice = "No blank changes"
		}
		return
	}
	if isLineSortCommand(dispatchCmd) && state.hasMultipleStreamSelections(doc) {
		state.notice = "Multiple stream selections cannot be sorted"
		return
	}
	if state.sortRectangleCommand(doc, dispatchCmd) {
		return
	}
	if mode, ascending, ok := numericSortForCommand(dispatchCmd); ok {
		changed := false
		var sortError error
		state.editLineTargetsWithBookmarks(doc, "replace", func() { changed, sortError = doc.SortLinesMode(mode, ascending) })
		if sortError != nil {
			state.notice = sortError.Error()
		} else if changed {
			state.notice = dispatchCmd
		} else {
			state.notice = "Lines already sorted"
		}
		return
	}
	switch dispatchCmd {
	case "New":
		state.showInActivePane(state.space.NewDocument())
	case "Open...":
		state.openFiles()
	case "Open Folder as Workspace...":
		state.chooseFolderRoot()
	case "Folder of Current Document as Workspace":
		state.addCurrentDocumentFolder()
	case "Open Containing Folder":
		state.menuOpen, state.containingMenuOpen = 0, true
	case "Explorer":
		state.revealCurrentFile()
	case openCommandPromptCommand:
		state.openCurrentConsole(external.CommandPrompt, "Command Prompt")
	case openPowerShellCommand:
		state.openCurrentConsole(external.WindowsPowerShell, "PowerShell")
	case "Open in Default Viewer":
		state.openDefaultViewer()
	case newWindowCommand:
		state.openNewWindow(doc)
	case moveTabNewWindowCommand:
		state.moveTabToNewWindow(nil)
	case styleConfiguratorCommand:
		state.openStyleConfigurator()
	case udlManagerCommand:
		state.openUDLManager(min(0, len(state.udls)-1))
	case projectPanelCommand:
		if state.activeDock() == "projects" {
			state.closeLeftDock("projects")
		} else {
			state.setLeftDockVisible("projects", true)
		}
		state.invalidator.Invalidate()
	case "Open File from Selection":
		state.openSelectedPath(false)
	case "Open Containing Folder from Selection":
		state.openSelectedPath(true)
	case "Auto-Completion":
		state.menuOpen, state.autoMenuOpen = 1, true
	case "Word Completion":
		state.startWordCompletion()
	case "Path Completion":
		state.startPathCompletion()
	case functionCompletionCommand:
		state.startFunctionCompletion()
	case parameterHintCommand:
		state.startCalltip()
	case previousHintCommand:
		state.cycleCalltip(-1)
	case nextHintCommand:
		state.cycleCalltip(1)
	case "Folder as Workspace":
		state.toggleLeftDock("workspace")
	case "Function List":
		state.toggleLeftDock("functions")
	case "Switch to Function List":
		state.setLeftDockVisible("functions", true)
	case "Document List":
		state.toggleLeftDock("documents")
	case "Switch to Document List":
		state.setLeftDockVisible("documents", true)
	case structureOutlineCommand:
		state.toggleStructureOutline(doc)
	case outlinePanelCommand:
		state.toggleOutlinePanel()
	case archiveExplorerCommand:
		state.toggleArchiveExplorer()
	case markdownPreviewCommand:
		state.markdownPreviewOpen = !state.markdownPreviewOpen
		state.markdownPreviewOnly = false
		if state.markdownPreviewOpen && state.splitEnabled {
			state.toggleSplit()
		}
		state.persistMarkdownPreview()
		state.invalidator.Invalidate()
	case markdownPreviewOnlyCommand:
		if state.canShowMarkdownPreview(doc) {
			state.markdownPreviewOpen = true
			state.markdownPreviewOnly = !state.markdownPreviewOnly
			state.persistMarkdownPreview()
			state.invalidator.Invalidate()
		}
	case exportMarkdownHTMLCommand:
		state.exportMarkdownHTML()
	case "Document Map":
		state.documentMapVisible = !state.documentMapVisible
		state.documentMapDragging = false
	case "Summary...":
		summaryDoc := doc
		if state.splitEnabled {
			summaryDoc = state.paneDocument(state.activePane)
		}
		state.summary, state.summaryOpen = state.summaryForPane(summaryDoc, state.activePane), true
	case aboutHelpCommand:
		state.openHelp(aboutHelp)
	case checkUpdatesCommand:
		state.openUpdatePreferences()
		state.startUpdate(false)
	case debugHelpCommand:
		state.openHelp(debugHelp)
	case projectPageHelpCommand, userGuideHelpCommand, commandLineHelpCommand, columnModeHelpCommand:
		state.openHelpLink(dispatchCmd, app.OpenURL)
	case "Monitoring (tail -f)":
		state.toggleMonitoring()
	case "Synchronize Vertical Scrolling":
		state.syncVertical = !state.syncVertical
		if state.syncVertical {
			state.captureSyncScroll()
		}
	case "Synchronize Horizontal Scrolling":
		state.syncHorizontal = !state.syncHorizontal
		if state.syncHorizontal {
			state.captureSyncScroll()
		}
	case "Sort By":
		state.menuOpen, state.windowSortMenuOpen = 11, true
	case "Windows...":
		state.openWindowsDialog()
	case tabOverflowPickerCommand:
		state.openTabOverflowPicker()
	case "Open as GB18030...":
		state.openFilesWithEncoding(document.GB18030)
	case "Open as Windows-1252...":
		state.openFilesWithEncoding(document.Windows1252)
	case "Open as Encoding...":
		state.menuOpen, state.charsetMenuOpen, state.charsetOffset = 0, true, 0
	case "Save":
		state.save(state.space.Active, false)
	case enableLargeEditCommand:
		state.requestOverlayEdit()
	case "Save As...":
		state.save(state.space.Active, true)
	case "Save a Copy As...":
		state.saveCopy(state.space.Active)
	case administratorWindowCommand:
		state.openAsAdministrator()
	case "Rename...":
		state.requestRename()
	case "Save All":
		state.requestEditorCommandFocus()
		for index, openDocument := range state.space.Documents {
			if openDocument.Dirty() && !state.save(index, false) {
				if job := state.largeSave; job != nil {
					job.saveAll = true
				}
				break
			}
		}
	case "Close":
		state.closePaneTab(state.activePane, state.paneDocument(state.activePane))
	case "Close All":
		state.startBatchClose(nil)
	case "Close Other Tabs":
		state.startBatchClose(state.space.Current())
	case "Close Multiple Documents":
		state.menuOpen, state.closeMultipleMenuOpen = 0, true
	case "Move to Recycle Bin":
		state.requestTrash()
	case "Close All but Active Document":
		state.startBatchClose(state.space.Current())
	case "Close All but Pinned Documents":
		state.startAllButPinned()
	case "Close All to the Left", "Close All to the Right", "Close All Unchanged":
		state.startViewClose(dispatchCmd)
	case "Pin Tab", "Unpin Tab":
		state.togglePinned(state.paneDocument(state.activePane), state.activePane)
	case "Reload from Disk":
		state.requestReload()
	case recentFilesCommand:
		state.menuOpen, state.recentOpen = 0, true
	case "Sessions":
		state.menuOpen, state.sessionMenuOpen = 0, true
	case "Character sets":
		state.menuOpen, state.charsetMenuOpen, state.charsetOffset = 4, true, 0
	case "Load Session...":
		state.loadNPPSession()
	case "Save Session...":
		state.openSaveSessionOptions()
	case "Print...":
		state.printCurrent(true)
	case "Print Now":
		state.printCurrent(false)
	case "Restore Recent Closed File":
		state.restoreClosed()
	case "Multi-select All":
		targetMenu := menuIndexSelection
		if fromMenu == menuIndexEdit {
			targetMenu = menuIndexEdit
		}
		state.menuOpen, state.multiAllMenuOpen = targetMenu, true
	case "Multi-select Next":
		targetMenu := menuIndexSelection
		if fromMenu == menuIndexEdit {
			targetMenu = menuIndexEdit
		}
		state.menuOpen, state.multiNextMenuOpen = targetMenu, true
	case "MD5", "SHA-1", "SHA-256", "SHA-512":
		state.hashAlgorithm = hashAlgorithmForName(dispatchCmd)
		state.hashMenuIndex = int(state.hashAlgorithm) - 1
		if fromMenu == menuIndexHash {
			state.menuOpen, state.hashMenuOpen = menuIndexHash, true
		} else {
			state.menuOpen, state.productivityMenu, state.hashMenuOpen = menuIndexTools, hashToolsMenu, true
		}
	default:
		if state.handleEditAndLineCommand(doc, dispatchCmd) {
			return
		}
		if state.handleViewAndSearchCommand(doc, dispatchCmd, fromSearchMenu) {
			return
		}
		state.executeWorkbenchCommand(command)
	}
}
