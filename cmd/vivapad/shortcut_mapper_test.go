package main

import (
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"vivapad/internal/macro"
	"vivapad/internal/preferences"
	"vivapad/internal/runcommand"
	"vivapad/internal/shortcuts"
)

func TestShortcutMapperRebindsAndRestoresFocus(t *testing.T) {
	state := newStartupModel(nil, filepath.Join(t.TempDir(), "session.json"))
	driver, err := app.NewDriver(newConfig(state), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	clickID(t, driver, editorID)
	clickID(t, driver, menuScope.At(6))
	clickID(t, driver, menuItemScope.At(slices.Index(menuCommands[6], shortcutMapperCommand)))
	requireEditorCommandFocus(t, driver, mapperSearchID)
	if err := driver.Type("New"); err != nil {
		t.Fatal(err)
	}
	clickMapperRow(t, driver, "New")
	clickID(t, driver, mapperCaptureID)
	if _, err := driver.ShortcutChord(primary(), 's'); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(state.mapper.message, "Save") {
		t.Fatalf("missing conflict: %q", state.mapper.message)
	}
	clickID(t, driver, mapperCaptureID)
	if err := driver.Key(gfx.KeyF9, 0); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, mapperApplyID)
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	requireEditorCommandFocus(t, driver, editorID)
	if _, err := driver.ShortcutChord(primary(), 'n'); err != nil || len(state.space.Documents) != 1 {
		t.Fatalf("old shortcut still active: %v", err)
	}
	if err := driver.Key(gfx.KeyF9, 0); err != nil || len(state.space.Documents) != 2 {
		t.Fatalf("replacement did not create a document: %v", err)
	}
	opened := newStartupModel(nil, state.sessionPath)
	if got := opened.shortcuts.Binding("New").Key; got != "F9" {
		t.Fatalf("reopened shortcut = %q", got)
	}
}

func TestMultiSelectShortcutMapperAndEditorDispatch(t *testing.T) {
	state, driver := startDriver(t)
	clickID(t, driver, editorID)
	doc := state.space.Current()
	doc.Editor.Insert("cat cat cat")
	doc.Editor.MoveTo(1, false)
	chord := func(key rune) {
		t.Helper()
		if _, err := driver.ShortcutChord(primary()|gfx.ModifierShift, key); err != nil {
			t.Fatal(err)
		}
	}
	check := func(count, caret int) {
		t.Helper()
		if got := len(state.multiSelections[0].ranges); got != count || doc.Editor.Caret() != caret {
			t.Fatalf("multi-select has %d ranges at %d, want %d at %d", got, doc.Editor.Caret(), count, caret)
		}
	}
	chord('d')
	check(1, 3)
	chord('d')
	check(2, 7)
	chord('j')
	check(2, 11)
	chord('l')
	check(3, 7)
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	check(0, 7)
	if doc.Editor.Selection().Start != 7 {
		t.Fatal("Escape left a selection instead of one caret")
	}
	for _, command := range []string{"Multi-select Next", "Multi-select All", "Skip Current Multi-Select", "Undo Latest Multi-Select", "Exit Multi-Selection"} {
		state.command(shortcutMapperCommand)
		requireEditorCommandFocus(t, driver, mapperSearchID)
		if err := driver.Type(command); err != nil {
			t.Fatal(err)
		}
		clickMapperRow(t, driver, command)
		if command == "Undo Latest Multi-Select" {
			clickID(t, driver, mapperCaptureID)
			if err := driver.Key(gfx.KeyF9, 0); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, mapperApplyID)
		}
		clickID(t, driver, mapperCloseID)
		requireEditorCommandFocus(t, driver, editorID)
	}
	doc.Editor.MoveTo(1, false)
	chord('l')
	check(3, 11)
	if err := driver.Key(gfx.KeyF9, 0); err != nil {
		t.Fatal(err)
	}
	check(2, 7)
}

func TestShortcutMapperSearchesBindingAndRunsSavedCommand(t *testing.T) {
	state, driver := startDriver(t)
	state.themeChoice = preferences.Monokai
	state.namedRuns = []runcommand.Named{{Name: "Inspect", Template: "inspect"}}
	launched := ""
	state.runLauncher = func(prepared runcommand.Prepared) error { launched = prepared.Executable; return nil }
	state.command(shortcutMapperCommand)
	requireEditorCommandFocus(t, driver, mapperSearchID)
	if err := driver.Type("F8"); err != nil {
		t.Fatal(err)
	}
	clickMapperRow(t, driver, "Next Difference")
	clickID(t, driver, mapperSearchID)
	if _, err := driver.ShortcutChord(primary(), 'a'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("Inspect"); err != nil {
		t.Fatal(err)
	}
	clickMapperRow(t, driver, "Run: Inspect")
	clickID(t, driver, mapperCaptureID)
	if err := driver.Key(gfx.KeyF9, 0); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, mapperApplyID)
	clickID(t, driver, mapperCloseID)
	requireEditorCommandFocus(t, driver, editorID)
	if err := driver.Key(gfx.KeyF9, 0); err != nil || launched != "inspect" {
		t.Fatalf("saved shortcut launched %q: %v", launched, err)
	}
}

