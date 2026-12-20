package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"vivapad/internal/preferences"
)

func TestSearchHistoryPersistenceAndAltCycling(t *testing.T) {
	dir := t.TempDir()
	prefPath := filepath.Join(dir, "preferences.json")
	state, driver := startDriver(t)
	state.preferencesPath = prefPath

	doc := state.space.Current()
	doc.Editor.Insert("alpha beta\ngamma alpha\nomega")
	state.searchOpen = true
	state.searchFocusPending = true
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	setSearchFieldText(state.query, "alpha")
	state.find(false)
	setSearchFieldText(state.query, "omega")
	state.find(false)
	setSearchFieldText(state.query, "alpha")
	state.find(false)

	if len(state.searchAssist.findHistory) != 2 || state.searchAssist.findHistory[0] != "alpha" || state.searchAssist.findHistory[1] != "omega" {
		t.Fatalf("unexpected MRU findHistory = %+v", state.searchAssist.findHistory)
	}

	// Verify persistence round-trip through the machine-local state store.
	loaded, err := preferences.LoadLocal(filepath.Join(dir, "local-state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.FindHistory) != 2 || loaded.FindHistory[0] != "alpha" {
		t.Fatalf("persisted FindHistory = %+v, want [alpha omega]", loaded.FindHistory)
	}

	// Verify Alt+Down / Alt+Up cycles find history via OnShortcut when query field is focused.
	setSearchFieldText(state.query, "")
	clickID(t, driver, queryID)
	cfg := newConfig(state)
	if res := cfg.OnShortcut(gfx.KeyEvent{Target: queryID, Key: gfx.KeyDown, Modifiers: gfx.ModifierAlt}); !res.Handled || state.query.String() != "alpha" {
		t.Fatalf("Alt+Down first item = %q (handled=%t), want alpha", state.query.String(), res.Handled)
	}
	if res := cfg.OnShortcut(gfx.KeyEvent{Target: queryID, Key: gfx.KeyDown, Modifiers: gfx.ModifierAlt}); !res.Handled || state.query.String() != "omega" {
		t.Fatalf("Alt+Down second item = %q (handled=%t), want omega", state.query.String(), res.Handled)
	}
	if res := cfg.OnShortcut(gfx.KeyEvent{Target: queryID, Key: gfx.KeyUp, Modifiers: gfx.ModifierAlt}); !res.Handled || state.query.String() != "alpha" {
		t.Fatalf("Alt+Up back item = %q (handled=%t), want alpha", state.query.String(), res.Handled)
	}

	// Clicking Find History button displays dropdown and selects item.
	clickID(t, driver, findHistoryBtnID)
	if state.searchAssist.popover != searchPopoverFindHistory {
		t.Fatalf("expected find history popover open, got %v", state.searchAssist.popover)
	}
	if issues := headless.CheckLayout(driver.Snapshot()); len(issues) > 0 {
		t.Fatalf("find history layout issues: %v", issues)
	}
	clickID(t, driver, searchPopoverScope.At(0))
	if state.query.String() != "alpha" || state.searchAssist.popover != searchPopoverNone {
		t.Fatalf("selecting history entry failed: query=%q popover=%v", state.query.String(), state.searchAssist.popover)
	}
}

func TestRegexPresetPopoverAndExportResultsToTab(t *testing.T) {
	state, driver := startDriver(t)
	doc := state.space.Current()
	doc.Editor.Insert("host=10.2.3.4 port=8080\nhost=192.168.1.10 port=443\n")
	state.searchOpen = true
	state.searchOptions.Regex = true
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// Open Regex Presets popover and validate layout at 1280x800 & 640x400.
	clickID(t, driver, regexPresetBtnID)
	if state.searchAssist.popover != searchPopoverRegexPresets {
		t.Fatalf("expected regex presets popover open, got %v", state.searchAssist.popover)
	}
	if issues := headless.CheckLayout(driver.Snapshot()); len(issues) > 0 {
		t.Fatalf("regex presets layout issues at 1280x800: %v", issues)
	}

	// Choose IPv4 preset (index 0).
	clickID(t, driver, searchPopoverScope.At(0))
	if state.query.String() != regexQuickPresets[0].pattern || state.searchAssist.popover != searchPopoverNone {
		t.Fatalf("selecting IPv4 preset gave %q (popover=%v)", state.query.String(), state.searchAssist.popover)
	}

	// Run Find All in Current Document and verify Export to Tab button.
	clickID(t, driver, findAllCurrentID)
	if !state.resultsOpen || len(state.fileResults.Matches) != 2 {
		t.Fatalf("expected 2 IPv4 matches in results, got open=%t count=%d", state.resultsOpen, len(state.fileResults.Matches))
	}
	if issues := headless.CheckLayout(driver.Snapshot()); len(issues) > 0 {
		t.Fatalf("results panel with export button layout issues: %v", issues)
	}

	tabsBefore := len(state.space.Documents)
	clickID(t, driver, resultsExportID)
	if len(state.space.Documents) != tabsBefore+1 {
		t.Fatalf("Export to Tab did not create new tab: before=%d after=%d", tabsBefore, len(state.space.Documents))
	}
	exported := state.space.Current().Editor.String()
	if !strings.Contains(exported, "10.2.3.4") || !strings.Contains(exported, "192.168.1.10") {
		t.Fatalf("exported results tab missing matches: %q", exported)
	}

	// Also verify compact 640x400 layout with search & regex bar open.
	if err := driver.Resize(640, 400); err != nil {
		t.Fatal(err)
	}
	state.searchOpen = true
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if issues := headless.CheckLayout(driver.Snapshot()); len(issues) > 0 {
		t.Fatalf("search + presets bar layout issues at 640x400: %v", issues)
	}
}
