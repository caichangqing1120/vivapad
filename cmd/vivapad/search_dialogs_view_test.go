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
