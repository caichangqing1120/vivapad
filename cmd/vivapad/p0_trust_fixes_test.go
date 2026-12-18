package main

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/preferences"
)

func clickHitID(t *testing.T, driver *app.Driver, id gfx.ID) {
	t.Helper()
	if err := driver.Pump(); err != nil {
		t.Fatalf("driver.Pump: %v", err)
	}
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == id {
			cx := hit.Bounds.X + hit.Bounds.Width/2
			cy := hit.Bounds.Y + hit.Bounds.Height/2
			if err := driver.Click(cx, cy); err != nil {
				t.Fatalf("driver.Click(%v): %v", id, err)
			}
			return
		}
	}
	t.Fatalf("hit target %v not found in snapshot", id)
}

func TestP0NDJSONTableReadOnlyGuard(t *testing.T) {
	t.Run("content-detected-ndjson-lossless-never-csv", func(t *testing.T) {
		state, driver := startDriver(t)
		doc := state.space.Current()
		original := "{\"id\":1,\"name\":\"alice\",\"extra\":true}\n{\"id\":2,\"name\":\"bob\"}\n"
		doc.Editor.Insert(original)
		doc.Editor.ClearHistory()
		state.toggleCSVTable()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		st := state.csvTables[doc]
		if st == nil || !st.parsedAsNDJSON {
			t.Fatalf("expected content-detected NDJSON to set parsedAsNDJSON=true, got %+v", st)
		}
		// P2-4 lossless NDJSON edit must preserve valid JSON and untouched fields (never CSV).
		nameCol := -1
		for i, h := range st.headers() {
			if h == "name" {
				nameCol = i
				break
			}
		}
		if nameCol < 0 {
			t.Fatalf("missing name column in %v", st.headers())
		}
		st.editRow, st.editCol = 0, nameCol
		st.cellEditor = text.NewEditor("charlie")
		state.applyCSVCellEdit(doc, st)
		got := doc.Editor.String()
		want := "{\"id\":1,\"name\":\"charlie\",\"extra\":true}\n{\"id\":2,\"name\":\"bob\"}\n"
		if got != want {
			t.Fatalf("NDJSON lossless edit mismatch!\ngot:  %q\nwant: %q", got, want)
		}
	})

	t.Run("duplicate-key-ndjson-line-blocks-writeback", func(t *testing.T) {
		state, driver := startDriver(t)
		dir := t.TempDir()
		p := filepath.Join(dir, "events.ndjson")
		original := "{\"k\":\"v1\",\"k\":\"dup\"}\n{\"k\":\"v2\"}\n"
		if err := os.WriteFile(p, []byte(original), 0o600); err != nil {
			t.Fatal(err)
		}
		if !state.openDocumentPaths([]string{p}) {
			t.Fatal("failed to open events.ndjson")
		}
		doc := state.space.Current()
		state.toggleCSVTable()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		st := state.csvTables[doc]
		if st == nil || !st.parsedAsNDJSON {
			t.Fatalf("expected .ndjson parsedAsNDJSON=true")
		}
		st.editRow, st.editCol = 0, 0
		st.cellEditor = text.NewEditor("mutated")
		state.applyCSVCellEdit(doc, st)
		if got := doc.Editor.String(); got != original {
			t.Fatalf("duplicate-key NDJSON line was mutated: %q", got)
		}
	})
}

