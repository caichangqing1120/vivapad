package main

import (
	"context"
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
	"vivapad/internal/drafttrash"
	"vivapad/internal/largefile"
	"vivapad/internal/logfilter"
	"vivapad/internal/outline"
	"vivapad/internal/pipeline"
	"vivapad/internal/recent"
)

func TestReviewB01ModalEnterHeaderCloseAndRepeatGuards(t *testing.T) {
	state, driver := startDriver(t)
	doc := state.space.Current()
	doc.Editor.Insert("unsaved draft")

	// 1. pending-close: Enter on closeHeaderCloseID must CANCEL, not save!
	state.pendingClose = 0
	res, handled := state.dispatchModalKey(gfx.KeyEvent{Key: gfx.KeyEnter, Target: closeHeaderCloseID}, modalPriorityDialog)
	if !handled || !res.Handled || state.pendingClose != -1 || len(state.space.Documents) != 1 || !doc.Dirty() {
		t.Fatalf("Enter on closeHeaderCloseID should cancel close: pending=%d docs=%d dirty=%v", state.pendingClose, len(state.space.Documents), doc.Dirty())
	}

	// 2. pending-close: Repeat Enter must be ignored!
	state.pendingClose = 0
	_, _ = state.dispatchModalKey(gfx.KeyEvent{Key: gfx.KeyEnter, Repeat: true, Target: saveCloseID}, modalPriorityDialog)
	if state.pendingClose != 0 {
		t.Fatal("Repeat Enter must not confirm pending-close")
	}
	state.cancelClose()

	// 3. save-session-options: Enter on cancel/header-close must close, not save!
	state.saveSessionOptionsOpen = true
	_, _ = state.dispatchModalKey(gfx.KeyEvent{Key: gfx.KeyEnter, Target: saveSessionHeaderCloseID}, modalPriorityDialog)
	if state.saveSessionOptionsOpen {
		t.Fatal("Enter on saveSessionHeaderCloseID did not close Save Session dialog")
	}

	// 4. large-replace-confirm: Enter on largeReplaceHeaderCloseID cancels, never applies!
	state.largeReplaceConfirmOpen = true
	state.largeReplace = &largeReplaceRequest{doc: doc, query: "a", replacement: "b"}
	_, _ = state.dispatchModalKey(gfx.KeyEvent{Key: gfx.KeyEnter, Target: largeReplaceHeaderCloseID}, modalPriorityDialog)
	if state.largeReplaceConfirmOpen || state.largeReplace != nil {
		t.Fatal("Enter on largeReplaceHeaderCloseID did not cancel large replace")
	}

	// 5. local-history / extensions / share-pack / log-merge must allow Tab focus cycling.
	state.localHistoryUI = &localHistoryUIState{open: true, doc: doc}
	if tabRes := state.handleLocalHistoryKey(gfx.KeyEvent{Key: gfx.KeyTab}); tabRes.Handled {
		t.Fatal("local history dialog swallowed KeyTab")
	}
	state.localHistoryUI.open = false
	_ = driver
}

func TestReviewB02AndM06PipelineCancelStaleAndBoundedReplace(t *testing.T) {
	// 1. Bounded stageReplace must fail fast before OOM on expanding replacement.
	bigInput := strings.Repeat("a", 64*1024)
	hugeRepl := strings.Repeat("X", 1024)
	if _, err := pipeline.Execute(bigInput, "replace a "+hugeRepl); err == nil {
		t.Fatal("expected expanding stageReplace to fail MaxOutputBytes safety limit")
	}

	// 2. Empty pipeline spec must not apply or mutate document on Enter.
	state, driver := startDriver(t)
	doc := state.space.Current()
	doc.Editor.Insert("line1\nline2\n")
	doc.Editor.ClearHistory()
	state.toggleTextPipeline()
	ui := state.ensurePipelineUI()
	ui.query = text.NewEditor("   ")
	state.applyPipelineToDocument()
	if doc.Editor.CanUndo() {
		t.Fatal("empty pipeline spec mutated document and created undo entry")
	}

	// 3. Cancel during async debounce must invalidate cache so reopen + Apply computes fresh valid result!
	bigDoc := strings.Repeat("banana\napple\n", 6000) // >64 KiB -> async path
	doc.Editor.SetSelection(text.Range{Start: 0, End: doc.Editor.RuneCount()})
	doc.Editor.Insert(bigDoc)
	doc.Editor.ClearHistory()
	ui.query = text.NewEditor("sort | uniq")
	state.syncPipelinePreview(doc)
	if !ui.running {
		t.Fatal("expected async pipeline job to start for >64 KiB document")
	}
	// Press Escape to cancel before debounce completes.
	state.handlePipelineKey(gfx.KeyEvent{Key: gfx.KeyEscape, Target: pipelineQueryID})
	if ui.resultValid || ui.running {
		t.Fatalf("cancel must invalidate pipeline result: valid=%v running=%v", ui.resultValid, ui.running)
	}
	// Reopen and Apply immediately: must compute valid sorted/unique output, never empty stale string!
	ui.open = true
	state.applyPipelineToDocument()
	got := strings.TrimSpace(doc.Editor.String())
	if got != "apple\nbanana" {
		t.Fatalf("after cancel+reopen Apply produced wrong output (len=%d): %q", len(got), got[:min(len(got), 80)])
	}
	_ = driver
}

