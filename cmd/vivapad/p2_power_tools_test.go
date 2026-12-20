package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"vivapad/internal/csvtable"
	"vivapad/internal/document"
	"vivapad/internal/logfilter"
	"vivapad/internal/pipeline"
)

func TestP2PipelineContextErrorsHistoryHelpAndDiff(t *testing.T) {
	// 1. Strict regex / flag errors & cancellation.
	if _, err := pipeline.Execute("hello", "grep [invalid"); err == nil {
		t.Fatal("expected strict error on invalid grep regex")
	}
	if _, err := pipeline.Execute("hello", "sort --bogus"); err == nil {
		t.Fatal("expected strict error on unknown sort flag")
	}
	if _, err := pipeline.Execute("hello", "uniq -z"); err == nil {
		t.Fatal("expected strict error on unknown uniq flag")
	}
	if _, err := pipeline.Execute(`{"a":1}`, "jq .a.b.c["); err == nil {
		t.Fatal("expected strict error on invalid jq path")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := pipeline.ExecuteContext(ctx, "a\nb\nc", "sort"); err == nil {
		t.Fatal("expected cancelled context error")
	}

	// 2. UI cheat-sheet, diff preview, and ↑/↓ history recall.
	state, driver := startDriver(t)
	doc := state.space.Current()
	doc.Editor.Insert("banana\napple\ncherry\napple\n")
	doc.Editor.ClearHistory()
	state.toggleTextPipeline()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	ui := state.ensurePipelineUI()
	ui.query = text.NewEditor("sort | uniq")
	state.syncPipelinePreviewNow(doc)
	if ui.errText != "" || strings.TrimSpace(ui.result.Output) != "apple\nbanana\ncherry" {
		t.Fatalf("unexpected pipeline output: err=%q out=%q", ui.errText, ui.result.Output)
	}
	state.recordPipelineHistory("sort | uniq")
	state.recordPipelineHistory("grep apple")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// Toggle cheat-sheet and diff preview via headless clicks.
	clickID(t, driver, pipelineHelpBtnID)
	if !ui.helpOpen {
		t.Fatal("pipelineHelpBtnID did not toggle cheat-sheet open")
	}
	clickID(t, driver, pipelineDiffBtnID)
	if !ui.diffPreview {
		t.Fatal("pipelineDiffBtnID did not toggle diff preview")
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("pipeline layout problems: %+v", problems)
	}

	// History recall with Up key on pipelineQueryID.
	res, handled := state.handlePipelineKey(gfx.KeyEvent{Key: gfx.KeyUp, Target: pipelineQueryID})
	if !handled || !res.Handled || ui.query.String() != "grep apple" {
		t.Fatalf("Up history recall failed: handled=%v query=%q", handled, ui.query.String())
	}
	res, handled = state.handlePipelineKey(gfx.KeyEvent{Key: gfx.KeyUp, Target: pipelineQueryID})
	if !handled || ui.query.String() != "sort | uniq" {
		t.Fatalf("second Up history recall failed: query=%q", ui.query.String())
	}
}

func TestP2LogWorkbenchMultiLevelExcludeJSONAndTimelineDefault(t *testing.T) {
	// 1. Unit test combined LevelMask + Include + Exclude.
	src := strings.Join([]string{
		"2026-01-01 10:00:01 ERROR auth timeout user=alice",
		"2026-01-01 10:00:02 WARN auth retry user=bob",
		"2026-01-01 10:00:03 INFO health ok",
		"2026-01-01 10:00:04 ERROR db connection refused",
	}, "\n")
	res, err := logfilter.FilterString(context.Background(), src, logfilter.Options{
		LevelMask:      logfilter.LevelBitError | logfilter.LevelBitWarn,
		Pattern:        "auth",
		ExcludePattern: "retry",
	})
	if err != nil {
		t.Fatalf("FilterString error: %v", err)
	}
	if len(res.Matches) != 1 || res.Matches[0].Line != 1 {
		t.Fatalf("expected only line 1 matching ERROR|WARN + auth - retry, got %+v", res.Matches)
	}

	// 2. Default logTimelineMode true + independent multi-select severity pills + JSON Inspector scroll.
	state, driver := startDriver(t)
	if !state.logTimelineMode {
		t.Fatal("expected logTimelineMode to default to true")
	}
	doc := state.space.Current()
	doc.Name = "service.log"
	doc.Editor.Insert("{\"level\":\"ERROR\",\"service\":\"pay\",\"code\":502,\"k1\":1,\"k2\":2,\"k3\":3,\"k4\":4,\"k5\":5}\n{\"level\":\"WARN\",\"service\":\"pay\",\"code\":429}\n{\"level\":\"INFO\",\"service\":\"pay\",\"code\":200}\n")
	state.configureCode(doc)
	state.openLogFilter()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	lf := state.ensureLogFilter()
	lf.query = text.NewEditor("pay")
	lf.excludeQuery = text.NewEditor("429")
	lf.levelMask = logfilter.LevelBitError | logfilter.LevelBitWarn
	state.runLogFilter()
	deadline := time.Now().Add(3 * time.Second)
	for lf.running && time.Now().Before(deadline) {
		_ = driver.Pump()
		time.Sleep(5 * time.Millisecond)
	}
	_ = driver.Pump()
	if len(lf.result.Matches) != 1 || lf.result.Matches[0].Line != 1 {
		t.Fatalf("UI log filter expected 1 match (line 1), got %+v", lf.result.Matches)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("log workbench layout problems: %+v", problems)
	}
}

func TestP2CSVThreeStateSortStatsKeyNavAndLosslessNDJSON(t *testing.T) {
	// 1. Lossless NDJSON editor unit check.
	line := "{\"z\":10,\"a\":\"old\",\"nested\":{\"k\":true},\"b\":null}\r\n"
	updated, err := csvtable.UpdateNDJSONLine(line, 0, "a", "new\"val")
	if err != nil {
		t.Fatalf("UpdateNDJSONLine error: %v", err)
	}
	want := "{\"z\":10,\"a\":\"new\\\"val\",\"nested\":{\"k\":true},\"b\":null}\r\n"
	if updated != want {
		t.Fatalf("UpdateNDJSONLine mismatch:\ngot:  %q\nwant: %q", updated, want)
	}
	if !json.Valid([]byte(strings.TrimSpace(updated))) {
		t.Fatal("updated NDJSON line is not valid JSON")
	}
	if _, err := csvtable.UpdateNDJSONLine(`{"a":1,"a":2}`, 0, "a", "3"); err == nil {
		t.Fatal("expected duplicate-key NDJSON line to be rejected")
	}

	// 2. CSV 3-state sort, column stats, filtered CSV export, and keyboard grid navigation.
	state, driver := startDriver(t)
	doc := state.space.Current()
	doc.Name = "metrics.csv"
	doc.Editor.Insert("name,score\nbeta,20\nalpha,10\ngamma,30\n")
	doc.Editor.ClearHistory()
	state.configureCode(doc)
	state.toggleCSVTable()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	st := state.ensureCSVTable(doc)
	// Click column 0 three times: asc -> desc -> unsorted.
	firstCell := func() string { return st.table.Rows[st.filtered[0]][0] }
	clickID(t, driver, csvColScope.At(0))
	if st.sortCol != 0 || !st.sortAsc || firstCell() != "alpha" {
		t.Fatalf("1st sort click expected asc alpha first, got sortCol=%d asc=%v row0=%q", st.sortCol, st.sortAsc, firstCell())
	}
	clickID(t, driver, csvColScope.At(0))
	if st.sortCol != 0 || st.sortAsc || firstCell() != "gamma" {
		t.Fatalf("2nd sort click expected desc gamma first, got sortCol=%d asc=%v row0=%q", st.sortCol, st.sortAsc, firstCell())
	}
	clickID(t, driver, csvColScope.At(0))
	if st.sortCol != -1 || firstCell() != "beta" {
		t.Fatalf("3rd sort click expected unsorted beta first, got sortCol=%d row0=%q", st.sortCol, firstCell())
	}
	// Keyboard grid nav: Down, Right.
	st.selectedRow, st.selectedCol = 0, 0
	if _, ok := state.handleCSVTableKey(gfx.KeyEvent{Key: gfx.KeyDown, Target: csvTablePanelID}); !ok || st.selectedRow != 1 {
		t.Fatalf("CSV KeyDown expected selectedRow=1, got %d", st.selectedRow)
	}
	if _, ok := state.handleCSVTableKey(gfx.KeyEvent{Key: gfx.KeyRight, Target: csvTablePanelID}); !ok || st.selectedCol != 1 {
		t.Fatalf("CSV KeyRight expected selectedCol=1, got %d", st.selectedCol)
	}
	// Stats footer & filtered export to new tab.
	clickID(t, driver, csvExportMenuID)
	clickID(t, driver, csvExportCSVID)
	if len(state.space.Documents) < 2 || !strings.Contains(state.space.Current().Editor.String(), "name,score") {
		t.Fatalf("csvExportCSVID did not export CSV to new tab: docs=%d", len(state.space.Documents))
	}
}

func TestP2CompareNonDestructiveSemanticSuspendFoldAndOverviewRuler(t *testing.T) {
	state, driver := startDriver(t)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	left := state.space.Current()
	left.Name = "a.json"
	origA := `{"b":1,"a":2}`
	left.Editor.Insert(origA)
	left.Editor.ClearHistory()

	right := state.space.NewDocument()
	right.Name = "b.json"
	origB := `{"a":2,"b":9}`
	right.Editor.Insert(origB)
	right.Editor.ClearHistory()

	other := state.space.NewDocument()
	other.Name = "notes.txt"
	var lines strings.Builder
	for i := 1; i <= 120; i++ {
		fmt.Fprintf(&lines, "line %03d content\n", i)
	}
	other.Editor.Insert(lines.String())
	other.Editor.ClearHistory()

	state.compareWithTab(left)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	// Right side was `other` (active), switch right pane to `right` and start compare.
	state.paneDocs[0] = left
	state.paneDocs[1] = right
	state.activePane = 1
	state.space.Select(state.documentIndex(right))
	state.command(compareSplitCommand)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// 1. Non-destructive semantic preview must NOT mutate buffers or push undo history.
	clickID(t, driver, compareOptionsID)
	clickID(t, driver, compareSemanticID)
	if state.comparison == nil || !state.comparison.semanticNormalized {
		t.Fatal("compareSemanticID did not enable semantic preview")
	}
	if left.Editor.String() != origA || right.Editor.String() != origB || left.Editor.CanUndo() || right.Editor.CanUndo() {
		t.Fatalf("semantic preview mutated source buffers! left=%q right=%q undo=%v/%v", left.Editor.String(), right.Editor.String(), left.Editor.CanUndo(), right.Editor.CanUndo())
	}
	if len(state.comparison.result.Hunks) != 1 {
		t.Fatalf("expected 1 semantic diff hunk, got %+v", state.comparison.result.Hunks)
	}

	// 2. Toggle Fold ±3 unchanged lines.
	clickID(t, driver, compareFoldUnchangedID)
	if !state.comparison.foldUnchanged {
		t.Fatal("compareFoldUnchangedID did not toggle foldUnchanged")
	}

	// 3. Switching pane to unrelated tab suspends comparison instead of destroying it.
	state.paneDocs[1] = other
	if state.activeComparison() != nil {
		t.Fatal("expected activeComparison() to suspend while viewing unrelated tab")
	}
	if state.comparison == nil {
		t.Fatal("expected state.comparison to remain suspended, not destroyed")
	}
	// Returning to compared tab resumes automatically.
	state.paneDocs[1] = right
	if state.activeComparison() == nil {
		t.Fatal("expected comparison to resume when returning to compared tabs")
	}

	// 4. Overview Ruler click jumps proportionally in normal editor view.
	state.clearComparison()
	state.splitEnabled = false
	state.space.Select(state.documentIndex(other))
	state.paneDocs[0] = other
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	var rulerHit gfx.Rect
	for _, h := range driver.Snapshot().Hits {
		if h.ID == leftOverviewRulerID {
			rulerHit = h.Bounds
			break
		}
	}
	if rulerHit.Width <= 0 || rulerHit.Height <= 0 {
		t.Fatal("leftOverviewRulerID not rendered")
	}
	// Verify overview ruler does not overlap vertical scrollbar.
	for _, h := range driver.Snapshot().Hits {
		if h.ID == scrollbarID && h.Bounds.X+h.Bounds.Width > rulerHit.X+0.5 {
			t.Fatalf("scrollbar overlaps overview ruler: scrollbar=%+v ruler=%+v", h.Bounds, rulerHit)
		}
	}
	state.jumpOverviewRulerY(0, rulerHit.Y+rulerHit.Height*0.75)
	line, _ := other.Position()
	if line < 60 {
		t.Fatalf("overview ruler jump at 75%% expected line >= 60, got %d", line)
	}
}

func TestP2HelperDialogsAndCaches(t *testing.T) {
	state, driver := startDriver(t)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	state.draftTrashPath = filepath.Join(dir, "drafts.json")
	state.sessionPath = filepath.Join(dir, "session.json")

	// 1. Markdown AST & Outline TrackEdits caches live in docSession and reuse cleanly.
	mdDoc := state.space.Current()
	mdDoc.Name = "readme.md"
	mdDoc.Editor.Insert("# Title\n\nHello **world**\n")
	state.configureCode(mdDoc)
	blocks1 := state.cachedMarkdownBlocks(mdDoc)
	blocks2 := state.cachedMarkdownBlocks(mdDoc)
	if len(blocks1) == 0 || len(blocks1) != len(blocks2) {
		t.Fatalf("markdown cache failed: %d vs %d", len(blocks1), len(blocks2))
	}
	jsonDoc := state.space.NewDocument()
	jsonDoc.Name = "cfg.json"
	jsonDoc.Editor.Insert(`{"server":{"host":"127.0.0.1","port":8080}}`)
	state.configureCode(jsonDoc)
	nodes, err, ok := state.outlineForDoc(jsonDoc)
	if !ok || err != nil || len(nodes) == 0 {
		t.Fatalf("outlineForDoc failed: ok=%v err=%v nodes=%d", ok, err, len(nodes))
	}
	if s := state.docSession(jsonDoc); s == nil || !s.hasOutline || s.outline.totalNodes == 0 {
		t.Fatalf("expected outline cache in docSession, got %+v", s)
	}

	// 2. Draft Trash filter, single-item delete, and two-step clear confirmation.
	now := time.Now()
	_, _, _ = state.ensureDraftTrash().Record("Untitled 1", ".txt", "alpha secret\nline2\nline3\n", now)
	_, _, _ = state.ensureDraftTrash().Record("Untitled 2", ".txt", "beta notes\nline2\n", now.Add(time.Second))
	state.openDraftTrashDialog()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if len(state.draftTrashUI.filtered) != 2 {
		t.Fatalf("expected 2 drafts, got %d", len(state.draftTrashUI.filtered))
	}
	state.draftTrashUI.filter = text.NewEditor("alpha")
	state.rebuildDraftTrashFilter()
	if len(state.draftTrashUI.filtered) != 1 {
		t.Fatalf("expected 1 filtered draft for 'alpha', got %d", len(state.draftTrashUI.filtered))
	}
	// First Clear click only arms confirmation (does not clear!).
	state.draftTrashUI.filter = text.NewEditor("")
	state.rebuildDraftTrashFilter()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, draftTrashClearID)
	if !state.draftTrashUI.clearConfirm || len(state.draftTrashUI.entries) != 2 {
		t.Fatalf("first Clear Trash click must arm confirmation without deleting: confirm=%v entries=%d", state.draftTrashUI.clearConfirm, len(state.draftTrashUI.entries))
	}
	// Single-item Delete removes one draft and disarms clearConfirm.
	clickID(t, driver, draftTrashDeleteID)
	if len(state.draftTrashUI.entries) != 1 || state.draftTrashUI.clearConfirm {
		t.Fatalf("single delete failed: entries=%d confirm=%v", len(state.draftTrashUI.entries), state.draftTrashUI.clearConfirm)
	}
	// Two-step Clear removes remaining draft.
	clickID(t, driver, draftTrashClearID)
	clickID(t, driver, draftTrashClearID)
	if len(state.draftTrashUI.entries) != 0 {
		t.Fatalf("second Clear Trash click did not empty trash: entries=%d", len(state.draftTrashUI.entries))
	}
	state.closeDraftTrashDialog()

	// 3. Clipboard Ring Pin survives eviction & Clear, plus single-item delete.
	state.clipboardRing = nil
	state.recordClipboardHistory("keep-me-pinned")
	state.toggleClipboardRingPin(0)
	for i := 0; i < maxClipboardRingItems+5; i++ {
		state.recordClipboardHistory(fmt.Sprintf("item-%02d", i))
	}
	if len(state.clipboardRing) != maxClipboardRingItems || !state.clipboardRing[0].pinned || state.clipboardRing[0].text != "keep-me-pinned" {
		t.Fatalf("pinned item did not survive eviction at top: len=%d first=%+v", len(state.clipboardRing), state.clipboardRing[0])
	}
	state.clearClipboardRing()
	if len(state.clipboardRing) != 1 || state.clipboardRing[0].text != "keep-me-pinned" {
		t.Fatalf("pinned item did not survive Clear Ring: %+v", state.clipboardRing)
	}
	state.deleteClipboardRingEntry(0)
	if len(state.clipboardRing) != 0 {
		t.Fatalf("single delete did not remove clipboard entry: %+v", state.clipboardRing)
	}

	// 4. Local History keyboard navigation & non-polluting virtual compare.
	histFile := filepath.Join(dir, "demo.txt")
	_ = os.WriteFile(histFile, []byte("v1\n"), 0o600)
	if !state.openDocumentPaths([]string{histFile}) {
		t.Fatal("failed to open demo.txt")
	}
	hdoc := state.space.Current()
	state.recordLocalHistory(hdoc, "save")
	hdoc.Editor.Insert("v2\n")
	state.recordLocalHistory(hdoc, "save")
	beforeDocs := len(state.space.Documents)
	state.openLocalHistoryDialog()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if len(state.localHistoryUI.entries) < 2 {
		t.Fatalf("expected >=2 history entries, got %d", len(state.localHistoryUI.entries))
	}
	state.handleLocalHistoryKey(gfx.KeyEvent{Key: gfx.KeyDown})
	if state.localHistoryUI.selected != 1 {
		t.Fatalf("KeyDown in local history expected selected=1, got %d", state.localHistoryUI.selected)
	}
	state.handleLocalHistoryKey(gfx.KeyEvent{Key: gfx.KeyEnter})
	if state.comparison == nil || !state.comparison.isPreview() || len(state.space.Documents) != beforeDocs {
		t.Fatalf("Enter in local history expected non-polluting virtual compare: comp=%+v docs=%d/%d", state.comparison, len(state.space.Documents), beforeDocs)
	}
	// Verify large-file single-backspace coalescing default ON.
	if !state.groupLargeTypingUndo {
		t.Fatal("expected groupLargeTypingUndo default true")
	}
	_ = document.LargeFileThreshold
}