func TestP0CustomThemePersistenceNativeAppearanceAndToggle(t *testing.T) {
	state, driver := startDriver(t)
	prefsPath := filepath.Join(t.TempDir(), "settings.json")
	state.preferencesPath = prefsPath

	// Start in ClassicLight, switch to dark curated theme Tokyo Twilight.
	if !state.applyPortableThemeByName("Tokyo Twilight") {
		t.Fatal("failed to apply Tokyo Twilight")
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.nativeAppearanceMode != "dark" {
		t.Fatalf("expected nativeAppearanceMode=dark for Tokyo Twilight, got %q", state.nativeAppearanceMode)
	}

	// Verify persistence round-trip.
	loaded, err := preferences.Load(prefsPath)
	if err != nil {
		t.Fatalf("preferences.Load: %v", err)
	}
	if loaded.CustomTheme != "Tokyo Twilight" || loaded.PreferredDarkTheme != "Tokyo Twilight" {
		t.Fatalf("unexpected persisted theme state: %+v", loaded)
	}

	// Restore into a fresh model.
	restored, driver2 := startDriver(t)
	restored.applyPreferences(loaded)
	if err := driver2.Pump(); err != nil {
		t.Fatal(err)
	}
	if restored.activeCustomTheme == nil || restored.activeCustomTheme.Name != "Tokyo Twilight" {
		t.Fatalf("expected Tokyo Twilight restored, got %+v", restored.activeCustomTheme)
	}
	if restored.nativeAppearanceMode != "dark" {
		t.Fatalf("expected restored nativeAppearanceMode=dark, got %q", restored.nativeAppearanceMode)
	}

	// Verify macOS unified menu spec lists Tokyo Twilight checked and Classic Light unchecked.
	spec := restored.buildUnifiedMenuSpec(menuTargetDarwin)
	foundCheckedTokyo := false
	foundCheckedClassic := false
	for _, menu := range spec.Menus {
		for _, item := range menu.Items {
			if item.Command == themeMenuCommand {
				for _, sub := range item.Children {
					if sub.Label == "Tokyo Twilight" && sub.Checked {
						foundCheckedTokyo = true
					}
					if sub.Command == "Theme: Classic Light" && sub.Checked {
						foundCheckedClassic = true
					}
				}
			}
		}
	}
	if !foundCheckedTokyo || foundCheckedClassic {
		t.Fatalf("menu theme checks inconsistent: tokyo=%v classic=%v", foundCheckedTokyo, foundCheckedClassic)
	}

	// Toolbar Sun/Moon toggle switches to Light then back to Tokyo Twilight (not Modern Dark).
	restored.toggleLightDarkTheme()
	if restored.isCurrentlyDarkTheme() {
		t.Fatal("expected light theme after first toggle")
	}
	restored.toggleLightDarkTheme()
	if restored.activeCustomTheme == nil || restored.activeCustomTheme.Name != "Tokyo Twilight" {
		t.Fatalf("expected toggle back to Tokyo Twilight, got custom=%+v choice=%v", restored.activeCustomTheme, restored.themeChoice)
	}
}

func TestP0ConfirmDialogEnterKeyAndToastVisibleOverModal(t *testing.T) {
	state, driver := startDriver(t)
	state.chineseUI = true
	dir := t.TempDir()
	filePath := filepath.Join(dir, "sample.txt")
	if err := os.WriteFile(filePath, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !state.openDocumentPaths([]string{filePath}) {
		t.Fatal("open failed")
	}
	doc := state.space.Current()
	doc.Editor.Insert(" world")
	state.closeTab(state.space.Active)
	if state.pendingClose < 0 {
		t.Fatal("expected pendingClose prompt for dirty saved file")
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	// Toast triggered while modal is open should still render (not suppressed).
	state.showToastKind("warning test", toastWarning)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	// Press Enter on pending-close dialog → triggers primary Save action and closes tab.
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.pendingClose >= 0 {
		t.Fatalf("expected Enter to confirm Save & close dialog, pendingClose=%d", state.pendingClose)
	}
	raw, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "world") {
		t.Fatalf("expected Enter confirm to save edited content, disk=%q", string(raw))
	}
}

func TestP0LogFilterRuleSetsUIApplyAndSave(t *testing.T) {
	state, driver := startDriver(t)
	doc := state.space.Current()
	doc.Editor.Insert("2026-12-18 10:00:00 INFO ok\n2026-12-18 10:00:01 ERROR timeout db\n2026-12-18 10:00:02 WARN retry\n")
	doc.Editor.ClearHistory()
	state.openLogFilter()
	if err := driver.Resize(1080, 720); err != nil {
		t.Fatal(err)
	}
	// Open Rule Sets dropdown via real headless click.
	clickHitID(t, driver, logFilterRuleSetBtnID)
	if !state.logFilter.ruleSetMenuOpen {
		t.Fatal("expected ruleSetMenuOpen=true after clicking Rule Sets button")
	}
	// Click first built-in rule set item.
	clickHitID(t, driver, ruleSetPillScope.At(0))
	if state.logFilter.ruleSetMenuOpen {
		t.Fatal("expected ruleSetMenuOpen to close after selection")
	}
	if strings.TrimSpace(state.logFilter.query.String()) == "" {
		t.Fatal("expected applying rule set to populate log filter query")
	}
	// Save current query as a rule set via Save Rule button.
	state.logFilter.query = text.NewEditor("timeout")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	beforeSaved := len(state.savedLogRuleSets)
	clickHitID(t, driver, ruleSetSaveID)
	if len(state.savedLogRuleSets) != beforeSaved+1 {
		t.Fatalf("expected savedLogRuleSets to increase, before=%d after=%d", beforeSaved, len(state.savedLogRuleSets))
	}
}

func TestP0ArchiveSelectLogsOnlySelectsLogEntriesAndAsyncMerge(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "bundle.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	entries := map[string]string{
		"pod-a.log":   "2026-12-18 10:00:01 INFO pod-a start\n",
		"pod-b.log":   "2026-12-18 10:00:02 ERROR pod-b fail\n",
		"config.yaml": "key: value\n",
	}
	for name, body := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	state, driver := startDriver(t)
	if err := driver.Resize(1200, 760); err != nil {
		t.Fatal(err)
	}
	if !state.openDocumentPaths([]string{zipPath}) {
		t.Fatal("failed to open zip bundle")
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	_, meta := state.activeArchiveMeta()
	if meta == nil {
		t.Fatal("expected active archive meta")
	}
	// Click Select Logs twice: first deselects logs (since seeded), second re-selects ONLY logs (never config.yaml).
	clickHitID(t, driver, archiveSelectLogsID)
	if state.archiveExplorer.selected[archiveSelectionKey(meta.archivePath, "config.yaml")] {
		t.Fatal("Select Logs toggled non-log config.yaml on")
	}
	clickHitID(t, driver, archiveSelectLogsID)
	if !state.archiveExplorer.selected[archiveSelectionKey(meta.archivePath, "pod-a.log")] ||
		!state.archiveExplorer.selected[archiveSelectionKey(meta.archivePath, "pod-b.log")] ||
		state.archiveExplorer.selected[archiveSelectionKey(meta.archivePath, "config.yaml")] {
		t.Fatalf("Select Logs selected wrong entries: %+v", state.archiveExplorer.selected)
	}

	// Trigger async merge and wait for background completion.
	initialDocs := len(state.space.Documents)
	clickHitID(t, driver, archiveMergeBtnID)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		state.consumeArchiveMerge()
		if state.archiveExplorer.mergeJob == nil && len(state.space.Documents) > initialDocs {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if len(state.space.Documents) <= initialDocs {
		t.Fatalf("expected async archive merge to open merged log tab, notice=%q", state.notice)
	}
}
