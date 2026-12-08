package main

import "github.com/vivaui/viva/gfx"

func isByteRangeTarget(target gfx.ID) bool {
	return target == byteRangePanelID ||
		target == byteRangeHeaderCloseID ||
		target == byteRangeStartID ||
		target == byteRangeEndID ||
		target == byteRangeDownID ||
		target == byteRangeUpID ||
		target == byteRangeWrapID ||
		target == byteRangeFindID ||
		target == byteRangeCloseID ||
		target.Scope() == byteRangeModeScope
}

func (state *model) handleShortcut(event gfx.KeyEvent) gfx.EventResult {
	if result, handled := state.largeCompositionKey(event); handled {
		return result
	}
	if state.overlayModal() {
		state.refuseLargeModalKey(event)
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if state.hexView != nil {
		return state.hexKey(event, true)
	}
	if state.editorContext.state.IsOpen() || state.tabContext.state.IsOpen() {
		return gfx.EventResult{Handled: true}
	}
	if result := state.dispatchPaletteShortcut(event); result.Handled {
		return result
	}
	if event.Key == gfx.KeyEnter && !event.Release && event.Target == csvCellInputID {
		if doc := state.activeCSVTableDoc(); state.isCSVTableActive(doc) {
			state.applyCSVCellEdit(doc, state.ensureCSVTable(doc))
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	if res, ok := state.handleSearchHistoryKey(event); ok {
		return res
	}
	if event.Key == gfx.KeyEscape && event.Modifiers == 0 {
		return gfx.EventResult{}
	}
	if state.commandPalette != nil {
		binding, ok := eventShortcut(event)
		return gfx.EventResult{Handled: event.Target != paletteInputID || ok && findShortcut(state.shortcuts, binding) != ""}
	}
	if dialog := state.nppImport; dialog != nil {
		return gfx.EventResult{Handled: dialog.textInput(event.Target) == nil}
	}
	if dialog := state.batchConvert; dialog != nil {
		return gfx.EventResult{Handled: dialog.textInput(event.Target) == nil}
	}
	if state.m5 != nil {
		return gfx.EventResult{Handled: state.m5TextInput(event.Target) == nil}
	}
	if state.mapper != nil {
		return state.shortcutMapperKey(event, true)
	}
	if !state.statusPopup.kind.IsZero() {
		return gfx.EventResult{Handled: true}
	}
	if isComparePreview(event.Target) {
		if result := state.dispatchShortcut(event); result.Handled {
			return result
		}
		return gfx.EventResult{Handled: event.Modifiers&primary() != 0}
	}
	if state.saveSessionOptionsOpen {
		return gfx.EventResult{Handled: true}
	}
	if state.byteRangeOpen && isByteRangeTarget(event.Target) {
		if event.Target == byteRangeStartID || event.Target == byteRangeEndID {
			return gfx.EventResult{}
		}
		return gfx.EventResult{Handled: true}
	}
	if state.columnDialogOpen {
		if state.columnField(event.Target) {
			return gfx.EventResult{}
		}
		return gfx.EventResult{Handled: true}
	}
	if state.preferencesOpen {
		if state.preferencesPage == preferencesShortcutsPage && state.prefMapper != nil && state.prefMapper.capturing {
			return state.shortcutMapperKeyFor(state.prefMapper, event, true, true)
		}
		if state.preferencesSearchField(event.Target) || state.adminSaveCacheField(event.Target) || state.printPreferenceField(event.Target) || (state.preferencesPage == preferencesShortcutsPage && event.Target == prefMapperSearchID) {
			return gfx.EventResult{}
		}
		return gfx.EventResult{Handled: true}
	}
	if state.runDialogOpen {
		if event.Target == runDialogInputID || event.Target == runDialogNameID {
			return gfx.EventResult{}
		}
		return gfx.EventResult{Handled: true}
	}
	if state.clipboardRingUI != nil && state.clipboardRingUI.open {
		if event.Target == clipboardRingFilterID {
			return gfx.EventResult{}
		}
		return gfx.EventResult{Handled: true}
	}
	if state.timeSliceUI != nil && state.timeSliceUI.open {
		if state.timeSliceField(event.Target) != nil {
			return gfx.EventResult{}
		}
		return gfx.EventResult{Handled: true}
	}
	if state.snippetsUI != nil && state.snippetsUI.open {
		if state.snippetFieldTarget(event.Target) != nil {
			return gfx.EventResult{}
		}
		return gfx.EventResult{Handled: true}
	}
	if state.summaryOpen || state.helpMode != noHelp || state.feedback.open || state.onboarding.open ||
		state.sharePackUI.open || (state.logMergeUI != nil && state.logMergeUI.open) ||
		(state.extensions != nil && state.extensions.open) ||
		(state.localHistoryUI != nil && state.localHistoryUI.open) ||
		(state.draftTrashUI != nil && state.draftTrashUI.open) {
		return gfx.EventResult{Handled: true}
	}
	if state.webSearchOpen {
		return gfx.EventResult{Handled: event.Target != webSearchTemplateID}
	}
	if state.windowsDialogOpen {
		if event.Key == gfx.KeyUnknown && event.Text == " " {
			return state.windowsDialogSpace(event)
		}
		return gfx.EventResult{Handled: true}
	}
	if state.tabPicker.open {
		if event.Target == tabPickerInputID {
			return gfx.EventResult{}
		}
		return gfx.EventResult{Handled: true}
	}
	if state.fileResultsVisible() && event.Target == resultsFilterID {
		return gfx.EventResult{}
	}
	if doc := state.activeCSVTableDoc(); state.isCSVTableActive(doc) && (event.Target == csvTableFilterID || event.Target == csvCellInputID) {
		return gfx.EventResult{}
	}
	if state.functionListVisible && state.activeDock() == "functions" && event.Target == functionFilterID {
		return gfx.EventResult{}
	}
	if state.menuOpen == 5 && event.Target == languageFilterID {
		return gfx.EventResult{}
	}
	if state.pipelineVisible() && event.Target == pipelineQueryID {
		return gfx.EventResult{}
	}
	if state.outlineVisible && state.activeDock() == "outline" && event.Target == outlineFilterID {
		return gfx.EventResult{}
	}
	if state.archiveExplorer.visible && state.activeDock() == "archive" && event.Target == archiveFilterID {
		return gfx.EventResult{}
	}
	if state.folderVisible && state.activeDock() == "workspace" && (event.Target == folderFilterInputID || event.Target == folderCrudInputID) {
		return gfx.EventResult{}
	}
	if state.macroSaveOpen || state.macroRunOpen {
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
	if state.dateTimeDialogOpen {
		if event.Target == dateTimeFieldID {
			return gfx.EventResult{}
		}
		return gfx.EventResult{Handled: true}
	}
	if state.renameDoc != nil {
		if event.Target == renameFieldID {
			return gfx.EventResult{}
		}
		return gfx.EventResult{Handled: true}
	}
	if state.renamePlan != nil || state.pendingTrash != nil {
		return gfx.EventResult{Handled: true}
	}
	if state.filesDialogOpen {
		if state.filesDialogField(event.Target) {
			if res, ok := state.handleSearchFieldOptionChord(event); ok {
				return res
			}
			plainText := event.Key == gfx.KeyUnknown && event.Text != "" && event.Modifiers&^gfx.ModifierShift == 0
			inputMethodToggle := event.Modifiers == gfx.ModifierControl &&
				(event.Key == gfx.KeySpace || event.Key == gfx.KeyUnknown && event.Text == " ")
			if plainText || inputMethodToggle {
				return gfx.EventResult{}
			}
		}
		return gfx.EventResult{Handled: true}
	}
	if state.pendingClose >= 0 || state.pendingReload >= 0 || state.replaceConfirmOpen || state.largeReplaceConfirmOpen {
		return gfx.EventResult{Handled: true}
	}
	if res, ok := state.handleSearchFieldOptionChord(event); ok {
		return res
	}
	return state.dispatchShortcut(event)
}
