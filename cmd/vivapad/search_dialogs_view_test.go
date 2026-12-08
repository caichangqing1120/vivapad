package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
)

func TestSearchCollapsibleFindAndExpandedReplace(t *testing.T) {
	state, driver := startDriver(t)
	state.space.Current().Editor.Insert("alpha beta alpha\n")

	// Primary+F opens compact single-line Find mode (Replace row collapsed).
	if _, err := driver.ShortcutChord(primary(), 'f'); err != nil {
		t.Fatal(err)
	}
	if !state.searchOpen || !state.searchReplaceCollapsed() {
		t.Fatalf("Primary+F state: open=%t collapsed=%t", state.searchOpen, state.searchReplaceCollapsed())
	}
	collapsedH := state.searchPanelHeight()
	if collapsedH != searchHeight-searchReplaceRowHeight {
		t.Fatalf("collapsed searchPanelHeight = %v, want %v", collapsedH, searchHeight-searchReplaceRowHeight)
	}
	snap := driver.Snapshot()
	if !snapshotHasHit(snap, searchToggleReplaceID) || !snapshotHasHit(snap, queryID) || !snapshotHasHit(snap, findNextID) {
		t.Fatal("collapsed Find bar missing core Find controls")
	}
	if snapshotHasHit(snap, replacementID) || snapshotHasHit(snap, replaceID) || snapshotHasHit(snap, replaceAllID) {
		t.Fatal("collapsed Find bar should hide Replace controls")
	}

	// Verify multi-size layout in both EN and ZH while collapsed and with Regex enabled.
	for _, chinese := range []bool{false, true} {
		state.chineseUI = chinese
		for _, regex := range []bool{false, true} {
			state.searchOptions.Regex = regex
			for _, sz := range []struct{ w, h int }{{1280, 800}, {640, 400}} {
				if err := driver.Resize(sz.w, sz.h); err != nil {
					t.Fatal(err)
				}
				pumpSearchUI(t, state, driver)
				if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
					t.Fatalf("collapsed find bar layout zh=%t regex=%t %dx%d: %+v", chinese, regex, sz.w, sz.h, problems)
				}
			}
		}
	}

	state.chineseUI = false
	state.searchOptions.Regex = false
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	pumpSearchUI(t, state, driver)

	// Clicking toggle chevron expands Replace row.
	clickID(t, driver, searchToggleReplaceID)
	if state.searchReplaceCollapsed() {
		t.Fatal("clicking searchToggleReplaceID did not expand Replace row")
	}
	if state.searchPanelHeight() != searchHeight {
		t.Fatalf("expanded searchPanelHeight = %v, want %v", state.searchPanelHeight(), searchHeight)
	}
	snap = driver.Snapshot()
	if !snapshotHasHit(snap, replacementID) || !snapshotHasHit(snap, replaceID) || !snapshotHasHit(snap, replaceAllID) {
		t.Fatal("expanded Find bar missing Replace controls")
	}
	if problems := headless.CheckLayout(snap); len(problems) != 0 {
		t.Fatalf("expanded search bar layout: %+v", problems)
	}

	// Clicking toggle chevron again collapses it back.
	clickID(t, driver, searchToggleReplaceID)
	if !state.searchReplaceCollapsed() {
		t.Fatal("second toggle did not collapse Replace row")
	}

	// Primary+H opens directly in expanded Replace mode.
	state.searchOpen = false
	pumpSearchUI(t, state, driver)
	if _, err := driver.ShortcutChord(primary(), 'h'); err != nil {
		t.Fatal(err)
	}
	if !state.searchOpen || state.searchReplaceCollapsed() {
		t.Fatalf("Primary+H state: open=%t collapsed=%t", state.searchOpen, state.searchReplaceCollapsed())
	}
	if !snapshotHasHit(driver.Snapshot(), replacementID) {
		t.Fatal("Primary+H did not expose replacement input")
	}
}

