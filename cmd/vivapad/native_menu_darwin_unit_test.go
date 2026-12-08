//go:build darwin

package main

import (
	"path/filepath"
	"testing"

	"vivapad/internal/preferences"
	"vivapad/internal/shortcuts"
)

func TestNativeMenuDarwinPreferencesKeyEquivalentFollowsShortcutBinding(t *testing.T) {
	state := newModel()
	const cmdMask = uint32(1 << 20)
	const shiftMask = uint32(1 << 17)

	// 1. Default binding on macOS: Cmd+,
	key, mods := darwinMenuKeyEquivalent(state.shortcuts.Binding("Preferences..."))
	if key != "," || mods != cmdMask {
		t.Fatalf("default Preferences keyEquivalent = (%q, 0x%x), want (%q, 0x%x)", key, mods, ",", cmdMask)
	}

	// 2. Rebound character chord: Cmd+Shift+;
	rebound := shortcuts.Chord{Modifiers: shortcuts.Primary | shortcuts.Shift, Key: ";"}
	key, mods = darwinMenuKeyEquivalent(rebound)
	if key != ";" || mods != (cmdMask|shiftMask) {
		t.Fatalf("rebound Preferences keyEquivalent = (%q, 0x%x), want (%q, 0x%x)", key, mods, ";", cmdMask|shiftMask)
	}

	// 3. Rebound function key: F9 (NSF9FunctionKey = 0xF70C)
	key, mods = darwinMenuKeyEquivalent(shortcuts.Chord{Key: "F9"})
	if key != "\uF70C" || mods != 0 {
		t.Fatalf("F9 Preferences keyEquivalent = (%q, 0x%x), want (\\uF70C, 0)", key, mods)
	}

	// 4. Unbound empty chord clears keyEquivalent and modifier mask
	key, mods = darwinMenuKeyEquivalent(shortcuts.Chord{})
	if key != "" || mods != 0 {
		t.Fatalf("unbound Preferences keyEquivalent = (%q, 0x%x), want empty", key, mods)
	}
}

func TestNativeMenuDarwinPreferencesBlockedByActiveModalAndResetSyncsLanguage(t *testing.T) {
	state := newModel()
	state.bindDarwinAppMenuPreferences("Preferences...")

	// 1. Blocking modals prevent opening Preferences via both cgo callback and state.command.
	state.pendingClose = 0
	vivapadAppMenuPreferencesCallback()
	if state.preferencesOpen {
		t.Fatal("cgo Preferences callback bypassed pendingClose blocking modal")
	}
	state.command("Preferences...")
	if state.preferencesOpen {
		t.Fatal("Preferences... command bypassed pendingClose blocking modal")
	}
	state.pendingClose = -1

	state.openShortcutMapper()
	vivapadAppMenuPreferencesCallback()
	state.command("Preferences...")
	if state.preferencesOpen {
		t.Fatal("Preferences... opened on top of blocking Shortcut Mapper modal")
	}
	state.closeShortcutMapper()

	// 2. Once blocking modals are cleared, callback opens Preferences cleanly.
	vivapadAppMenuPreferencesCallback()
	if !state.preferencesOpen {
		t.Fatal("cgo Preferences callback did not open Preferences when unblocked")
	}

	// 3. resetPreferences restores default language and resolves UI state without error.
	state.preferencesPath = filepath.Join(t.TempDir(), "preferences.json")
	state.language = "en"
	state.resolveInterfaceLanguage()
	if state.chineseUI {
		t.Fatal("expected English UI before reset")
	}
	state.language = "zh-CN"
	state.resolveInterfaceLanguage()
	if !state.chineseUI {
		t.Fatal("expected Chinese UI before reset")
	}
	state.resetPreferences()
	if state.language != preferences.Default().Language {
		t.Fatalf("language after resetPreferences = %q, want %q", state.language, preferences.Default().Language)
	}
}
