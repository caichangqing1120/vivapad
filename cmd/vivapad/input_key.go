package main

import "github.com/vivaui/viva/gfx"

func (state *model) handleKey(event gfx.KeyEvent) gfx.EventResult {
	state.syncWinAppMenuState()
	if result, handled := state.largeCompositionKey(event); handled {
		return result
	}
	if result, handled := state.dispatchModalKey(event, modalPrioritySystem); handled {
		return result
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
	if state.folderContext.state.IsOpen() {
		if event.Key == gfx.KeyEscape && !event.Release {
			state.folderContext.state = state.folderContext.state.Escape()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}
		}
		return gfx.EventResult{Handled: true}
	}
	if result := state.dispatchPaletteShortcut(event); result.Handled {
		return result
	}
	if result, handled := state.dispatchModalKey(event, modalPriorityOverlay); handled {
		return result
	}
	if !state.statusPopup.kind.IsZero() && event.Key == gfx.KeyEscape {
		if !event.Release {
			state.statusPopup = statusPopup{}
			return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}
		}
		return gfx.EventResult{Handled: true}
	}
	if !state.statusPopup.kind.IsZero() {
		if result, handled := state.statusPopupKey(event); handled {
			return result
		}
		return gfx.EventResult{}
	}
	menuActive := state.menuOpen >= 0 || state.menuOverflowOpen || state.winAppMenuOpen
	if !menuActive && event.Key == gfx.KeyEscape && state.openSearch != nil {
		if !event.Release {
			state.cancelOpenSearch()
			state.notice = "Search canceled"
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if !menuActive && event.Key == gfx.KeyEscape && state.largeSearch != nil {
		if event.Release {
			return gfx.EventResult{Handled: true}
		}
		doc := state.largeSearch.doc
		state.cancelLargeSearch()
		state.setLargeSearchNotice(doc, "Search canceled")
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if !menuActive && state.markDialogOpen {
		if event.Key == gfx.KeyEscape {
			if event.Release {
				return gfx.EventResult{Handled: true}
			}
			state.markDialogOpen = false
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		if event.Key == gfx.KeyEnter && event.Target == queryID {
			if event.Release {
				return gfx.EventResult{Handled: true}
			}
			state.markAll()
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	if !menuActive && state.byteRangeOpen {
		if event.Key == gfx.KeyEscape {
			if event.Release {
				return gfx.EventResult{Handled: true}
			}
			state.byteRangeOpen = false
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		if event.Key == gfx.KeyEnter && (event.Target == byteRangeStartID || event.Target == byteRangeEndID || event.Target == byteRangeFindID) {
			if event.Release {
				return gfx.EventResult{Handled: true}
			}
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
	if result, handled := state.dispatchModalKey(event, modalPriorityDialog); handled {
		return result
	}
	if !menuActive && state.functionListVisible && state.activeDock() == "functions" && event.Target == functionFilterID {
		if result, handled := state.functionListKey(event); handled {
			return result
		}
	}
	if state.menuOpen == menuIndexLanguage && event.Target == languageFilterID && event.Key != gfx.KeyEscape {
		return gfx.EventResult{}
	}
	if !menuActive {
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
			} else if event.Release {
				switch event.Key {
				case gfx.KeyEscape, gfx.KeyDown, gfx.KeyUp, gfx.KeyEnter, gfx.KeyTab:
					return gfx.EventResult{Handled: true}
				}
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
	}
	if event.Release && menuActive {
		return gfx.EventResult{Handled: true}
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
	if result, handled := state.menuNavigationKey(event); handled {
		return result
	}
	if event.Key == gfx.KeyEscape && !menuActive && state.calltip != nil {
		if event.Release {
			return gfx.EventResult{Handled: true}
		}
		state.calltip = nil
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}
	}
	if event.Key == gfx.KeyEscape {
		if event.Release {
			return gfx.EventResult{Handled: true}
		}
		wasMenuOpen := state.menuOpen >= 0
		wasOverflowOpen := state.menuOverflowOpen
		wasAppMenuOpen := state.winAppMenuOpen
		if res, handled := state.handleEscapeKey(event); handled {
			state.syncWinAppMenuState()
			if wasMenuOpen && state.menuOpen < 0 {
				state.closeAllMenuSubmenus()
				if res.Focus.IsZero() && (event.Target == languageFilterID || isMenuOrSubmenuTarget(event.Target)) && !state.editorCommandFocusBlocked() {
					res.Focus = state.commandEditorFocusID()
				}
			} else if (wasOverflowOpen && !state.menuOverflowOpen || wasAppMenuOpen && !state.winAppMenuOpen) && res.Focus.IsZero() && isMenuOrSubmenuTarget(event.Target) && !state.editorCommandFocusBlocked() {
				res.Focus = state.commandEditorFocusID()
			}
			return res
		}
	}
	if state.menuOpen >= 0 || state.menuOverflowOpen || state.winAppMenuOpen {
		if result := state.dispatchShortcut(event); result.Handled {
			return result
		}
		if event.Key == gfx.KeyTab && (isMenuOrSubmenuTarget(event.Target) || event.Target == languageFilterID) {
			return gfx.EventResult{}
		}
		return gfx.EventResult{Handled: true}
	}
	return state.handleEditorAndDialogBodyKey(event)
}
