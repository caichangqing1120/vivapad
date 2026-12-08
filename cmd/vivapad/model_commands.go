package main

import (
	"slices"

	"github.com/vivaui/viva/app"
	"vivapad/internal/crashguard"
	"vivapad/internal/document"
	"vivapad/internal/external"
	"vivapad/internal/macro"
)

func (state *model) command(command string) {
	crashguard.Log("cmd:%s", command)
	if state.handleDebugCrashCommand(command) {
		return
	}
	// Submenu-bridge entries switch active popup without canceling IME composition or macro focus.
	switch command {
	case encodingSubmenuCommand:
		state.selectTopMenu(menuIndexEncoding)
		return
	case languageSubmenuCommand:
		state.selectTopMenu(menuIndexLanguage)
		return
	case settingsSubmenuCommand:
		state.selectTopMenu(menuIndexSettings)
		return
	case macroSubmenuCommand:
		state.selectTopMenu(menuIndexMacro)
		return
	case runSubmenuCommand:
		state.selectTopMenu(menuIndexRun)
		return
	case windowSubmenuCommand:
		state.selectTopMenu(menuIndexWindow)
		return
	case hashToolsMenu:
		state.selectTopMenu(menuIndexHash)
		return
	case ecosystemSubmenuCommand:
		state.selectTopMenu(menuIndexEcosystem)
		return
	}
	if doc := state.space.Current(); doc.LargeFile() != nil {
		if view := state.largeView(doc, state.activePane); view.preedit != nil {
			switch command {
			case "Undo", "Redo", "Cut", "Paste":
				state.cancelLargeComposition(doc)
				return
			}
		}
	}
	if state.overlayModal() {
		if doc := state.space.Current(); doc.LargeFile() != nil && state.textMutation(command) {
			state.largeInputAllowed(doc)
		}
		return
	}
	if state.nativeMenuBar {
		defer state.syncNativeMenuBar()
	}
	if state.themeCommand(command) {
		return
	}
	// Post-It settles editor state only after the native transition is confirmed.
	if command == postItCommand {
		state.togglePostIt()
		return
	}
	if command == textDirectionRTL || command == textDirectionLTR {
		state.setTextDirection(command == textDirectionRTL)
		return
	}
	doc := state.space.Current()
	fromMenu := state.menuOpen
	fromSearchMenu := fromMenu == 2
	tool, wholeDocument := findTextTool(command)
	// Clear refuses a live composition without mutating anything, so its preflight
	// must run before the generic composition cancel below.
	historyNotice := false
	switch command {
	case "Clear Change History":
		if err := doc.ClearChangeHistoryPreflight(); err != nil {
			// A refusal still dismisses the menus and returns focus, so the user can
			// retry after finishing the composition.
			state.menuOpen, state.changeHistoryMenuOpen, state.menuOverflowOpen = -1, false, false
			state.notice = err.Error()
			state.restoreEditorCommandFocus(command)
			return
		}
		historyNotice = true
	case "Next Change", "Previous Change", "Change History",
		"Change History: Margin", "Change History: Indicator", "Change History: Both", "Change History: Off":
		// Opening the submenu and changing the display mode report through the same
		// notice, which a bookmark synchronization must not overwrite.
		historyNotice = true
	}
	columnHelp := command == columnModeHelpCommand
	checksComposition := command == "Replace All in Open Documents" ||
		command == "Next Search Result" || command == "Previous Search Result" || isCompletionCommand(command) ||
		command == "Auto-Completion" || command == webSearchCommand || isCalltipCommand(command) ||
		command == pasteSpecialCommand || isPasteSourceCommand(command) || columnHelp
	if !checksComposition {
		state.cancelLiveComposition()
	}
	// Batch replacement and result navigation validate composition before acting.
	// Do not map bookmarks or selection anchors against a provisional buffer.
	trackActiveSource := !columnHelp && !isPasteSourceCommand(command) && (!checksComposition || !doc.Editor.CompositionActive())
	if trackActiveSource {
		state.bookmarkLines(doc)
	}
	before := doc.Editor.String()
	editStart := doc.Editor.Selection().Start
	defer func() {
		notice := state.notice
		if trackActiveSource {
			state.bookmarkLines(doc)
			state.relocateSelectAnchors(doc, before, doc.Editor.String(), editStart)
		}
		if historyNotice || tool.transform != nil || command == formatDocumentCommand {
			// Bookmark synchronisation has its own warnings; a change-history command
			// owns its result (success, refusal or unavailable reason).
			state.notice = notice
		}
		state.restoreEditorCommandFocus(command)
		if !state.editorCommandFocusBlocked() && slices.Contains(menuCommands[menuIndexSelection], command) {
			state.requestEditorCommandFocus()
		}
	}()
	state.menuOpen = -1
	state.recentOpen, state.lineMenuOpen, state.caseMenuOpen, state.sessionMenuOpen, state.bookmarkMenuOpen, state.changeHistoryMenuOpen, state.closeMultipleMenuOpen, state.containingMenuOpen, state.autoMenuOpen, state.selectedSearchMenuOpen, state.blankMenuOpen, state.copyPathsMenuOpen, state.readOnlyMenuOpen, state.onSelectionMenuOpen, state.multiAllMenuOpen, state.multiNextMenuOpen = false, false, false, false, false, false, false, false, false, false, false, false, false, false, false, false
	state.insertDateOpen = false
	state.pasteSpecialOpen = false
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
	if state.openProductivityMenu(command, fromMenu) {
		return
	}
	if !isCompletionCommand(command) {
		state.wordCompletion = nil
		state.wordFocusPending = false
	}
	if doc.LargeFile() != nil {
		switch command {
		case "Copy":
			state.copyLarge(doc)
			return
		case "Select All":
			state.selectAllLarge(doc)
			return
		case "Rename...", "Read-Only on Current Document", "Toggle File Read-Only Attribute", "Read-Only Attribute in Windows", "File Read-Only Attribute":
			state.notice = document.ErrLargeFileReadOnly.Error()
			return
		}
		if state.largeInputCommand(doc, command) {
			return
		}
		if state.textMutation(command) {
			state.notice = document.ErrLargeFileReadOnly.Error()
			return
		}
	}
	if state.isReadOnly(doc) && state.textMutation(command) {
		state.notice = "Read-only document"
		return
	}
	if tool.transform != nil {
		state.cancelMacroForCommand()
		state.applyTextTool(doc, tool, wholeDocument)
		return
	}
	if command == formatDocumentCommand {
		state.cancelMacroForCommand()
		state.applyFormatDocument(doc)
		return
	}
	if state.compareCommand(command) {
		return
	}
	if all, options, ok := multiSelectModeForCommand(command); ok {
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
	if state.macroRecording && !columnHelp && !macroMenuSupported(command) && !isCalltipCommand(command) {
		state.cancelMacroUnsupported("command")
	}
	if language, ok := state.languageForCommand(command); ok {
		state.languages[doc] = language
		state.configureCode(doc)
		return
	}
	if foldLevelForCommand(command) {
		state.foldCommand(doc, command)
		return
	}
	if sortCommand, ok := windowSortFor(command); ok {
		if err := state.sortWindowTabs(sortCommand); err != nil {
			state.notice = "Window sort failed: " + err.Error()
		} else {
			state.notice = command
		}
		return
	}
	if encoding, ok := document.EncodingFromLabel(command); ok {
		doc.SetEncoding(encoding)
		return
	}
	if operation, ok := blankOperationForCommand(command); ok {
		if state.applyBlankOperation(doc, operation) {
			state.notice = command
		} else {
			state.notice = "No blank changes"
		}
		return
	}
	if isLineSortCommand(command) && state.hasMultipleStreamSelections(doc) {
		state.notice = "Multiple stream selections cannot be sorted"
		return
	}
	if state.sortRectangleCommand(doc, command) {
		return
	}
	if mode, ascending, ok := numericSortForCommand(command); ok {
		changed := false
		var sortError error
		state.editLineTargetsWithBookmarks(doc, "replace", func() { changed, sortError = doc.SortLinesMode(mode, ascending) })
		if sortError != nil {
			state.notice = sortError.Error()
		} else if changed {
			state.notice = command
		} else {
			state.notice = "Lines already sorted"
		}
		return
	}
	switch command {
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
	case outlinePanelCommand:
		state.toggleOutlinePanel()
	case archiveExplorerCommand:
		state.toggleArchiveExplorer()
	case markdownPreviewCommand:
		state.markdownPreviewOpen = !state.markdownPreviewOpen
		if state.markdownPreviewOpen && state.splitEnabled {
			state.toggleSplit()
		}
		state.invalidator.Invalidate()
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
	case feedbackHelpCommand:
		state.openFeedbackDialog()
	case projectPageHelpCommand, userGuideHelpCommand, commandLineHelpCommand, columnModeHelpCommand:
		state.openHelpLink(command, app.OpenURL)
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
		state.startViewClose(command)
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
		state.hashAlgorithm = hashAlgorithmForName(command)
		state.hashMenuIndex = int(state.hashAlgorithm) - 1
		state.menuOpen, state.hashMenuOpen = menuIndexHash, true
	default:
		if state.handleEditAndLineCommand(doc, command) {
			return
		}
		if state.handleViewAndSearchCommand(doc, command, fromSearchMenu) {
			return
		}
		state.ensureWorkbench().Execute(command, modelCommandContext{state: state})
	}
}
