package main

import (
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/text"
	"vivapad/internal/datetime"
	"vivapad/internal/document"
	"vivapad/internal/macro"
)

var editCaseCommands = map[string]struct {
	mode   document.CaseMode
	notice string
}{
	"UPPERCASE":             {document.CaseUpper, "Converted to uppercase"},
	"lowercase":             {document.CaseLower, "Converted to lowercase"},
	"Proper Case":           {document.CaseProperForce, "Converted to Proper Case"},
	"Proper Case (blend)":   {document.CaseProperBlend, "Blended Proper Case"},
	"Sentence case":         {document.CaseSentenceForce, "Converted to sentence case"},
	"Sentence case (blend)": {document.CaseSentenceBlend, "Blended sentence case"},
	"Invert Case":           {document.CaseInvert, "Inverted case"},
	"Random Case":           {document.CaseRandom, "Randomized case"},
}

var dateTimeCommands = map[string]datetime.Kind{
	"Date Time (short)":      datetime.Short,
	"Date Time (long)":       datetime.Long,
	"Date Time (customized)": datetime.Customized,
}

var npcModeCommands = map[string]string{
	"Non-Printing Mode: Original":     "identity",
	"Non-Printing Mode: Abbreviation": "abbreviation",
	"Non-Printing Mode: Codepoint":    "codepoint",
}

func (state *model) toggleSavedPref(flag *bool) {
	*flag = !*flag
	state.savePreferences()
}

func (state *model) toggleRepPref(flag *bool) {
	*flag = !*flag
	state.representationsReady = false
	state.savePreferences()
}

func (state *model) runLineBoolEdit(doc *document.Document, kind string, edit func() bool, okNotice, noopNotice string) {
	changed := false
	state.editLineTargetsWithBookmarks(doc, kind, func() { changed = edit() })
	if changed {
		state.notice = okNotice
	} else {
		state.notice = noopNotice
	}
}

func (state *model) runLineCountEdit(doc *document.Document, kind string, edit func() int, suffix string) {
	removed := 0
	state.editLineTargetsWithBookmarks(doc, kind, func() { removed = edit() })
	state.notice = strconv.Itoa(removed) + suffix
}

func (state *model) handleEditAndLineCommand(doc *document.Document, command string) bool {
	switch command {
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
			copiedText := string(value[selection.Start:selection.End])
			if err := app.SetClipboardText(copiedText); err != nil {
				state.notice = err.Error()
			} else {
				state.recordClipboardHistory(copiedText)
				if command == "Cut" {
					state.editWithBookmarkAnchor(doc, func() { doc.Editor.Insert("") })
					state.recordMacro(doc, macro.Step{Kind: macro.TextStep, TextKind: app.TextCommandEvent, Command: app.TextDeleteForward})
				}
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
		state.rectangles[state.activePane] = rectangleSelection{}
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
	case smartRedactCommand:
		target := doc
		if paneDoc := state.paneDocument(state.activePane); paneDoc != nil {
			target = paneDoc
		}
		state.smartRedact(target)
	case copyRedactedCommand:
		target := doc
		if paneDoc := state.paneDocument(state.activePane); paneDoc != nil {
			target = paneDoc
		}
		state.copyRedactedText(target)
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
	case "Date Time (short)", "Date Time (long)", "Date Time (customized)":
		state.insertDateTime(doc, dateTimeCommands[command])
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
		state.toggleSavedPref(&state.showWhitespace)
	case "Show End of Line":
		state.toggleSavedPref(&state.showEOL)
	case "Show Indent Guide":
		state.toggleSavedPref(&state.showIndentGuides)
	case "Show Wrap Symbol":
		state.toggleSavedPref(&state.showWrapSymbol)
	case "Show Non-Printing Characters":
		state.toggleRepPref(&state.showNonPrinting)
	case "Show Control Characters & Unicode EOL":
		state.toggleRepPref(&state.showControls)
	case "Show All Characters":
		enabled := !(state.showWhitespace && state.showEOL && state.showNonPrinting && state.showControls)
		state.showWhitespace, state.showEOL, state.showNonPrinting, state.showControls = enabled, enabled, enabled, enabled
		state.representationsReady = false
		state.savePreferences()
	case "Non-Printing Mode: Original", "Non-Printing Mode: Abbreviation", "Non-Printing Mode: Codepoint":
		state.npcMode = npcModeCommands[command]
		state.representationsReady = false
		state.savePreferences()
	case "Include Control Characters in NPC Mode":
		state.toggleRepPref(&state.npcIncludeControls)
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
			return true
		}
		breaks := state.codeEditorForPane(state.activePane).SoftWrapOffsets(nil)
		state.runLineBoolEdit(doc, "split", func() bool { return doc.SplitLinesAt(breaks) }, "Split at visual line wraps", "No visual line breaks to split")
	case "Join Lines":
		state.runLineBoolEdit(doc, "join", doc.JoinLines, "Joined selected lines", "Select two or more lines to join")
	case "Reverse Line Order":
		state.runLineBoolEdit(doc, "replace", doc.ReverseLines, "Reversed line order", "Line order unchanged")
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
	case addCursorAboveCommand:
		state.addCursorVertical(true)
	case addCursorBelowCommand:
		state.addCursorVertical(false)
	case addCursorsLineEndsCommand:
		state.addCursorsToLineEnds()
	case "UPPERCASE", "lowercase", "Proper Case", "Proper Case (blend)", "Sentence case", "Sentence case (blend)", "Invert Case", "Random Case":
		spec := editCaseCommands[command]
		state.convertSelectedCase(doc, spec.mode, spec.notice)
	case "Sort Lines Ascending":
		state.runLineBoolEdit(doc, "replace", func() bool { return doc.SortLines(true) }, "Sorted lines ascending", "Lines already sorted")
	case "Sort Lines Descending":
		state.runLineBoolEdit(doc, "replace", func() bool { return doc.SortLines(false) }, "Sorted lines descending", "Lines already sorted")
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
	case "Change History: Margin", "Change History: Indicator", "Change History: Both", "Change History: Off":
		state.setChangeHistoryView(strings.ToLower(strings.TrimPrefix(command, "Change History: ")))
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
		state.runLineCountEdit(doc, "replace", doc.RemoveDuplicateLines, " duplicate line(s) removed")
	case "Sort Ascending (Ignore Case)":
		state.runLineBoolEdit(doc, "replace", func() bool { return doc.SortLinesIgnoreCase(true) }, "Sorted lines ignoring case", "Lines already sorted")
	case "Sort Descending (Ignore Case)":
		state.runLineBoolEdit(doc, "replace", func() bool { return doc.SortLinesIgnoreCase(false) }, "Sorted lines descending ignoring case", "Lines already sorted")
	case "Remove Empty Lines":
		state.runLineCountEdit(doc, "delete", func() int { return doc.RemoveEmptyLines(false) }, " empty line(s) removed")
	case "Remove Blank Lines":
		state.runLineCountEdit(doc, "delete", func() int { return doc.RemoveEmptyLines(true) }, " blank line(s) removed")
	case "Remove Consecutive Duplicates":
		state.runLineCountEdit(doc, "delete", doc.RemoveConsecutiveDuplicateLines, " consecutive duplicate line(s) removed")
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
	default:
		return false
	}
	return true
}
