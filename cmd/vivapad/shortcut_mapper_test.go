package main

import (
	"os"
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

func TestShortcutMapperCategoryPillsSeparateBadgesAndFooterSafety(t *testing.T) {
	state, driver := startDriver(t)
	state.chineseUI = true
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	state.command("Preferences...")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, preferencesShortcutsID)

	snap := driver.Snapshot()
	if problems := headless.CheckLayout(snap); len(problems) != 0 {
		t.Fatalf("Preferences shortcuts desktop layout issues: %+v", problems)
	}

	copyChord := formatShortcut(state.shortcuts.Binding("Copy"))
	foundBuiltinBadge := false
	foundPureCopyKey := false
	for _, txt := range snap.Texts {
		if strings.Contains(txt.Value, "· 内置") || strings.Contains(txt.Value, "· Built-in") {
			t.Fatalf("keycap concatenated status badge into chord text: %q", txt.Value)
		}
		if txt.Value == "内置" {
			foundBuiltinBadge = true
			if txt.Style.Mono {
				t.Fatal("status badge '内置' must use proportional font, not Mono")
			}
		}
		if txt.Value == copyChord {
			foundPureCopyKey = true
		}
	}
	if !foundBuiltinBadge || !foundPureCopyKey {
		t.Fatalf("expected separate '内置' badge (%t) and pure %q keycap (%t)", foundBuiltinBadge, copyChord, foundPureCopyKey)
	}

	// Verify footer buttons have compact natural width (not giant stretched bricks) and stay strictly unclipped.
	for _, btnID := range []gfx.ID{prefMapperClearID, prefMapperResetID, prefMapperCaptureID, prefMapperApplyID} {
		found := false
		for _, hit := range snap.Hits {
			if hit.ID == btnID {
				found = true
				if hit.Bounds.Width > 140 {
					t.Fatalf("footer button %v stretched too wide: %.1fpx", hit.Label, hit.Bounds.Width)
				}
			}
		}
		if !found {
			t.Fatalf("missing footer button hit %v", btnID)
		}
	}

	// Click "编辑" category pill (index 2): filters exclusively to Edit commands and hides redundant row category tags inside list panel.
	var listBounds gfx.Rect
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == prefMapperPanelID {
			listBounds = hit.Bounds
			break
		}
	}
	clickID(t, driver, prefMapperCategories.At(2))
	if state.prefMapper.category != "Edit" || len(state.prefMapper.rows) == 0 {
		t.Fatalf("Edit category filter failed: category=%q rows=%d", state.prefMapper.category, len(state.prefMapper.rows))
	}
	for _, cmd := range state.prefMapper.rows {
		if got := state.shortcutCategoryKey(cmd.ID); got != "Edit" {
			t.Fatalf("Edit filter leaked command %q with category %q", cmd.ID, got)
		}
	}
	for _, txt := range driver.Snapshot().Texts {
		if txt.Value == "编辑" && txt.Bounds.X >= listBounds.X && txt.Bounds.Y >= listBounds.Y &&
			txt.Bounds.X < listBounds.X+listBounds.Width && txt.Bounds.Y < listBounds.Y+listBounds.Height {
			t.Fatalf("expected redundant row category badge '编辑' hidden inside list panel when '编辑' pill is selected, found at %+v", txt.Bounds)
		}
	}

	// Verify scroll gutter prev/next click compatibility.
	clickID(t, driver, prefMapperCategories.At(0))
	if state.prefMapper.category != "" {
		t.Fatalf("expected All category reset, got %q", state.prefMapper.category)
	}
	clickID(t, driver, prefMapperNextID)
	if state.prefMapper.offset <= 0 {
		t.Fatalf("expected prefMapperNextID to advance offset, got %d", state.prefMapper.offset)
	}
	clickID(t, driver, prefMapperPrevID)
	if state.prefMapper.offset != 0 {
		t.Fatalf("expected prefMapperPrevID to return offset to 0, got %d", state.prefMapper.offset)
	}

	// Verify compact 640x400 layout has zero CheckLayout issues.
	if err := driver.Resize(640, 400); err != nil {
		t.Fatal(err)
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("Preferences shortcuts compact layout issues: %+v", problems)
	}
}

func TestCaptureShortcutsV2ScreenshotsWhenRequested(t *testing.T) {
	outDir := os.Getenv("VIVAPAD_SHORTCUTS_V2_SHOTS")
	if outDir == "" {
		t.Skip("set VIVAPAD_SHORTCUTS_V2_SHOTS to render verification screenshots")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}

	state := newModel()
	state.chineseUI = true
	state.language = "zh-CN"
	doc := state.space.Current()
	doc.Name = "workbench.go"
	state.languages[doc] = ".go"
	doc.Editor.Insert("package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println(\"VivaPad Shortcuts Atelier\")\n}\n")

	session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	drv := session.Driver()

	mustCheckAndSave := func(name string) {
		t.Helper()
		if err := drv.Pump(); err != nil {
			t.Fatalf("%s pump: %v", name, err)
		}
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			t.Fatalf("%s layout problems: %+v", name, problems)
		}
		if err := session.Screenshot(filepath.Join(outDir, name)); err != nil {
			t.Fatalf("%s screenshot: %v", name, err)
		}
	}

	// 1. Light Preferences -> Shortcuts (shows ⌘C + 内置, selected item, category pills, compact footer)
	state.command("Theme: Classic Light")
	if err := session.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	state.command("Preferences...")
	if err := drv.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, drv, preferencesShortcutsID)
	// Select "Save" (保存 ⌘S) right above Copy (复制 内置 ⌘C) so both selected editable row & built-in ⌘C are highlighted!
	for i, cmd := range state.prefMapper.rows[:min(10, len(state.prefMapper.rows))] {
		if cmd.ID == "Save" {
			clickID(t, drv, prefMapperRows.At(i))
			break
		}
	}
	mustCheckAndSave("shortcuts_v2_light_prefs.png")

	// 2. Dark Preferences -> Shortcuts (Edit category filtered + active recording state)
	state.command("Theme: Modern Dark")
	state.invalidator.Invalidate()
	if err := drv.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, drv, prefMapperCategories.At(2)) // "编辑"
	for i, cmd := range state.prefMapper.rows[:min(10, len(state.prefMapper.rows))] {
		if !cmd.Fixed && !nativeEditShortcut(cmd.ID) {
			clickID(t, drv, prefMapperRows.At(i))
			clickID(t, drv, prefMapperCaptureID)
			break
		}
	}
	mustCheckAndSave("shortcuts_v2_dark_prefs.png")

	// 3. Compact Preferences -> Shortcuts (640x400 zero truncation & zero clipping)
	if err := drv.Key(gfx.KeyEscape, 0); err != nil { // exit capturing first
		t.Fatal(err)
	}
	clickID(t, drv, prefMapperCategories.At(0)) // "全部"
	state.command("Theme: Classic Light")
	if err := session.Resize(640, 400); err != nil {
		t.Fatal(err)
	}
	if err := drv.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, drv, prefMapperRows.At(1))
	mustCheckAndSave("shortcuts_v2_compact.png")

	// 4. Light Standalone Shortcut Mapper Modal
	clickID(t, drv, preferencesCloseID)
	if err := session.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	state.command(shortcutMapperCommand)
	state.invalidator.Invalidate()
	if err := drv.Pump(); err != nil {
		t.Fatal(err)
	}
	// Click row 0 ("Close" / "关闭") so selected row bar + active Record Keys button show cleanly alongside Unassigned & assigned rows.
	clickID(t, drv, mapperRows.At(0))
	mustCheckAndSave("shortcuts_v2_light_modal.png")
}
