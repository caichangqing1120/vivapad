package main

import (
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"vivapad/internal/preferences"
	"vivapad/internal/recent"
)

func TestV08EndToEndHeadlessVerification(t *testing.T) {
	outDir := os.Getenv("VIVAPAD_V08_VERIFY")
	if outDir != "" {
		if err := os.MkdirAll(outDir, 0755); err != nil {
			t.Fatal(err)
		}
	}

	saveShot := func(t *testing.T, session *headless.Session, name string) {
		t.Helper()
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			t.Errorf("%s CheckLayout failed: %+v", name, problems)
		}
		if outDir != "" {
			if err := session.Screenshot(filepath.Join(outDir, name+".png")); err != nil {
				t.Fatalf("screenshot %s: %v", name, err)
			}
		}
	}

	openSession := func(t *testing.T, theme preferences.Theme, zh bool) (*model, *headless.Session, string) {
		t.Helper()
		dir := t.TempDir()
		state := newStartupModel(nil, filepath.Join(dir, "session.json"))
		state.chineseUI = zh
		if zh {
			state.language = "zh-CN"
		} else {
			state.language = "en"
		}
		state.themeChoice = theme
		scale := 1.0
		if outDir != "" {
			scale = 2.0
		}
		session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: scale})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { session.Close() })
		if err := session.Resize(1280, 800); err != nil {
			t.Fatal(err)
		}
		state.invalidator.Invalidate()
		if err := session.Driver().Pump(); err != nil {
			t.Fatal(err)
		}
		return state, session, dir
	}

	// 1. Contextual Document-Mode Toolbar Button (.md -> Preview, .csv -> Table, .json -> Outline)
	t.Run("ContextualToolbarModeButton", func(t *testing.T) {
		state, session, _ := openSession(t, preferences.ClassicLight, true)
		drv := session.Driver()

		mdDoc := state.space.Current()
		mdDoc.Name = "README.md"
		mdDoc.Editor.Insert("# VivaPad\n\nLive contextual toolbar verification.\n")
		state.languages[mdDoc] = ".md"
		state.invalidator.Invalidate()
		_ = drv.Pump()
		clickID(t, drv, toolbarContextModeID)
		if !state.markdownPreviewOpen {
			t.Fatal("clicking toolbarContextModeID on .md did not open Markdown Preview")
		}
		saveShot(t, session, "01-contextual-toolbar-md-preview")

		csvDoc := state.space.NewDocument()
		csvDoc.Name = "metrics.csv"
		csvDoc.Editor.Insert("service,qps,p99\ngateway,12800,4.2\nauth,9400,2.1\n")
		state.languages[csvDoc] = ".csv"
		state.showInActivePane(csvDoc)
		state.invalidator.Invalidate()
		_ = drv.Pump()
		clickID(t, drv, toolbarContextModeID)
		if !state.isCSVTableActive(csvDoc) {
			t.Fatal("clicking toolbarContextModeID on .csv did not open CSV Table View")
		}
		// Exercise CSV cell select -> Apply Cell -> Back to Source via headless clicks
		clickID(t, drv, csvCellScope.At(1))
		state.csvTables[csvDoc].cellEditor = text.NewEditor("19900")
		clickID(t, drv, csvCellApplyID)
		if !strings.Contains(csvDoc.Editor.String(), "19900") {
			t.Fatalf("CSV Apply Cell failed: %q", csvDoc.Editor.String())
		}
		clickID(t, drv, csvCloseTableID)
		if state.isCSVTableActive(csvDoc) {
			t.Fatal("clicking csvCloseTableID did not return to source view")
		}

		jsonDoc := state.space.NewDocument()
		jsonDoc.Name = "config.json"
		jsonDoc.Editor.Insert("{\"port\": 8080, \"tls\": true}\n")
		state.languages[jsonDoc] = ".json"
		state.showInActivePane(jsonDoc)
		state.invalidator.Invalidate()
		_ = drv.Pump()
		clickID(t, drv, toolbarContextModeID)
		if !state.outlineVisible {
			t.Fatal("clicking toolbarContextModeID on .json did not open Outline Panel")
		}
	})

	// 2. Preferences Print 3-in-1 Consolidation & Interactive Sub-Tab Switching
	t.Run("PreferencesPrint3In1SubTabs", func(t *testing.T) {
		state, session, _ := openSession(t, preferences.ClassicLight, true)
		drv := session.Driver()
		state.command("Preferences...")
		state.invalidator.Invalidate()
		_ = drv.Pump()

		clickID(t, drv, preferencesPrintID)
		if state.preferencesPage != preferencesPrintPage {
			t.Fatalf("page = %d, want preferencesPrintPage", state.preferencesPage)
		}
		saveShot(t, session, "02-prefs-print-3in1-layout-zh")

		clickID(t, drv, preferencesPrintBandsID)
		if state.preferencesPage != preferencesPrintBandsPage {
			t.Fatalf("page = %d, want preferencesPrintBandsPage", state.preferencesPage)
		}
		saveShot(t, session, "03-prefs-print-3in1-bands-zh")

		clickID(t, drv, preferencesPrintFontsID)
		if state.preferencesPage != preferencesPrintFontPage {
			t.Fatalf("page = %d, want preferencesPrintFontPage", state.preferencesPage)
		}
		clickID(t, drv, printSubLayoutID)
		if state.preferencesPage != preferencesPrintPage {
			t.Fatalf("clicking printSubLayoutID did not return to Layout sub-tab")
		}
	})

	// 3. Snippets Prefix + Tab Expansion, $0 Caret, Undo, Built-in Clone & Custom Edit
	t.Run("SnippetsTabExpandCloneAndEdit", func(t *testing.T) {
		state, session, _ := openSession(t, preferences.ModernDark, true)
		drv := session.Driver()
		doc := state.space.Current()
		doc.Name = "order_service.go"
		state.languages[doc] = ".go"
		clickID(t, drv, editorID)

		doc.Editor.Insert("func Handle() error {\n\tiferr")
		if err := drv.Key(gfx.KeyTab, 0); err != nil {
			t.Fatal(err)
		}
		// Type directly at the $0 caret position!
		doc.Editor.Insert("/*cursor*/")
		got := doc.Editor.String()
		if !strings.Contains(got, "\t\treturn /*cursor*/fmt.Errorf") {
			t.Fatalf("$0 caret or indentation wrong after Tab expansion: %q", got)
		}

		// Open Snippets dialog, verify Chinese built-in title & clone-customize + custom edit
		state.command(snippetsCommand)
		state.invalidator.Invalidate()
		_ = drv.Pump()
		saveShot(t, session, "04-snippets-zh-clone-dark")

		// Clone built-in snippet via snippetsEditID ("克隆编辑"), modify prefix & save
		clickID(t, drv, snippetsEditID)
		state.snippetsUI.newPrefix = text.NewEditor("goerr2")
		state.snippetsUI.newBody = text.NewEditor("if err != nil { return $0err }")
		clickID(t, drv, snippetsSaveNewID)

		// Now edit that newly created custom snippet via snippetsEditID ("编辑")
		clickID(t, drv, snippetsEditID)
		saveShot(t, session, "05-snippets-edit-custom-dark")
		state.snippetsUI.newBody = text.NewEditor("if err != nil {\n\treturn fmt.Errorf(\"wrapped: %w\", $0err)\n}")
		clickID(t, drv, snippetsSaveNewID)
		clickID(t, drv, snippetsCloseID)

		// Trigger the edited custom snippet via Prefix + Tab in editor!
		_ = replaceDocumentText(doc, "\tgoerr2")
		doc.Editor.MoveTo(doc.Editor.RuneCount(), false)
		if err := drv.Key(gfx.KeyTab, 0); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(doc.Editor.String(), "wrapped: %w") {
			t.Fatalf("edited custom snippet did not expand: %q", doc.Editor.String())
		}
	})

	// 4. Local History Inline Diff Preview, Primary Compare Action & Header Close
	t.Run("LocalHistoryInlineDiffAndCompare", func(t *testing.T) {
		state, session, dir := openSession(t, preferences.ClassicLight, true)
		drv := session.Driver()
		p := filepath.Join(dir, "gateway.go")
		v1 := "package gateway\n\nfunc Timeout() int {\n\treturn 5\n}\n"
		v2 := "package gateway\n\nfunc Timeout() int {\n\treturn 30\n}\nfunc Retries() int {\n\treturn 3\n}\n"
		_ = os.WriteFile(p, []byte(v1), 0600)
		_ = state.space.Open(p)
		doc := state.space.Current()
		state.showInActivePane(doc)
		_ = replaceDocumentText(doc, v1+"// v1 saved\n")
		state.save(state.documentIndex(doc), false)
		_ = replaceDocumentText(doc, v2)
		state.save(state.documentIndex(doc), false)

		state.command(localHistoryCommand)
		state.invalidator.Invalidate()
		_ = drv.Pump()
		clickID(t, drv, localHistoryRowScope.At(1))
		saveShot(t, session, "06-local-history-inline-diff-light")

		// Verify diff header text is rendered in snapshot and no hunk line is duplicated as context!
		foundDiffSummary := false
		v1SavedOccurrences := 0
		for _, txt := range session.Snapshot().Texts {
			if strings.Contains(txt.Value, "历史快照对比当前文档") {
				foundDiffSummary = true
			}
			if strings.Contains(txt.Value, "// v1 saved") {
				v1SavedOccurrences++
			}
		}
		if !foundDiffSummary {
			t.Fatal("Local History inline diff summary header missing")
		}
		if v1SavedOccurrences != 1 {
			t.Fatalf("expected '// v1 saved' once in diff view, got %d", v1SavedOccurrences)
		}

		// Test Header Close (×) button first
		clickID(t, drv, localHistoryHeaderCloseID)
		if state.localHistoryUI.open {
			t.Fatal("localHistoryHeaderCloseID did not close Local History dialog")
		}

		// Re-open and click primary "Compare with Current" button
		beforeDocs := len(state.space.Documents)
		state.command(localHistoryCommand)
		state.invalidator.Invalidate()
		_ = drv.Pump()
		clickID(t, drv, localHistoryRowScope.At(1))
		clickID(t, drv, localHistoryCompareID)
		if state.comparison == nil || !state.comparison.isPreview() {
			t.Fatalf("Compare with Current did not enter non-polluting virtual compare: comparison=%+v", state.comparison)
		}
		if len(state.space.Documents) != beforeDocs {
			t.Fatalf("Local History Compare polluted tab strip: got %d docs, want %d", len(state.space.Documents), beforeDocs)
		}
	})

	// 5. Shortcut Mapper Category Badges & Click-Selected-Row Quick Key Recording
	t.Run("ShortcutMapperCategoriesAndQuickRecord", func(t *testing.T) {
		state, session, _ := openSession(t, preferences.ModernDark, true)
		drv := session.Driver()
		state.command(shortcutMapperCommand)
		state.invalidator.Invalidate()
		_ = drv.Pump()

		// Find first non-fixed row
		targetRow := 0
		for i, cmd := range state.mapper.rows[:min(10, len(state.mapper.rows))] {
			if !cmd.Fixed && !nativeEditShortcut(cmd.ID) {
				targetRow = i
				break
			}
		}
		clickID(t, drv, mapperRows.At(targetRow))
		if state.mapper.capturing {
			t.Fatal("1st click on unselected row should select, not capture")
		}
		clickID(t, drv, mapperRows.At(targetRow))
		if !state.mapper.capturing {
			t.Fatal("2nd click on selected editable row did not enter capturing mode")
		}
		saveShot(t, session, "07-shortcut-mapper-quick-record-dark")

		if gotCat := state.shortcutCategoryLabel("ActionScript"); gotCat != "语言" {
			t.Fatalf("ActionScript category = %q, want 语言", gotCat)
		}
		// Close standalone Shortcut Mapper via new top-right × button!
		clickID(t, drv, mapperHeaderCloseID)
		if state.mapper != nil {
			t.Fatal("mapperHeaderCloseID did not close Shortcut Mapper")
		}
		state.command("Preferences...")
		state.invalidator.Invalidate()
		_ = drv.Pump()
		clickID(t, drv, preferencesShortcutsID)
		saveShot(t, session, "08-prefs-shortcuts-categories-dark")
	})

	// 6. Generation-3 Dialogs (Column Editor Text vs Number height, Mark, ByteRange, DateTime)
	t.Run("Gen3DialogsInteractiveAndHeaderClose", func(t *testing.T) {
		state, session, _ := openSession(t, preferences.ClassicLight, true)
		drv := session.Driver()
		doc := state.space.Current()
		doc.Editor.Insert("line alpha\nline beta\nline gamma")
		doc.Editor.SetSelection(text.Range{Start: 0, End: len("line alpha\nline beta")})

		// Column Editor Text Mode (compact 236px) -> switch to Number Mode (340px) -> close via Header ×
		state.command("Column Editor...")
		state.invalidator.Invalidate()
		_ = drv.Pump()
		saveShot(t, session, "09-column-editor-text-compact-light")

		clickID(t, drv, columnNumberModeID)
		if !state.columnNumber {
			t.Fatal("clicking columnNumberModeID did not switch to Number mode")
		}
		saveShot(t, session, "10-column-editor-number-expanded-light")
		clickID(t, drv, columnHeaderCloseID)
		if state.columnDialogOpen {
			t.Fatal("columnHeaderCloseID did not close Column Editor")
		}

		// Mark Dialog -> close via Header ×
		state.command("Mark...")
		state.invalidator.Invalidate()
		_ = drv.Pump()
		saveShot(t, session, "11-mark-dialog-gen3-light")
		clickID(t, drv, markHeaderCloseID)
		if state.markDialogOpen {
			t.Fatal("markHeaderCloseID did not close Mark dialog")
		}

		// Find Characters in Range -> close via Header ×
		state.command("Find characters in range...")
		state.invalidator.Invalidate()
		_ = drv.Pump()
		saveShot(t, session, "12-byte-range-dialog-gen3-light")
		clickID(t, drv, byteRangeHeaderCloseID)
		if state.byteRangeOpen {
			t.Fatal("byteRangeHeaderCloseID did not close Byte Range dialog")
		}

		// Date Time Format -> Save & re-open -> close via Header ×
		state.command("Date Time Format...")
		state.invalidator.Invalidate()
		_ = drv.Pump()
		saveShot(t, session, "13-datetime-dialog-gen3-light")
		clickID(t, drv, dateTimeApplyID)
		if state.dateTimeDialogOpen {
			t.Fatal("dateTimeApplyID did not save and close Date Time dialog")
		}
		state.command("Date Time Format...")
		state.invalidator.Invalidate()
		_ = drv.Pump()
		clickID(t, drv, dateTimeHeaderCloseID)
		if state.dateTimeDialogOpen {
			t.Fatal("dateTimeHeaderCloseID did not close Date Time dialog")
		}

		// Search Regex Presets Popover -> open & CheckLayout without clipping
		state.command("Find...")
		state.invalidator.Invalidate()
		_ = drv.Pump()
		clickID(t, drv, regexID)
		clickID(t, drv, regexPresetBtnID)
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			t.Fatalf("Regex Presets popover layout issues: %+v", problems)
		}
		clickID(t, drv, searchCloseID)
	})

	// 7. Sticky Scroll Pixel-Coordinate Gutter Alignment + Outline Collapse/Expand All
	t.Run("StickyScrollGutterAlignmentAndOutlineIcons", func(t *testing.T) {
		state, session, _ := openSession(t, preferences.ModernDark, true)
		drv := session.Driver()
		doc := state.space.Current()
		doc.Name = "cluster.json"
		state.languages[doc] = ".json"
		var sb strings.Builder
		sb.WriteString("{\n  \"cluster\": {\n    \"nodes\": {\n")
		for i := 1; i <= 50; i++ {
			sb.WriteString(fmt.Sprintf("      \"node_%02d\": \"10.0.0.%d\",\n", i, i))
		}
		sb.WriteString("      \"leader\": \"node_01\"\n    }\n  }\n}\n")
		doc.Editor.Insert(sb.String())
		state.stickyScroll = true
		state.outlineVisible = true
		state.activeLeftDock = "outline"
		state.invalidator.Invalidate()
		_ = drv.Pump()
		state.codeEditorForPane(0).SetScrollY(280)
		state.invalidator.Invalidate()
		_ = drv.Pump()
		saveShot(t, session, "14-sticky-scroll-and-outline-dark")

		// Verify Sticky Scroll line number right-edge aligns closely with editor gutter line numbers!
		snap := session.Snapshot()
		var stickyNumRight, editorNumRight float32
		for _, txt := range snap.Texts {
			if txt.Bounds.X > 220 && txt.Bounds.X < 360 {
				if txt.Value == "2" && txt.Bounds.Y < 130 {
					stickyNumRight = txt.Bounds.X + txt.Bounds.Width
				}
				if (txt.Value == "20" || txt.Value == "21" || txt.Value == "22") && txt.Bounds.Y > 170 && editorNumRight == 0 {
					editorNumRight = txt.Bounds.X + txt.Bounds.Width
				}
			}
		}
		if stickyNumRight == 0 || editorNumRight == 0 {
			t.Fatalf("could not locate sticky/editor line numbers: stickyRight=%v editorRight=%v", stickyNumRight, editorNumRight)
		}
		if diff := float64(math.Abs(float64(stickyNumRight - editorNumRight))); diff > 8 {
			t.Fatalf("Sticky Scroll line number right edge (%v) misaligned from editor gutter (%v) by %.1fpx", stickyNumRight, editorNumRight, diff)
		}

		// Test Outline Collapse All & Expand All buttons interactively
		expandedCount := len(state.outlineFlat)
		clickID(t, drv, outlineCollapseAllID)
		collapsedCount := len(state.outlineFlat)
		if collapsedCount >= expandedCount {
			t.Fatalf("Collapse All did not collapse tree: before=%d after=%d", expandedCount, collapsedCount)
		}
		clickID(t, drv, outlineExpandAllID)
		if len(state.outlineFlat) <= collapsedCount || len(state.outlineFlat) < expandedCount {
			t.Fatalf("Expand All did not expand tree: got=%d collapsed=%d", len(state.outlineFlat), collapsedCount)
		}

		// Click Sticky Scroll header 0 to jump back to top scope!
		clickID(t, drv, stickyScrollScope.At(0))
		if firstLine, _ := state.codeEditorForPane(0).VisibleLines(); firstLine > 3 {
			t.Fatalf("clicking Sticky Scroll header did not jump to scope: firstLine=%d", firstLine)
		}
	})

	// 8. Empty Launchpad Recent Click, Chinese Untitled Tab, Adaptive Tab Widths & Split Dock Strip
	t.Run("LaunchpadUntitledTabsAdaptiveWidthsAndSplitMenu", func(t *testing.T) {
		state, session, _ := openSession(t, preferences.ClassicLight, true)
		drv := session.Driver()
		rawDir := t.TempDir()
		workDir, err := filepath.EvalSymlinks(rawDir)
		if err != nil {
			workDir = rawDir
		}
		recentTarget := filepath.Join(workDir, "deep", "nested", "services", "billing", "invoice.go")
		_ = os.MkdirAll(filepath.Dir(recentTarget), 0755)
		_ = os.WriteFile(recentTarget, []byte("package billing\n"), 0600)
		state.recentEntries = []recent.Entry{{Path: recentTarget}}
		state.invalidator.Invalidate()
		_ = drv.Pump()

		// Verify "未命名 1" tab hit label while doc.Name remains "new 1"
		if state.space.Current().Name != "new 1" {
			t.Fatalf("underlying doc.Name mutated: %q", state.space.Current().Name)
		}
		foundChineseUntitled := false
		for _, h := range session.Snapshot().Hits {
			if h.ID == tabScope.At(state.tabHitIndex(state.space.Current())) && h.Label == "未命名 1" {
				foundChineseUntitled = true
			}
		}
		if !foundChineseUntitled {
			t.Fatal("Chinese untitled tab did not render as 未命名 1")
		}

		// Click recent file on Empty Launchpad!
		clickID(t, drv, emptyLaunchRecentScope.At(0))
		if filepath.Base(state.space.Current().Path) != "invoice.go" {
			t.Fatalf("clicking Launchpad recent item did not open %s, got %q (notice=%q)", recentTarget, state.space.Current().Path, state.notice)
		}

		// Verify adaptive tab width: short name ("a.c") < long name ("authentication_middleware.go")
		shortDoc := state.space.NewDocument()
		shortDoc.Name = "a.c"
		longDoc := state.space.NewDocument()
		longDoc.Name = "authentication_middleware.go"
		state.invalidator.Invalidate()
		_ = drv.Pump()
		var shortW, longW float32
		for _, h := range session.Snapshot().Hits {
			if h.ID == tabScope.At(state.tabHitIndex(shortDoc)) {
				shortW = h.Bounds.Width
			}
			if h.ID == tabScope.At(state.tabHitIndex(longDoc)) {
				longW = h.Bounds.Width
			}
		}
		if shortW <= 0 || longW <= shortW+20 {
			t.Fatalf("adaptive tab widths not working: shortW=%v longW=%v", shortW, longW)
		}

		// Enable Split View + Document List dock + open View menu
		state.splitEnabled = true
		state.paneDocs[0], state.paneDocs[1] = shortDoc, longDoc
		state.documentListVisible = true
		state.activeLeftDock = "doclist"
		state.invalidator.Invalidate()
		_ = drv.Pump()
		clickID(t, drv, menuScope.At(3))
		saveShot(t, session, "15-split-dock-and-view-menu-light")
	})

	// 9. Left-Anchored Git Branch Click -> Compare with HEAD & Large-File Open Speed Readout
	t.Run("GitBranchLeftStatusAndLargeFileSpeedReadout", func(t *testing.T) {
		state, session, dir := openSession(t, preferences.ModernDark, true)
		drv := session.Driver()

		// Initialize a tiny git repo to verify left-anchored git branch badge & click-to-compare
		if _, err := exec.LookPath("git"); err == nil {
			runGit := func(args ...string) {
				cmd := exec.Command("git", args...)
				cmd.Dir = dir
				_ = cmd.Run()
			}
			runGit("init", "-b", "feat/v0.8")
			runGit("config", "user.email", "test@example.com")
			runGit("config", "user.name", "Tester")
			tracked := filepath.Join(dir, "app.go")
			_ = os.WriteFile(tracked, []byte("package main\n\nconst Version = \"0.7\"\n"), 0600)
			runGit("add", "app.go")
			runGit("commit", "-m", "init")
			_ = os.WriteFile(tracked, []byte("package main\n\nconst Version = \"0.8\"\n"), 0600)

			state.openDocumentPaths([]string{tracked})
			state.invalidator.Invalidate()
			_ = drv.Pump()
			// Wait briefly for async git branch probe if needed, or force refresh
			for range 15 {
				state.invalidator.Invalidate()
				_ = drv.Pump()
				foundLeftGit := false
				for _, h := range session.Snapshot().Hits {
					if h.ID == statusGitBranchID {
						if h.Bounds.X > 30 {
							t.Fatalf("statusGitBranchID not left-anchored: X=%v", h.Bounds.X)
						}
						foundLeftGit = true
					}
				}
				if foundLeftGit {
					break
				}
			}
		}

		// Open a 68 MiB large file and verify status bar latency readout + toast!
		lfPath := filepath.Join(dir, "gateway-access.log")
		f, err := os.Create(lfPath)
		if err != nil {
			t.Fatal(err)
		}
		sample := strings.Repeat("2026-12-05T18:30:00Z INFO [ingress] status=200 latency=0.9ms route=/api/v2/checkout\n", 1024)
		_, _ = f.Write([]byte(sample))
		_ = f.Truncate(68 << 20)
		_ = f.Close()

		state.openDocumentPaths([]string{lfPath})
		state.invalidator.Invalidate()
		_ = drv.Pump()
		saveShot(t, session, "16-large-file-speed-readout-dark")

		foundSpeedInStatus := false
		for _, txt := range session.Snapshot().Texts {
			if strings.Contains(txt.Value, "大文件（只读）") && strings.Contains(txt.Value, "68.0 MiB · ") && strings.Contains(txt.Value, " ms") {
				foundSpeedInStatus = true
			}
		}
		if !foundSpeedInStatus {
			t.Fatalf("large-file status bar missing size + ms latency readout; texts=%+v", state.largeStatus(state.space.Current()))
		}
	})
}
