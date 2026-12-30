package main

import (
	"runtime"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/macro"
)

func (state *model) handleEscapeKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if event.Release {
		return gfx.EventResult{Handled: true}, true
	}
	if state.styleMenuMode != "" {
		state.styleMenuMode = ""
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.markJumpMenuOpen {
		state.markJumpMenuOpen = false
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.macroSaveOpen || state.macroRunOpen {
		state.closeMacroDialog()
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.hashDialogOpen {
		state.closeHashDialog()
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.dateTimeDialogOpen {
		state.closeDateTimeDialog()
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.renameDoc != nil || state.renamePlan != nil {
		state.cancelRename()
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.pendingTrash != nil {
		state.dismissTrash()
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.replaceConfirmOpen {
		state.cancelReplacePreview()
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.largeReplaceConfirmOpen {
		state.cancelLargeReplace()
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.selectedSearchMenuOpen {
		state.selectedSearchMenuOpen = false
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.pendingClose >= 0 {
		state.cancelClose()
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.pendingReload >= 0 {
		state.cancelReload()
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.recentOpen {
		state.recentOpen = false
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.lineMenuOpen {
		state.lineMenuOpen = false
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
	if state.insertDateOpen {
		state.insertDateOpen = false
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.hashMenuOpen {
		state.hashMenuOpen = false
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.productivityMenu != "" {
		state.productivityMenu = ""
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.symbolMenuOpen {
		state.symbolMenuOpen = false
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.viewTabMenuOpen {
		state.viewTabMenuOpen = false
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.themeMenuOpen {
		state.themeMenuOpen = false
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.namedBrowserMenuOpen {
		state.namedBrowserMenuOpen = false
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.foldMenuOpen {
		state.foldMenuOpen = false
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.windowSortMenuOpen {
		state.windowSortMenuOpen = false
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.menuOverflowOpen {
		state.menuOverflowOpen = false
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.caseMenuOpen {
		state.caseMenuOpen = false
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.commentMenuOpen {
		state.commentMenuOpen = false
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.eolMenuOpen {
		state.eolMenuOpen = false
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.sessionMenuOpen {
		state.sessionMenuOpen = false
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.bookmarkMenuOpen {
		state.bookmarkMenuOpen = false
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.changeHistoryMenuOpen {
		state.changeHistoryMenuOpen = false
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.closeMultipleMenuOpen {
		state.closeMultipleMenuOpen = false
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.containingMenuOpen {
		state.containingMenuOpen = false
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.autoMenuOpen {
		state.autoMenuOpen = false
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.blankMenuOpen {
		state.blankMenuOpen = false
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.copyPathsMenuOpen {
		state.copyPathsMenuOpen = false
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.pasteSpecialOpen {
		state.pasteSpecialOpen = false
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.onSelectionMenuOpen {
		state.onSelectionMenuOpen = false
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.multiAllMenuOpen || state.multiNextMenuOpen {
		state.multiAllMenuOpen, state.multiNextMenuOpen = false, false
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.readOnlyMenuOpen {
		state.readOnlyMenuOpen = false
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.menuOpen >= 0 {
		state.closeAllMenus()
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.winAppMenuOpen {
		state.closeAllMenus()
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}, true
	}
	if state.searchAssist.popover != searchPopoverNone {
		state.searchAssist.popover = searchPopoverNone
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.filesDialogOpen {
		state.cancelFilesDialog()
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}, true
	}
	if (state.searchOpen || state.goToOpen) && !(state.fileResultsVisible() && (event.Target == resultsPaneID || event.Target == resultsFilterID || event.Target.Scope() == resultScope || event.Target.Scope() == resultsGroupHeaderScope)) {
		result := gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}
		state.searchOpen, state.goToOpen = false, false
		return result, true
	}
	if state.fileResultsVisible() {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.dismissFileResults(event.Target)}, true
	}
	if state.incrementOpen {
		state.closeIncrementalSearch()
		focus := editorID
		if state.splitEnabled && state.activePane == 1 {
			focus = rightEditorID
		}
		return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}, true
	}
	if doc := state.activeCSVTableDoc(); state.isCSVTableActive(doc) &&
		(event.Target == csvTableFilterID || event.Target == csvCellInputID || event.Target == csvTablePanelID || event.Target.Scope() == csvRowScope || event.Target.Scope() == csvColScope || event.Target.Scope() == csvCellScope) {
		st := state.ensureCSVTable(doc)
		if event.Target == csvCellInputID && st.table != nil && st.editRow >= 0 && st.editCol >= 0 {
			st.cellEditor = text.NewEditor(st.table.Cell(st.editRow, st.editCol))
			return gfx.EventResult{Handled: true, Repaint: true, Focus: csvTableFilterID}, true
		}
		st.open = false
		state.requestEditorCommandFocus()
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}, true
	}
	if state.logFilter != nil && state.logFilter.open &&
		(event.Target == logFilterQueryID || event.Target == logFilterExcludeID || event.Target == logFilterPaneID || event.Target.Scope() == logFilterRowScope || event.Target.Scope() == logFilterPresetScope) {
		state.closeLogFilter()
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}, true
	}
	if event.Modifiers == 0 {
		if result := state.dispatchShortcut(event); result.Handled {
			return result, true
		}
	}
	if state.postIt.active {
		state.command(postItCommand)
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if state.fullscreen {
		state.command(state.fullscreenExitCommand())
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	return gfx.EventResult{}, false
}

func (state *model) handleEditorAndDialogBodyKey(event gfx.KeyEvent) gfx.EventResult {
	if event.Release {
		if state.renamePlan != nil || state.pendingTrash != nil || state.pendingClose >= 0 || state.pendingReload >= 0 ||
			state.replaceConfirmOpen || state.largeReplaceConfirmOpen || isComparePreview(event.Target) {
			return gfx.EventResult{Handled: true}
		}
		if state.dateTimeDialogOpen && event.Target != dateTimeFieldID ||
			(state.macroSaveOpen || state.macroRunOpen) && event.Target != macroNameID && event.Target != macroCountID ||
			state.hashDialogOpen && !(state.hashMode == hashFromText && event.Target == hashInputID) {
			return gfx.EventResult{Handled: true}
		}
		switch event.Key {
		case gfx.KeyEnter, gfx.KeyEscape, gfx.KeyUp, gfx.KeyDown, gfx.KeyLeft, gfx.KeyRight, gfx.KeyHome, gfx.KeyEnd, gfx.KeyPageUp, gfx.KeyPageDown, gfx.KeyTab:
			return gfx.EventResult{Handled: true}
		}
		return gfx.EventResult{}
	}
	if state.renameDoc != nil {
		if event.Key == gfx.KeyEnter && event.Target == renameFieldID {
			state.applyUntitledRename()
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		return gfx.EventResult{}
	}
	if state.dateTimeDialogOpen {
		if event.Key == gfx.KeyEnter && event.Target == dateTimeFieldID {
			state.applyDateTimeSettings()
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		if event.Target == dateTimeFieldID {
			return gfx.EventResult{}
		}
		return gfx.EventResult{Handled: true}
	}
	if state.macroSaveOpen || state.macroRunOpen {
		if event.Key == gfx.KeyEnter && (event.Target == macroNameID || event.Target == macroCountID) {
			state.applyMacroDialog()
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		if event.Target == macroNameID || event.Target == macroCountID {
			return gfx.EventResult{}
		}
		return gfx.EventResult{Handled: true}
	}
	if state.hashDialogOpen {
		if state.hashMode == hashFromText && event.Target == hashInputID {
			return gfx.EventResult{}
		}
		return gfx.EventResult{Handled: true}
	}
	if state.renamePlan != nil || state.pendingTrash != nil {
		return gfx.EventResult{Handled: true}
	}
	if state.filesDialogOpen {
		if event.Key == gfx.KeyEnter && state.filesDialogField(event.Target) {
			if event.Repeat {
				return gfx.EventResult{Handled: true}
			}
			if state.filesReplaceMode {
				state.startReplacePreview()
			} else {
				state.startFileSearch()
			}
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		return gfx.EventResult{}
	}
	if state.pendingClose >= 0 || state.pendingReload >= 0 || state.replaceConfirmOpen || state.largeReplaceConfirmOpen {
		return gfx.EventResult{Handled: true}
	}
	if isComparePreview(event.Target) {
		if result := state.dispatchShortcut(event); result.Handled {
			return result
		}
		result := gfx.EventResult{Handled: true}
		if event.Key == gfx.KeyEscape || event.Key == gfx.KeyTab {
			result.Focus = state.commandEditorFocusID()
		}
		return result
	}
	if result := state.folderWorkspaceKey(event); result.Handled {
		return result
	}
	if res, ok := state.outlinePanelKey(event); ok {
		return res
	}
	if res, ok := state.handleCSVTableKey(event); ok {
		return res
	}
	if (event.Target == editorID || event.Target == rightEditorID) && event.Modifiers == gfx.ModifierAlt|gfx.ModifierShift {
		pane := paneForTarget(event.Target)
		if state.paneDocument(pane).LargeFile() == nil && state.extendRectangleKey(pane, event) {
			state.activatePane(pane)
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	if res, ok := state.handleSearchHistoryKey(event); ok {
		return res
	}
	if event.Target == markdownPreviewID && event.Modifiers&primary() != 0 && !event.Release && (event.Text == "c" || event.Text == "C") {
		if state.copyMarkdownPreviewSelection() {
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	if result := state.dispatchShortcut(event); result.Handled {
		return result
	}
	if event.Target == markdownPreviewID && event.Modifiers == 0 {
		if _, y, ok := state.markdownScrollArea(nil).ScrollForKey(0, state.markdownScrollY, event.Key, 36); ok {
			return state.scrollMarkdownPreviewTo(y)
		}
	}
	if state.resultsOpen && (event.Target == resultsPaneID || event.Target.Scope() == resultScope) {
		rows := state.buildResultDisplayRows()
		visibleMatches := make([]int, 0, len(rows))
		for _, r := range rows {
			if !r.isHeader {
				visibleMatches = append(visibleMatches, r.matchIdx)
			}
		}
		curPos := -1
		for i, mIdx := range visibleMatches {
			if mIdx == state.resultSelected {
				curPos = i
				break
			}
		}
		nextPos := curPos
		handled := true
		switch event.Key {
		case gfx.KeyDown:
			nextPos++
		case gfx.KeyUp:
			if nextPos < 0 {
				nextPos = len(visibleMatches)
			}
			nextPos--
		case gfx.KeyHome:
			nextPos = 0
		case gfx.KeyEnd:
			nextPos = len(visibleMatches) - 1
		case gfx.KeyPageDown:
			if nextPos < 0 {
				nextPos = 0
			} else {
				nextPos += max(1, state.resultVisible)
			}
		case gfx.KeyPageUp:
			if nextPos < 0 {
				nextPos = 0
			} else {
				nextPos -= max(1, state.resultVisible)
			}
		case gfx.KeyEnter:
			if state.resultSelected >= 0 && state.openFileResult(state.resultSelected) {
				state.resultFocusMode = false
				focus := editorID
				if state.splitEnabled && state.activePane == 1 {
					focus = rightEditorID
				}
				return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}
			}
			return gfx.EventResult{Handled: true, Repaint: true}
		default:
			handled = false
		}
		if handled {
			if len(visibleMatches) != 0 {
				nextPos = min(max(0, nextPos), len(visibleMatches)-1)
				state.selectFileResult(visibleMatches[nextPos])
			}
			return gfx.EventResult{Handled: true, Repaint: true, Focus: resultsPaneID}
		}
	}
	if res, ok := state.handleSearchFieldOptionChord(event); ok {
		return res
	}
	if state.searchOpen && event.Target == queryID && event.Key == gfx.KeyEnter {
		if event.Modifiers == gfx.ModifierAlt {
			if state.selectAllFindMatchesAsMultiCursors() {
				return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}
			}
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		state.find(event.Modifiers&gfx.ModifierShift != 0)
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if state.searchOpen && !state.searchReplaceCollapsed() && event.Target == replacementID && event.Key == gfx.KeyEnter {
		if event.Modifiers&(gfx.ModifierAlt|primary()|gfx.ModifierShift) != 0 {
			state.replaceAllInCurrentDoc()
		} else {
			state.replaceCurrentAndFindNext()
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if event.Target == goToFieldID && event.Key == gfx.KeyEnter {
		state.goToLine()
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}
	}
	if state.incrementOpen && event.Target == incrementQueryID && event.Key == gfx.KeyEnter {
		state.findIncremental(event.Modifiers&gfx.ModifierShift != 0, true)
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if state.logFilter != nil && state.logFilter.open && (event.Target == logFilterQueryID || event.Target == logFilterExcludeID) && event.Key == gfx.KeyEnter {
		state.runLogFilter()
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if result := state.splitKey(event, state.splitWidth); result.Handled {
		return result
	}
	pane := paneForTarget(event.Target)
	if pane < 0 || event.Target != editorID && event.Target != rightEditorID {
		return gfx.EventResult{}
	}
	state.activatePane(pane)
	doc := state.paneDocument(pane)
	if doc.LargeFile() != nil {
		return state.largeKey(doc, event)
	}
	if !event.Release && state.handleMultiCursorKey(pane, event) {
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if state.moveShapedHorizontal(pane, doc, event) {
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if state.isReadOnly(doc) && (event.Key == gfx.KeyLeft || event.Key == gfx.KeyRight) {
		modifiers := event.Modifiers &^ gfx.ModifierShift
		extend := event.Modifiers&gfx.ModifierShift != 0
		switch {
		case modifiers == 0:
			if event.Key == gfx.KeyLeft {
				doc.Editor.MoveLeft(extend)
			} else {
				doc.Editor.MoveRight(extend)
			}
			return gfx.EventResult{Handled: true, Repaint: true}
		case modifiers == gfx.ModifierControl || runtime.GOOS == "darwin" && modifiers == gfx.ModifierAlt:
			doc.Editor.MoveWord(event.Key == gfx.KeyRight, extend)
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	if command, ok := components.CodeEditorCommandForKey(event); event.Key == gfx.KeyTab && ok {
		if state.isReadOnly(doc) {
			state.notice = "Read-only document"
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		if event.Modifiers == 0 && state.tryExpandSnippetAtCaret(doc, pane) {
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		state.cancelLiveComposition()
		state.applyCodeCommand(doc, command)
		state.recordMacro(doc, macro.Step{Kind: macro.CodeStep, Code: command})
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	movement, extend := components.TextareaMovementForKey(event.Key, event.Modifiers)
	if movement == components.TextareaMoveNone {
		return gfx.EventResult{}
	}
	value := state.cachedDocText(doc)
	next := state.codeEditorForPane(pane).Move(value, doc.Editor.ByteOffset(doc.Editor.Caret()), movement)
	doc.Editor.MoveTo(doc.Editor.RuneIndex(next), extend)
	if state.macroRecording {
		state.cancelMacroUnsupported("movement")
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}
