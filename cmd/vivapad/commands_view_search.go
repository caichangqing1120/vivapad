package main

import (
	"strings"

	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/shortcuts"
)

var (
	indentModeCommands = map[string]string{
		"Indent: Language Default": "language",
		"Indent: Tabs":             "tabs",
		"Indent: Spaces":           "spaces",
	}
	styleMenuCommands = map[string]string{
		"Style All Occurrences of Token": "all",
		"Style One Token":                "one",
		"Clear Style":                    "clear",
		"Copy Styled Text":               "copy",
	}
	eolLineEndings = map[string]document.LineEnding{
		"Unix (LF)":       document.LF,
		"Windows (CR LF)": document.CRLF,
		"Macintosh (CR)":  document.CR,
	}
	encodingCommands = map[string]document.Encoding{
		"UTF-16 LE":    document.UTF16LE,
		"UTF-16 BE":    document.UTF16BE,
		"GB18030":      document.GB18030,
		"Windows-1252": document.Windows1252,
	}
)

func (state *model) handleViewAndSearchCommand(doc *document.Document, command string, fromSearchMenu bool) bool {
	switch command {
	case "Show Line Numbers":
		state.toggleSavedPref(&state.showLineNumbers)
	case stickyScrollCommand:
		state.toggleSavedPref(&state.stickyScroll)
	case fontLigaturesCommand:
		state.toggleSavedPref(&state.fontLigatures)
	case smoothWheelCommand:
		state.smoothWheel = !state.smoothWheel
		if !state.smoothWheel {
			state.wheelSmooth[0].Reset()
			state.wheelSmooth[1].Reset()
		}
		state.savePreferences()
	case localHistoryCommand:
		state.openLocalHistoryDialog()
	case closedDraftsCommand:
		state.openDraftTrashDialog()
	case clipboardRingCommand:
		state.openClipboardRingDialog()
	case textPipelineCommand:
		state.toggleTextPipeline()
	case undoLargeBurstCommand:
		if doc.LargeFile() == nil && doc.CanUndo() {
			doc.Undo()
		}
	case highlightTokenAutoCommand:
		state.styleTokenAuto()
	case extractStyledLinesCommand:
		state.extractStyledLines(state.space.Current())
	case installCLICommand:
		state.installCLICommandAction()
	case "Word Wrap":
		state.toggleSavedPref(&state.wrap)
	case "Tab Width: 2", "Tab Width: 4", "Tab Width: 8":
		state.tabWidth = int(command[len(command)-1] - '0')
		state.savePreferences()
	case "Indent: Language Default", "Indent: Tabs", "Indent: Spaces":
		state.indentMode = indentModeCommands[command]
		state.savePreferences()
	case "Auto Indent":
		state.toggleSavedPref(&state.autoIndent)
	case "Pair Brackets":
		state.toggleSavedPref(&state.autoClose)
	case "Print Line Numbers":
		state.toggleSavedPref(&state.printSettings.LineNumbers)
	case "Print Form Feed":
		state.toggleSavedPref(&state.printSettings.FormFeedPageBreak)
	case "Preferences...":
		state.preferencesOpen, state.preferencesPage = true, preferencesEditingPage
		state.preferencesNotice = ""
		state.openPrintPreferenceFields()
		state.syncAdminSaveCacheDraft()
		state.invalidator.Invalidate()
	case shortcutMapperCommand:
		state.openShortcutMapper()
		state.invalidator.Invalidate()
	case "Column Editor...":
		state.openColumnDialog()
	case "Split View":
		state.splitHorizontal = false
		state.toggleSplit()
	case splitHorizontallyCommand:
		state.toggleSplitHorizontal()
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
	case "Move to Other View", "Clone to Other View":
		state.moveToOtherView(command == "Clone to Other View")
	case "Zoom In", "Zoom Out", "Restore Default Zoom":
		state.zoom(command)
	case "Synchronize Zoom Across Views":
		state.toggleZoomSync()
	case "Find...":
		state.prepareInlineSearchOpen(false)
	case "Replace...":
		state.prepareInlineSearchOpen(true)
	case "Find characters in range...":
		state.openByteRangeDialog()
	case "Incremental Search":
		state.openIncrementalSearch(false)
	case "Find Next", "Find Previous":
		state.find(command == "Find Previous")
	case "Selected Text Search":
		state.menuOpen, state.selectedSearchMenuOpen = 2, true
	case "Select and Find Next", "Select and Find Previous", "Find (Volatile) Next", "Find (Volatile) Previous":
		state.selectedFind(strings.HasSuffix(command, "Previous"), strings.Contains(command, "(Volatile)"))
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
	case "Style All Occurrences of Token", "Style One Token", "Clear Style", "Copy Styled Text":
		state.menuOpen, state.styleMenuMode = 2, styleMenuCommands[command]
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
	case filterLinesCommand:
		state.openLogFilter()
	case logTimelineCommand:
		state.toggleLogTimeline()
	case newFromClipboardCommand:
		state.newFromClipboardAutoParse()
	case copyMarkdownSnippetCommand:
		state.copyMarkdownSnippet()
	case timeSliceCommand:
		state.openTimeSliceDialog()
	case csvTableCommand:
		state.toggleCSVTable()
	case snippetsCommand:
		state.openSnippetsDialog()
	case extractRegexMatchesCommand:
		state.extractRegexMatchesToNewTab()
	case extensionsCommand:
		state.openExtensionsDialog()
	case "Replace in Files...":
		state.openFilesDialog()
		state.filesReplaceMode = true
	case shortcuts.CommandPalette, shortcuts.QuickSwitcher, quickNotesCommand:
		state.openCommandPalette(command, state.commandEditorFocusID())
	case "Go to Line...":
		state.closeIncrementalSearch()
		state.goToOpen, state.searchOpen = true, false
	case "Go to Matching Brace", "Select All In-between {} [] or ()":
		state.matchBrace(command != "Go to Matching Brace")
	case "Unix (LF)", "Windows (CR LF)", "Macintosh (CR)":
		doc.SetLineEnding(eolLineEndings[command])
	case "EOL Conversion":
		state.menuOpen, state.eolMenuOpen = 1, true
	case hexViewCommand:
		state.openHexView()
	case nppImportCommand:
		state.openNPPImportDialog()
	case batchConvertCommand:
		state.openBatchConvertDialog()
	case "UTF-8", "UTF-8 BOM":
		doc.SetUTF8BOM(command == "UTF-8 BOM")
	case "UTF-16 LE", "UTF-16 BE", "GB18030", "Windows-1252":
		doc.SetEncoding(encodingCommands[command])
	default:
		return false
	}
	return true
}

func (state *model) prepareInlineSearchOpen(replaceExpanded bool) {
	state.closeIncrementalSearch()
	state.markDialogOpen = false
	state.setSearchReplaceCollapsed(!replaceExpanded)
	state.searchOpen, state.goToOpen = true, false
	state.searchFocusPending = true
	if doc := state.space.Current(); doc != nil && doc.LargeFile() == nil && doc.Editor != nil {
		sel := doc.Editor.Selection()
		if sel.Start != sel.End && sel.End-sel.Start <= 256 {
			raw := state.cachedDocText(doc)
			start, end := doc.Editor.ByteOffset(sel.Start), doc.Editor.ByteOffset(sel.End)
			if start >= 0 && start < end && end <= len(raw) {
				selected := raw[start:end]
				if !strings.ContainsAny(selected, "\r\n") {
					setSearchFieldText(state.query, selected)
				}
			}
		}
	}
	if state.query != nil && state.query.RuneCount() > 0 {
		state.query.SetSelection(text.Range{Start: 0, End: state.query.RuneCount()})
	}
	state.livePreviewFindMatch()
}
