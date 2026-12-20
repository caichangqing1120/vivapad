package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"vivapad/internal/logfilter"
	"vivapad/internal/shortcuts"
)

func saveUXShot(t *testing.T, session *headless.Session, name string) {
	t.Helper()
	dir := os.Getenv("VIVAPAD_E2E_SHOTS")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := session.Screenshot(filepath.Join(dir, name)); err != nil && !strings.Contains(err.Error(), "no offscreen renderer") {
		t.Fatal(err)
	}
}

func openUXSession(t *testing.T, state *model, w, h int) *headless.Session {
	t.Helper()
	scale := 1.0
	if os.Getenv("VIVAPAD_E2E_SHOTS") != "" {
		scale = 2.0
	}
	session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: scale})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	if err := session.Resize(w, h); err != nil {
		t.Fatal(err)
	}
	if err := session.Driver().Pump(); err != nil {
		t.Fatal(err)
	}
	return session
}

func TestUXP0P3VisualLayoutGate(t *testing.T) {
	// 1. Dark workbench: contextual toolbar (JSON), Overview Ruler, Bookmarks, Status Bar Indent + Zoom.
	t.Run("01-workbench-dark", func(t *testing.T) {
		state := newModel()
		state.command("Theme: Modern Dark")
		doc := state.space.Current()
		doc.Name = "config.json"
		doc.Editor.Insert("{\n  \"service\": \"vivapad-gateway\",\n  \"port\": 8443,\n  \"tls\": {\n    \"enabled\": true,\n    \"minVersion\": \"1.3\"\n  },\n  \"features\": [\"overview-ruler\", \"command-center\", \"log-workbench\"]\n}\n")
		state.configureCode(doc)
		doc.Editor.ClearHistory()
		doc.GoToLine(3)
		state.command("Toggle Bookmark")
		doc.GoToLine(8)
		doc.Editor.Insert("// modified line for change margin\n")
		state.command("Zoom In")
		session := openUXSession(t, state, 1280, 800)
		assertZeroLayoutProblems(t, session, "01-workbench-dark")
		saveUXShot(t, session, "01-workbench-dark.png")
	})

	// 2. Light workbench: Markdown preview + Outline Markdown headings + contextual Preview button.
	t.Run("02-workbench-light-markdown-outline", func(t *testing.T) {
		state := newModel()
		state.command("Theme: Classic Light")
		doc := state.space.Current()
		doc.Name = "README.md"
		doc.Editor.Insert("# VivaPad 1.2\n\nFast native desktop editor.\n\n## Highlights\n\n- Multi-cursor editing\n- Log Workbench 2.0\n\n### Quick Start\n\n```go\nfmt.Println(\"hello vivapad\")\n```\n\nVisit [Docs](https://example.com/vivapad).\n")
		state.configureCode(doc)
		state.markdownPreviewOpen = true
		state.setLeftDockVisible("outline", true)
		session := openUXSession(t, state, 1280, 800)
		assertZeroLayoutProblems(t, session, "02-workbench-light-markdown-outline")
		saveUXShot(t, session, "02-workbench-light-markdown-outline.png")
	})

	// 3. Coexisting Find/Replace + Find Results + Regex Presets at 1280x800 and 640x400.
	t.Run("03-search-results-coexist", func(t *testing.T) {
		state := newModel()
		state.command("Theme: Modern Dark")
		doc := state.space.Current()
		doc.Name = "server.log"
		doc.Editor.Insert("10.0.1.12 INFO ready\n10.0.1.18 WARN retry\n192.168.1.44 ERROR timeout\n10.0.1.99 INFO done\n")
		state.configureCode(doc)
		session := openUXSession(t, state, 1280, 800)
		drv := session.Driver()
		state.command("Replace...")
		state.searchOptions.Regex = true
		state.query = text.NewEditor(`\b\d{1,3}(?:\.\d{1,3}){3}\b`)
		state.replacement = text.NewEditor(`<REDACTED_IP>`)
		state.invalidator.Invalidate()
		if err := drv.Pump(); err != nil {
			t.Fatal(err)
		}
		clickID(t, drv, findAllCurrentID)
		state.searchOpen = true
		state.invalidator.Invalidate()
		if err := drv.Pump(); err != nil {
			t.Fatal(err)
		}
		assertZeroLayoutProblems(t, session, "03-search-results-coexist-1280x800")
		saveUXShot(t, session, "03-search-results-coexist-1280x800.png")

		if err := session.Resize(640, 400); err != nil {
			t.Fatal(err)
		}
		assertZeroLayoutProblems(t, session, "03-search-results-coexist-640x400")
		saveUXShot(t, session, "03-search-results-coexist-640x400.png")
	})

	// 4. Unified Command Center (Primary+P).
	t.Run("04-command-center", func(t *testing.T) {
		state := newModel()
		state.command("Theme: Modern Dark")
		d1 := state.space.Current()
		d1.Name = "main.go"
		d1.Editor.Insert("package main\nfunc main() {}\n")
		d2 := state.space.NewDocument()
		d2.Name = "router.go"
		d2.Editor.Insert("package main\nfunc route() {}\n")
		session := openUXSession(t, state, 1280, 800)
		state.command(shortcuts.QuickSwitcher)
		state.invalidator.Invalidate()
		if err := session.Driver().Pump(); err != nil {
			t.Fatal(err)
		}
		assertZeroLayoutProblems(t, session, "04-command-center")
		saveUXShot(t, session, "04-command-center.png")
	})

	// 5. Log Workbench 2.0: multi-level severity pills + Exclude + JSON Inspector + Timeline default.
	t.Run("05-log-workbench", func(t *testing.T) {
		state := newModel()
		state.command("Theme: Modern Dark")
		doc := state.space.Current()
		doc.Name = "gateway.log"
		var b strings.Builder
		base := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
		for i := 0; i < 60; i++ {
			ts := base.Add(time.Duration(i) * 15 * time.Second).Format(time.RFC3339)
			lvl := "INFO"
			code := 200
			if i%7 == 0 {
				lvl = "ERROR"
				code = 502
			} else if i%5 == 0 {
				lvl = "WARN"
				code = 429
			}
			fmt.Fprintf(&b, "{\"ts\":%q,\"level\":%q,\"service\":\"payments\",\"code\":%d,\"req_id\":\"req-%03d\",\"latency_ms\":%d}\n", ts, lvl, code, i, 12+i*3)
		}
		doc.Editor.Insert(b.String())
		state.configureCode(doc)
		state.documentMapVisible = true
		state.openLogFilter()
		session := openUXSession(t, state, 1280, 800)
		lf := state.ensureLogFilter()
		lf.query = text.NewEditor("payments")
		lf.excludeQuery = text.NewEditor("req-000")
		lf.levelMask = logfilter.LevelBitError | logfilter.LevelBitWarn
		state.runLogFilter()
		deadline := time.Now().Add(3 * time.Second)
		for lf.running && time.Now().Before(deadline) {
			_ = session.Driver().Pump()
			time.Sleep(5 * time.Millisecond)
		}
		_ = session.Driver().Pump()
		assertZeroLayoutProblems(t, session, "05-log-workbench")
		saveUXShot(t, session, "05-log-workbench.png")
	})

	// 6. Text Pipeline 2.0 with Cheat Sheet & Diff preview.
	t.Run("06-pipeline-cheat-diff", func(t *testing.T) {
		state := newModel()
		state.command("Theme: Modern Dark")
		doc := state.space.Current()
		doc.Name = "items.txt"
		doc.Editor.Insert("banana\napple\ncherry\napple\ndate\nbanana\n")
		state.toggleTextPipeline()
		session := openUXSession(t, state, 1280, 800)
		ui := state.ensurePipelineUI()
		ui.query = text.NewEditor("sort | uniq")
		state.syncPipelinePreviewNow(doc)
		if err := session.Driver().Pump(); err != nil {
			t.Fatal(err)
		}
		clickID(t, session.Driver(), pipelineDiffBtnID)
		clickID(t, session.Driver(), pipelineHelpBtnID)
		assertZeroLayoutProblems(t, session, "06-pipeline-cheat-diff")
		saveUXShot(t, session, "06-pipeline-cheat-diff.png")
	})

	// 7. CSV Table 2.0 with 3-state sort indicator & column stats footer.
	t.Run("07-csv-table", func(t *testing.T) {
		state := newModel()
		state.command("Theme: Classic Light")
		doc := state.space.Current()
		doc.Name = "metrics.csv"
		doc.Editor.Insert("service,region,p99_ms,qps\ngateway,us-east,14.2,1250\nauth,eu-west,8.7,890\nbilling,ap-south,22.5,410\nsearch,us-east,11.0,2100\n")
		state.configureCode(doc)
		state.toggleCSVTable()
		session := openUXSession(t, state, 1280, 800)
		clickID(t, session.Driver(), csvColScope.At(2))
		assertZeroLayoutProblems(t, session, "07-csv-table")
		saveUXShot(t, session, "07-csv-table.png")
	})

	// 8. Compare 2.5 non-destructive semantic JSON diff + Fold Unchanged.
	t.Run("08-compare-25", func(t *testing.T) {
		state := newModel()
		state.command("Theme: Modern Dark")
		left := state.space.Current()
		left.Name = "prod-a.json"
		left.Editor.Insert(`{"timeout":30,"service":"api","region":"us-east","retries":3}`)
		left.Editor.ClearHistory()
		right := state.space.NewDocument()
		right.Name = "prod-b.json"
		right.Editor.Insert(`{"region":"us-east","retries":5,"service":"api","timeout":30}`)
		right.Editor.ClearHistory()
		state.splitEnabled = true
		state.paneDocs[0] = left
		state.paneDocs[1] = right
		state.activePane = 1
		state.space.Select(state.documentIndex(right))
		state.command(compareSplitCommand)
		session := openUXSession(t, state, 1280, 800)
		clickID(t, session.Driver(), compareOptionsID)
		clickID(t, session.Driver(), compareSemanticID)
		clickID(t, session.Driver(), compareFoldUnchangedID)
		assertZeroLayoutProblems(t, session, "08-compare-25")
		saveUXShot(t, session, "08-compare-25.png")
	})

	// 9 & 10. Preferences View (theme chips + font stepper + toggles) & Shortcuts (Keymap Preset).
	t.Run("09-preferences-view-and-shortcuts", func(t *testing.T) {
		state := newModel()
		state.command("Theme: Modern Dark")
		state.command("Preferences...")
		session := openUXSession(t, state, 1280, 800)
		clickID(t, session.Driver(), preferencesViewID)
		assertZeroLayoutProblems(t, session, "09-preferences-view")
		saveUXShot(t, session, "09-preferences-view.png")

		clickID(t, session.Driver(), preferencesShortcutsID)
		assertZeroLayoutProblems(t, session, "10-preferences-shortcuts")
		saveUXShot(t, session, "10-preferences-shortcuts.png")
	})

	// 11. Left Dock narrow icon-only degradation + Folder Context Menu.
	t.Run("11-left-dock-narrow-and-folder-menu", func(t *testing.T) {
		root := t.TempDir()
		f1 := filepath.Join(root, "app.go")
		_ = os.WriteFile(f1, []byte("package app\n"), 0o600)
		_ = os.MkdirAll(filepath.Join(root, "pkg"), 0o755)
		_ = os.WriteFile(filepath.Join(root, "pkg", "util.go"), []byte("package pkg\n"), 0o600)

		state := newModel()
		state.command("Theme: Modern Dark")
		if err := state.addFolderRoot(root); err != nil {
			t.Fatal(err)
		}
		state.setLeftDockVisible("functions", true)
		state.setLeftDockVisible("documents", true)
		state.setLeftDockVisible("outline", true)
		state.setLeftDockVisible("characters", true)
		state.setLeftDockVisible("workspace", true)
		state.leftDockCustomWidth = 175
		session := openUXSession(t, state, 1280, 800)
		if len(state.folderRowHits) > 0 {
			state.openFolderContextMenu(gfx.PointerEvent{X: 90, Y: 180, Target: state.folderRowHits[0].id}, state.folderRowHits[0])
			state.invalidator.Invalidate()
			if err := session.Driver().Pump(); err != nil {
				t.Fatal(err)
			}
		}
		assertZeroLayoutProblems(t, session, "11-left-dock-narrow-and-folder-menu")
		saveUXShot(t, session, "11-left-dock-narrow-and-folder-menu.png")
	})

	// 12. Split pane "+" button + Tab Context Menu with embedded 5-color swatch strip.
	t.Run("12-tab-context-colors", func(t *testing.T) {
		state := newModel()
		state.command("Theme: Modern Dark")
		d1 := state.space.Current()
		d1.Name = "main.go"
		d1.Editor.Insert("package main\nfunc main() {}\n")
		d2 := state.space.NewDocument()
		d2.Name = "handler.go"
		d2.Editor.Insert("package main\nfunc serve() {}\n")
		state.tabColors[d1] = 2
		state.toggleSplit()
		session := openUXSession(t, state, 1280, 800)
		state.openTabContextMenu(gfx.PointerEvent{X: 110, Y: 72}, d1, 0)
		state.invalidator.Invalidate()
		if err := session.Driver().Pump(); err != nil {
			t.Fatal(err)
		}
		assertZeroLayoutProblems(t, session, "12-tab-context-colors")
		saveUXShot(t, session, "12-tab-context-colors.png")
	})

	// 13. Snippets multiline CodeEditor dialog.
	t.Run("13-snippets-multiline", func(t *testing.T) {
		state := newModel()
		state.command("Theme: Modern Dark")
		state.sessionPath = filepath.Join(t.TempDir(), "session.json")
		state.openSnippetsDialog()
		session := openUXSession(t, state, 1280, 800)
		clickID(t, session.Driver(), snippetsNewBtnID)
		state.snippetsUI.newName = text.NewEditor("HTTP Handler")
		state.snippetsUI.newPrefix = text.NewEditor("httph")
		state.snippetsUI.newBody = text.NewEditor("func ${1:handle}(w http.ResponseWriter, r *http.Request) {\n\tw.WriteHeader(http.StatusOK)\n\t$0\n}")
		state.invalidator.Invalidate()
		if err := session.Driver().Pump(); err != nil {
			t.Fatal(err)
		}
		assertZeroLayoutProblems(t, session, "13-snippets-multiline")
		saveUXShot(t, session, "13-snippets-multiline.png")
	})

	// 14. Close Confirmation Dialog (untitled draft -> Trash notice) + Warning Toast.
	t.Run("14-close-dialog-and-toast", func(t *testing.T) {
		state := newModel()
		state.command("Theme: Modern Dark")
		doc := state.space.Current()
		doc.Editor.Insert("scratch notes before closing\n")
		state.showToastKind("Read-only mode active on backup.log", toastWarning)
		state.pendingClose = 0
		session := openUXSession(t, state, 1280, 800)
		assertZeroLayoutProblems(t, session, "14-close-dialog-and-toast")
		saveUXShot(t, session, "14-close-dialog-and-toast.png")
	})
}