func TestFindInFilesModelessAndLineScopedPCRE(t *testing.T) {
	dir := t.TempDir()
	samplePath := filepath.Join(dir, "sample.txt")
	if err := os.WriteFile(samplePath, []byte("foo123\nbar456\nfoo789\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	state, driver := startDriver(t)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	doc := state.space.Current()
	doc.Editor.Insert(strings.Repeat("line of text in main editor\n", 120))
	state.command("Find in Files...")
	state.filesRoot = text.NewEditor(".")
	pumpSearchUI(t, state, driver)

	snap := driver.Snapshot()
	if snapshotHasHit(snap, filesBackdropID) {
		t.Fatal("Find in Files should be modeless and must not paint fullscreen filesBackdropID")
	}
	if !snapshotHasHit(snap, filesSheetID) {
		t.Fatal("Find in Files floating sheet hit missing")
	}
	for _, sz := range []struct{ w, h int }{{1280, 800}, {640, 400}} {
		if err := driver.Resize(sz.w, sz.h); err != nil {
			t.Fatal(err)
		}
		pumpSearchUI(t, state, driver)
		if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
			t.Fatalf("modeless Find in Files layout %dx%d: %+v", sz.w, sz.h, problems)
		}
	}

	// Resize back to 1280x800 where sheet is anchored on the right and left editor is exposed.
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	pumpSearchUI(t, state, driver)

	// Scroll main editor on exposed left side while Find in Files remains open!
	ed := state.codeEditor()
	ed.SetScrollY(0)
	pumpSearchUI(t, state, driver)
	beforeScroll := ed.ScrollY()
	if err := driver.Scroll(gfx.ScrollEvent{X: 160, Y: 260, DeltaY: 120}); err != nil {
		t.Fatal(err)
	}
	if !state.filesDialogOpen {
		t.Fatal("scrolling editor closed modeless Find in Files dialog")
	}
	if ed.ScrollY() <= beforeScroll {
		t.Fatalf("main editor did not scroll while Find in Files was open: before=%v after=%v", beforeScroll, ed.ScrollY())
	}

	// Click exposed left editor area -> editor receives click/focus while Find in Files stays open!
	if err := driver.Click(160, 260); err != nil {
		t.Fatal(err)
	}
	if !state.filesDialogOpen {
		t.Fatal("clicking editor closed modeless Find in Files dialog")
	}
	if driver.Snapshot().Focused != editorID {
		t.Fatalf("focused = %v, want editorID after clicking exposed editor", driver.Snapshot().Focused)
	}

	// Execute line-scoped PCRE search via Find in Files dialog and verify matches!
	state.filesRoot = text.NewEditor(dir)
	state.filesPattern = text.NewEditor("*.txt")
	state.searchOptions.Regex = true
	state.query = text.NewEditor(`(?<=foo)\d+`)
	pumpSearchUI(t, state, driver)
	if !searchUIContains(driver, "PCRE") {
		t.Fatal("Find in Files did not display PCRE badge for line-scoped PCRE")
	}
	clickID(t, driver, filesSearchID)
	waitMonitorState(t, driver, func() bool { return !state.filesSearching })
	if state.filesMessage != "" || len(state.fileResults.Matches) != 2 {
		t.Fatalf("line-scoped PCRE Find in Files: msg=%q matches=%d, want 2", state.filesMessage, len(state.fileResults.Matches))
	}
}

func TestSearchDialogsKeepHitIDsIntact(t *testing.T) {
	if filesSheetID.IsZero() || searchToggleReplaceID.IsZero() {
		t.Fatal("expected non-zero hit IDs")
	}
	_ = gfx.Rect{}
}

func TestFindInFilesModelessEditorTypeCopyPasteAndSearch(t *testing.T) {
	dir := t.TempDir()
	targetFile := filepath.Join(dir, "code.go")
	if err := os.WriteFile(targetFile, []byte("package main\n// unique_token_42\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	state, driver := startDriver(t)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	doc := state.space.Current()
	doc.Editor.Insert("seed\n")

	// 1. Open Find in Files and verify it is truly modeless on Layer 2.
	state.command("Find in Files...")
	state.filesRoot = text.NewEditor(dir)
	state.filesPattern = text.NewEditor("*.go")
	pumpSearchUI(t, state, driver)

	if state.hasBlockingModal() || state.editorCommandFocusBlocked() || state.blocksFileDrop() || state.blocksShortcuts() {
		t.Fatal("Find in Files must not activate any blocking modal gate")
	}
	var canvas gfx.Canvas
	state.paintFilesDialog(&canvas, gfx.Size{Width: 1280, Height: 800})
	for _, h := range canvas.Hits() {
		if h.ID == filesSheetID && h.Layer != 2 {
			t.Fatalf("filesSheetID layer = %d, want 2", h.Layer)
		}
	}

	// 2. Click exposed main editor while Find in Files stays open, type text, select and Cmd/Ctrl+C copy!
	if err := driver.Click(160, 260); err != nil {
		t.Fatal(err)
	}
	if !state.filesDialogOpen || driver.Snapshot().Focused != editorID {
		t.Fatalf("expected editorID focus with Find in Files open: open=%t focused=%v", state.filesDialogOpen, driver.Snapshot().Focused)
	}
	if err := driver.SelectText(0, doc.Editor.RuneCount()); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("unique_token_42"); err != nil {
		t.Fatalf("driver.Type on editorID while Find in Files open failed: %v", err)
	}
	if doc.Editor.String() != "unique_token_42" {
		t.Fatalf("editor content = %q, want %q", doc.Editor.String(), "unique_token_42")
	}
	if err := driver.SelectText(0, doc.Editor.RuneCount()); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primary(), 'c'); err != nil {
		t.Fatalf("Cmd/Ctrl+C in editor failed: %v", err)
	}
	if got := driver.Clipboard(); got != "unique_token_42" {
		t.Fatalf("clipboard after Cmd/Ctrl+C = %q, want %q", got, "unique_token_42")
	}

	// Right-click on main editor works while Find in Files is open, and Escape dismisses context menu first.
	if err := driver.ClickButton(160, 260, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if !state.editorContext.state.IsOpen() {
		t.Fatal("expected right-click context menu on editor to open while Find in Files is open")
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.editorContext.state.IsOpen() || !state.filesDialogOpen {
		t.Fatalf("first Escape should close context menu only: ctx=%t files=%t", state.editorContext.state.IsOpen(), state.filesDialogOpen)
	}

	// 3. Click queryID inside Find in Files, paste via Cmd/Ctrl+V, toggle Alt+C/W/R, and press Enter to search!
	clickID(t, driver, queryID)
	if state.query.RuneCount() > 0 {
		if err := driver.SelectText(0, state.query.RuneCount()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := driver.ShortcutChord(primary(), 'v'); err != nil {
		t.Fatalf("Cmd/Ctrl+V in files queryID failed: %v", err)
	}
	if state.query.String() != "unique_token_42" {
		t.Fatalf("pasted query = %q, want %q", state.query.String(), "unique_token_42")
	}

	beforeCase := state.searchOptions.MatchCase
	if _, err := driver.ShortcutChord(gfx.ModifierAlt, 'c'); err != nil {
		t.Fatal(err)
	}
	if state.searchOptions.MatchCase == beforeCase {
		t.Fatal("Alt+C did not toggle MatchCase inside Find in Files")
	}
	state.searchOptions.MatchCase = false

	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	waitMonitorState(t, driver, func() bool { return !state.filesSearching })
	if !state.resultsOpen || len(state.fileResults.Matches) != 1 {
		t.Fatalf("Find in Files search after paste: open=%t matches=%d msg=%q", state.resultsOpen, len(state.fileResults.Matches), state.filesMessage)
	}

	// 4. Re-open Find in Files while results dock is visible and verify typing into resultsFilterID works!
	state.command("Find in Files...")
	pumpSearchUI(t, state, driver)
	clickID(t, driver, resultsFilterID)
	if err := driver.Type("code"); err != nil {
		t.Fatalf("typing into resultsFilterID while Find in Files open failed: %v", err)
	}
	if state.ensureResultsFilter().String() != "code" {
		t.Fatalf("resultsFilter = %q, want %q", state.ensureResultsFilter().String(), "code")
	}

	// Escape closes Find in Files cleanly.
	clickID(t, driver, queryID)
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.filesDialogOpen {
		t.Fatal("Escape did not close Find in Files")
	}
}

func TestSearchCollapseReplaceRowRestoresQueryFocusAndClosesReplaceHistory(t *testing.T) {
	state, driver := startDriver(t)
	state.recordReplaceHistory("old_replacement")

	if _, err := driver.ShortcutChord(primary(), 'h'); err != nil {
		t.Fatal(err)
	}
	if !state.searchOpen || state.searchReplaceCollapsed() {
		t.Fatalf("expected expanded Replace bar: open=%t collapsed=%t", state.searchOpen, state.searchReplaceCollapsed())
	}

	// 1. Focus replacementID and click collapse chevron -> focus must move safely to queryID.
	clickID(t, driver, replacementID)
	if driver.Snapshot().Focused != replacementID {
		t.Fatalf("focused = %v, want replacementID", driver.Snapshot().Focused)
	}
	clickID(t, driver, searchToggleReplaceID)
	if !state.searchReplaceCollapsed() {
		t.Fatal("expected Replace row to collapse")
	}
	if driver.Snapshot().Focused != queryID {
		t.Fatalf("focused after collapsing Replace row from replacementID = %v, want queryID", driver.Snapshot().Focused)
	}

	// 2. Verify collapsing Replace row via toggle click also closes searchPopoverReplaceHistory.
	state.setSearchReplaceCollapsed(false)
	state.searchAssist.popover = searchPopoverReplaceHistory
	var canvas gfx.Canvas
	canvas.BeginEventPass(searchToggleReplaceID, gfx.ClickInfo{})
	state.paintSearch(&canvas, 1280, 96)
	canvas.EndEventPass()
	if !state.searchReplaceCollapsed() || state.searchAssist.popover != searchPopoverNone {
		t.Fatalf("collapse toggle did not clear searchPopoverReplaceHistory: collapsed=%t popover=%v",
			state.searchReplaceCollapsed(), state.searchAssist.popover)
	}

	// 3. Switching from expanded Replace (with Replace History open) to collapsed Find via Primary+F also clears popover.
	state.setSearchReplaceCollapsed(false)
	pumpSearchUI(t, state, driver)
	clickID(t, driver, replaceHistoryBtnID)
	if state.searchAssist.popover != searchPopoverReplaceHistory {
		t.Fatalf("popover = %v, want searchPopoverReplaceHistory", state.searchAssist.popover)
	}
	if _, err := driver.ShortcutChord(primary(), 'f'); err != nil {
		t.Fatal(err)
	}
	pumpSearchUI(t, state, driver)
	if !state.searchReplaceCollapsed() || state.searchAssist.popover != searchPopoverNone {
		t.Fatalf("Primary+F collapse kept Replace History popover open: collapsed=%t popover=%v",
			state.searchReplaceCollapsed(), state.searchAssist.popover)
	}
}
