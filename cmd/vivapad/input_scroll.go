package main

import (
	"github.com/vivaui/viva/gfx"
	"vivapad/internal/document"
	"vivapad/internal/wheelsmooth"
)

func scrollBoundedOffset(offset *int, total, visible, stepMag int, rowH float32, event gfx.ScrollEvent) gfx.EventResult {
	step := stepMag
	if event.StepY(rowH) < 0 {
		step = -stepMag
	}
	*offset = min(max(0, *offset+step), max(0, total-visible))
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (state *model) handleScroll(event gfx.ScrollEvent) gfx.EventResult {
	if es := state.extensions; es != nil && es.open && es.pending != nil {
		if event.Target == extConsentListID {
			return scrollBoundedOffset(&es.consentOffset, len(es.pending.cmd.Permissions), max(1, es.consentVisible), 1, 22, event)
		}
		return gfx.EventResult{Handled: true}
	}
	if state.replaceConfirmOpen && state.replacePlan != nil &&
		(event.Target == replaceConfirmListID || event.Target.Scope() == replaceFileCheckScope) {
		return scrollBoundedOffset(&state.searchAssist.replaceConfirmOffset, len(state.replacePlan.Changes), max(1, state.searchAssist.replaceConfirmVisible), 1, 26, event)
	}
	if state.overlayModal() {
		return gfx.EventResult{Handled: true}
	}
	if state.searchOpen && state.searchAssist.popover != searchPopoverNone &&
		(event.Target == searchPopoverPanelID || event.Target.Scope() == searchPopoverScope) {
		total := len(regexQuickPresets)
		if state.searchAssist.popover == searchPopoverFindHistory {
			total = len(state.searchAssist.findHistory)
		} else if state.searchAssist.popover == searchPopoverReplaceHistory {
			total = len(state.searchAssist.replaceHistory)
		}
		return scrollBoundedOffset(&state.searchAssist.popoverOffset, total, max(1, state.searchAssist.popoverVisible), 1, 28, event)
	}
	if state.hexView != nil {
		return state.hexScroll(event)
	}
	if palette := state.commandPalette; palette != nil {
		if palette.visible > 0 && (event.Target == palettePanelID || event.Target.Scope() == paletteRowScope) {
			palette.offset = min(max(0, palette.offset+scrollListStep(event)), max(0, len(palette.matches)-palette.visible))
			palette.selected = min(max(palette.selected, palette.offset), palette.offset+palette.visible-1)
			palette.navigated = true
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if dialog := state.nppImport; dialog != nil {
		if event.Target == nppListID || event.Target.Scope() == nppRows {
			dialog.offset = max(0, dialog.offset+scrollListStep(event))
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if dialog := state.batchConvert; dialog != nil {
		if event.Target == batchListID || event.Target.Scope() == batchRows {
			dialog.offset = min(max(0, dialog.offset+scrollListStep(event)), max(0, dialog.rowCount()-dialog.visible))
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if state.m5 != nil {
		return gfx.EventResult{Handled: true}
	}
	if state.mapper != nil {
		if event.Target == mapperPanelID || event.Target == mapperPrevID || event.Target == mapperNextID || event.Target.Scope() == mapperRows {
			state.mapper.offset = min(max(0, state.mapper.offset+scrollListStep(event)), max(0, len(state.mapper.rows)-max(1, state.mapper.visible)))
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if state.preferencesOpen && state.preferencesPage == preferencesShortcutsPage && state.prefMapper != nil &&
		(event.Target == prefMapperPanelID || event.Target == prefMapperPrevID || event.Target == prefMapperNextID || event.Target.Scope() == prefMapperRows) {
		state.prefMapper.offset = min(max(0, state.prefMapper.offset+scrollListStep(event)), max(0, len(state.prefMapper.rows)-max(1, state.prefMapper.visible)))
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if !state.statusPopup.kind.IsZero() {
		if event.Target == statusMenuID || event.Target == statusLanguageFilterID || event.Target == statusPreviousID || event.Target == statusNextID || event.Target.Scope() == statusChoiceScope {
			items, _ := state.statusPopupItems()
			state.statusPopup.offset = min(max(0, state.statusPopup.offset+scrollListStep(event)), max(0, len(items)-max(1, state.statusPopup.visible)))
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if isComparePreview(event.Target) {
		if view := state.activeComparison(); view != nil {
			if ed, side, _ := comparePreviewTargetEditor(view, event.Target); ed != nil {
				result := ed.Scroll(event)
				state.syncCompareFrom(view, side)
				return result
			}
		}
		return gfx.EventResult{Handled: true}
	}
	if state.saveSessionOptionsOpen || state.columnDialogOpen ||
		(state.byteRangeOpen && (event.Target == byteRangePanelID || event.Target.Scope() == byteRangeModeScope || event.Target == byteRangeStartID || event.Target == byteRangeEndID)) {
		return gfx.EventResult{Handled: true}
	}
	if state.preferencesOpen {
		if state.printPreferenceField(event.Target) || state.prefStyleField(event.Target) {
			return gfx.EventResult{}
		}
		if state.preferencesMaxScroll > 0 {
			step := float32(36)
			if event.StepY(36) < 0 {
				step = -36
			}
			if next := min(max(0, state.preferencesScrollY+step), state.preferencesMaxScroll); next != state.preferencesScrollY {
				state.preferencesScrollY = next
				return gfx.EventResult{Handled: true, Repaint: true}
			}
		}
		return gfx.EventResult{Handled: true}
	}
	if state.menuOpen == 0 && (event.Target == fileMenuPanelID || event.Target == fileMenuPreviousID || event.Target == fileMenuNextID || event.Target.Scope() == menuItemScope) {
		hadFlyout := state.activeFlyoutParentCommand() != ""
		res := scrollBoundedOffset(&state.fileMenuOffset, fileMenuCount(), state.fileMenuVisible, 1, 20, event)
		state.closeFlyoutSubmenusOnly()
		res.Repaint = res.Repaint || hadFlyout
		return res
	}
	if state.menuOpen == menuIndexRun && (event.Target == runMenuPanelID || event.Target == menuBackID || event.Target == runOpenID || event.Target == runMenuPreviousID || event.Target == runMenuNextID || event.Target.Scope() == runNamedScope) {
		return scrollBoundedOffset(&state.runMenuOffset, len(state.namedRuns)+2, state.runMenuVisible, 1, 24, event)
	}
	if state.menuOpen == 1 && (event.Target == editMenuPanelID || event.Target == editMenuPreviousID || event.Target == editMenuNextID || event.Target.Scope() == menuItemScope) {
		hadFlyout := state.activeFlyoutParentCommand() != ""
		res := scrollBoundedOffset(&state.editMenuOffset, len(state.menuCommandsFor(1)), state.editMenuVisible, 1, 24, event)
		state.closeFlyoutSubmenusOnly()
		res.Repaint = res.Repaint || hadFlyout
		return res
	}
	if state.menuOpen == 2 && (event.Target == searchMenuPanelID || event.Target == searchMenuPreviousID || event.Target == searchMenuNextID || event.Target.Scope() == menuItemScope) {
		hadFlyout := state.activeFlyoutParentCommand() != ""
		res := scrollBoundedOffset(&state.searchMenuOffset, len(state.menuCommandsFor(2)), state.searchMenuVisible, 1, 24, event)
		state.closeSearchSubmenus()
		state.closeFlyoutSubmenusOnly()
		res.Repaint = res.Repaint || hadFlyout
		res.Focus = searchMenuPanelID
		return res
	}
	if (state.markJumpMenuOpen && event.Target.Scope() == markJumpScope) || (state.styleMenuMode != "" && event.Target.Scope() == styleMenuScope) {
		return gfx.EventResult{Handled: true}
	}
	if state.menuOpen == 3 && (event.Target == viewMenuPanelID || event.Target == viewMenuPreviousID || event.Target == viewMenuNextID || event.Target == menuBackID || event.Target.Scope() == menuItemScope) {
		hadFlyout := state.activeFlyoutParentCommand() != ""
		res := scrollBoundedOffset(&state.viewMenuOffset, len(state.menuCommandsFor(3)), state.viewMenuVisible, 1, 20, event)
		state.closeFlyoutSubmenusOnly()
		res.Repaint = res.Repaint || hadFlyout
		return res
	}
	if state.menuOpen == menuIndexSettings && (event.Target == settingsMenuPanelID || event.Target == settingsMenuPreviousID || event.Target == settingsMenuNextID || event.Target == menuBackID || event.Target.Scope() == menuItemScope) {
		res := scrollBoundedOffset(&state.settingsMenuOffset, len(state.menuCommandsFor(menuIndexSettings)), state.settingsMenuVisible, 1, 22, event)
		state.closeFlyoutSubmenusOnly()
		return res
	}
	if state.menuOpen == menuIndexTools && (event.Target == toolsMenuPanelID || event.Target == toolsMenuPreviousID || event.Target == toolsMenuNextID || event.Target == menuBackID || event.Target.Scope() == menuItemScope) {
		hadFlyout := state.activeFlyoutParentCommand() != ""
		res := scrollBoundedOffset(&state.toolsMenuOffset, len(state.menuCommandsFor(menuIndexTools)), state.toolsMenuVisible, 1, 22, event)
		state.closeFlyoutSubmenusOnly()
		res.Repaint = res.Repaint || hadFlyout
		return res
	}
	if state.summaryOpen || state.helpMode != noHelp || state.webSearchOpen || state.feedback.open || state.onboarding.open {
		return gfx.EventResult{Handled: true}
	}
	if state.activeDock() == "characters" && (event.Target == characterPanelID || event.Target.Scope() == characterCellScope) {
		step := 1
		if event.StepY(21) < 0 {
			step = -1
		}
		state.moveCharacterPanel(step)
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if state.activeDock() == "projects" && (event.Target == projectsPanelID || event.Target.Scope() == projectRows || event.Target.Scope() == projectRemoveRows) {
		state.projects.offset = max(0, state.projects.offset+scrollListStep(event))
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if state.documentListVisible && state.activeDock() == "documents" &&
		(event.Target == documentListPanelID || event.Target.Scope() == documentListRowScope || event.Target.Scope() == documentListRowCloseScope) {
		return scrollBoundedOffset(&state.documentListOffset, len(state.documentListRows), state.documentListVisibleRows, 1, 23, event)
	}
	if state.menuOpen == 11 && (event.Target == windowRecentPanelID || event.Target == windowRecentPreviousID || event.Target == windowRecentNextID || event.Target.Scope() == windowRecentScope) {
		return scrollBoundedOffset(&state.windowRecentOffset, min(40, len(state.activeViewTabs())), state.windowRecentVisible, 1, 23, event)
	}
	if state.windowsDialogOpen {
		if event.Target == windowsPanelID || event.Target.Scope() == windowsRowScope {
			return state.scrollWindowsDialog(event)
		}
		return gfx.EventResult{Handled: true}
	}
	if state.tabPicker.open {
		if state.tabPickerContainsTarget(event.Target) {
			return state.scrollTabOverflowPicker(event)
		}
		return gfx.EventResult{Handled: true}
	}
	if state.functionListVisible && state.activeDock() == "functions" && (event.Target == functionPanelID || event.Target.Scope() == functionSymbolScope) {
		return state.scrollFunctionList(event)
	}
	if state.outlineVisible && state.activeDock() == "outline" {
		if event.Target == outlineQueryPreviewID {
			return scrollBoundedOffset(&state.outlineQueryScroll, state.outlineQueryTotal, max(1, state.outlineQueryVisible), 2, 15.5, event)
		}
		if event.Target == outlinePanelID || event.Target.Scope() == outlineRowScope || event.Target.Scope() == outlineToggleScope {
			return state.scrollOutlinePanel(event)
		}
	}
	if state.archiveExplorer.visible && state.activeDock() == "archive" && (event.Target == archivePanelID || event.Target.Scope() == archiveRowScope || event.Target.Scope() == archiveCheckScope) {
		return state.scrollArchivePanel(event)
	}
	if state.markdownPreviewOpen && (event.Target == markdownPreviewID || event.Target == markdownPreviewBarID || event.Target.Scope() == markdownLinkScope || event.Target.Scope() == markdownCodeCopyScope) {
		return state.scrollMarkdownPreviewTo(state.markdownScrollY + event.StepYIn(36, state.markdownBody.Height))
	}
	if state.snippetsUI != nil && state.snippetsUI.open {
		if state.snippetsUI.creating && (event.Target == snippetsBodyID || event.Target == snippetsBodyScrollID || event.Target == snippetsBodyHorizID) {
			return state.snippetsUI.bodyEditor.Scroll(event)
		}
		if event.Target == snippetsListID || event.Target.Scope() == snippetsRowScope {
			return scrollBoundedOffset(&state.snippetsUI.offset, len(state.snippetsUI.filtered), max(1, state.snippetsUI.visible), 1, 44, event)
		}
	}
	if event.Target == csvInspectorPanelID || event.Target.Scope() == csvInspectorCopyScope {
		if doc := state.activeCSVTableDoc(); state.isCSVTableActive(doc) {
			st := state.ensureCSVTable(doc)
			return scrollBoundedOffset(&st.inspectorScroll, len(st.headers()), max(1, st.inspectorVis), 2, 32, event)
		}
	}
	if event.Target == csvTablePanelID || event.Target.Scope() == csvRowScope || event.Target.Scope() == csvColScope || event.Target.Scope() == csvColResizeScope || event.Target.Scope() == csvCellScope {
		if doc := state.activeCSVTableDoc(); state.isCSVTableActive(doc) {
			st := state.ensureCSVTable(doc)
			cols := st.headers()
			if (event.DeltaX != 0 || event.Modifiers&gfx.ModifierShift != 0) && len(cols) > 1 {
				dx := event.StepX(40)
				if dx == 0 && event.Modifiers&gfx.ModifierShift != 0 {
					dx = event.StepY(40)
				}
				if dx != 0 {
					cStep := 1
					if dx < 0 {
						cStep = -1
					}
					minCol := 0
					if st.freezeFirstCol && len(cols) > 1 {
						minCol = 1
					}
					st.scrollCol = min(max(minCol, st.scrollCol+cStep), max(minCol, len(cols)-1))
					return gfx.EventResult{Handled: true, Repaint: true}
				}
			}
			return scrollBoundedOffset(&st.scrollRow, st.activeRowCount(), max(1, st.visibleRows), 3, 24, event)
		}
	}
	if state.localHistoryUI != nil && state.localHistoryUI.open {
		if event.Target == localHistoryPreviewID {
			return scrollBoundedOffset(&state.localHistoryUI.previewOffset, len(state.localHistoryUI.diffRows), max(1, state.localHistoryUI.previewVisible), 3, 17, event)
		}
		if event.Target == localHistoryListID || event.Target.Scope() == localHistoryRowScope {
			return scrollBoundedOffset(&state.localHistoryUI.offset, len(state.localHistoryUI.entries), max(1, state.localHistoryUI.visible), 1, 42, event)
		}
	}
	if state.clipboardRingUI != nil && state.clipboardRingUI.open {
		if event.Target == clipboardRingPreviewID {
			return scrollBoundedOffset(&state.clipboardRingUI.previewOffset, state.clipboardRingUI.previewLines, max(1, state.clipboardRingUI.previewVisible), 3, 18, event)
		}
		if event.Target == clipboardRingListID || event.Target.Scope() == clipboardRingRowScope || event.Target.Scope() == clipboardRingPinScope || event.Target.Scope() == clipboardRingDelScope {
			return scrollBoundedOffset(&state.clipboardRingUI.offset, len(state.clipboardRingUI.filtered), max(1, state.clipboardRingUI.visible), 1, 42, event)
		}
	}
	if state.draftTrashUI != nil && state.draftTrashUI.open {
		if event.Target == draftTrashPreviewID {
			return scrollBoundedOffset(&state.draftTrashUI.previewOffset, state.draftTrashUI.previewTotal, max(1, state.draftTrashUI.previewVisible), 3, 18, event)
		}
		if event.Target == draftTrashListID || event.Target.Scope() == draftTrashRowScope {
			return scrollBoundedOffset(&state.draftTrashUI.offset, len(state.draftTrashUI.filtered), max(1, state.draftTrashUI.visible), 1, 44, event)
		}
	}
	if state.pipelineVisible() && (event.Target == pipelinePaneID || event.Target == pipelineQueryID) {
		return state.scrollPipelinePanel(event)
	}
	if state.documentMapVisible && event.Target == documentMapID {
		result := state.codeEditor().Scroll(event)
		state.syncScrollFrom(state.activePane)
		return result
	}
	if state.menuOpen == menuIndexLanguage && (event.Target == languagePanelID || event.Target == menuBackID || event.Target == languageFilterID || event.Target == udlManagerID || event.Target == languageMoreToggleID || event.Target == languagePrevID || event.Target == languageNextID || event.Target.Scope() == menuItemScope) {
		return scrollBoundedOffset(&state.languageOffset, state.languageSubmenuItemCount(), state.languageVisible, 1, 22, event)
	}
	if state.macroRunOpen && state.macroSourceOpen && (event.Target == macroSourcePrevID || event.Target == macroSourceNextID || event.Target.Scope() == macroSourceScope) {
		return scrollBoundedOffset(&state.macroSourceOffset, state.macroSourceCount(), state.macroSourceVisible, 1, 24, event)
	}
	if state.renameDoc != nil || state.renamePlan != nil || state.pendingTrash != nil {
		return gfx.EventResult{Handled: true}
	}
	if state.hashDialogOpen {
		if event.Target == hashInputID && state.hashMode == hashFromText {
			state.hashInputLayout.ScrollBy(event.DeltaY)
		} else if event.Target == hashResultID {
			state.hashResultLayout.ScrollBy(event.DeltaY)
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if state.lineMenuOpen && state.menuOpen == 1 && (event.Target == linePanelID || event.Target == linePrevID || event.Target == lineNextID || event.Target.Scope() == lineScope) {
		return scrollBoundedOffset(&state.lineMenuOffset, len(lineCommands), state.lineMenuVisible, 1, 24, event)
	}
	if state.charsetMenuOpen && (state.menuOpen == 0 || state.menuOpen == 4) && (event.Target == charsetPanelID || event.Target == charsetPrevID || event.Target == charsetNextID || event.Target.Scope() == charsetScope) {
		return scrollBoundedOffset(&state.charsetOffset, len(document.LegacyEncodings()), state.charsetVisible, 1, 22, event)
	}
	if state.savedMacroMenuOpen && state.menuOpen == 8 && (event.Target == savedMacroPanelID || event.Target == savedMacroPrevID || event.Target == savedMacroNextID || event.Target.Scope() == savedMacroScope) {
		return scrollBoundedOffset(&state.savedMacroOffset, len(state.namedMacros), state.savedMacroVisible, 1, 22, event)
	}
	if state.viewTabMenuOpen && state.menuOpen == 3 && (event.Target == viewTabPanelID || event.Target == viewTabPreviousID || event.Target == viewTabNextID || event.Target.Scope() == viewTabScope) {
		return scrollBoundedOffset(&state.viewTabOffset, len(viewTabCommands), state.viewTabVisible, 1, 21, event)
	}
	if state.folderVisible && (event.Target == folderPanelID || event.Target.Scope() == folderRowScope) {
		state.folderWatchRefreshPending = false
		visible := max(1, int((event.Viewport.Height-state.topChromeHeight()-statusHeight-36)/22))
		return scrollBoundedOffset(&state.folderOffset, len(state.folderRows()), visible, 1, 22, event)
	}
	if _, pane, ok := state.tabByHitTarget(event.Target); ok || event.Target == tabBarID || (state.splitEnabled && (event.Target == leftPaneID || event.Target == rightPaneID)) {
		delta := event.DeltaX
		if delta == 0 {
			delta = event.DeltaY
		}
		if delta != 0 {
			step := 1
			if delta < 0 {
				step = -1
			}
			if event.Target == rightPaneID || pane == 1 {
				docs := state.paneTabs(1)
				state.paneTabOffset[1] = min(max(0, state.paneTabOffset[1]+step), max(0, len(docs)-max(1, state.paneTabVisible[1])))
			} else if event.Target == leftPaneID || pane == 0 {
				docs := state.paneTabs(0)
				state.paneTabOffset[0] = min(max(0, state.paneTabOffset[0]+step), max(0, len(docs)-max(1, state.paneTabVisible[0])))
			} else if !state.splitEnabled && (ok || event.Target == tabBarID) {
				state.tabOffset = min(max(0, state.tabOffset+step), max(0, len(state.space.Documents)-max(1, state.tabVisible)))
			}
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	if event.Target == resultsPaneID || event.Target == resultsScrollbarID || event.Target.Scope() == resultScope || event.Target.Scope() == resultsGroupHeaderScope {
		before := state.resultOffset
		res := scrollBoundedOffset(&state.resultOffset, state.resultDisplayRowCount(), max(1, state.resultVisible), 1, resultRowHeight, event)
		if state.resultOffset != before {
			state.resultScrolled = true
		}
		return res
	}
	if state.logMergeUI != nil && state.logMergeUI.open &&
		(event.Target == mergeListID || event.Target.Scope() == mergeDelScope) {
		return scrollBoundedOffset(&state.logMergeUI.offset, len(state.logMergeUI.sources), max(1, state.logMergeUI.visible), 1, 28, event)
	}
	if lf := state.logFilter; lf != nil && lf.open && (event.Target == logJSONPanelID || event.Target.Scope() == logJSONFieldScope) {
		if lf.jsonDiffOpen {
			return scrollBoundedOffset(&lf.jsonDiffOffset, len(lf.jsonDiffRows), max(1, lf.jsonDiffVisible), 1, 18, event)
		}
		return scrollBoundedOffset(&lf.jsonScroll, lf.jsonFieldCount, max(1, lf.jsonVisible), 1, 20, event)
	}
	if lf := state.logFilter; lf != nil && lf.open && (event.Target == logFilterPaneID || event.Target.Scope() == logFilterRowScope) {
		return scrollBoundedOffset(&lf.offset, len(lf.result.Matches), max(1, lf.visible), 1, 22, event)
	}
	pane := paneForTarget(event.Target)
	if pane < 0 || pane == 1 && !state.splitEnabled {
		return gfx.EventResult{}
	}
	if event.Phase == gfx.ScrollPhaseWheel && event.DeltaY != 0 &&
		(event.Modifiers == gfx.ModifierControl || event.Modifiers == primary()) {
		return state.zoomWheel(pane, event)
	}
	state.wheelZoomDelta[pane] = 0
	if doc := state.paneDocument(pane); doc.LargeFile() != nil {
		return state.scrollLarge(pane, doc, event)
	}
	if state.smoothWheel && (state.application != nil || state.forceSmoothWheel) && !event.Precise && event.Pages == 0 && wheelsmooth.IsDiscreteWheel(event.DeltaX, event.DeltaY) {
		linePx := max(float32(16), float32(state.paneFontSize(pane))*1.45)
		// StepY already returns pixels, including the system's wheel-line setting.
		if targetPx := event.StepY(linePx); targetPx != 0 {
			if state.wheelSmooth[pane].Active() && state.wheelSmoothModifiers[pane] != event.Modifiers {
				// A pending impulse belongs to the modifier state that created it.
				// Drop it before accepting a different axis so Shift-wheel cannot
				// redirect the tail of a plain-wheel animation, or vice versa.
				state.wheelSmooth[pane].Reset()
			}
			state.wheelSmoothModifiers[pane] = event.Modifiers
			event.DeltaY = state.wheelSmooth[pane].Push(targetPx)
			event.Precise = true
		}
	}
	ed := state.codeEditorForPane(pane)
	result := ed.Scroll(event)
	if doc := state.paneDocument(pane); doc != nil && state.monitors[doc] != nil {
		if state.monitorPaused == nil {
			state.monitorPaused = make(map[*document.Document]bool)
		}
		if event.DeltaY < 0 && ed.ScrollY() < ed.MaxScrollY()-2 {
			state.monitorPaused[doc] = true
		} else if ed.ScrollY() >= ed.MaxScrollY()-2 {
			delete(state.monitorPaused, doc)
		}
	}
	state.syncScrollFrom(pane)
	return result
}