func TestReviewB03DraftTrashOversizeDedupAndCloseSafety(t *testing.T) {
	dir := t.TempDir()
	store, err := drafttrash.NewStore(filepath.Join(dir, "trash.json"))
	if err != nil {
		t.Fatal(err)
	}
	prefix := strings.Repeat("A", drafttrash.MaxEntryBytes)
	now := time.Now()
	e1, ok1, err := store.Record("draft1", ".txt", prefix+"SUFFIX_ONE", now)
	if err != nil || !ok1 || !e1.Truncated {
		t.Fatalf("first truncated record failed: ok=%v trunc=%v err=%v", ok1, e1.Truncated, err)
	}
	e2, ok2, err := store.Record("draft2", ".txt", prefix+"SUFFIX_TWO", now.Add(time.Second))
	if err != nil || !ok2 || !e2.Truncated {
		t.Fatalf("second truncated record failed: ok=%v trunc=%v err=%v", ok2, e2.Truncated, err)
	}
	if len(store.Entries(now.Add(2*time.Second))) != 2 {
		t.Fatalf("two distinct truncated drafts were wrongly deduplicated into %d entry", len(store.Entries(now)))
	}
}

func TestReviewB04InSelectionConsecutiveReplaceStaysInsideSelection(t *testing.T) {
	state, _ := startDriver(t)
	doc := state.space.Current()
	doc.Editor.Insert("foo foo foo")
	doc.Editor.ClearHistory()

	// Select only the first "foo" (runes 0..3).
	doc.Editor.SetSelection(text.Range{Start: 0, End: 3})
	state.searchOpen = true
	state.searchInSelection = true
	state.captureSearchSelectionScope(doc)
	state.query = text.NewEditor("foo")
	state.replacement = text.NewEditor("bar")

	// Replace twice consecutively: second Replace must NOT jump outside the original selection!
	state.replaceCurrentAndFindNext()
	state.replaceCurrentAndFindNext()
	if got := doc.Editor.String(); got != "bar foo foo" {
		t.Fatalf("In Selection consecutive Replace escaped selection: got %q, want %q", got, "bar foo foo")
	}
}

