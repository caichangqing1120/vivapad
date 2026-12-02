package main

import (
	"strconv"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/text"
	"vivapad/internal/datetime"
	"vivapad/internal/document"
	"vivapad/internal/external"
	"vivapad/internal/macro"
)

func (state *model) command(command string) {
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
		if historyNotice || tool.transform != nil {
			// Bookmark synchronisation has its own warnings; a change-history command
			// owns its result (success, refusal or unavailable reason).
			state.notice = notice
		}
		state.restoreEditorCommandFocus(command)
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
			view := state.largeView(doc, state.activePane)
			view.anchor, view.caret = 0, len(view.value)
			return
		case "Read-Only on Current Document", "Toggle File Read-Only Attribute", "Read-Only Attribute in Windows", "File Read-Only Attribute":
			state.notice = document.ErrLargeFileReadOnly.Error()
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
	case styleConfiguratorCommand:
		state.openStyleConfigurator()
	case udlManagerCommand:
		state.openUDLManager(min(0, len(state.udls)-1))
	case projectPanelCommand:
		if state.activeDock() == "projects" {
			state.projects.visible = false
			state.activeLeftDock = state.activeDock()
		} else {
			state.projects.visible, state.activeLeftDock = true, "projects"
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
		state.folderVisible = !state.folderVisible
		if !state.folderVisible {
			state.stopFolderWatching()
			if state.functionListVisible {
				state.activeLeftDock = "functions"
			} else if state.documentListVisible {
				state.activeLeftDock = "documents"
			} else {
				state.activeLeftDock = ""
			}
		} else {
			state.activeLeftDock = "workspace"
		}
	case "Function List":
		state.functionListVisible = !state.functionListVisible
		if state.functionListVisible {
			state.activeLeftDock, state.functionFilterFocus = "functions", true
		} else if state.folderVisible {
			state.activeLeftDock = "workspace"
		} else if state.documentListVisible {
			state.activeLeftDock = "documents"
		} else {
			state.activeLeftDock = ""
		}
	case "Switch to Function List":
		state.functionListVisible, state.activeLeftDock, state.functionFilterFocus = true, "functions", true
	case "Document List":
		state.documentListVisible = !state.documentListVisible
		if state.documentListVisible {
			state.activeLeftDock, state.documentListFocusRequested = "documents", true
		} else if state.folderVisible {
			state.activeLeftDock = "workspace"
		} else if state.functionListVisible {
			state.activeLeftDock = "functions"
		} else {
			state.activeLeftDock = ""
		}
	case "Switch to Document List":
		state.documentListVisible, state.activeLeftDock, state.documentListFocusRequested = true, "documents", true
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
	case "Open as GB18030...":
		state.openFilesWithEncoding(document.GB18030)
	case "Open as Windows-1252...":
		state.openFilesWithEncoding(document.Windows1252)
	case "Open as Encoding...":
		state.menuOpen, state.charsetMenuOpen, state.charsetOffset = 0, true, 0
	case "Save":
		state.save(state.space.Active, false)
	case "Save As...":
		state.save(state.space.Active, true)
	case "Save a Copy As...":
		state.saveCopy(state.space.Active)
	case "Rename...":
		state.requestRename()
	case "Save All":
		state.requestEditorCommandFocus()
		for index, openDocument := range state.space.Documents {
			if openDocument.Dirty() && !state.save(index, false) {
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
	case "Undo":
		before := doc.Editor.String()
		if doc.Undo() {
			state.restoreRectangleAcrossViews(doc, before, doc.Editor.String(), true)
			state.restoreMultiSelectionAcrossViews(doc, before, doc.Editor.String(), true)
		}
		state.recordMacro(doc, macro.Step{Kind: macro.TextStep, TextKind: app.TextCommandEvent, Command: app.TextUndo})
	case "Redo":
		before := doc.Editor.String()
		if doc.Redo() {
			state.restoreRectangleAcrossViews(doc, before, doc.Editor.String(), false)
			state.restoreMultiSelectionAcrossViews(doc, before, doc.Editor.String(), false)
		}
		state.recordMacro(doc, macro.Step{Kind: macro.TextStep, TextKind: app.TextCommandEvent, Command: app.TextRedo})
	case "Cut", "Copy":
		if state.multiSelections[state.activePane].active && state.multiSelections[state.activePane].doc == doc {
			state.copyMultiSelection(doc, command == "Cut")
			break
		}
		if selection := state.rectangles[state.activePane]; selection.active && selection.doc == doc && selection.value == doc.Editor.String() {
			state.copyRectangle(doc, command == "Cut")
			break
		}
		selection := doc.Editor.Selection()
		value := []rune(doc.Editor.String())
		if selection.Start != selection.End {
			if err := app.SetClipboardText(string(value[selection.Start:selection.End])); err != nil {
				state.notice = err.Error()
			} else if command == "Cut" {
				state.editWithBookmarkAnchor(doc, func() { doc.Editor.Insert("") })
				state.recordMacro(doc, macro.Step{Kind: macro.TextStep, TextKind: app.TextCommandEvent, Command: app.TextDeleteForward})
			}
		}
	case pasteSpecialCommand:
		state.menuOpen, state.pasteSpecialOpen = 1, true
	case pasteHTMLCommand, pasteRTFCommand:
		state.pasteClipboardSource(command)
	case "Paste":
		value, rectangular, err := app.ClipboardTextWithFormat()
		if err != nil {
			state.notice = err.Error()
		} else if state.multiSelections[state.activePane].active && state.multiSelections[state.activePane].doc == doc {
			state.pasteMultiSelection(state.activePane, value)
		} else if rectangular {
			if selection := doc.Editor.Selection(); selection.Start != selection.End {
				state.notice = "Clear the selection before column paste"
				break
			}
			state.editWithBookmarkAnchor(doc, func() {
				_, err = doc.PasteRectangleLines(document.Rectangle{Anchor: doc.Editor.Caret(), Caret: doc.Editor.Caret(), TabWidth: state.tabWidth}, value)
			})
			if err != nil {
				state.notice = err.Error()
			} else if state.macroRecording {
				state.cancelMacroUnsupported("column paste")
			}
		} else {
			state.editWithBookmarkAnchor(doc, func() { doc.Editor.Paste(value) })
			state.recordMacro(doc, macro.Step{Kind: macro.TextStep, TextKind: app.TextPaste, Text: value})
		}
	case "Delete":
		state.syncMultiSelection(state.activePane, doc)
		if state.multiSelections[state.activePane].active {
			if _, err := state.editMultiSelection(state.activePane, "", multiDeleteForward); err != nil {
				state.notice = "Multi-selection edit failed: " + err.Error()
			}
			break
		}
		deleted := false
		state.editWithBookmarkAnchor(doc, func() { deleted = doc.Editor.DeleteForward() })
		if deleted {
			state.recordMacro(doc, macro.Step{Kind: macro.TextStep, TextKind: app.TextCommandEvent, Command: app.TextDeleteForward})
		}
	case "Select All":
		state.multiSelections[state.activePane] = multiSelectionState{}
		doc.Editor.SetSelection(text.Range{Start: 0, End: doc.Editor.RuneCount()})
		state.recordMacro(doc, macro.Step{Kind: macro.TextStep, TextKind: app.TextCommandEvent, Command: app.TextSelectAll})
	case "Begin/End Select":
		state.beginEndSelect()
	case "Begin/End Select in Column Mode":
		state.beginEndColumnSelect()
	case "Read-Only in Notepad++":
		state.menuOpen, state.readOnlyMenuOpen = 1, true
	case "Read-Only on Current Document":
		state.readOnly[doc] = !state.readOnly[doc]
		state.notice = "Read-only mode changed"
	case "Read-Only Attribute in Windows", "File Read-Only Attribute", "Toggle File Read-Only Attribute":
		readonly, err := document.ToggleFileReadOnly(doc.Path)
		if err != nil {
			state.notice = "File attribute change failed: " + err.Error()
		} else if readonly {
			state.notice = "File is read-only"
		} else {
			state.notice = "File is writable"
		}
	case "Read-Only for All Documents":
		for _, open := range state.space.Documents {
			state.readOnly[open] = true
		}
		state.notice = "Open documents are read-only"
	case "Clear Read-Only for All Documents":
		clear(state.readOnly)
		state.notice = "Open documents are editable"
	case "Copy to Clipboard":
		state.menuOpen, state.copyPathsMenuOpen = 1, true
	case "On Selection":
		state.menuOpen, state.onSelectionMenuOpen = 1, true
	case webSearchCommand:
		state.searchActiveEditorOnInternet()
	case webSearchSettingsCommand:
		state.openWebSearchSettings()
	case characterPanelCommand:
		state.toggleCharacterPanel()
	case "Multi-select All":
		state.menuOpen, state.multiAllMenuOpen = 1, true
	case "Multi-select Next":
		state.menuOpen, state.multiNextMenuOpen = 1, true
	case "Undo Latest Multi-Select":
		state.undoMultiSelect()
		state.recordMacro(doc, macro.Step{Kind: macro.SelectionStep, Selection: macro.UndoLatestSelection})
		state.focusViewRequested, state.focusViewArmed = true, false
		state.invalidator.Invalidate()
	case "Skip Current Multi-Select":
		state.skipMultiSelect()
		state.recordMacro(doc, macro.Step{Kind: macro.SelectionStep, Selection: macro.SkipCurrentMatch})
		state.focusViewRequested, state.focusViewArmed = true, false
		state.invalidator.Invalidate()
	case "Redact Selection", "Redact Selection with Bullets":
		state.redactSelection(command == "Redact Selection with Bullets")
	case "Copy Current Full File path", "Copy Current Filename", "Copy Current Dir. Path", "Copy All Filenames", "Copy All File Paths":
		state.copyDocumentPaths(command)
	case "Duplicate Line":
		state.applyCodeCommand(doc, components.CodeEditorDuplicateLinesDown)
		state.recordMacro(doc, macro.Step{Kind: macro.LineStep, Line: command})
	case "Duplicate Lines Up":
		state.applyCodeCommand(doc, components.CodeEditorDuplicateLinesUp)
		state.recordMacro(doc, macro.Step{Kind: macro.CodeStep, Code: components.CodeEditorDuplicateLinesUp})
	case "Delete Line":
		state.deleteLineWithBookmarks(doc)
		state.recordMacro(doc, macro.Step{Kind: macro.LineStep, Line: command})
	case "Indent Lines":
		doc.IndentLines()
		state.recordMacro(doc, macro.Step{Kind: macro.LineStep, Line: command})
	case "Unindent Lines":
		doc.UnindentLines()
		state.recordMacro(doc, macro.Step{Kind: macro.LineStep, Line: command})
	case "Move Up Current Line", "Move Down Current Line":
		state.moveLinesWithBookmarks(doc, command == "Move Up Current Line")
	case "Line Operations":
		state.menuOpen, state.lineMenuOpen, state.lineMenuOffset = 1, true, 0
	case "Insert":
		state.menuOpen, state.insertDateOpen = 1, true
	case "Date Time (short)":
		state.insertDateTime(doc, datetime.Short)
	case "Date Time (long)":
		state.insertDateTime(doc, datetime.Long)
	case "Date Time (customized)":
		state.insertDateTime(doc, datetime.Customized)
	case "Date Time Format...":
		state.openDateTimeDialog()
	case "Show Symbol":
		state.menuOpen, state.symbolMenuOpen = 3, true
	case "Tab":
		state.menuOpen, state.viewTabMenuOpen, state.viewTabOffset = 3, true, 0
	case namedBrowserMenuCommand:
		state.menuOpen, state.namedBrowserMenuOpen = 3, true
	case "Apply Color 1", "Apply Color 2", "Apply Color 3", "Apply Color 4", "Apply Color 5", "Remove Color":
		state.setTabColor(command)
	case "1st Tab", "2nd Tab", "3rd Tab", "4th Tab", "5th Tab", "6th Tab", "7th Tab", "8th Tab", "9th Tab":
		for index := 0; index < 9; index++ {
			if command == viewTabCommands[index] {
				state.selectViewTab(index)
				break
			}
		}
	case "First Tab":
		state.selectViewTab(0)
	case "Last Tab":
		state.selectViewTab(len(state.activeViewTabs()) - 1)
	case "Next Tab":
		state.cycleTabs(false)
	case "Previous Tab":
		state.cycleTabs(true)
	case "Move to Start", "Move to End", "Move Tab Forward", "Move Tab Backward":
		state.moveViewTab(command)
	case "Show Space and Tab":
		state.showWhitespace = !state.showWhitespace
		state.savePreferences()
	case "Show End of Line":
		state.showEOL = !state.showEOL
		state.savePreferences()
	case "Show Indent Guide":
		state.showIndentGuides = !state.showIndentGuides
		state.savePreferences()
	case "Show Wrap Symbol":
		state.showWrapSymbol = !state.showWrapSymbol
		state.savePreferences()
	case "Show Non-Printing Characters":
		state.showNonPrinting = !state.showNonPrinting
		state.representationsReady = false
		state.savePreferences()
	case "Show Control Characters & Unicode EOL":
		state.showControls = !state.showControls
		state.representationsReady = false
		state.savePreferences()
	case "Show All Characters":
		enabled := !(state.showWhitespace && state.showEOL && state.showNonPrinting && state.showControls)
		state.showWhitespace, state.showEOL, state.showNonPrinting, state.showControls = enabled, enabled, enabled, enabled
		state.representationsReady = false
		state.savePreferences()
	case "Non-Printing Mode: Original", "Non-Printing Mode: Abbreviation", "Non-Printing Mode: Codepoint":
		state.npcMode = map[string]string{"Non-Printing Mode: Original": "identity", "Non-Printing Mode: Abbreviation": "abbreviation", "Non-Printing Mode: Codepoint": "codepoint"}[command]
		state.representationsReady = false
		state.savePreferences()
	case "Include Control Characters in NPC Mode":
		state.npcIncludeControls = !state.npcIncludeControls
		state.representationsReady = false
		state.savePreferences()
	case "MD5", "SHA-1", "SHA-256", "SHA-512":
		state.hashAlgorithm = hashAlgorithmForName(command)
		state.hashMenuIndex = int(state.hashAlgorithm) - 1
		state.menuOpen, state.hashMenuOpen = 7, true
	case "Generate...":
		state.openHashDialog(hashFromText)
	case "Generate from files...":
		state.openHashDialog(hashFromFiles)
	case "Generate from selection into clipboard":
		state.hashSelectionToClipboard(doc)
	case "Split Lines":
		if state.splitHasMultipleSelections(doc) {
			state.notice = "Split Lines requires a single selection"
			return
		}
		breaks := state.codeEditorForPane(state.activePane).SoftWrapOffsets(nil)
		changed := false
		state.editLineTargetsWithBookmarks(doc, "split", func() { changed = doc.SplitLinesAt(breaks) })
		if changed {
			state.notice = "Split at visual line wraps"
		} else {
			state.notice = "No visual line breaks to split"
		}
	case "Join Lines":
		changed := false
		state.editLineTargetsWithBookmarks(doc, "join", func() { changed = doc.JoinLines() })
		if changed {
			state.notice = "Joined selected lines"
		} else {
			state.notice = "Select two or more lines to join"
		}
	case "Reverse Line Order":
		changed := false
		state.editLineTargetsWithBookmarks(doc, "replace", func() { changed = doc.ReverseLines() })
		if changed {
			state.notice = "Reversed line order"
		} else {
			state.notice = "Line order unchanged"
		}
	case "Insert Blank Line Above Current":
		state.editLineTargetsWithBookmarks(doc, "replace", doc.InsertBlankLineAbove)
		state.notice = "Inserted blank line above"
	case "Insert Blank Line Below Current":
		state.editLineTargetsWithBookmarks(doc, "replace", doc.InsertBlankLineBelow)
		state.notice = "Inserted blank line below"
	case "Blank Operations":
		state.menuOpen, state.blankMenuOpen = 1, true
	case "Convert Case":
		state.menuOpen, state.caseMenuOpen = 1, true
	case "Comment/Uncomment":
		state.menuOpen, state.commentMenuOpen = 1, true
	case "Toggle Single Line Comment", "Single Line Comment", "Single Line Uncomment", "Block Comment", "Block Uncomment":
		state.applyCommentCommand(doc, command)
	case "UPPERCASE":
		state.convertSelectedCase(doc, document.CaseUpper, "Converted to uppercase")
	case "lowercase":
		state.convertSelectedCase(doc, document.CaseLower, "Converted to lowercase")
	case "Proper Case":
		state.convertSelectedCase(doc, document.CaseProperForce, "Converted to Proper Case")
	case "Proper Case (blend)":
		state.convertSelectedCase(doc, document.CaseProperBlend, "Blended Proper Case")
	case "Sentence case":
		state.convertSelectedCase(doc, document.CaseSentenceForce, "Converted to sentence case")
	case "Sentence case (blend)":
		state.convertSelectedCase(doc, document.CaseSentenceBlend, "Blended sentence case")
	case "Invert Case":
		state.convertSelectedCase(doc, document.CaseInvert, "Inverted case")
	case "Random Case":
		state.convertSelectedCase(doc, document.CaseRandom, "Randomized case")
	case "Sort Lines Ascending":
		changed := false
		state.editLineTargetsWithBookmarks(doc, "replace", func() { changed = doc.SortLines(true) })
		if changed {
			state.notice = "Sorted lines ascending"
		} else {
			state.notice = "Lines already sorted"
		}
	case "Sort Lines Descending":
		changed := false
		state.editLineTargetsWithBookmarks(doc, "replace", func() { changed = doc.SortLines(false) })
		if changed {
			state.notice = "Sorted lines descending"
		} else {
			state.notice = "Lines already sorted"
		}
	case "Sort In Locale Order Ascending", "Sort In Locale Order Descending":
		changed := false
		var sortError error
		state.editLineTargetsWithBookmarks(doc, "replace", func() {
			changed, sortError = doc.SortLinesLocaleWithError(preferredSortLanguage(), command == "Sort In Locale Order Ascending")
		})
		if sortError != nil {
			state.notice = sortError.Error()
		} else if changed {
			state.notice = command
		} else {
			state.notice = "Lines already sorted"
		}
	case "Change History: Margin":
		state.setChangeHistoryView("margin")
	case "Change History: Indicator":
		state.setChangeHistoryView("indicator")
	case "Change History: Both":
		state.setChangeHistoryView("both")
	case "Change History: Off":
		state.setChangeHistoryView("off")
	case "Next Change":
		state.navigateChange(false)
	case "Previous Change":
		state.navigateChange(true)
	case "Clear Change History":
		state.clearChangeHistory()
	case "Randomize Line Order":
		changed, randomizeErr := state.randomizeLineOrder(doc, uint64(time.Now().Unix()))
		if randomizeErr != nil {
			state.notice = randomizeErr.Error()
		} else if changed {
			state.notice = "Randomized line order"
		} else {
			state.notice = "Line order unchanged"
		}
	case "Remove Duplicate Lines":
		removed := 0
		state.editLineTargetsWithBookmarks(doc, "replace", func() { removed = doc.RemoveDuplicateLines() })
		state.notice = strconv.Itoa(removed) + " duplicate line(s) removed"
	case "Sort Ascending (Ignore Case)":
		changed := false
		state.editLineTargetsWithBookmarks(doc, "replace", func() { changed = doc.SortLinesIgnoreCase(true) })
		if changed {
			state.notice = "Sorted lines ignoring case"
		} else {
			state.notice = "Lines already sorted"
		}
	case "Sort Descending (Ignore Case)":
		changed := false
		state.editLineTargetsWithBookmarks(doc, "replace", func() { changed = doc.SortLinesIgnoreCase(false) })
		if changed {
			state.notice = "Sorted lines descending ignoring case"
		} else {
			state.notice = "Lines already sorted"
		}
	case "Remove Empty Lines":
		removed := 0
		state.editLineTargetsWithBookmarks(doc, "delete", func() { removed = doc.RemoveEmptyLines(false) })
		state.notice = strconv.Itoa(removed) + " empty line(s) removed"
	case "Remove Blank Lines":
		removed := 0
		state.editLineTargetsWithBookmarks(doc, "delete", func() { removed = doc.RemoveEmptyLines(true) })
		state.notice = strconv.Itoa(removed) + " blank line(s) removed"
	case "Remove Consecutive Duplicates":
		removed := 0
		state.editLineTargetsWithBookmarks(doc, "delete", func() { removed = doc.RemoveConsecutiveDuplicateLines() })
		state.notice = strconv.Itoa(removed) + " consecutive duplicate line(s) removed"
	case "Record Macro":
		state.startMacro()
	case "Stop Recording":
		state.stopMacro()
	case "Playback Macro":
		state.playMacro(1)
	case "Save Current Recorded Macro...":
		state.openSaveMacroDialog()
	case "Run a Macro Multiple Times...":
		state.openRunMacroDialog()
	case "Saved Macros":
		state.menuOpen, state.savedMacroMenuOpen, state.savedMacroOffset = 8, true, 0
	case "Playback 5 Times":
		state.playMacro(5)
	case "Clear Macro":
		state.clearMacro()
	case "Show Line Numbers":
		state.showLineNumbers = !state.showLineNumbers
		state.savePreferences()
	case "Word Wrap":
		state.wrap = !state.wrap
		state.savePreferences()
	case "Tab Width: 2", "Tab Width: 4", "Tab Width: 8":
		state.tabWidth = int(command[len(command)-1] - '0')
		state.savePreferences()
	case "Indent: Language Default":
		state.indentMode = "language"
		state.savePreferences()
	case "Indent: Tabs":
		state.indentMode = "tabs"
		state.savePreferences()
	case "Indent: Spaces":
		state.indentMode = "spaces"
		state.savePreferences()
	case "Auto Indent":
		state.autoIndent = !state.autoIndent
		state.savePreferences()
	case "Pair Brackets":
		state.autoClose = !state.autoClose
		state.savePreferences()
	case "Print Line Numbers":
		state.printSettings.LineNumbers = !state.printSettings.LineNumbers
		state.savePreferences()
	case "Print Form Feed":
		state.printSettings.FormFeedPageBreak = !state.printSettings.FormFeedPageBreak
		state.savePreferences()
	case "Preferences...":
		state.preferencesOpen, state.preferencesPage = true, preferencesEditingPage
		state.preferencesNotice = ""
		state.openPrintPreferenceFields()
		state.invalidator.Invalidate()
	case shortcutMapperCommand:
		state.openShortcutMapper()
		state.invalidator.Invalidate()
	case "Column Editor...":
		state.openColumnDialog()
	case "Split View":
		state.toggleSplit()
	case "Focus on Another View":
		if state.splitEnabled {
			state.activatePane(1 - state.activePane)
		}
		state.focusViewRequested, state.focusViewArmed = true, false
		state.invalidator.Invalidate()
	case "Fold All", "Unfold All", "Fold Current Level", "Unfold Current Level":
		state.foldCommand(doc, command)
	case "Hide Lines":
		state.hideSelectedLines(state.paneDocument(state.activePane))
	case "Exit":
		if state.closeWindow == nil {
			state.notice = "Window close unavailable"
		} else {
			state.closeWindow()
		}
	case "Toggle Full Screen Mode":
		if state.postIt.active || state.postIt.pending {
			break
		}
		if state.requestFullscreen == nil {
			state.notice = "Full screen unavailable"
		} else if err := state.requestFullscreen(!state.fullscreen); err != nil {
			state.notice = "Full screen unavailable: " + err.Error()
		}
	case distractionFreeCommand:
		if !state.postIt.active && !state.postIt.pending {
			state.toggleDistractionFree()
		}
	case "Always on Top":
		if state.postIt.active || state.postIt.pending || state.postIt.raised {
			break
		}
		if state.requestAlwaysOnTop == nil {
			state.notice = "Always on Top unavailable"
		} else if err := state.requestAlwaysOnTop(!state.alwaysOnTop); err != nil {
			state.notice = "Always on Top unavailable: " + err.Error()
		} else {
			state.alwaysOnTop = !state.alwaysOnTop
		}
	case "Run...":
		state.openRunDialog()
	case "Fold Level", "Unfold Level":
		state.menuOpen, state.foldMenuOpen, state.foldMenuUnfold = 3, true, command == "Unfold Level"
	case "Move to Other View":
		state.moveToOtherView(false)
	case "Clone to Other View":
		state.moveToOtherView(true)
	case "Zoom In":
		state.zoom(command)
	case "Zoom Out":
		state.zoom(command)
	case "Restore Default Zoom":
		state.zoom(command)
	case "Synchronize Zoom Across Views":
		state.toggleZoomSync()
	case "Find...", "Replace...":
		state.closeIncrementalSearch()
		state.markDialogOpen = false
		state.searchOpen, state.goToOpen = true, false
	case "Find characters in range...":
		state.openByteRangeDialog()
	case "Incremental Search":
		state.openIncrementalSearch(false)
	case "Find Next":
		state.find(false)
	case "Find Previous":
		state.find(true)
	case "Selected Text Search":
		state.menuOpen, state.selectedSearchMenuOpen = 2, true
	case "Select and Find Next":
		state.selectedFind(false, false)
	case "Select and Find Previous":
		state.selectedFind(true, false)
	case "Find (Volatile) Next":
		state.selectedFind(false, true)
	case "Find (Volatile) Previous":
		state.selectedFind(true, true)
	case "Next Search Result", "Previous Search Result":
		state.navigateFileResult(command == "Previous Search Result")
		if fromSearchMenu {
			state.resultFocusMode = false
			state.requestNativeChooserFocus()
		}
	case "Search Results Window":
		if !state.resultsOpen || len(state.fileResults.Matches) == 0 {
			state.notice = "No search results"
		} else {
			state.searchOpen, state.goToOpen = false, false
			state.resultReturnToEditor = state.resultFocusMode
			state.resultFocusMode = !state.resultReturnToEditor
			state.resultFocusRequested = true
		}
	case "Find All in Current Document":
		state.findAllCurrent()
	case "Find All in Open Documents":
		state.findAllOpenDocuments()
	case "Mark...":
		state.markDialogOpen, state.searchOpen, state.goToOpen, state.filesDialogOpen = true, false, false, false
		state.markFocusPending = true
		if state.searchOptions.Regex {
			state.markMode = "regex"
		}
	case "Mark All":
		state.markAll()
	case "Jump Up", "Jump Down":
		state.menuOpen, state.markJumpMenuOpen = 2, true
		state.markJumpPrevious = command == "Jump Up"
	case "Style All Occurrences of Token":
		state.menuOpen, state.styleMenuMode = 2, "all"
	case "Style One Token":
		state.menuOpen, state.styleMenuMode = 2, "one"
	case "Clear Style":
		state.menuOpen, state.styleMenuMode = 2, "clear"
	case "Copy Styled Text":
		state.menuOpen, state.styleMenuMode = 2, "copy"
	case "Previous Find Mark", "Next Find Mark":
		state.navigateMarks(command == "Previous Find Mark")
	case "Clear Marks":
		state.clearMarks()
	case "Toggle Bookmark":
		state.toggleBookmark()
	case "Next Bookmark":
		state.navigateBookmark(false)
	case "Previous Bookmark":
		state.navigateBookmark(true)
	case "Clear All Bookmarks":
		delete(state.bookmarks, doc)
		state.notice = "Bookmarks cleared"
	case "Inverse Bookmarks":
		state.inverseBookmarks()
	case "Copy Bookmarked Lines":
		state.copyBookmarkedLines(false)
	case "Cut Bookmarked Lines":
		state.copyBookmarkedLines(true)
	case "Paste to (Replace) Bookmarked Lines":
		state.pasteToBookmarkedLines()
	case "Remove Bookmarked Lines":
		state.removeBookmarkedLines(true)
	case "Remove Non-Bookmarked Lines":
		state.removeBookmarkedLines(false)
	case "Bookmark":
		state.menuOpen, state.bookmarkMenuOpen = 2, true
	case "Change History":
		state.menuOpen, state.changeHistoryMenuOpen = 2, true
		if reason, bad := changeHistoryUnavailable(doc); bad {
			// Opening the submenu tells the user why its entries cannot act.
			state.notice = reason
		}
	case "Replace All in Open Documents":
		state.replaceAllOpenDocuments()
	case "Find in Files...":
		state.openFilesDialog()
		state.filesReplaceMode = false
	case "Replace in Files...":
		state.openFilesDialog()
		state.filesReplaceMode = true
	case "Go to Line...":
		state.closeIncrementalSearch()
		state.goToOpen, state.searchOpen = true, false
	case "Go to Matching Brace":
		state.matchBrace(false)
	case "Select All In-between {} [] or ()":
		state.matchBrace(true)
	case "Unix (LF)":
		doc.SetLineEnding(document.LF)
	case "Windows (CR LF)":
		doc.SetLineEnding(document.CRLF)
	case "Macintosh (CR)":
		doc.SetLineEnding(document.CR)
	case "EOL Conversion":
		state.menuOpen, state.eolMenuOpen = 1, true
	case batchConvertCommand:
		state.openBatchConvertDialog()
	case "UTF-8":
		doc.SetUTF8BOM(false)
	case "UTF-8 BOM":
		doc.SetUTF8BOM(true)
	case "UTF-16 LE":
		doc.SetEncoding(document.UTF16LE)
	case "UTF-16 BE":
		doc.SetEncoding(document.UTF16BE)
	case "GB18030":
		doc.SetEncoding(document.GB18030)
	case "Windows-1252":
		doc.SetEncoding(document.Windows1252)
	}
}
