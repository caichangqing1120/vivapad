package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
)

func TestNextWaveAllTiersHeadlessE2E(t *testing.T) {
	shotDir := os.Getenv("VIVAPAD_NEXT_WAVE_SHOTS")
	saveShot := func(session *headless.Session, name string) {
		t.Helper()
		if shotDir == "" {
			return
		}
		if err := os.MkdirAll(shotDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := session.Screenshot(filepath.Join(shotDir, name)); err != nil {
			t.Fatalf("screenshot %s: %v", name, err)
		}
	}
	checkDualViewport := func(t *testing.T, session *headless.Session, label string) {
		t.Helper()
		for _, vp := range []struct{ w, h int }{{1280, 800}, {640, 400}} {
			if err := session.Resize(vp.w, vp.h); err != nil {
				t.Fatalf("%s resize %vx%v: %v", label, vp.w, vp.h, err)
			}
			if err := session.Driver().Pump(); err != nil {
				t.Fatalf("%s pump %vx%v: %v", label, vp.w, vp.h, err)
			}
			if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
				t.Fatalf("%s layout (%vx%v): %+v", label, vp.w, vp.h, problems)
			}
		}
		_ = session.Resize(1280, 800)
		_ = session.Driver().Pump()
	}

	// =========================================================================
	// Tier 1: Streaming LargeFile Find All + Search Results 2.0 Grouped Tree
	// =========================================================================
	t.Run("Tier1_LargeStreamSearchAndGroupedResults", func(t *testing.T) {
		dir := t.TempDir()
		largeLogPath := filepath.Join(dir, "cluster-audit.log")
		var logBuf strings.Builder
		for i := 1; i <= 120; i++ {
			if i == 42 || i == 96 {
				fmt.Fprintf(&logBuf, "2026-12-06T16:10:%02dZ ERROR [raft-node-%d] quorum lost leader_epoch=%d\n", i%60, i%3, i)
			} else {
				fmt.Fprintf(&logBuf, "2026-12-06T16:10:%02dZ INFO  [raft-node-%d] heartbeat ok seq=%d\n", i%60, i%3, i)
			}
		}
		if err := os.WriteFile(largeLogPath, []byte(logBuf.String()), 0o600); err != nil {
			t.Fatal(err)
		}
		largeDoc, err := document.OpenLarge(largeLogPath)
		if err != nil {
			t.Fatal(err)
		}

		st := newModel()
		st.chineseUI = true
		st.language = "zh-CN"
		st.command("Theme: Modern Dark")
		untitled := st.space.Current()
		untitled.Editor.Insert("2026-12-06T16:09:58Z INFO  gateway boot\n2026-12-06T16:09:59Z ERROR upstream connection reset\n")
		st.space.Documents = append(st.space.Documents, largeDoc)
		st.space.Select(1)
		st.showInActivePane(largeDoc)

		session, err := headless.Open(newConfig(st), nil, headless.Options{Scale: 2})
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		drv := session.Driver()
		_ = session.Resize(1280, 800)
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) && !largeDoc.LargeProgress().Done {
			_ = drv.Pump()
			time.Sleep(5 * time.Millisecond)
		}

		st.query = text.NewEditor("ERROR")
		st.command("Find All in Open Documents")
		waitOpenSearch(t, st)
		st.invalidator.Invalidate()
		if err := drv.Pump(); err != nil {
			t.Fatal(err)
		}
		if st.fileResults.FilesSkipped != 0 || len(st.fileResults.Matches) != 3 {
			t.Fatalf("expected 3 matches across untitled + LargeFile with 0 skipped, got matches=%d skipped=%d", len(st.fileResults.Matches), st.fileResults.FilesSkipped)
		}

		// Open documents start grouped. The user can switch to flat rows and back.
		if !st.resultGroupByFile {
			t.Fatal("open document results should start grouped")
		}
		clickID(t, drv, resultsGroupToggleID)
		if st.resultGroupByFile {
			t.Fatal("could not switch to flat rows")
		}
		clickID(t, drv, resultsGroupToggleID)
		if !st.resultGroupByFile {
			t.Fatal("expected resultGroupByFile enabled after clicking group toggle")
		}
		checkDualViewport(t, session, "search-results-grouped-dark")
		saveShot(session, "29-search-results-grouped-tree-dark.png")

		// Verify Review Fix #1: shortcut chords on resultsFilterID must NOT leak to main editor,
		// and Escape returns focus to editor cleanly.
		if res := st.handleShortcut(gfx.KeyEvent{Key: gfx.KeyUnknown, Text: "a", Modifiers: primary(), Target: resultsFilterID}); res.Handled {
			t.Fatal("Primary+A on resultsFilterID leaked into global shortcut dispatcher")
		}
		if res := st.handleKey(gfx.KeyEvent{Key: gfx.KeyEscape, Target: resultsFilterID}); !res.Handled || res.Focus != st.commandEditorFocusID() {
			t.Fatalf("Escape on resultsFilterID did not return focus to editor: %+v", res)
		}

		// Verify Review Fix #3: F4 navigation respects secondary filter, auto-expands collapsed groups,
		// and maps resultOffset to displayRows; a new Find All resets filter & collapsed groups.
		st.ensureResultsFilter().Insert("raft-node")
		st.resultCollapsedGroups = map[string]bool{largeLogPath: true}
		st.resultSelected = -1
		if !st.navigateFileResult(false) {
			t.Fatal("navigateFileResult failed with active secondary filter")
		}
		if st.fileResults.Matches[st.resultSelected].Path != largeLogPath {
			t.Fatalf("F4 navigated to filtered-out match %+v", st.fileResults.Matches[st.resultSelected])
		}
		if st.resultCollapsedGroups[largeLogPath] {
			t.Fatal("F4 navigation did not expand collapsed file group")
		}
		st.command("Find All in Open Documents")
		if st.resultFilter.String() != "" || len(st.resultCollapsedGroups) != 0 {
			t.Fatalf("new Find All did not reset secondary filter/collapsed groups: filter=%q collapsed=%v", st.resultFilter.String(), st.resultCollapsedGroups)
		}
	})

	// =========================================================================
	// Tier 2: LargeFile Virtual CSV/NDJSON Table + Freeze Col + Record Inspector
	// =========================================================================
	t.Run("Tier2_LargeVirtualTableFreezeResizeAndInspector", func(t *testing.T) {
		dir := t.TempDir()
		csvPath := filepath.Join(dir, "gateway-metrics.csv")
		var csvBuf strings.Builder
		csvBuf.WriteString("req_id,service_name,region_zh,p99_ms,status,context_json\n")
		for i := 1; i <= 600; i++ {
			status := "200 OK"
			if i%5 == 0 {
				status = "504 TIMEOUT"
			}
			fmt.Fprintf(&csvBuf, "req-%04d,payment-core-v2,华东-上海-%d,%d,%s,\"{\"\"trace\"\":\"\"tr-%04d\"\",\"\"tenant\"\":\"\"acme-cn\"\",\"\"retry\"\":%d,\"\"degraded\"\":%t}\"\n",
				i, (i%3)+1, 18+(i*7)%240, status, i, i%4, i%5 == 0)
		}
		if err := os.WriteFile(csvPath, []byte(csvBuf.String()), 0o600); err != nil {
			t.Fatal(err)
		}
		largeCSV, err := document.OpenLarge(csvPath)
		if err != nil {
			t.Fatal(err)
		}

		st := newModel()
		st.chineseUI = true
		st.language = "zh-CN"
		st.command("Theme: Modern Dark")
		st.space.Documents = []*document.Document{largeCSV}
		st.space.Select(0)
		st.showInActivePane(largeCSV)
		st.languages[largeCSV] = ".csv"

		session, err := headless.Open(newConfig(st), nil, headless.Options{Scale: 2})
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		drv := session.Driver()
		_ = session.Resize(1280, 800)
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) && !largeCSV.LargeProgress().Done {
			_ = drv.Pump()
			time.Sleep(5 * time.Millisecond)
		}

		st.command(csvTableCommand)
		if err := drv.Pump(); err != nil {
			t.Fatal(err)
		}
		clickID(t, drv, csvFreezeColID)
		clickID(t, drv, csvInspectorToggleID)
		// Select row 5 ("504 TIMEOUT" with nested JSON) to inspect in drawer.
		clickID(t, drv, csvCellScope.At(4*6+5))
		if err := drv.Pump(); err != nil {
			t.Fatal(err)
		}
		checkDualViewport(t, session, "large-csv-virtual-inspector-dark")
		saveShot(session, "30-large-csv-virtual-table-inspector-dark.png")

		// Verify Review Fix #1: shortcut chords on csvTableFilterID and csvCellInputID must not leak.
		for _, id := range []gfx.ID{csvTableFilterID, csvCellInputID} {
			if res := st.handleShortcut(gfx.KeyEvent{Key: gfx.KeyUnknown, Text: "v", Modifiers: primary(), Target: id}); res.Handled {
				t.Fatalf("Primary+V on %v leaked into global shortcut dispatcher", id)
			}
		}
	})

	// =========================================================================
	// Tier 3A: One-Click Scratch Diff Dual Editable Split Compare
	// =========================================================================
	t.Run("Tier3A_ScratchDiffDualEditableCompare", func(t *testing.T) {
		st := newModel()
		st.chineseUI = true
		st.language = "zh-CN"
		st.command("Theme: Modern Dark")

		session, err := headless.Open(newConfig(st), nil, headless.Options{Scale: 2})
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		drv := session.Driver()
		_ = session.Resize(1280, 800)
		if err := drv.Pump(); err != nil {
			t.Fatal(err)
		}

		clickID(t, drv, emptyLaunchScratchDiffID)
		left := st.paneDocument(0)
		right := st.paneDocument(1)
		st.languages[left] = ".json"
		st.languages[right] = ".json"
		left.Editor.Insert("{\n  \"cluster\": \"hz-prod-01\",\n  \"max_conns\": 1024,\n  \"timeout_ms\": 1500,\n  \"canary\": false\n}\n")
		right.Editor.Insert("{\n  \"cluster\": \"hz-prod-01\",\n  \"max_conns\": 4096,\n  \"timeout_ms\": 800,\n  \"canary\": true,\n  \"region\": \"cn-east\"\n}\n")
		st.invalidator.Invalidate()
		if err := drv.Pump(); err != nil {
			t.Fatal(err)
		}
		st.command(nextDiffCommand)
		if err := drv.Pump(); err != nil {
			t.Fatal(err)
		}
		checkDualViewport(t, session, "scratch-diff-dual-pane-dark")
		saveShot(session, "31-scratch-diff-dual-pane-dark.png")
	})

	// =========================================================================
	// Tier 3B: Tab Context Menu "Move Tab to New Window" & Lossless Tear-Off
	// =========================================================================
	t.Run("Tier3B_TabContextMoveToNewWindow", func(t *testing.T) {
		st := newModel()
		st.chineseUI = true
		st.language = "zh-CN"
		st.command("Theme: Modern Dark")

		var launched [][]string
		st.launchWindow = func(args ...string) error {
			launched = append(launched, slices.Clone(args))
			return nil
		}

		doc1 := st.space.Current()
		doc1.Name = "architecture.md"
		doc1.Editor.Insert("# VivaPad Cross-Platform Architecture\n\n- Zero-copy mmap large files\n- Streaming Virtual CSV/NDJSON\n")
		st.languages[doc1] = ".md"

		doc2 := st.space.NewDocument()
		doc2.Name = "incident-notes.sql"
		doc2.Editor.Insert("SELECT service, count(*) FROM errors WHERE ts >= '2026-12-06' GROUP BY service;\n")
		st.languages[doc2] = ".sql"
		st.space.Select(1)
		st.showInActivePane(doc2)

		session, err := headless.Open(newConfig(st), nil, headless.Options{Scale: 2})
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		drv := session.Driver()
		_ = session.Resize(1280, 800)
		if err := drv.Pump(); err != nil {
			t.Fatal(err)
		}

		// Right-click second tab to open Tab Context Menu showing "移至独立新窗口".
		hitIdx := st.tabHitIndex(doc2)
		var tabBounds gfx.Rect
		for _, h := range drv.Snapshot().Hits {
			if h.ID == tabScope.At(hitIdx) {
				tabBounds = h.Bounds
				break
			}
		}
		cx, cy := tabBounds.X+tabBounds.Width/2, tabBounds.Y+tabBounds.Height/2
		if err := drv.Press(cx, cy, gfx.PointerButtonSecondary); err != nil {
			t.Fatal(err)
		}
		if err := drv.Release(cx, cy, gfx.PointerButtonSecondary); err != nil {
			t.Fatal(err)
		}
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			t.Fatalf("tab context menu layout: %+v", problems)
		}
		saveShot(session, "32-tab-context-move-new-window-dark.png")

		// Click "移至独立新窗口" item and verify lossless tear-off!
		clickID(t, drv, tabContextItems.At(3))
		if len(launched) != 1 || launched[0][1] != tearoffDraftFlag {
			t.Fatalf("expected tearoff draft launch, got %v", launched)
		}
		_ = os.Remove(launched[0][2])
	})

	// =========================================================================
	// Tier 4: Unified Abstractions (Modal Shell, Shortcut Workbench, Left Docks, Submenus)
	// =========================================================================
	t.Run("Tier4_UnifiedAbstractionsDialogsDocksAndSubmenus", func(t *testing.T) {
		st := newModel()
		st.chineseUI = true
		st.language = "zh-CN"
		st.command("Theme: Modern Dark")
		doc := st.space.Current()
		st.languages[doc] = ".go"
		doc.Editor.Insert("package main\n\nfunc ServeCluster() error {\n\treturn nil\n}\n")

		session, err := headless.Open(newConfig(st), nil, headless.Options{Scale: 2})
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		drv := session.Driver()
		_ = session.Resize(1280, 800)
		if err := drv.Pump(); err != nil {
			t.Fatal(err)
		}

		// 1. Unified Shortcut Mapper modal workbench + header × close.
		st.command(shortcutMapperCommand)
		st.invalidator.Invalidate()
		if err := drv.Pump(); err != nil {
			t.Fatal(err)
		}
		checkDualViewport(t, session, "shortcut-mapper-unified-dark")
		saveShot(session, "33-shortcut-mapper-unified-dark.png")
		clickID(t, drv, mapperHeaderCloseID)
		if st.mapper != nil {
			t.Fatal("expected Shortcut Mapper closed after clicking mapperHeaderCloseID")
		}

		// 2. Unified Modal Shell on External Extensions in Classic Light + header × close.
		st.command("Theme: Classic Light")
		st.command(extensionsCommand)
		st.invalidator.Invalidate()
		if err := drv.Pump(); err != nil {
			t.Fatal(err)
		}
		checkDualViewport(t, session, "extensions-modal-shell-light")
		saveShot(session, "34-extensions-modal-shell-light.png")
		clickID(t, drv, extensionsHeaderCloseID)
		if st.extensions != nil && st.extensions.open {
			t.Fatal("expected Extensions modal closed after clicking extensionsHeaderCloseID")
		}

		// 3. Unified Left-Dock stack, chrome close, and priority fallback.
		st.command("Function List")
		st.command("Document List")
		st.command(outlinePanelCommand)
		st.invalidator.Invalidate()
		if err := drv.Pump(); err != nil {
			t.Fatal(err)
		}
		if st.activeDock() != "outline" {
			t.Fatalf("expected activeDock=outline, got %q", st.activeDock())
		}
		clickID(t, drv, outlineCloseID)
		if st.activeDock() != "functions" {
			t.Fatalf("expected fallback activeDock=functions after closing outline, got %q", st.activeDock())
		}

		// 4. Unified Cascading Submenu checkable + command dispatch.
		st.command("EOL Conversion")
		st.invalidator.Invalidate()
		if err := drv.Pump(); err != nil {
			t.Fatal(err)
		}
		clickID(t, drv, eolScope.At(0))
		if doc.LineEnding() != document.CRLF {
			t.Fatalf("expected CRLF after clicking eolScope.At(0), got %v", doc.LineEnding())
		}

		// 5. Verify Review Fix #5: NPP Import modal header × close button + Archive tab click focus.
		st.command(archiveExplorerCommand)
		st.invalidator.Invalidate()
		if err := drv.Pump(); err != nil {
			t.Fatal(err)
		}
		st.archiveExplorer.filterFocus = false
		clickID(t, drv, leftDockFunctionsID)
		clickID(t, drv, leftDockArchiveID)
		if st.activeDock() != "archive" {
			t.Fatalf("expected activeDock=archive after clicking leftDockArchiveID, got %q", st.activeDock())
		}

		st.command(nppImportCommand)
		st.invalidator.Invalidate()
		if err := drv.Pump(); err != nil {
			t.Fatal(err)
		}
		checkDualViewport(t, session, "npp-import-header-close-light")
		saveShot(session, "35-npp-import-header-close-light.png")
		clickID(t, drv, nppHeaderCloseID)
		if st.nppImport != nil {
			t.Fatal("expected NPP Import dialog closed after clicking nppHeaderCloseID")
		}
	})
}
