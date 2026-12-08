package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"vivapad/internal/preferences"
)

func TestClassicLightThemeUnifiesAccentAndDangerSemantics(t *testing.T) {
	state, driver := startDriver(t)
	state.themeChoice = preferences.ClassicLight
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	palette := state.palette()
	theme := state.uiTheme()
	if palette.accent == palette.danger {
		t.Fatalf("classic accent %v should differ from danger %v", palette.accent, palette.danger)
	}
	if theme.Primary != palette.accent || theme.Ring != palette.accent {
		t.Fatalf("classic uiTheme did not unify Primary/Ring with palette.accent: primary=%v ring=%v accent=%v", theme.Primary, theme.Ring, palette.accent)
	}
	state.showToastKind("Failed to save", toastError)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(driver.Snapshot().Texts, func(label gfx.Text) bool {
		return label.Layer > 0 && label.Value == "Failed to save"
	}) {
		t.Fatal("error toast was not rendered")
	}
}

func TestEmptyPluginsMenuIsHiddenWithoutBreakingWindowOrHelpMenu(t *testing.T) {
	state, driver := startDriver(t)
	state.chineseUI = false
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	hits := driver.Snapshot().Hits
	if slices.ContainsFunc(hits, func(hit gfx.Hit) bool { return hit.ID == menuScope.At(10) }) {
		t.Fatal("empty Plugins menu should be hidden from the menu bar")
	}
	for _, tc := range []struct {
		index int
		label string
	}{{11, "Window"}, {12, "Help"}} {
		clickID(t, driver, menuScope.At(tc.index))
		if state.menuOpen != tc.index {
			t.Fatalf("clicking %s (%d) opened menu %d", tc.label, tc.index, state.menuOpen)
		}
		if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
			t.Fatalf("%s menu layout problems: %+v", tc.label, problems)
		}
		if err := driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPreferencesShortcutOpensDialogAndShowsInPalette(t *testing.T) {
	state, driver := startDriver(t)
	state.chineseUI = false
	clickID(t, driver, editorID)
	if handled, err := driver.ShortcutChord(primary(), ','); !handled || err != nil {
		t.Fatalf("Primary+, shortcut handled=%t: %v", handled, err)
	}
	if !state.preferencesOpen {
		t.Fatal("Primary+, did not open Preferences dialog")
	}
	clickID(t, driver, preferencesCloseID)
	pressPaletteShortcut(t, driver, gfx.ModifierShift)
	if err := driver.Type("preferences"); err != nil {
		t.Fatal(err)
	}
	wantBadge := formatShortcut(state.shortcuts.Binding("Preferences..."))
	if wantBadge == "" {
		t.Fatal("Preferences... shortcut badge is empty")
	}
	if !slices.ContainsFunc(driver.Snapshot().Texts, func(label gfx.Text) bool {
		return label.Layer > 0 && label.Value == wantBadge
	}) {
		t.Fatalf("command palette missing shortcut badge %q", wantBadge)
	}
}

func TestTabsDisambiguateDuplicateNamesAndCloseWithMiddleClick(t *testing.T) {
	dir := t.TempDir()
	apiDir := filepath.Join(dir, "api")
	webDir := filepath.Join(dir, "web")
	if err := os.MkdirAll(apiDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(webDir, 0700); err != nil {
		t.Fatal(err)
	}
	apiFile := filepath.Join(apiDir, "main.go")
	webFile := filepath.Join(webDir, "main.go")
	if err := os.WriteFile(apiFile, []byte("package api\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(webFile, []byte("package web\n"), 0600); err != nil {
		t.Fatal(err)
	}

	state := newStartupModel([]string{apiFile, webFile}, filepath.Join(dir, "session.json"))
	driver, err := app.NewDriver(newConfig(state), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()

	texts := driver.Snapshot().Texts
	if !slices.ContainsFunc(texts, func(label gfx.Text) bool { return label.Value == "main.go · api" }) ||
		!slices.ContainsFunc(texts, func(label gfx.Text) bool { return label.Value == "main.go · web" }) {
		t.Fatalf("duplicate tabs were not disambiguated by parent directory")
	}

	// Middle click closes the first tab without switching or breaking dirty gate.
	firstTabID := tabScope.At(state.tabHitIndex(state.space.Documents[0]))
	var bounds gfx.Rect
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == firstTabID {
			bounds = hit.Bounds
			break
		}
	}
	if bounds.Width == 0 {
		t.Fatal("missing first tab hit bounds")
	}
	if err := driver.ClickButton(bounds.X+bounds.Width/2, bounds.Y+bounds.Height/2, gfx.PointerButtonMiddle); err != nil {
		t.Fatal(err)
	}
	if len(state.space.Documents) != 1 || filepath.Base(filepath.Dir(state.space.Documents[0].Path)) != "web" {
		t.Fatalf("middle click did not close first tab: docs=%+v", state.space.Documents)
	}
}

func TestSearchBarShowsLiveMatchCountWithoutCompactOverlap(t *testing.T) {
	state, driver := startDriver(t)
	state.chineseUI = false
	doc := state.space.Current()
	doc.Editor.Insert("alpha beta alpha gamma alpha")
	doc.Editor.MoveTo(0, false)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	state.command("Find...")
	state.query.Insert("alpha")
	state.find(false)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(driver.Snapshot().Texts, func(label gfx.Text) bool { return label.Value == "1 / 3" }) {
		t.Fatalf("search bar missing 1 / 3 live match count: texts=%+v", driver.Snapshot().Labels)
	}
	state.find(false)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(driver.Snapshot().Texts, func(label gfx.Text) bool { return label.Value == "2 / 3" }) {
		t.Fatalf("search bar missing 2 / 3 live match count")
	}
	state.query.Insert("-missing")
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(driver.Snapshot().Texts, func(label gfx.Text) bool { return label.Value == "No results" }) {
		t.Fatalf("search bar missing No results indicator")
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("desktop search bar layout problems: %+v", problems)
	}
	if err := driver.Resize(640, 400); err != nil {
		t.Fatal(err)
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("compact search bar layout problems: %+v", problems)
	}
}

func TestEmptyDocumentWatermarkAppearsAndVanishesOnInput(t *testing.T) {
	state, driver := startDriver(t)
	state.chineseUI = false
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(driver.Snapshot().Texts, func(label gfx.Text) bool { return label.Value == "Command Palette" }) {
		t.Fatal("empty sole document missing command palette watermark hint")
	}
	// Switching to dark theme must not emit pure white rectangles from watermark.
	state.command("Theme: Modern Dark")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	for _, primitive := range driver.Snapshot().Primitives {
		if primitive.Color == gfx.RGB24(0xffffff) {
			t.Fatalf("dark watermark emitted white rectangle at %+v", primitive.Bounds)
		}
	}
	clickID(t, driver, editorID)
	if err := driver.Type("a"); err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(driver.Snapshot().Texts, func(label gfx.Text) bool { return label.Value == "Command Palette" }) {
		t.Fatal("watermark did not disappear after typing into document")
	}
}