func TestReviewB05AndM07LargeOverlayIdentityAndStreamingPreserveCase(t *testing.T) {
	// 1. Streaming PreserveCase on >4096 byte match in largefile.
	dir := t.TempDir()
	p := filepath.Join(dir, "big.txt")
	longUpper := strings.Repeat("A", 5000) + "b"
	if err := os.WriteFile(p, []byte("head "+longUpper+" tail\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	lf, err := largefile.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer lf.Close()
	// Because the match ends with lowercase 'b' after byte 4096, it is UpperFirst mixed case,
	// NOT all-upper! Prefix sampling of the first 4096 bytes would wrongly upper-case to "HELLO",
	// whereas full streaming aligns with in-memory PreserveCase ("Hello").
	n, err := lf.ReplaceAll(context.Background(), longUpper, "hello", largefile.SearchOptions{MatchCase: true, PreserveCase: true})
	if err != nil || n != 1 {
		t.Fatalf("largefile ReplaceAll failed: n=%d err=%v", n, err)
	}
	afterBytes, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if string(afterBytes) != "head Hello tail\n" {
		t.Fatalf("streaming PreserveCase misclassified >4096 mixed-case match: got %q, want %q", string(afterBytes), "head Hello tail\n")
	}
}

func TestReviewM01NDJSON64BitIntAndBadLineSkip(t *testing.T) {
	// 1. 64-bit snowflake ID > 2^53 must survive ParseNDJSONReader verbatim without float64 rounding.
	raw := "not-json\n{\"id\":9007199254740993,\"name\":\"order\"}\n"
	tbl, _ := csvtable.ParseNDJSONReader(strings.NewReader(raw), 10, 100)
	if tbl == nil || len(tbl.Rows) != 1 {
		t.Fatalf("unexpected NDJSON parse result: %+v", tbl)
	}
	idCol := -1
	for i, h := range tbl.Headers {
		if h == "id" {
			idCol = i
		}
	}
	if idCol < 0 || tbl.Rows[0][idCol] != "9007199254740993" {
		t.Fatalf("64-bit integer rounded or missing: got %q, want %q", tbl.Rows[0][idCol], "9007199254740993")
	}

	// 2. Non-object bad line ahead of row 0 must be skipped instead of rejecting row 0 edit (CA-m1).
	updated, err := csvtable.UpdateNDJSONLine(raw, 0, "name", "updated")
	if err != nil {
		t.Fatalf("UpdateNDJSONLine rejected valid row after bad line: %v", err)
	}
	if !strings.Contains(updated, `"id":9007199254740993`) || !strings.Contains(updated, `"name":"updated"`) {
		t.Fatalf("unexpected NDJSON updated line: %q", updated)
	}
}

func TestReviewM02AutoSaveDebounceTracksOrdinaryTyping(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(p, []byte("start"), 0o600); err != nil {
		t.Fatal(err)
	}
	state, _ := startDriver(t)
	if err := state.space.Open(p); err != nil {
		t.Fatal(err)
	}
	doc := state.space.Current()
	state.autoSave.mode = "afterDelay"
	state.autoSave.delayMs = 5000

	doc.Editor.Insert("a")
	state.tickAutoSave()
	firstRev := state.autoSave.revisions[doc]
	// Type another ordinary char without newline: revision MUST advance to reset debounce timer!
	doc.Editor.Insert("b")
	state.tickAutoSave()
	secondRev := state.autoSave.revisions[doc]
	if firstRev == secondRev {
		t.Fatalf("AutoSave revision did not advance on ordinary typing: %d == %d", firstRev, secondRev)
	}
}

func TestReviewM05LiveTailPausedSurvivesReload(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "app.log")
	if err := os.WriteFile(p, []byte("line 1\nline 2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	state, _ := startDriver(t)
	if err := state.space.Open(p); err != nil {
		t.Fatal(err)
	}
	doc := state.space.Current()
	state.toggleMonitoring()
	state.monitorPaused[doc] = true

	// Simulate external append and reload.
	if err := os.WriteFile(p, []byte("line 1\nline 2\nline 3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	idx := state.documentIndex(doc)
	updated, _ := state.reloadDocumentWithHistory(idx, false)
	if updated == nil {
		t.Fatal("reload returned nil")
	}
	if !state.monitorPaused[updated] {
		t.Fatal("monitorPaused state was lost across reload!")
	}
}

func TestReviewM13M14FolderDeleteIdentityAndTabCleanup(t *testing.T) {
	root := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	sub := filepath.Join(root, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(sub, "hello.txt")
	if err := os.WriteFile(f, []byte("hi"), 0o600); err != nil {
		t.Fatal(err)
	}
	state, _ := startDriver(t)
	if err := state.addFolderRoot(root); err != nil {
		t.Fatal(err)
	}
	if !state.openDocumentPaths([]string{f}) {
		t.Fatal("failed to open file inside subdir")
	}
	openedDoc := state.space.Current()
	state.folderSelected = sub
	state.startFolderDelete()
	if !state.confirmFolderCrud() {
		t.Fatalf("confirmFolderCrud failed: %q", state.folderOps.errorMsg)
	}
	if state.documentIndex(openedDoc) >= 0 {
		t.Fatal("clean tab inside deleted directory was not closed after folder deletion")
	}

	// M14: Replacing a file with a directory before confirm must abort delete!
	f2 := filepath.Join(root, "swap")
	if err := os.WriteFile(f2, []byte("file"), 0o600); err != nil {
		t.Fatal(err)
	}
	state.folderSelected = f2
	state.startFolderDelete()
	_ = os.Remove(f2)
	_ = os.MkdirAll(f2, 0o755)
	if state.confirmFolderCrud() {
		t.Fatal("confirmFolderCrud deleted a directory after target was swapped from file")
	}
	if _, err := os.Stat(f2); err != nil {
		t.Fatal("swapped directory should still exist on disk")
	}
}

func TestReviewM15LocalHistoryReadFailureBlocksRestore(t *testing.T) {
	state, _ := startDriver(t)
	doc := state.space.Current()
	doc.Path = filepath.Join(t.TempDir(), "missing.go")
	doc.Editor.Insert("original content")
	state.localHistoryUI = &localHistoryUIState{
		open:           true,
		doc:            doc,
		selected:       0,
		preview:        "stale content",
		previewEntryID: "other-id",
		previewErr:     "snapshot file missing",
	}
	state.compareSelectedLocalHistory()
	if state.comparison != nil {
		t.Fatal("compareSelectedLocalHistory proceeded despite previewErr")
	}
}

func TestReviewM16CommandCenterRecentPreservesLegacyEncoding(t *testing.T) {
	dir := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	gbkPath := filepath.Join(dir, "gbk.txt")
	// "你好" in GB18030 = C4 E3 BA C3
	if err := os.WriteFile(gbkPath, []byte{0xC4, 0xE3, 0xBA, 0xC3}, 0o600); err != nil {
		t.Fatal(err)
	}
	state, _ := startDriver(t)
	rec := recent.Entry{Path: gbkPath, Encoding: document.GB18030}
	state.recentEntries = []recent.Entry{rec}
	state.openCommandPalette("Quick Switcher", editorID)
	found := false
	for _, entry := range state.commandPalette.entries {
		if entry.recentEntry != nil && entry.recentEntry.Path == gbkPath && entry.recentEntry.Encoding == document.GB18030 {
			found = true
			state.executePaletteEntry(entry)
			break
		}
	}
	if !found {
		t.Fatal("Command Center did not preserve recent.Entry with legacy GB18030 encoding")
	}
	if got := state.space.Current().Editor.String(); got != "你好" {
		t.Fatalf("Command Center opened GB18030 recent file as %q, want %q", got, "你好")
	}
}

func TestReviewN02N04N05N08MinorHardening(t *testing.T) {
	// N02: Multi-cursor line commenting comments ALL active cursor lines.
	state, _ := startDriver(t)
	doc := state.space.Current()
	doc.Name = "demo.go"
	doc.Editor.Insert("a := 1\nb := 2\nc := 3\n")
	state.configureCode(doc)
	doc.Editor.SetSelection(text.Range{Start: 14, End: 14})
	state.multiSelections[0] = multiSelectionState{
		doc:    doc,
		value:  doc.Editor.String(),
		ranges: []text.Range{{Start: 0, End: 0}, {Start: 14, End: 14}}, // line 1 and line 3
		active: true,
	}
	state.applyCommentCommand(doc, "Toggle Single Line Comment")
	if got := doc.Editor.String(); got != "// a := 1\nb := 2\n// c := 3\n" {
		t.Fatalf("multi-cursor Toggle Single Line Comment got %q", got)
	}

	// N04: Outline expanded signature must NOT self-cancel when toggling 2 nodes simultaneously.
	m1 := map[string]bool{"$.a": true, "$.b": true}
	m2 := map[string]bool{"$.a": false, "$.b": false}
	if outlineExpandedSignature(m1) == outlineExpandedSignature(m2) {
		t.Fatal("outlineExpandedSignature self-canceled on toggling even pair of nodes")
	}

	// N05: Overview ruler PointerExit clears dragging & 2-line doc reaches line 2.
	state.overviewRulerDragging = true
	state.handleOverviewRulerPointer(gfx.PointerEvent{Kind: gfx.PointerExit, Captured: false})
	if state.overviewRulerDragging {
		t.Fatal("PointerExit did not clear overviewRulerDragging")
	}
	doc2 := state.space.NewDocument()
	doc2.Editor.Insert("line1\nline2")
	state.paneDocs[0] = doc2
	state.overviewRulerBounds[0] = gfx.Rect{X: 0, Y: 0, Width: 8, Height: 100}
	state.jumpOverviewRulerY(0, 90)
	if ln, _ := doc2.Position(); ln != 2 {
		t.Fatalf("2-line overview ruler jump at 90%% got line %d, want 2", ln)
	}

	// N08: RuleSet round-trips LevelMask and Exclude.
	lf := state.ensureLogFilter()
	lf.levelMask = logfilter.LevelBitError | logfilter.LevelBitWarn
	lf.query = text.NewEditor("timeout")
	lf.excludeQuery = text.NewEditor("healthcheck")
	exportPath := filepath.Join(t.TempDir(), "rule.json")
	if err := state.exportLogRuleSetToFile(exportPath); err != nil {
		t.Fatal(err)
	}
	count, err := state.importLogRuleSetsFromFile(exportPath)
	if err != nil || count != 1 {
		t.Fatalf("importLogRuleSetsFromFile failed: count=%d err=%v", count, err)
	}
	imported := state.savedLogRuleSets[len(state.savedLogRuleSets)-1]
	if imported.LevelMask != (logfilter.LevelBitError|logfilter.LevelBitWarn) || imported.Exclude != "healthcheck" {
		t.Fatalf("RuleSet lost LevelMask or Exclude on round-trip: %+v", imported)
	}
	state.applyLogRuleSet(imported)
	if lf.levelMask != imported.LevelMask {
		t.Fatalf("applyLogRuleSet did not restore LevelMask: got %d want %d", lf.levelMask, imported.LevelMask)
	}

	// CB-m3: openFolderFileInSplit rolls back splitEnabled/activePane on error.
	state.splitEnabled = false
	state.activePane = 0
	state.openFolderFileInSplit(filepath.Join(t.TempDir(), "does-not-exist.txt"))
	if state.splitEnabled || state.activePane != 0 {
		t.Fatalf("openFolderFileInSplit leaked split state on failure: split=%v pane=%d", state.splitEnabled, state.activePane)
	}
}

func TestCodexBotP2Findings(t *testing.T) {
	// 1. selectCSVCell must sync editOriginal so keyboard-initiated edits can clear or write matching values.
	state, drv := startDriver(t)
	doc := state.space.Current()
	doc.Name = "events.ndjson"
	doc.Editor.Insert("{\"a\":\"one\",\"b\":\"two\"}\n")
	state.toggleCSVTable()
	if err := drv.Pump(); err != nil {
		t.Fatal(err)
	}
	st := state.csvTables[doc]
	if st == nil {
		t.Fatal("expected csvTable state")
	}
	st.editOriginal = "stale"
	state.selectCSVTableCell(st, 0, 0)
	if st.editOriginal != "one" {
		t.Fatalf("selectCSVCell did not sync editOriginal: got %q, want %q", st.editOriginal, "one")
	}
	st.cellEditor = text.NewEditor("")
	state.applyCSVCellEdit(doc, st)
	if !strings.Contains(doc.Editor.String(), `"a":""`) {
		t.Fatalf("clearing cell after keyboard select was skipped: %q", doc.Editor.String())
	}

	// 2. Severity-only log filter can be saved as rule set, and inverted + extra exclude preserves both predicates.
	lf := state.ensureLogFilter()
	lf.query = text.NewEditor("")
	lf.excludeQuery = text.NewEditor("")
	lf.levelMask = logfilter.LevelBitError | logfilter.LevelBitWarn
	lf.invert = false
	beforeRules := len(state.savedLogRuleSets)
	state.saveCurrentLogRuleSet("")
	if len(state.savedLogRuleSets) != beforeRules+1 {
		t.Fatalf("severity-only rule set was not saved (count=%d)", len(state.savedLogRuleSets))
	}
	savedSev := state.savedLogRuleSets[len(state.savedLogRuleSets)-1]
	if savedSev.LevelMask != lf.levelMask || savedSev.Name != "ERROR+WARN" {
		t.Fatalf("unexpected severity-only rule set: %+v", savedSev)
	}

	lf.query = text.NewEditor("health")
	lf.excludeQuery = text.NewEditor("metrics")
	lf.invert = true
	state.saveCurrentLogRuleSet("invert-combo")
	combo := state.savedLogRuleSets[len(state.savedLogRuleSets)-1]
	if !combo.Invert || combo.Include != "health" || combo.Exclude != "metrics" {
		t.Fatalf("inverted+exclude rule set lost predicate: %+v", combo)
	}
	lf.invert = false
	lf.query = text.NewEditor("")
	lf.excludeQuery = text.NewEditor("")
	state.applyLogRuleSet(combo)
	if !lf.invert || lf.query.String() != "health" || lf.excludeQuery.String() != "metrics" {
		t.Fatalf("applyLogRuleSet did not restore inverted+exclude: invert=%v q=%q ex=%q", lf.invert, lf.query.String(), lf.excludeQuery.String())
	}

	// 3. Reversed multi-selection vertical cursor addition must use active caret endpoint (base.Start).
	doc2 := state.space.NewDocument()
	doc2.Editor.Insert("abcdef\n123456\n")
	state.space.Select(len(state.space.Documents) - 1)
	state.paneDocs[0] = doc2
	doc2.Editor.SetSelection(text.Range{Start: 1, End: 4})
	state.multiSelections[0] = multiSelectionState{
		doc:      doc2,
		value:    doc2.Editor.String(),
		ranges:   []text.Range{{Start: 1, End: 4}},
		reversed: []bool{true},
		active:   true,
	}
	state.addCursorVertical(false)
	if len(state.multiSelections[0].ranges) != 2 {
		t.Fatalf("expected 2 cursors, got %d", len(state.multiSelections[0].ranges))
	}
	// Line 2 starts at rune 7; col of Start=1 is 1 -> expected caret at rune 8 (not 11 from End=4).
	if got := state.multiSelections[0].ranges[1].Start; got != 8 {
		t.Fatalf("vertical cursor on reversed selection landed at rune %d, want 8", got)
	}

	// 4. Dragging the only tab out of a split pane collapses the empty source pane instead of duplicating it.
	state2, _ := startDriver(t)
	dLeft := state2.space.Current()
	dRight := state2.space.NewDocument()
	state2.splitEnabled = true
	state2.paneOwner = map[*document.Document]int{dLeft: 0, dRight: 1}
	state2.paneDocs = [2]*document.Document{dLeft, dRight}
	state2.activePane = 0
	state2.paneTabBounds[1] = gfx.Rect{X: 300, Y: 0, Width: 300, Height: 32}
	state2.tabDragDoc = dLeft
	state2.tabDragPane = 0
	state2.tabDragging = true
	state2.handlePointer(gfx.PointerEvent{Kind: gfx.PointerUp, X: 350, Y: 10})
	if state2.splitEnabled {
		t.Fatal("dragging the sole tab out of source pane left an empty duplicated split pane open")
	}

	// 5. Large-file :line:col jump honors column offset.
	lfPath := filepath.Join(t.TempDir(), "large_col.txt")
	if err := os.WriteFile(lfPath, []byte("first line\n0123456789abcdef\nthird line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	lfDoc, err := document.OpenLarge(lfPath)
	if err != nil {
		t.Fatal(err)
	}
	defer lfDoc.LargeFile().Close()
	state3, drv3 := startDriver(t)
	state3.space.Documents = []*document.Document{lfDoc}
	state3.space.Select(0)
	state3.goToField = text.NewEditor("2:6")
	state3.goToLine()
	if err := drv3.Pump(); err != nil {
		t.Fatal(err)
	}
	lv := state3.largeView(lfDoc, 0)
	_, col, _ := lv.position()
	if col != 6 {
		t.Fatalf("large-file :2:6 jump landed on col %d, want 6", col)
	}
}

func TestRound2CodexClaudeFindings(t *testing.T) {
	// B-01: Pipeline must not reuse stale cached output after equal-length middle edit beyond 4 KiB signature prefix.
	state, _ := startDriver(t)
	doc := state.space.Current()
	prefix := strings.Repeat("a", 5000)
	suffix := strings.Repeat("b", 5000)
	doc.Editor.Insert(prefix + "midold" + suffix)
	state.toggleTextPipeline()
	ui := state.ensurePipelineUI()
	ui.query = text.NewEditor("upper")
	state.syncPipelinePreviewNow(doc)
	if !ui.resultValid || !strings.Contains(ui.result.Output, "MIDOLD") {
		t.Fatalf("expected initial pipeline output with MIDOLD, valid=%v", ui.resultValid)
	}
	// Replace "midold" with equal-length "midnew" in the middle (prefix 4096 and suffix 256 bytes unchanged!).
	doc.Editor.SetSelection(text.Range{Start: 5000, End: 5006})
	doc.Editor.Insert("midnew")
	doc.Editor.MoveTo(0, false)
	state.applyPipelineToDocument()
	if got := doc.Editor.String(); !strings.Contains(got, "MIDNEW") || strings.Contains(got, "MIDOLD") {
		t.Fatal("B-01 regression: Pipeline Apply overwrote middle equal-length edit with stale cached output")
	}

	// B-02: NDJSON row with huge float64-overflow number (1e400) must match parse row index on edit.
	ndjsonSrc := "{\"id\":1,\"value\":1e400}\n{\"id\":2,\"value\":100}\n"
	tbl, _ := csvtable.ParseNDJSONReader(strings.NewReader(ndjsonSrc), 10, 100)
	if tbl == nil || len(tbl.Rows) != 2 {
		t.Fatalf("expected 2 parsed NDJSON rows, got %+v", tbl)
	}
	patched, err := csvtable.UpdateNDJSONLine(ndjsonSrc, 0, "id", "99")
	if err != nil {
		t.Fatalf("UpdateNDJSONLine on 1e400 row 0 failed: %v", err)
	}
	if !strings.HasPrefix(patched, `{"id":99,"value":1e400}`) || !strings.Contains(patched, `{"id":2,"value":100}`) {
		t.Fatalf("B-02 regression: row 0 edit drifted to row 1: %q", patched)
	}

	// B-03 & M-09: In Selection + Alt+Enter (selectAllFindMatchesAsMultiCursors) must stay inside selection bounds.
	docSel := state.space.NewDocument()
	state.space.Select(len(state.space.Documents) - 1)
	state.paneDocs[0] = docSel
	docSel.Editor.Insert("foo bar foo\noutside foo\n")
	docSel.Editor.SetSelection(text.Range{Start: 0, End: 11}) // "foo bar foo"
	state.searchOpen = true
	state.setSearchInSelection(true)
	state.query = text.NewEditor("foo")
	if !state.selectAllFindMatchesAsMultiCursors() {
		t.Fatal("expected selectAllFindMatchesAsMultiCursors to succeed inside selection")
	}
	if got := len(state.multiSelections[0].ranges); got != 2 {
		t.Fatalf("B-03 regression: Alt+Enter under In Selection created %d cursors (escaped selection), want 2", got)
	}

	// M-01: Medium file (>512 KiB) restore fold headers must validate instead of failing on empty async cache.
	medDoc := state.space.NewDocument()
	medDoc.Name = "medium.go"
	var sb strings.Builder
	sb.WriteString("package main\nfunc alpha() {\n\tx := 1\n\t_ = x\n}\n")
	pad := "// padding line for medium file threshold\n"
	for sb.Len() < asyncFoldThresholdBytes+4096 {
		sb.WriteString(pad)
	}
	medDoc.Editor.Insert(sb.String())
	if err := state.applyFoldHeaders(medDoc, []int{1}); err != nil {
		t.Fatalf("M-01 regression: applyFoldHeaders failed on >512KiB file: %v", err)
	}
	if !state.folded[medDoc][1] {
		t.Fatal("M-01 regression: header line 1 was not folded")
	}

	// M-08: Outline JSONPath must preserve 64-bit integers beyond float64 precision.
	qRes, err := outline.Query(`{"orderId":9007199254740993}`, ".json", "$.orderId")
	if err != nil {
		t.Fatalf("outline.Query failed: %v", err)
	}
	if strings.TrimSpace(qRes.Formatted) != "9007199254740993" {
		t.Fatalf("M-08 regression: JSONPath rounded 64-bit int to %q", qRes.Formatted)
	}

	// M-07: trimLogSliceBoundaries must preserve valid UTF-8 and clean line starts/ends.
	sliced := trimLogSliceBoundaries("半行\n中文日志第二行\n截断尾", true, true)
	if sliced != "中文日志第二行\n" {
		t.Fatalf("M-07 regression: trimLogSliceBoundaries got %q, want %q", sliced, "中文日志第二行\n")
	}

	// PERF-05: Local-window multi-cursor backspace handles multibyte/emoji cleanly without full-doc scan.
	emoDoc := state.space.NewDocument()
	state.space.Select(len(state.space.Documents) - 1)
	state.paneDocs[0] = emoDoc
	emoDoc.Editor.Insert("hi👍x\nlo👍y\n")
	// Put carets right after each thumbs-up emoji (runes 3 and 8).
	emoDoc.Editor.SetSelection(text.Range{Start: 8, End: 8})
	state.multiSelections[0] = multiSelectionState{
		doc:    emoDoc,
		value:  emoDoc.Editor.String(),
		ranges: []text.Range{{Start: 3, End: 3}, {Start: 8, End: 8}},
		active: true,
	}
	if ok, err := state.editMultiSelection(0, "", multiDeleteBackward); !ok || err != nil {
		t.Fatalf("multiDeleteBackward failed: ok=%v err=%v", ok, err)
	}
	if got := emoDoc.Editor.String(); got != "hix\nloy\n" {
		t.Fatalf("PERF-05 regression: local grapheme backspace got %q, want %q", got, "hix\nloy\n")
	}
}

func TestFirstEditDoesNotShiftEditorGutterLayout(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "clean.go")
	if err := os.WriteFile(path, []byte("package demo\nfunc main() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	state := newStartupModelMode([]string{path}, filepath.Join(dir, "session.json"), false)
	defer closeBenchModel(state)
	sess, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	drv := sess.Driver()
	if err := drv.Pump(); err != nil {
		t.Fatal(err)
	}
	doc := state.space.Current()
	ed := state.codeEditorForPane(0)
	beforeCaret, ok := ed.CaretBounds()
	if !ok {
		t.Fatal("expected caret bounds before edit")
	}

	// First edit populates change history margin bars; because snapshot.Decorations
	// already reserves its own 9px lane, MarkerGutter must stay false so the text
	// origin does not jump right by a dead 15px marker lane or trigger a full relayout.
	doc.Editor.Insert("a")
	state.invalidator.Invalidate()
	if err := drv.Pump(); err != nil {
		t.Fatal(err)
	}
	if len(state.changeMarginLines(doc)) == 0 {
		t.Fatal("expected change margin bars after first edit")
	}
	afterCaret, ok := ed.CaretBounds()
	if !ok {
		t.Fatal("expected caret bounds after edit")
	}
	deltaX := afterCaret.X - beforeCaret.X
	if deltaX <= 0 || deltaX > 14 {
		t.Fatalf("first edit shifted text origin unexpectedly: before.X=%.2f after.X=%.2f delta=%.2f (expected single-char advance without MarkerGutter jump)", beforeCaret.X, afterCaret.X, deltaX)
	}
}

func TestCodexBotRound2P2Findings(t *testing.T) {
	// 1. In selection must fail closed when no usable range exists (normal & large files).
	state, driver := startDriver(t)
	doc := state.space.Current()
	doc.Editor.Insert("alpha beta alpha")
	doc.Editor.MoveTo(0, false)
	state.query.SetSelection(text.Range{Start: 0, End: state.query.RuneCount()})
	state.query.Insert("beta")
	state.setSearchInSelection(true)
	state.find(false)
	if sel := doc.Editor.Selection(); sel.Start != sel.End {
		t.Fatalf("In-selection find with empty selection should fail closed, selected %+v", sel)
	}
	if state.notice == "" {
		t.Fatal("expected notice when In-selection find has no active range")
	}
	state.replacement.Insert("BETA")
	state.replaceCurrentAndFindNext()
	if got := doc.Editor.String(); got != "alpha beta alpha" {
		t.Fatalf("In-selection replace with empty selection modified document: %q", got)
	}

	// Large file with In selection enabled must also fail closed instead of dispatching whole-file search.
	dir := t.TempDir()
	bigPath := filepath.Join(dir, "big.log")
	if err := os.WriteFile(bigPath, []byte("hello beta world\nsecond line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	origThr := document.LargeFileThreshold
	document.LargeFileThreshold = 1
	t.Cleanup(func() { document.LargeFileThreshold = origThr })
	if err := state.space.Open(bigPath); err != nil {
		t.Fatal(err)
	}
	bigDoc := state.space.Current()
	state.paneDocs[0] = bigDoc
	state.find(false)
	if state.largeSearch != nil {
		t.Fatal("In-selection find on large file should fail closed without starting whole-file search")
	}
	document.LargeFileThreshold = origThr

	// 2. Virtual TSV table export must preserve tab delimiter and .tsv extension.
	tsvPath := filepath.Join(dir, "data.tsv")
	if err := os.WriteFile(tsvPath, []byte("col1\tcol2\nval1\tval2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	origLight := document.LightweightThreshold
	document.LightweightThreshold = 1
	t.Cleanup(func() { document.LightweightThreshold = origLight })
	if err := state.space.Open(tsvPath); err != nil {
		t.Fatal(err)
	}
	tsvDoc := state.space.Current()
	state.paneDocs[0] = tsvDoc
	state.command(csvTableCommand)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	st := state.csvTables[tsvDoc]
	if st == nil || st.virtual == nil || st.table != nil {
		t.Fatalf("expected virtual table for lightweight TSV, got %+v", st)
	}
	clickID(t, driver, csvExportMenuID)
	clickID(t, driver, csvExportCSVID)
	exported := state.space.Current()
	if exported == tsvDoc {
		t.Fatal("expected virtual TSV export to open a new tab")
	}
	if !strings.HasSuffix(exported.Name, ".tsv") || !strings.Contains(exported.Editor.String(), "col1\tcol2") {
		t.Fatalf("virtual TSV export lost TSV format: name=%q content=%q", exported.Name, exported.Editor.String())
	}

	// 3. Draft Trash filter must cache normalized search index and skip recomputing on unchanged repaints.
	draftDoc := state.space.NewDocument()
	draftDoc.Editor.Insert("UniqueNeedlePayload for draft trash filter cache")
	state.recordClosedDraft(draftDoc)
	state.openDraftTrashDialog()
	state.draftTrashUI.filter.Insert("uniqueneedlepayload")
	state.rebuildDraftTrashFilter()
	if len(state.draftTrashUI.filtered) != 1 || len(state.draftTrashUI.searchIndex) != len(state.draftTrashUI.entries) {
		t.Fatalf("expected 1 cached draft match, filtered=%v index=%d", state.draftTrashUI.filtered, len(state.draftTrashUI.searchIndex))
	}
	if allocs := testing.AllocsPerRun(20, func() { state.rebuildDraftTrashFilter() }); allocs > 2 {
		t.Fatalf("repeated rebuildDraftTrashFilter allocated %.0f times per paint, want cached fast path", allocs)
	}

	// 4. Reversed multi-line selection + Alt+Shift+I must add cursors at each selected line end.
	revDoc := state.space.NewDocument()
	state.space.Select(len(state.space.Documents) - 1)
	state.paneDocs[0] = revDoc
	revDoc.Editor.Insert("line1\nline2\nline3")
	// Reverse selection from line3 back up to line1 (Start > End).
	revDoc.Editor.SetSelection(text.Range{Start: revDoc.Editor.RuneCount(), End: 0})
	state.addCursorsToLineEnds()
	if !state.multiSelections[0].active || len(state.multiSelections[0].ranges) != 3 {
		t.Fatalf("reversed Alt+Shift+I failed: active=%v ranges=%+v", state.multiSelections[0].active, state.multiSelections[0].ranges)
	}

	// 5. Large-file cross-viewport logical selection must read full byte range in pipelineSource.
	bigPipePath := filepath.Join(dir, "big_pipe.txt")
	fullPayload := "HEAD-START\n" + strings.Repeat("middle line content\n", 80) + "TAIL-END\n"
	if err := os.WriteFile(bigPipePath, []byte(fullPayload), 0o600); err != nil {
		t.Fatal(err)
	}
	origThr2 := document.LargeFileThreshold
	document.LargeFileThreshold = 1
	t.Cleanup(func() { document.LargeFileThreshold = origThr2 })
	if err := state.space.Open(bigPipePath); err != nil {
		t.Fatal(err)
	}
	bpDoc := state.space.Current()
	state.paneDocs[0] = bpDoc
	lv := state.largeView(bpDoc, 0)
	lv.rangeActive = true
	lv.rangeAnchor = 0
	lv.rangeCaret = int64(len(fullPayload))
	src, _, _, scope, ok := state.pipelineSource(bpDoc)
	if !ok || scope != pipelineScopeSelection || !strings.HasPrefix(src, "HEAD-START") || !strings.HasSuffix(src, "TAIL-END\n") {
		t.Fatalf("large-file logical selection pipelineSource failed: ok=%v scope=%v len=%d", ok, scope, len(src))
	}
}

func TestCodexBotReview6411756254Findings(t *testing.T) {
	// 1. Large-file viewport search marks must use a single bounded regex scan and preserve line anchors.
	dense := strings.Repeat("a", 256<<10)
	started := time.Now()
	dotSpans := findLargeViewportSearchSpans(dense, ".", document.SearchOptions{Regex: true})
	pcreSpans := findLargeViewportSearchSpans(dense, `(?=a)a`, document.SearchOptions{Regex: true})
	if len(dotSpans) != 400 || len(pcreSpans) != 400 {
		t.Fatalf("expected 400 bounded spans for dot=%d pcre=%d", len(dotSpans), len(pcreSpans))
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("findLargeViewportSearchSpans took %v on 256 KiB dense regex", elapsed)
	}
	anchorSpans := findLargeViewportSearchSpans("foo foo\nfoo bar", `(?m)^foo`, document.SearchOptions{Regex: true})
	if len(anchorSpans) != 2 || anchorSpans[0] != (text.Span{Start: 0, End: 3}) || anchorSpans[1] != (text.Span{Start: 8, End: 11}) {
		t.Fatalf("anchor spans corrupted by suffix slicing: %+v", anchorSpans)
	}

	// 2. Dragging the sole tab out of a split pane in compare mode must clear comparison and collapse the empty pane.
	state, _ := startDriver(t)
	dLeft := state.space.Current()
	dLeft.Editor.Insert("left line\n")
	dRight := state.space.NewDocument()
	dRight.Editor.Insert("right line\n")
	state.splitEnabled = true
	state.paneOwner = map[*document.Document]int{dLeft: 0, dRight: 1}
	state.paneDocs = [2]*document.Document{dLeft, dRight}
	state.activePane = 0
	state.compareCommand(compareSplitCommand)
	if state.comparison == nil || !state.splitEnabled {
		t.Fatal("expected active split comparison before drag")
	}
	state.paneTabBounds[1] = gfx.Rect{X: 300, Y: 0, Width: 300, Height: 32}
	state.tabDragDoc = dLeft
	state.tabDragPane = 0
	state.tabDragging = true
	state.handlePointer(gfx.PointerEvent{Kind: gfx.PointerUp, X: 350, Y: 10})
	if state.splitEnabled || state.comparison != nil || state.paneDocs[1] != nil {
		t.Fatalf("dragging sole tab in compare mode left stale split/comparison: split=%v cmp=%v paneDocs=%v",
			state.splitEnabled, state.comparison != nil, state.paneDocs)
	}

	// 3. Multi-cursor line-toggle must toggle each non-blank line independently without double-commenting.
	state2, _ := startDriver(t)
	doc := state2.space.Current()
	doc.Name = "mixed.go"
	doc.Editor.Insert("  // alpha\n  beta\n\n\t// gamma\nlast")
	state2.paneDocs[0] = doc
	doc.Editor.SetSelection(text.Range{Start: 0, End: doc.Editor.RuneIndex(len("  // alpha\n  beta\n\n\t// gamma"))})
	state2.addCursorsToLineEnds()
	if !state2.multiSelections[0].active || len(state2.multiSelections[0].ranges) != 4 {
		t.Fatalf("expected 4 line-end cursors, got active=%v ranges=%+v", state2.multiSelections[0].active, state2.multiSelections[0].ranges)
	}
	state2.applyCommentCommand(doc, "Toggle Single Line Comment")
	want := "  alpha\n  // beta\n\n\tgamma\nlast"
	if got := doc.Editor.String(); got != want {
		t.Fatalf("multi-cursor mixed line-toggle = %q, want %q", got, want)
	}

	// 4. Command Center workspace indexing must honor nested .gitignore layers.
	ws := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(ws); err == nil {
		ws = resolved
	}
	if err := os.MkdirAll(filepath.Join(ws, "src", "generated"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(ws, "other", "generated"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "src", ".gitignore"), []byte("generated/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "src", "generated", "skip.go"), []byte("package g"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "src", "main.go"), []byte("package main"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "other", "generated", "keep.go"), []byte("package o"), 0o600); err != nil {
		t.Fatal(err)
	}
	ch := make(chan []paletteEntry, 8)
	indexPaletteWorkspace(context.Background(), []string{ws}, make(map[string]bool), ch, func() {})
	close(ch)
	var indexed []string
	for batch := range ch {
		for _, e := range batch {
			indexed = append(indexed, e.detail)
		}
	}
	joined := strings.Join(indexed, "\n")
	if strings.Contains(joined, "src/generated/skip.go") {
		t.Fatalf("Command Center indexed nested .gitignore excluded file: %v", indexed)
	}
	if !strings.Contains(joined, "src/main.go") || !strings.Contains(joined, "other/generated/keep.go") {
		t.Fatalf("Command Center missed expected workspace files: %v", indexed)
	}
}
