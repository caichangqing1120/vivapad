package main

import "github.com/vivaui/viva/gfx"

func (state *model) paneFontSize(pane int) int {
	if state.m5 != nil && state.m5.kind == styleConfiguratorCommand {
		return state.m5.size
	}
	if state.splitEnabled && pane == 1 {
		return state.subFontSize
	}
	return state.fontSize
}

func (state *model) zoom(command string) {
	pane := state.activePane
	if !state.splitEnabled {
		pane = 0
	}
	state.zoomPane(pane, command)
}

func (state *model) zoomWheel(pane int, event gfx.ScrollEvent) gfx.EventResult {
	// Stop a previous scroll before repainting the pane at the new size.
	state.wheelSmooth[pane].Reset()
	state.wheelSmoothModifiers[pane] = 0
	delta := event.DeltaY
	if event.Precise && event.Pages == 0 {
		// Accumulate fractional wheel ticks so a stream of tiny deltas
		// doesn't step through every font size in a single gesture.
		const step = 48 // three 16-pixel lines
		if pending := state.wheelZoomDelta[pane]; pending*delta > 0 {
			delta += pending
		}
		if delta > -step && delta < step {
			state.wheelZoomDelta[pane] = delta
			return gfx.EventResult{Handled: true}
		}
		if delta >= step {
			state.wheelZoomDelta[pane] = delta - step
		} else {
			state.wheelZoomDelta[pane] = delta + step
		}
		if state.wheelZoomDelta[pane] == 0 {
			state.wheelZoomDelta[pane] = 0
		}
	}
	command := "Zoom Out"
	if event.DeltaY < 0 {
		command = "Zoom In"
	}
	state.zoomPane(pane, command)
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (state *model) zoomPane(pane int, command string) {
	current := state.paneFontSize(pane)
	size := current
	switch command {
	case "Zoom In":
		size = min(24, size+1)
	case "Zoom Out":
		size = max(9, size-1)
	case "Restore Default Zoom":
		size = 13
	}
	if size == current {
		return
	}
	if pane == 1 || state.zoomSync {
		state.subFontSize = size
	}
	if pane == 0 || state.zoomSync {
		state.fontSize = size
	}
	state.savePreferences()
}

func (state *model) toggleZoomSync() {
	state.zoomSync = !state.zoomSync
	if state.zoomSync {
		size := state.paneFontSize(state.activePane)
		state.fontSize, state.subFontSize = size, size
	}
	state.savePreferences()
}
