package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/preferences"
)

func TestStatusActionsDriver(t *testing.T) {
	for _, theme := range []preferences.Theme{preferences.ClassicLight, preferences.ModernDark, preferences.Monokai} {
		t.Run(string(theme), func(t *testing.T) {
			state, driver := startDriver(t)
			state.themeChoice = theme
			if err := driver.Resize(640, 400); err != nil {
				t.Fatal(err)
			}
			doc := state.space.Current()
			doc.Editor.Insert("first\nsecond\nthird")
			clickID(t, driver, statusGoToID)
			requireEditorCommandFocus(t, driver, goToFieldID)
			if err := driver.Type("2"); err != nil {
				t.Fatal(err)
			}
			if err := driver.Key(gfx.KeyEnter, 0); err != nil {
				t.Fatal(err)
			}
			if line, column := doc.Position(); line != 2 || column != 1 {
				t.Fatalf("position = %d, %d", line, column)
			}
			clickID(t, driver, statusEOLID)
			clickStatusOption(t, driver, "Windows (CR LF)")
			if doc.LineEnding() != document.CRLF {
				t.Fatal("status did not change EOL")
			}
			clickID(t, driver, statusEncodingID)
			clickStatusOption(t, driver, "GB18030")
			if doc.Encoding() != document.GB18030 {
				t.Fatal("status did not change encoding")
			}
			clickID(t, driver, statusLanguageID)
			clickStatusOption(t, driver, "JSON")
			if got := state.languageLabel(doc); got != "JSON" {
				t.Fatalf("language = %q", got)
			}
			requireEditorCommandFocus(t, driver, editorID)
		})
	}
}

func TestStatusFormatActionsRefuseReadOnly(t *testing.T) {
	for _, large := range []bool{false, true} {
		state, driver := startDriver(t)
		if large {
			oldThreshold := document.LargeFileThreshold
			document.LargeFileThreshold = 10
			path := filepath.Join(t.TempDir(), "status.txt")
			if err := os.WriteFile(path, []byte("a large test\nsecond line\n"), 0600); err != nil {
				document.LargeFileThreshold = oldThreshold
				t.Fatal(err)
			}
			opened := state.openDocumentPaths([]string{path})
			document.LargeFileThreshold = oldThreshold
			if !opened || state.space.Current().LargeFile() == nil {
				t.Fatal("large test file did not open")
			}
		} else {
			state.command("Read-Only on Current Document")
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		doc := state.space.Current()
		encoding, ending := doc.Encoding(), doc.LineEnding()
		for _, target := range []gfx.ID{statusEOLID, statusEncodingID} {
			clickID(t, driver, target)
			if !state.statusPopup.kind.IsZero() || !strings.Contains(strings.ToLower(state.notice), "read-only") || doc.Encoding() != encoding || doc.LineEnding() != ending || doc.Dirty() {
				t.Fatalf("readonly format action mutated state: %q", state.notice)
			}
		}
		clickID(t, driver, statusGoToID)
		requireEditorCommandFocus(t, driver, goToFieldID)
	}
}

func clickStatusOption(t *testing.T, driver *app.Driver, label string) {
	t.Helper()
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID.Scope() == statusChoiceScope && hit.Label == label {
			clickID(t, driver, hit.ID)
			return
		}
	}
	t.Fatalf("missing status choice %q", label)
}

