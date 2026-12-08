package main

import (
	"slices"

	"github.com/vivaui/viva/gfx"
)

var bookmarkCommands = [...]string{
	"Toggle Bookmark", "Next Bookmark", "Previous Bookmark", "Clear All Bookmarks",
	"Cut Bookmarked Lines", "Copy Bookmarked Lines", "Paste to (Replace) Bookmarked Lines",
	"Remove Bookmarked Lines", "Remove Non-Bookmarked Lines", "Inverse Bookmarks",
}

func (state *model) bookmarkMenuKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if event.Modifiers != 0 {
		return gfx.EventResult{}, false
	}
	parent := menuItemScope.At(slices.Index(menuCommands[2], "Bookmark"))
	inBookmark := event.Target.Scope() == bookmarkScope
	if !inBookmark && (state.menuOpen != 2 || event.Target != parent) {
		return gfx.EventResult{}, false
	}
	if event.Release {
		if inBookmark || isMenuControlKey(event.Key) {
			return gfx.EventResult{Handled: true}, true
		}
		return gfx.EventResult{}, false
	}
	if state.menuOpen != 2 {
		return gfx.EventResult{}, false
	}
	if !state.bookmarkMenuOpen {
		if event.Target != parent || event.Key != gfx.KeyRight && event.Key != gfx.KeyEnter {
			return gfx.EventResult{}, false
		}
		state.command("Bookmark")
	}
	if event.Key == gfx.KeyLeft || event.Key == gfx.KeyEscape {
		state.bookmarkMenuOpen = false
		return gfx.EventResult{Handled: true, Repaint: true, Focus: parent, FocusVisible: true}, true
	}
	readOnly := state.isReadOnly(state.space.Current())
	index, step := -1, 1
	for i := range bookmarkCommands {
		if event.Target == bookmarkScope.At(i) {
			index = i
			break
		}
	}
	switch event.Key {
	case gfx.KeyEnter:
		if index >= 0 && (!readOnly || !state.textMutation(bookmarkCommands[index])) {
			state.command(bookmarkCommands[index])
			state.focusViewRequested, state.focusViewArmed = false, false
			return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}, true
		}
		index = -1
	case gfx.KeyRight:
		if index >= 0 {
			return gfx.EventResult{Handled: true}, true
		}
	case gfx.KeyHome, gfx.KeyPageUp:
		index = -1
	case gfx.KeyEnd, gfx.KeyPageDown:
		index, step = len(bookmarkCommands), -1
	case gfx.KeyUp:
		index, step = max(0, index), -1
	case gfx.KeyDown:
	default:
		return gfx.EventResult{}, false
	}
	for range bookmarkCommands {
		index = (index + step + len(bookmarkCommands)) % len(bookmarkCommands)
		if !readOnly || !state.textMutation(bookmarkCommands[index]) {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: bookmarkScope.At(index), FocusVisible: true}, true
		}
	}
	return gfx.EventResult{Handled: true}, true
}

func (state *model) paintBookmarkMenu(canvas *gfx.Canvas, size gfx.Size, parentRight, parentY float32) {
	readOnly := state.isReadOnly(state.space.Current())
	state.paintCommandSubmenu(canvas, size, parentRight, submenuSpec{
		Scope: bookmarkScope, Commands: bookmarkCommands[:], MaxWidth: 320, AnchorY: parentY,
		Disabled: func(_ int, command string) bool { return readOnly && state.textMutation(command) },
	})
}
