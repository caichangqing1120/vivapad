package main

import (
	"slices"

	"github.com/vivaui/viva/gfx"
)

func (state *model) editorCommandFocusBlocked() bool {
	state.syncWinAppMenuState()
	return state.menuOpen >= 0 || state.winAppMenuOpen || state.commandPalette != nil || state.editorDialogOpen()
}

func (state *model) editorDialogOpen() bool {
	return state.updates.autoPrompt || state.updates.downgradePrompt || state.otherDialogOpen()
}

func (state *model) otherDialogOpen() bool {
	return state.hasFocusBlockingModal()
}

func (state *model) restoreEditorCommandFocus(command string) {
	if command == "" || state.editorCommandFocusBlocked() {
		return
	}
	if command == "Record Macro" && !state.macroRecording {
		return
	}
	// The change-history commands act on the editor even though they sit in the
	// Search menu, so they hand focus back like the edit commands do.
	historyCommand := command == "Next Change" || command == "Previous Change" || command == "Clear Change History"
	returnsToEditor := state.textMutation(command) || historyCommand || slices.Contains(compareCommands, command) ||
		slices.Contains(state.menuCommandsFor(menuIndexEdit), command) || slices.Contains(menuCommands[6][:], command) ||
		slices.Contains(symbolCommands[:], command) || slices.Contains(copyPathsCommands[:], command) ||
		slices.Contains(viewTabCommands[:], command) || foldLevelForCommand(command)
	if _, language := state.languageForCommand(command); language {
		returnsToEditor = true
	}
	switch command {
	case "Record Macro", "Stop Recording", "Clear Macro", "Print...", "Print Now", "Generate from selection into clipboard",
		openCommandPromptCommand, openPowerShellCommand, webSearchCommand, parameterHintCommand, previousHintCommand, nextHintCommand,
		"Read-Only on Current Document", "Read-Only for All Documents", "Clear Read-Only for All Documents",
		"Monitoring (tail -f)",
		"Show Line Numbers", "Word Wrap", "Zoom In", "Zoom Out", "Restore Default Zoom", "Toggle Full Screen Mode", distractionFreeCommand,
		"Split View", splitHorizontallyCommand, "Move to Other View", "Clone to Other View", "Focus on Another View",
		markdownPreviewCommand, markdownPreviewOnlyCommand,
		"Fold All", "Unfold All", "Fold Current Level", "Unfold Current Level", "Hide Lines",
		highlightTokenAutoCommand, extractStyledLinesCommand,
		"Synchronize Vertical Scrolling", "Synchronize Horizontal Scrolling", "Synchronize Zoom Across Views":
		returnsToEditor = true
	}
	if !returnsToEditor {
		return
	}
	state.requestEditorCommandFocus()
}

// focusSettlement encapsulates the two-frame focus handoff state machine used
// across editor command focus, search-results focus, and incremental-search
// focus restoration.
//
// Frame 1 (requested=true, armed=false): arms the request and schedules a
// repaint so target layout and hit regions settle first.
// Frame 2 (requested=true, armed=true): issues canvas.RequestFocus(target) and
// resets both flags.
// Immediate first-frame requests (such as native chooser return or restored
// split sessions) start with requested=true, armed=true.
type focusSettlement struct {
	requested *bool
	armed     *bool
}

func (f focusSettlement) active() bool {
	return f.requested != nil && *f.requested
}

func (f focusSettlement) request(immediate bool, invalidate func()) {
	if f.requested == nil || f.armed == nil {
		return
	}
	*f.requested = true
	*f.armed = immediate
	if invalidate != nil {
		invalidate()
	}
}

func (f focusSettlement) clear() {
	if f.requested != nil {
		*f.requested = false
	}
	if f.armed != nil {
		*f.armed = false
	}
}

// settle advances the two-frame focus state machine by one paint frame.
// It returns true if canvas.RequestFocus(target) was issued on this frame.
func (f focusSettlement) settle(canvas *gfx.Canvas, target gfx.ID, blocked bool, invalidate func()) bool {
	if !f.active() {
		return false
	}
	if blocked {
		f.clear()
		return false
	}
	if f.armed != nil && *f.armed {
		if canvas != nil {
			canvas.RequestFocus(target)
		}
		f.clear()
		return true
	}
	if f.armed != nil {
		*f.armed = true
	}
	if invalidate != nil {
		invalidate()
	}
	return false
}

func (state *model) editorCommandFocusSettlement() focusSettlement {
	return focusSettlement{
		requested: &state.focusViewRequested,
		armed:     &state.focusViewArmed,
	}
}

func (state *model) resultFocusSettlement() focusSettlement {
	return focusSettlement{
		requested: &state.resultFocusRequested,
		armed:     &state.resultFocusArmed,
	}
}

func (state *model) incrementReturnFocusSettlement() focusSettlement {
	return focusSettlement{
		requested: &state.incrementReturnFocusRequested,
		armed:     &state.incrementReturnFocusArmed,
	}
}

func (state *model) requestInitialViewFocus() {
	state.editorCommandFocusSettlement().request(true, nil)
}

func (state *model) requestIncrementalReturnFocus() {
	state.incrementReturnFocusSettlement().request(false, nil)
}

func (state *model) requestEditorCommandFocus() {
	if state.editorCommandFocusBlocked() {
		return
	}
	state.editorCommandFocusSettlement().request(false, state.invalidator.Invalidate)
}

func (state *model) requestNativeChooserFocus() {
	if state.editorCommandFocusBlocked() {
		return
	}
	state.editorCommandFocusSettlement().request(true, state.invalidator.Invalidate)
}

func (state *model) focusEditorOnTabClick(canvas *gfx.Canvas) {
	if state.editorCommandFocusBlocked() {
		return
	}
	// Carry focus out of this click so native input does not wait for a redraw.
	state.editorCommandFocusSettlement().clear()
	canvas.RequestFocus(state.commandEditorFocusID())
}

func (state *model) commandEditorFocusID() gfx.ID {
	if state.markdownPreviewOnlyActive() {
		return markdownPreviewID
	}
	if state.activePane == 1 {
		if state.splitEnabled {
			return rightEditorID
		}
		// A preview comparison renders the live document in the right pane even
		// without Split View, but only while that comparison is displayed.
		if view := state.activeComparison(); view != nil && view.isPreview() {
			return rightEditorID
		}
	}
	return editorID
}

func (state *model) paintPendingFocusSettlements(canvas *gfx.Canvas) {
	if state.resultFocusSettlement().active() {
		focus := resultsPaneID
		if state.resultReturnToEditor {
			focus = state.commandEditorFocusID()
		}
		if state.resultFocusSettlement().settle(canvas, focus, false, state.invalidator.Invalidate) {
			state.resultReturnToEditor = false
		}
	}
	state.incrementReturnFocusSettlement().settle(canvas, state.commandEditorFocusID(), false, state.invalidator.Invalidate)
	state.paintEditorCommandFocus(canvas)
}

func (state *model) paintEditorCommandFocus(canvas *gfx.Canvas) {
	settlement := state.editorCommandFocusSettlement()
	if !settlement.active() {
		return
	}
	focus := state.commandEditorFocusID()
	requested := canvas.FocusRequest()
	blocked := state.editorCommandFocusBlocked() || requested != (gfx.ID{}) && requested != focus
	settlement.settle(canvas, focus, blocked, state.invalidator.Invalidate)
}