func TestStatusLanguagePopupKeywordFilterAndHooks(t *testing.T) {
	state, driver := startDriver(t)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// Open language popup from status bar.
	clickID(t, driver, statusLanguageID)
	snap := driver.Snapshot()
	if !snapshotHasHit(snap, statusLanguageFilterID) {
		t.Fatal("status language popup missing keyword filter input")
	}
	if state.statusLanguageTextInput(statusLanguageFilterID) == nil {
		t.Fatal("statusLanguageTextInput returned nil for statusLanguageFilterID")
	}
	if state.statusLanguageTextInput(editorID) != nil {
		t.Fatal("statusLanguageTextInput should return nil for unrelated IDs")
	}
	if !state.statusLanguageAllowShortcut(statusLanguageFilterID) || state.statusLanguageAllowShortcut(editorID) {
		t.Fatal("statusLanguageAllowShortcut mismatch")
	}

	// Filter for "rust" and verify only matching languages remain.
	state.ensureStatusLanguageFilter().Insert("rust")
	for _, chinese := range []bool{false, true} {
		state.chineseUI = chinese
		for _, sz := range []struct{ w, h int }{{1280, 800}, {640, 400}} {
			if err := driver.Resize(sz.w, sz.h); err != nil {
				t.Fatal(err)
			}
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
				t.Fatalf("status language filter layout zh=%t %dx%d: %+v", chinese, sz.w, sz.h, problems)
			}
		}
	}
	state.chineseUI = false
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	foundRust, foundPython := false, false
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID.Scope() == statusChoiceScope {
			if hit.Label == "Rust" {
				foundRust = true
			}
			if hit.Label == "Python" {
				foundPython = true
			}
		}
	}
	if !foundRust || foundPython {
		t.Fatalf("filtered status language choices: rust=%t python=%t", foundRust, foundPython)
	}

	// Non-matching keyword keeps popup open and renders empty state.
	state.ensureStatusLanguageFilter().Insert("zzzz_none")
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.statusPopup.kind != statusLanguageID {
		t.Fatal("empty filter result unexpectedly closed status language popup")
	}
	if !searchUIContains(driver, "No matching languages") {
		t.Fatal("empty filter result missing 'No matching languages' label")
	}

	// Reset filter to "rust" and click Rust to apply language.
	state.statusPopup.filter = text.NewEditor("rust")
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickStatusOption(t, driver, "Rust")
	if got := state.languageLabel(state.space.Current()); got != "Rust" {
		t.Fatalf("language after filtered pick = %q, want Rust", got)
	}
}

func TestStatusReadOnlyNoticeLocalized(t *testing.T) {
	state, driver := startDriver(t)
	state.chineseUI = true
	state.command("Read-Only on Current Document")
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, statusEOLID)
	if state.notice != "当前文档为只读" {
		t.Fatalf("Chinese read-only notice = %q, want 当前文档为只读", state.notice)
	}
}