func TestShortcutMapperClearResetAndCancelInSplit(t *testing.T) {
	state, driver := startDriver(t)
	state.themeChoice = preferences.ModernDark
	state.command("Split View")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, rightEditorID)
	open := func() {
		state.command(shortcutMapperCommand)
		requireEditorCommandFocus(t, driver, mapperSearchID)
		if err := driver.Type("New"); err != nil {
			t.Fatal(err)
		}
		clickMapperRow(t, driver, "New")
	}
	open()
	clickID(t, driver, mapperClearID)
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	requireEditorCommandFocus(t, driver, rightEditorID)
	if state.shortcuts.Binding("New").Empty() {
		t.Fatal("Escape saved a pending clear")
	}
	open()
	clickID(t, driver, mapperClearID)
	clickID(t, driver, mapperApplyID)
	if !state.shortcuts.Binding("New").Empty() {
		t.Fatal("Apply did not clear the binding")
	}
	clickID(t, driver, mapperResetID)
	if state.shortcuts.Binding("New").Key != "N" {
		t.Fatal("Reset Binding did not restore New")
	}
	clickID(t, driver, mapperClearID)
	clickID(t, driver, mapperApplyID)
	clickID(t, driver, mapperResetAll)
	if state.shortcuts.Binding("New").Key != "N" {
		t.Fatal("Reset All did not restore New")
	}
}

func TestShortcutMapperRunsSavedMacro(t *testing.T) {
	state, driver := startDriver(t)
	state.namedMacros = []macro.Named{{Name: "Insert greeting", Steps: []macro.Step{{Kind: macro.TextStep, TextKind: app.TextInsert, Text: "hello"}}}}
	state.command(shortcutMapperCommand)
	requireEditorCommandFocus(t, driver, mapperSearchID)
	if err := driver.Type("Insert greeting"); err != nil {
		t.Fatal(err)
	}
	clickMapperRow(t, driver, "Macro: Insert greeting")
	clickID(t, driver, mapperCaptureID)
	if _, err := driver.ShortcutChord(primary(), 'j'); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, mapperApplyID)
	clickID(t, driver, mapperCloseID)
	requireEditorCommandFocus(t, driver, editorID)
	if _, err := driver.ShortcutChord(primary(), 'j'); err != nil || state.space.Current().Editor.String() != "hello" {
		t.Fatalf("saved macro did not run: %v, %q", err, state.space.Current().Editor.String())
	}
}

func clickMapperRow(t *testing.T, driver *app.Driver, name string) {
	t.Helper()
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID.Scope() == mapperRows && hit.Label == name {
			clickID(t, driver, hit.ID)
			return
		}
	}
	t.Fatalf("mapper row %q is not visible", name)
}

func TestShortcutMapperSystemConflictWarningAndReplaceAppConflict(t *testing.T) {
	state, driver := startDriver(t)
	state.chineseUI = false
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, editorID)
	state.command(shortcutMapperCommand)
	requireEditorCommandFocus(t, driver, mapperSearchID)
	if err := driver.Type("New"); err != nil {
		t.Fatal(err)
	}
	clickMapperRow(t, driver, "New")

	// 1. Escape while capturing cancels capture without closing dialog.
	clickID(t, driver, mapperCaptureID)
	if !state.mapper.capturing {
		t.Fatal("mapper did not enter capture mode")
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.mapper == nil || state.mapper.capturing {
		t.Fatal("Escape during capture should exit capture mode cleanly while keeping dialog open")
	}

	// 2. Built-in Primary+1 tab chord is blocked.
	clickID(t, driver, mapperCaptureID)
	if _, err := driver.ShortcutChord(primary(), '1'); err != nil {
		t.Fatal(err)
	}
	if !state.mapper.failed || !strings.Contains(state.mapper.message, "Tab 1") {
		t.Fatalf("expected built-in Tab 1 conflict, got failed=%t msg=%q", state.mapper.failed, state.mapper.message)
	}

	// 3. App conflict (Primary+S vs Save) offers one-click Override (mapperReplaceID).
	clickID(t, driver, mapperCaptureID)
	if _, err := driver.ShortcutChord(primary(), 's'); err != nil {
		t.Fatal(err)
	}
	if !state.mapper.failed || state.mapper.conflictID != "Save" {
		t.Fatalf("expected Save conflictID, got failed=%t conflictID=%q msg=%q", state.mapper.failed, state.mapper.conflictID, state.mapper.message)
	}
	clickID(t, driver, mapperReplaceID)
	if state.shortcuts.Lookup(state.shortcuts.Binding("New")) != "New" || !state.shortcuts.Binding("Save").Empty() {
		t.Fatalf("Override did not transfer shortcut cleanly: New=%+v Save=%+v", state.shortcuts.Binding("New"), state.shortcuts.Binding("Save"))
	}

	// 4. OS system shortcut conflict shows non-blocking warning and still allows Apply.
	clickID(t, driver, mapperCaptureID)
	switch runtime.GOOS {
	case "darwin":
		if _, err := driver.ShortcutChord(primary(), 'q'); err != nil {
			t.Fatal(err)
		}
	case "windows":
		if err := driver.Key(gfx.KeyF4, gfx.ModifierAlt); err != nil {
			t.Fatal(err)
		}
	default:
		if _, err := driver.ShortcutChord(gfx.ModifierControl|gfx.ModifierAlt, 't'); err != nil {
			t.Fatal(err)
		}
	}
	if state.mapper.failed || state.mapper.warning == "" {
		t.Fatalf("expected non-blocking system conflict warning on %s, got failed=%t warning=%q", runtime.GOOS, state.mapper.failed, state.mapper.warning)
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("Shortcut Mapper layout problems with banner: %+v", problems)
	}
	clickID(t, driver, mapperApplyID)
	if state.mapper.pending || state.shortcuts.Binding("New").Empty() {
		t.Fatal("Apply should still succeed after OS conflict warning")
	}
}

