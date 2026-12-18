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
	if result, handled := state.dispatchModalShortcut(event, modalPrioritySystem); handled {
		return result
	}
	if state.editorContext.state.IsOpen() || state.tabContext.state.IsOpen() || state.folderContext.state.IsOpen() {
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
	if result, handled := state.dispatchModalShortcut(event, modalPriorityOverlay); handled {
		return result
	}
	if !state.statusPopup.kind.IsZero() {
		if state.statusLanguageAllowShortcut(event.Target) {
			return gfx.EventResult{}
		}
		if event.Target.Scope() == statusChoiceScope && event.Modifiers == 0 &&
			(event.Key == gfx.KeySpace || event.Key == gfx.KeyUnknown && event.Text == " ") {
			return gfx.EventResult{}
		}
		return gfx.EventResult{Handled: true}
	}
	if isComparePreview(event.Target) {
		if result := state.dispatchShortcut(event); result.Handled {
			return result
		}
		return gfx.EventResult{Handled: event.Modifiers&primary() != 0}
	}
	if state.byteRangeOpen && isByteRangeTarget(event.Target) {
		if event.Target == byteRangeStartID || event.Target == byteRangeEndID {
			return gfx.EventResult{}
		}
		return gfx.EventResult{Handled: true}
	}
	if result, handled := state.dispatchModalShortcut(event, modalPriorityDialog); handled {
		return result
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
	if res, ok := state.handleSearchFieldOptionChord(event); ok {
		return res
	}
	return state.dispatchShortcut(event)
}