func TestStatusLanguagePopupKeyboardTypingFiltersChoices(t *testing.T) {
	state, driver := startDriver(t)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	doc := state.space.Current()
	doc.Editor.Insert("initial content")
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// Open language popup from status bar; focus should land in the filter input.
	clickID(t, driver, statusLanguageID)
	requireEditorCommandFocus(t, driver, statusLanguageFilterID)

	// Type "rust" via real driver keyboard/text input and confirm live filtering.
	if err := driver.Type("rust"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if got := state.ensureStatusLanguageFilter().String(); got != "rust" {
		t.Fatalf("status language filter text = %q, want %q", got, "rust")
	}
	if doc.Editor.String() != "initial content" {
		t.Fatalf("typing in status language filter mutated document: %q", doc.Editor.String())
	}

	var choices []string
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID.Scope() == statusChoiceScope {
			choices = append(choices, hit.Label)
		}
	}
	foundRust, foundPython := false, false
	for _, c := range choices {
		if c == "Rust" {
			foundRust = true
		}
		if c == "Python" {
			foundPython = true
		}
	}
	if !foundRust || foundPython {
		t.Fatalf("live keyboard filter for 'rust' produced choices=%v (rust=%t python=%t)", choices, foundRust, foundPython)
	}

	// Backspace clears the query and typing "json" switches the filtered list to JSON.
	for range 4 {
		if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
			t.Fatal(err)
		}
	}
	if err := driver.Type("json"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if got := state.ensureStatusLanguageFilter().String(); got != "json" {
		t.Fatalf("status language filter after backspace+type = %q, want %q", got, "json")
	}
	clickStatusOption(t, driver, "JSON")
	if got := state.languageLabel(doc); got != "JSON" {
		t.Fatalf("language after keyboard-filtered click = %q, want JSON", got)
	}
	requireEditorCommandFocus(t, driver, editorID)

	// Escape while focused in the status language filter closes the popup cleanly.
	clickID(t, driver, statusLanguageID)
	if err := driver.Type("go"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if !state.statusPopup.kind.IsZero() {
		t.Fatal("Escape did not dismiss status language popup while filter input was focused")
	}
	requireEditorCommandFocus(t, driver, editorID)
}

func TestStatusLanguagePopupKeyboardNavEnterEmptyGuardTabSpaceAndLayer(t *testing.T) {
	state := newModel()
	session, err := headless.Open(newConfig(state), nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	driver := session.Driver()
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	doc := state.space.Current()

	// 1. Open popup, verify Layer >= 8, filter to "script", navigate Down/Up, and press Enter.
	clickID(t, driver, statusLanguageID)
	requireEditorCommandFocus(t, driver, statusLanguageFilterID)
	for _, h := range driver.Snapshot().Hits {
		if h.ID == statusMenuID && h.Layer < 8 {
			t.Fatalf("status popup menu layer = %d, want >= 8", h.Layer)
		}
	}
	if err := driver.Type("script"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	items, _ := state.statusPopupItems()
	if len(items) < 2 {
		t.Fatalf("expected at least 2 'script' language matches, got %v", items)
	}
	if state.statusPopup.selected != 0 {
		t.Fatalf("initial filtered selected = %d, want 0", state.statusPopup.selected)
	}
	if err := driver.Key(gfx.KeyDown, 0); err != nil {
		t.Fatal(err)
	}
	if state.statusPopup.selected != 1 {
		t.Fatalf("selected after KeyDown = %d, want 1", state.statusPopup.selected)
	}
	wantSecond := items[1]
	if err := driver.Key(gfx.KeyUp, 0); err != nil {
		t.Fatal(err)
	}
	if state.statusPopup.selected != 0 {
		t.Fatalf("selected after KeyUp = %d, want 0", state.statusPopup.selected)
	}
	if err := driver.Key(gfx.KeyDown, 0); err != nil {
		t.Fatal(err)
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("status language keyboard selection layout problems: %+v", problems)
	}
	if shotDir := os.Getenv("VIVAPAD_REDTEAM_SHOT_DIR"); shotDir != "" {
		if err := os.MkdirAll(shotDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := session.Screenshot(filepath.Join(shotDir, "04-status-language-keyboard-selected.png")); err != nil && !strings.Contains(err.Error(), "no offscreen renderer") {
			t.Fatalf("screenshot status language keyboard selection: %v", err)
		}
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if !state.statusPopup.kind.IsZero() {
		t.Fatal("Enter did not close status language popup")
	}
	if got := state.languageLabel(doc); got != wantSecond {
		t.Fatalf("language after Down+Enter = %q, want %q", got, wantSecond)
	}
	requireEditorCommandFocus(t, driver, editorID)

	// 2. Empty filter result: Up/Down/Enter are safe no-ops without panic or language mutation.
	clickID(t, driver, statusLanguageID)
	if err := driver.Type("zzzz_no_such_lang"); err != nil {
		t.Fatal(err)
	}
	for _, k := range []gfx.Key{gfx.KeyDown, gfx.KeyUp, gfx.KeyEnter} {
		if err := driver.Key(k, 0); err != nil {
			t.Fatal(err)
		}
	}
	if state.statusPopup.kind != statusLanguageID {
		t.Fatal("empty filter Enter unexpectedly closed popup")
	}
	if got := state.languageLabel(doc); got != wantSecond {
		t.Fatalf("empty filter Enter mutated language to %q, want %q", got, wantSecond)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}

	// 3. Tab into statusChoiceScope item and press Space to activate selection.
	clickID(t, driver, statusLanguageID)
	if err := driver.Type("go"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyTab, 0); err != nil {
		t.Fatal(err)
	}
	focused := driver.Snapshot().Focused
	if focused.Scope() != statusChoiceScope {
		// If pagination Previous button received Tab first, Tab once more into statusChoiceScope.
		if err := driver.Key(gfx.KeyTab, 0); err != nil {
			t.Fatal(err)
		}
		focused = driver.Snapshot().Focused
	}
	if focused.Scope() != statusChoiceScope {
		t.Fatalf("focused after Tab = %v, want statusChoiceScope item", focused)
	}
	var wantTabChoice string
	for _, h := range driver.Snapshot().Hits {
		if h.ID == focused {
			wantTabChoice = h.Label
			break
		}
	}
	if err := driver.Key(gfx.KeySpace, 0); err != nil {
		t.Fatal(err)
	}
	if !state.statusPopup.kind.IsZero() {
		t.Fatal("Space on focused statusChoiceScope item did not activate and close popup")
	}
	if got := state.languageLabel(doc); got != wantTabChoice {
		t.Fatalf("language after Tab+Space = %q, want %q", got, wantTabChoice)
	}
}

func TestStatusAndMenusCaptureVisualAuditWhenRequested(t *testing.T) {
	dir := os.Getenv("VIVAPAD_MENU_SHOTS")
	if dir == "" {
		t.Skip("set VIVAPAD_MENU_SHOTS to capture status/tab/submenu visual audit screenshots")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. Status language popup with keyboard selection highlight + CheckLayout
	{
		state := newModel()
		session, err := headless.Open(newConfig(state), nil, headless.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if err := session.Resize(1280, 800); err != nil {
			session.Close()
			t.Fatal(err)
		}
		drv := session.Driver()
		clickID(t, drv, statusLanguageID)
		if err := drv.Type("script"); err != nil {
			session.Close()
			t.Fatal(err)
		}
		if err := drv.Key(gfx.KeyDown, 0); err != nil {
			session.Close()
			t.Fatal(err)
		}
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			session.Close()
			t.Fatalf("status language visual audit layout: %+v", problems)
		}
		if err := session.Screenshot(filepath.Join(dir, "05-status-lang-keynav.png")); err != nil {
			session.Close()
			t.Fatal(err)
		}
		session.Close()
	}

	// 2. Tab context menu with pinned tabs disabled Close Others / Close Right
	{
		state := newModel()
		p1 := state.space.Current()
		p2 := state.space.NewDocument()
		state.togglePinned(p1, 0)
		state.togglePinned(p2, 0)
		session, err := headless.Open(newConfig(state), nil, headless.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if err := session.Resize(1280, 800); err != nil {
			session.Close()
			t.Fatal(err)
		}
		state.openTabContextMenu(gfx.PointerEvent{X: 110, Y: 62}, p1, -1)
		state.invalidator.Invalidate()
		if err := session.Driver().Pump(); err != nil {
			session.Close()
			t.Fatal(err)
		}
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			session.Close()
			t.Fatalf("tab context pinned visual audit layout: %+v", problems)
		}
		if err := session.Screenshot(filepath.Join(dir, "06-tab-context-pinned.png")); err != nil {
			session.Close()
			t.Fatal(err)
		}
		session.Close()
	}

	// 3. Shortcut Mapper with Extensions & Ecosystem category badge
	{
		state := newModel()
		state.chineseUI = true
		session, err := headless.Open(newConfig(state), nil, headless.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if err := session.Resize(1280, 800); err != nil {
			session.Close()
			t.Fatal(err)
		}
		state.openShortcutMapper()
		state.mapper.search.Insert("分享包")
		state.invalidator.Invalidate()
		if err := session.Driver().Pump(); err != nil {
			session.Close()
			t.Fatal(err)
		}
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			session.Close()
			t.Fatalf("shortcut mapper visual audit layout: %+v", problems)
		}
		if err := session.Screenshot(filepath.Join(dir, "07-shortcut-mapper-cat-zh.png")); err != nil {
			session.Close()
			t.Fatal(err)
		}
		session.Close()
	}
}