func TestShortcutMapperChineseLocalizationAndSearch(t *testing.T) {
	state, driver := startDriver(t)
	state.chineseUI = true
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, editorID)
	state.command(shortcutMapperCommand)
	requireEditorCommandFocus(t, driver, mapperSearchID)

	for _, text := range driver.Snapshot().Texts {
		if text.Value == "Unassigned" {
			t.Fatal("Shortcut Mapper leaked English 'Unassigned' in Chinese UI mode")
		}
	}
	if !slices.ContainsFunc(driver.Snapshot().Texts, func(text gfx.Text) bool { return text.Value == "未绑定" }) {
		t.Fatal("Shortcut Mapper did not display Chinese '未绑定' for unassigned commands")
	}

	// Search by Chinese status keyword "未绑定"
	if err := driver.Type("未绑定"); err != nil {
		t.Fatal(err)
	}
	if len(state.mapper.rows) == 0 {
		t.Fatal("searching '未绑定' returned zero unassigned commands")
	}

	// Clear search and search by Chinese command name "自动换行"
	if _, err := driver.ShortcutChord(primary(), 'a'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("自动换行"); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(driver.Snapshot().Texts, func(text gfx.Text) bool { return text.Value == "自动换行" }) {
		t.Fatal("searching '自动换行' did not display localized Chinese command name")
	}
	clickMapperRow(t, driver, "Word Wrap")
	clickID(t, driver, mapperCaptureID)
	if _, err := driver.ShortcutChord(primary(), '1'); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(state.mapper.message, "切换到第 1 个标签页") {
		t.Fatalf("expected localized built-in Tab 1 conflict in Chinese, got %q", state.mapper.message)
	}
}

func TestShortcutMapperCategoriesCoverSelectionHashEcosystemAndExcludeBridges(t *testing.T) {
	state, driver := startDriver(t)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}

	catalog := state.shortcutCatalog()
	for bridge := range submenuBridgeTargets {
		if slices.ContainsFunc(catalog, func(c shortcuts.Command) bool { return c.ID == bridge }) {
			t.Errorf("shortcutCatalog unexpectedly exposed pure submenu bridge command %q", bridge)
		}
	}

	cases := []struct {
		id     string
		wantEN string
		wantZH string
	}{
		{"Multi-select All", "Selection", "选择"},
		{"Multi-select Next", "Selection", "选择"},
		{"Undo Latest Multi-Select", "Selection", "选择"},
		{"Skip Current Multi-Select", "Selection", "选择"},
		{"Column Editor...", "Selection", "选择"},
		{"Begin/End Select", "Selection", "选择"},
		{"Begin/End Select in Column Mode", "Selection", "选择"},
		{columnModeHelpCommand, "Selection", "选择"},
		{"MD5", "Hash", "哈希"},
		{"SHA-1", "Hash", "哈希"},
		{"SHA-256", "Hash", "哈希"},
		{"SHA-512", "Hash", "哈希"},
		{extensionsCommand, "Extensions & Ecosystem", "扩展与生态"},
		{sharePackCommand, "Extensions & Ecosystem", "扩展与生态"},
	}

	state.chineseUI = false
	for _, tc := range cases {
		if got := state.shortcutCategoryLabel(tc.id); got != tc.wantEN {
			t.Errorf("EN shortcutCategoryLabel(%q) = %q, want %q", tc.id, got, tc.wantEN)
		}
	}
	state.chineseUI = true
	for _, tc := range cases {
		if got := state.shortcutCategoryLabel(tc.id); got != tc.wantZH {
			t.Errorf("ZH shortcutCategoryLabel(%q) = %q, want %q", tc.id, got, tc.wantZH)
		}
	}

	// Render Shortcut Mapper with Ecosystem category badge visible in EN & ZH and verify layout.
	for _, zh := range []bool{false, true} {
		state.chineseUI = zh
		state.openShortcutMapper()
		state.mapper.search.Insert("Share Pack")
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
			t.Fatalf("Shortcut Mapper layout issues (zh=%t): %+v", zh, problems)
		}
		state.closeShortcutMapper()
	}
}
