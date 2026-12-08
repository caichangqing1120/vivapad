package main

import "github.com/vivaui/viva/gfx"

func (state *model) handleKey(event gfx.KeyEvent) gfx.EventResult {
	if result, handled := state.largeCompositionKey(event); handled {
		return result
	}
	if state.overlayModal() {
		state.refuseLargeModalKey(event)
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if state.hexView != nil {
		return state.hexKey(event, false)
	}
	if state.editorContext.state.IsOpen() {
		if event.Key == gfx.KeyEscape && !event.Release {
			state.editorContext.state = state.editorContext.state.Escape()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}
		}
		return gfx.EventResult{Handled: true}
	}
	if state.tabContext.state.IsOpen() {
		if event.Key == gfx.KeyEscape && !event.Release {
			state.tabContext.state = state.tabContext.state.Escape()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}
		}
		return gfx.EventResult{Handled: true}
	}
	if result := state.dispatchPaletteShortcut(event); result.Handled {
		return result
	}
	if state.commandPalette != nil {
		return state.paletteKey(event)
	}
	if state.nppImport != nil {
		state.refuseLargeModalKey(event)
		if event.Key == gfx.KeyEscape && !event.Release {
			if state.closeNPPImportDialog() {
				return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}
			}
			return gfx.EventResult{Handled: true}
		}
		return gfx.EventResult{}
	}
	if state.batchConvert != nil {
		if event.Key == gfx.KeyEscape && !event.Release {
			if state.closeBatchConvertDialog() {
				return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}
			}
			return gfx.EventResult{Handled: true}
		}
		return gfx.EventResult{}
	}
	if state.m5 != nil {
		if event.Key == gfx.KeyEscape && !event.Release {
			state.closeM5Dialog()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}
		}
		return gfx.EventResult{}
	}
	if state.mapper != nil {
		return state.shortcutMapperKey(event, false)
	}
	if !state.statusPopup.kind.IsZero() && event.Key == gfx.KeyEscape {
		state.statusPopup = statusPopup{}
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}
	}
	if !state.statusPopup.kind.IsZero() {
		return gfx.EventResult{}
	}
	if event.Key == gfx.KeyEscape && state.largeSearch != nil {
		doc := state.largeSearch.doc
		state.cancelLargeSearch()
		state.setLargeSearchNotice(doc, "Search canceled")
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if state.markDialogOpen {
		if event.Key == gfx.KeyEscape && state.menuOpen < 0 {
			state.markDialogOpen = false
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		if event.Key == gfx.KeyEnter && event.Target == queryID {
			state.markAll()
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	if state.saveSessionOptionsOpen {
		if event.Key == gfx.KeyEscape {
			state.saveSessionOptionsOpen = false
		} else if event.Key == gfx.KeyEnter {
			state.saveNPPSession(state.saveSessionIncludeWorkspace)
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if state.byteRangeOpen {
		if event.Key == gfx.KeyEscape {
			state.byteRangeOpen = false
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		if event.Key == gfx.KeyEnter && (event.Target == byteRangeStartID || event.Target == byteRangeEndID || event.Target == byteRangeFindID) {
			state.findByteRange()
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		if event.Target == byteRangeStartID || event.Target == byteRangeEndID {
			return gfx.EventResult{}
		}
		if isByteRangeTarget(event.Target) {
			return gfx.EventResult{Handled: true}
		}
	}
	if state.columnDialogOpen {
		if event.Key == gfx.KeyEscape {
			state.columnDialogOpen = false
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		if event.Key == gfx.KeyEnter && state.columnField(event.Target) {
			state.applyColumnDialog()
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		if state.columnField(event.Target) {
			return gfx.EventResult{}
		}
		return gfx.EventResult{Handled: true}
	}
	if state.preferencesOpen {
		if state.preferencesPage == preferencesShortcutsPage && state.prefMapper != nil && state.prefMapper.capturing {
			return state.shortcutMapperKeyFor(state.prefMapper, event, false, true)
		}
		if event.Key == gfx.KeyEscape {
			state.escapePreferences()
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		if event.Key == gfx.KeyEnter && state.adminSaveCacheField(event.Target) {
			state.applyAdminSaveCacheDraft()
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		if state.preferencesSearchField(event.Target) || state.adminSaveCacheField(event.Target) || state.printPreferenceField(event.Target) || (state.preferencesPage == preferencesShortcutsPage && event.Target == prefMapperSearchID) {
			return gfx.EventResult{}
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if state.runDialogOpen {
		switch event.Key {
		case gfx.KeyEscape:
			state.cancelRunDialog()
			return gfx.EventResult{Handled: true, Repaint: true}
		case gfx.KeyEnter:
			if event.Target == runDialogInputID || event.Target == runDialogNameID {
				state.applyRunDialog()
				return gfx.EventResult{Handled: true, Repaint: true}
			}
		}
		if event.Target == runDialogInputID || event.Target == runDialogNameID {
			return gfx.EventResult{}
		}
		return gfx.EventResult{Handled: true}
	}
	if state.extensions != nil && state.extensions.open {
		if event.Key == gfx.KeyEscape && !event.Release {
			if state.extensions.pending != nil {
				state.denyExtensionConsent()
				return gfx.EventResult{Handled: true, Repaint: true}
			}
			state.closeExtensionsDialog()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}
		}
		return gfx.EventResult{Handled: true}
	}
	if state.sharePackUI.open {
		if event.Key == gfx.KeyEscape && !event.Release {
			state.closeSharePackDialog()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}
		}
		return gfx.EventResult{Handled: true}
	}
	if state.logMergeUI != nil && state.logMergeUI.open {
		if event.Key == gfx.KeyEscape && !event.Release {
			state.closeLogMergeDialog()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}
		}
		return gfx.EventResult{Handled: true}
	}
	if state.onboarding.open {
		if event.Key == gfx.KeyEscape {
			state.closeOnboardingDialog()
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		return gfx.EventResult{}
	}
	if state.feedback.open {
		if event.Key == gfx.KeyEscape {
			state.closeFeedbackDialog()
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		return gfx.EventResult{}
	}
	if state.helpMode != noHelp {
		if event.Key == gfx.KeyEscape {
			state.closeHelp()
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		return gfx.EventResult{}
	}
	if state.webSearchOpen {
		switch {
		case event.Key == gfx.KeyEscape:
			state.closeWebSearchSettings()
		case event.Key == gfx.KeyEnter && event.Target == webSearchTemplateID:
			state.saveWebSearchSettings()
		default:
			return gfx.EventResult{}
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if state.snippetsUI != nil && state.snippetsUI.open {
		if event.Key == gfx.KeyEscape && !event.Release {
			if state.snippetsUI.creating {
				state.snippetsUI.creating = false
			} else {
				state.closeSnippetsDialog()
				return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}
			}
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		if state.snippetFieldTarget(event.Target) != nil {
			return gfx.EventResult{}
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if state.localHistoryUI != nil && state.localHistoryUI.open {
		if event.Key == gfx.KeyEscape && !event.Release {
			state.closeLocalHistoryDialog()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if state.clipboardRingUI != nil && state.clipboardRingUI.open {
		return state.handleClipboardRingKey(event)
	}
	if state.timeSliceUI != nil && state.timeSliceUI.open {
		if event.Key == gfx.KeyEscape && !event.Release {
			state.closeTimeSliceDialog()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}
		}
		if event.Key == gfx.KeyEnter && !event.Release && !state.timeSliceUI.running {
			state.runTimeSliceExtract()
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		if state.timeSliceField(event.Target) != nil {
			return gfx.EventResult{}
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if state.draftTrashUI != nil && state.draftTrashUI.open {
		if event.Key == gfx.KeyEscape && !event.Release {
			state.closeDraftTrashDialog()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}
		}
		if event.Key == gfx.KeyEnter && !event.Release && state.draftTrashUI.selected >= 0 {
			state.restoreSelectedDraft()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if state.summaryOpen {
		if event.Key == gfx.KeyEscape || event.Key == gfx.KeyEnter {
			state.summaryOpen = false
			return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if state.windowsDialogOpen {
		return state.windowsDialogKey(event)
	}
	if result, handled := state.handleTabOverflowPickerKey(event); handled {
		return result
	}
	if state.functionListVisible && state.activeDock() == "functions" && event.Target == functionFilterID {
		if result, handled := state.functionListKey(event); handled {
			return result
		}
	}
	if state.menuOpen == 5 && event.Target == languageFilterID {
		return gfx.EventResult{}
	}
	if result, handled := state.handlePipelineKey(event); handled {
		return result
	}
	if state.fileResultsVisible() && event.Target == resultsFilterID {
		if result, handled := state.outlineFilterKey(event); handled {
			return result
		}
	}
	if state.outlineVisible && state.activeDock() == "outline" && event.Target == outlineFilterID {
		if result, handled := state.outlineFilterKey(event); handled {
			return result
		}
	}
	if state.archiveExplorer.visible && state.activeDock() == "archive" && event.Target == archiveFilterID {
		if result, handled := state.outlineFilterKey(event); handled {
			return result
		}
	}
	if state.folderVisible && state.activeDock() == "workspace" {
		if result, handled := state.handleFolderCrudKey(event); handled {
			return result
		}
	}
	if state.wordCompletion != nil {
		if !state.validWordCompletion() {
			state.wordCompletion = nil
		} else {
			switch event.Key {
			case gfx.KeyEscape:
				state.wordCompletion = nil
				focus := editorID
				if state.activePane == 1 {
					focus = rightEditorID
				}
				return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}
			case gfx.KeyDown, gfx.KeyUp:
				current := state.wordCompletion
				step := 1
				if event.Key == gfx.KeyUp {
					step = -1
				}
				current.selected = (current.selected + step + len(current.items)) % len(current.items)
				state.wordFocusPending = true
				return gfx.EventResult{Handled: true, Repaint: true}
			case gfx.KeyEnter, gfx.KeyTab:
				state.acceptWordCompletion(state.wordCompletion.selected)
				focus := editorID
				if state.activePane == 1 {
					focus = rightEditorID
				}
				return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}
			default:
				state.wordCompletion = nil
			}
		}
	}
	if result, handled := state.changeHistoryMenuKey(event); handled {
		return result
	}
	if result, handled := state.bookmarkMenuKey(event); handled {
		return result
	}
	if result, handled := state.productivityMenuKey(event); handled {
		return result
	}
	if result, handled := state.recentMenuKey(event); handled {
		return result
	}
	if event.Key == gfx.KeyEscape && state.menuOpen < 0 && !state.menuOverflowOpen && state.calltip != nil {
		state.calltip = nil
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}
	}
	if event.Key == gfx.KeyEscape {
		if res, handled := state.handleEscapeKey(event); handled {
			return res
		}
	}
	return state.handleEditorAndDialogBodyKey(event)
}
