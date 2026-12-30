package main

import (
	"math"

	"github.com/vivaui/viva/gfx"
	"vivapad/internal/document"
)

func (state *model) handlePointer(event gfx.PointerEvent) gfx.EventResult {
	if event.Kind == gfx.PointerDown || event.Kind == gfx.PointerExit && !event.Captured {
		state.selectionDragDoc = nil
		if event.Kind == gfx.PointerExit && !event.Captured {
			state.overviewRulerDragging = false
		}
		state.markdownSplit.dragging = false
		state.resultBarDragging = false
	}
	if state.overlayModal() {
		return gfx.EventResult{}
	}
	if state.hexView != nil {
		return state.hexPointer(event)
	}
	if ui := state.snippetsUI; ui != nil && ui.open && ui.creating &&
		(event.Target == snippetsBodyID || event.Target == snippetsBodyScrollID || event.Target == snippetsBodyHorizID) {
		res := ui.bodyEditor.Pointer(event)
		if event.Kind == gfx.PointerDown && event.Target == snippetsBodyID {
			if offset, ok := ui.bodyEditor.OffsetAt(gfx.Point{X: event.X, Y: event.Y}); ok {
				ui.newBody.MoveTo(ui.newBody.RuneIndex(offset), event.Modifiers&gfx.ModifierShift != 0)
			}
			res.Focus = snippetsBodyID
			res.Repaint = true
		}
		res.Handled = true
		return res
	}
	if state.m5 != nil || state.batchConvert != nil || state.nppImport != nil || state.commandPalette != nil {
		return gfx.EventResult{}
	}
	if isComparePreview(event.Target) {
		if view := state.activeComparison(); view != nil {
			if ed, side, focusID := comparePreviewTargetEditor(view, event.Target); ed != nil {
				result := ed.Pointer(event)
				state.syncCompareFrom(view, side)
				result.Handled = true
				if event.Kind == gfx.PointerDown {
					result.Focus = focusID
				}
				return result
			}
		}
		return gfx.EventResult{Handled: true}
	}
	if result, handled := state.handleOverviewRulerPointer(event); handled {
		return result
	}
	if event.Kind == gfx.PointerDown {
		state.pointerCompositionAway(event.Target)
	}
	if event.Target == resultsScrollbarID && state.fileResultsVisible() {
		return state.resultScrollbarPointer(event)
	}
	if event.Target == markdownPreviewBarID && state.shouldShowMarkdownPreview(state.space.Current()) {
		return state.markdownScrollbarPointer(event)
	}
	if result, handled := state.markdownPreviewPointer(event); handled {
		return result
	}
	if result, handled := state.handleCSVColResizePointer(event); handled {
		return result
	}
	if event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonSecondary && event.Target.Scope() == csvColScope {
		doc := state.activeCSVTableDoc()
		if state.isCSVTableActive(doc) {
			st := state.ensureCSVTable(doc)
			for col := range st.headers() {
				if event.Target == csvColScope.At(col) {
					st.selectedCol = col
					st.colMenuCol = col
					st.colMenuOpen = true
					st.colMenuPoint = gfx.Point{X: event.X, Y: event.Y}
					st.exportMenuOpen = false
					return gfx.EventResult{Handled: true, Repaint: true}
				}
			}
		}
	}
	if event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonPrimary {
		if doc := state.activeCSVTableDoc(); state.isCSVTableActive(doc) {
			if st := state.ensureCSVTable(doc); st.colMenuOpen || st.exportMenuOpen {
				target := event.Target
				inColMenu := target == csvColMenuPanelID || target == csvColMenuCopyID || target == csvColMenuSortID || target == csvColMenuStatsID
				inExportMenu := target == csvExportMenuID || target == csvExportCSVID || target == csvExportJSONID || target == csvExportMDID || target == csvExportSQLID
				if !inColMenu {
					st.colMenuOpen = false
				}
				if !inExportMenu {
					st.exportMenuOpen = false
				}
			}
		}
	}
	if event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonSecondary &&
		!state.editorCommandFocusBlocked() && state.statusPopup.kind.IsZero() {
		if doc, pane, ok := state.tabByHitTarget(event.Target); ok {
			return state.openTabContextMenu(event, doc, pane)
		}
		if state.folderVisible && state.activeDock() == "workspace" {
			if hit, ok := state.folderHitForTarget(event.Target); ok {
				return state.openFolderContextMenu(event, hit)
			}
		}
	}
	if event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonSecondary &&
		(event.Target == editorID || event.Target == rightEditorID || foldPaneForTarget(event.Target) >= 0) &&
		!state.editorCommandFocusBlocked() && state.statusPopup.kind.IsZero() {
		return state.openEditorContextMenu(event)
	}
	if state.prefsResizeMode != 0 {
		if event.Kind == gfx.PointerMove {
			dx := event.X - state.prefsResizeStartX
			dy := event.Y - state.prefsResizeStartY
			maxW := max(0, event.Viewport.Width-32)
			minW := min(float32(560), maxW)
			minH, maxH, _ := state.preferencesDialogVerticalLimits(event.Viewport.Height)
			w, h := state.prefsResizeStartW, state.prefsResizeStartH
			switch state.prefsResizeMode {
			case 1:
				w += 2 * dx
			case 2:
				h += 2 * dy
			case 3:
				w += 2 * dx
				h += 2 * dy
			case 4:
				w -= 2 * dx
			case 5:
				h -= 2 * dy
			case 6:
				w -= 2 * dx
				h -= 2 * dy
			case 7:
				w += 2 * dx
				h -= 2 * dy
			case 8:
				w -= 2 * dx
				h += 2 * dy
			}
			switch state.prefsResizeMode {
			case 1, 3, 4, 6, 7, 8:
				state.prefsCustomWidth = max(minW, min(w, maxW))
			}
			switch state.prefsResizeMode {
			case 2, 3, 5, 6, 7, 8:
				state.prefsCustomHeight = max(minH, min(h, maxH))
			}
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		state.prefsResizeMode = 0
		state.persistLayoutSizes()
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonPrimary && state.preferencesOpen {
		var mode int
		switch event.Target {
		case prefsResizeRightID:
			mode = 1
		case prefsResizeBottomID:
			mode = 2
		case prefsResizeCornerID:
			mode = 3
		case prefsResizeLeftID:
			mode = 4
		case prefsResizeTopID:
			mode = 5
		case prefsResizeTopLeftID:
			mode = 6
		case prefsResizeTopRightID:
			mode = 7
		case prefsResizeBottomLeftID:
			mode = 8
		}
		if mode != 0 {
			state.prefsResizeMode = mode
			state.prefsResizeStartX, state.prefsResizeStartY = event.X, event.Y
			state.prefsResizeStartW, state.prefsResizeStartH = state.preferencesDialogSize(event.Viewport)
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	if state.leftDockResizing {
		if event.Kind == gfx.PointerMove {
			state.leftDockCustomWidth = max(150, min(event.X, event.Viewport.Width-180, 420))
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		state.leftDockResizing = false
		state.persistLayoutSizes()
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonPrimary && event.Target == leftDockSplitterID {
		state.leftDockResizing = true
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if state.resultResizing {
		if event.Kind == gfx.PointerMove {
			delta := state.resultResizeStartY - event.Y
			state.resultCustomHeight = max(110, min(state.resultResizeStartH+delta, max(120, event.Viewport.Height*0.65)))
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		state.resultResizing = false
		state.persistLayoutSizes()
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonPrimary && event.Target == resultsSplitterID {
		state.resultResizing = true
		state.resultResizeStartY = event.Y
		state.resultResizeStartH = state.activeResultPaneHeight(event.Viewport.Height)
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if state.tabDragDoc != nil {
		if event.Kind == gfx.PointerMove {
			if !state.tabDragging && (math.Abs(float64(event.X-state.tabDragStartX)) >= 8 || math.Abs(float64(event.Y-state.tabDragStartY)) >= 12) {
				state.tabDragging = true
			}
			if state.tabDragging {
				state.tabDragX, state.tabDragY = event.X, event.Y
				return gfx.EventResult{Handled: true, Repaint: true}
			}
		} else if event.Kind == gfx.PointerUp {
			wasDragging := state.tabDragging
			doc, pane, target, splitZone := state.tabDragDoc, state.tabDragPane, state.tabDragTarget, state.tabDropSplitZone
			state.tabDragDoc, state.tabDragging, state.tabDropSplitZone = nil, false, 0
			if wasDragging {
				if state.isTabDragTearoffPoint(event.X, event.Y, event.Viewport) && state.canTearOffTab(doc) {
					state.moveTabToNewWindow(doc)
				} else if splitZone > 0 {
					state.dropDraggedTabToSplit(doc, splitZone)
				} else if state.splitEnabled && pane >= 0 && pointInMenuRect(gfx.Point{X: event.X, Y: event.Y}, state.paneTabBounds[1-pane]) {
					other := 1 - pane
					state.paneOwner[doc] = other
					state.paneDocs[other] = doc
					state.activePane = other
					if idx := state.documentIndex(doc); idx >= 0 {
						state.space.Select(idx)
					}
					var nextSource *document.Document
					for _, cand := range state.space.Documents {
						if cand != doc && state.paneOwner[cand] == pane {
							nextSource = cand
							break
						}
					}
					if nextSource != nil {
						if state.paneDocs[pane] == doc {
							state.paneDocs[pane] = nextSource
						}
					} else {
						if state.comparison != nil {
							state.clearComparison()
						}
						state.resetPaneOwnership()
						state.toggleSplit()
					}
					state.paneTabScratch = [2][]*document.Document{}
				} else {
					state.reorderDraggedTab(doc, pane, target)
				}
				return gfx.EventResult{Handled: true, Repaint: true}
			}
		}
	}
	if event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonPrimary && event.ClickCount == 1 &&
		!state.editorCommandFocusBlocked() && !state.menuOverflowOpen && state.statusPopup.kind.IsZero() {
		scope := event.Target.Scope()
		if scope == tabScope || scope == leftTabScope || scope == rightTabScope {
			if doc, pane, ok := state.tabByHitTarget(event.Target); ok {
				state.tabDragDoc, state.tabDragPane = doc, pane
				state.tabDragStartX, state.tabDragX = event.X, event.X
				state.tabDragStartY, state.tabDragY = event.Y, event.Y
				state.tabDragging, state.tabDropSplitZone = false, 0
			}
		}
	}
	if event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonMiddle &&
		!state.editorCommandFocusBlocked() && !state.menuOverflowOpen && state.statusPopup.kind.IsZero() {
		if doc, pane, ok := state.tabByHitTarget(event.Target); ok {
			state.cancelMacroForCommand()
			if pane < 0 {
				if index := state.documentIndex(doc); index >= 0 {
					state.closeTab(index)
				}
			} else {
				state.closePaneTab(pane, doc)
			}
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	if event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonPrimary && event.ClickCount == 2 &&
		!state.editorCommandFocusBlocked() && !state.menuOverflowOpen && state.statusPopup.kind.IsZero() {
		switch event.Target {
		case tabBarID:
			state.cancelMacroForCommand()
			state.showInActivePane(state.space.NewDocument())
			return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}
		case leftPaneID, rightPaneID:
			if state.splitEnabled {
				pane := 0
				if event.Target == rightPaneID {
					pane = 1
				}
				state.activatePane(pane)
				state.cancelMacroForCommand()
				state.showInActivePane(state.space.NewDocument())
				return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}
			}
		}
	}
	if event.Kind == gfx.PointerDown || event.Kind == gfx.PointerUp {
		state.menuPointerShift = event.Modifiers&gfx.ModifierShift != 0
	}
	if result, handled := state.handleMenuPointerMove(event); handled {
		return result
	}
	if result, handled := state.changeHistoryMenuPointer(event); handled {
		return result
	}
	if result, handled := state.largePointer(event); handled {
		return result
	}
	if result := state.altEditorPointer(event); result.Handled {
		return result
	}
	if event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonPrimary && (event.Target == editorID || event.Target == rightEditorID) {
		pane := paneForTarget(event.Target)
		state.multiSelections[pane] = multiSelectionState{}
		state.rectangles[pane] = rectangleSelection{}
	}
	if event.Target.Scope() == wordCompletionScope {
		return gfx.EventResult{}
	}
	if event.Kind == gfx.PointerDown {
		state.wordCompletion = nil
	}
	if result, handled := state.handleTimelineBrushPointer(event); handled {
		return result
	}
	if state.documentMapDragging {
		if event.Kind == gfx.PointerMove || event.Kind == gfx.PointerUp {
			state.scrollFromDocumentMap(event.Y)
			state.syncScrollFrom(state.activePane)
			if event.Kind == gfx.PointerUp {
				state.documentMapDragging = false
			}
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	if state.documentMapVisible && event.Target == documentMapID && event.Kind == gfx.PointerDown {
		state.documentMapDragging = true
		state.scrollFromDocumentMap(event.Y)
		state.syncScrollFrom(state.activePane)
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if event.Kind == gfx.PointerDown {
		switch {
		case event.Target == resultsPaneID || event.Target.Scope() == resultScope:
			state.resultFocusMode = true
		case event.Target.Scope() == menuScope || event.Target.Scope() == menuItemScope ||
			event.Target.Scope() == hiddenMenuScope || event.Target == winAppMenuButtonID ||
			event.Target == winAppMenuPanelID || event.Target == menuOverflowID:
		default:
			state.resultFocusMode = false
		}
	}
	if doc := state.selectionDragDoc; doc != nil && (event.Kind == gfx.PointerMove || event.Kind == gfx.PointerUp) {
		pane := state.selectionDragPane
		if event.Kind == gfx.PointerUp || state.paneDocument(pane) != doc {
			state.selectionDragDoc = nil
			return gfx.EventResult{Handled: true}
		}
		state.movePointerCaret(doc, pane, event, true)
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonPrimary && (event.Target == editorID || event.Target == rightEditorID) {
		pane := paneForTarget(event.Target)
		doc := state.paneDocument(pane)
		extend := event.Modifiers&gfx.ModifierShift != 0
		// Viva places the caret for an ordinary click. Shift-click keeps the anchor.
		if state.isReadOnly(doc) || extend && !doc.Editor.CompositionActive() {
			state.activatePane(pane)
			if state.movePointerCaret(doc, pane, event, extend) {
				state.selectionDragDoc, state.selectionDragPane = doc, pane
				return gfx.EventResult{Handled: true, Repaint: true, Focus: event.Target}
			}
		}
	}
	if event.Target == markdownSplitterID {
		return state.markdownSplitPointer(event)
	}
	if state.splitEnabled {
		if event.Kind == gfx.PointerDown && event.Target == splitterID {
			state.splitDragging = true
			return gfx.EventResult{Handled: true}
		}
		if state.splitDragging {
			if event.Kind == gfx.PointerMove {
				if state.splitHorizontal {
					h := max(140, state.splitHeight)
					minimum := min(120, max(56, (h-8)/2))
					topChrome := state.topChromeHeight()
					position := event.Y - topChrome
					state.splitRatio = min(max(position, minimum), h-minimum-8) / h
				} else {
					width := max(160, state.splitWidth)
					minimum := min(200, max(70, (width-8)/2))
					position := event.X - state.folderPanelWidth(event.Viewport.Width)
					state.splitRatio = min(max(position, minimum), width-minimum-8) / width
				}
				return gfx.EventResult{Handled: true, Repaint: true}
			}
			state.splitDragging = false
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		if pane := paneForTarget(event.Target); pane >= 0 {
			if event.Kind == gfx.PointerDown {
				state.activatePane(pane)
			}
			result := state.codeEditorForPane(pane).Pointer(event)
			state.syncScrollFrom(pane)
			return result
		}
	}
	return state.codeEditor().Pointer(event)
}

func (state *model) movePointerCaret(doc *document.Document, pane int, event gfx.PointerEvent, extend bool) bool {
	offset, ok := state.codeEditorForPane(pane).OffsetAt(gfx.Point{X: event.X, Y: event.Y})
	if !ok {
		return false
	}
	caret := doc.Editor.RuneIndex(offset)
	if state.macroRecording && !state.isReadOnly(doc) && doc.Editor.Caret() != caret {
		state.cancelMacroUnsupported("selection")
	}
	doc.Editor.MoveTo(caret, extend)
	return true
}
