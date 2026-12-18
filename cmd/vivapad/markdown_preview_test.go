package main

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

func TestMarkdownPreviewDividerDragAndResize(t *testing.T) {
	state := newModel()
	doc := state.space.Current()
	doc.Name = "guide.md"
	doc.Editor.Insert("# Guide\n\nDrag the divider to resize the preview.")
	state.command("Document List")
	state.documentMapVisible = true
	state.splitRatio = 0.4
	session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	driver := session.Driver()
	clickID(t, driver, toolbarContextModeID)

	// Use the actual space between the two side panels, not the window width.
	editor := mustHitBounds(t, driver, editorID)
	preview := mustHitBounds(t, driver, markdownPreviewID)
	width := preview.Right() - editor.X
	x, y := editor.X+width/2, preview.Y+preview.Height/2
	if err := driver.Move(x, y); err != nil {
		t.Fatal(err)
	}
	snap := driver.Snapshot()
	if snap.Cursor != app.CursorResizeHorizontal {
		t.Fatalf("cursor over Markdown divider = %v, want horizontal resize", snap.Cursor)
	}
	dividerID := snap.Hovered
	var dividerHit gfx.Hit
	for i := len(snap.Hits) - 1; i >= 0; i-- {
		if snap.Hits[i].ID == dividerID {
			dividerHit = snap.Hits[i]
			break
		}
	}
	if dividerHit.Role != gfx.RoleSlider {
		t.Fatalf("Markdown divider role = %v, want slider", dividerHit.Role)
	}
	checkSplit := func(want float32) {
		t.Helper()
		snap := driver.Snapshot()
		left := mustFindHit(t, snap, editorID).Bounds
		right := mustFindHit(t, snap, markdownPreviewID).Bounds
		divider := dividerHit.Bounds
		for i := len(snap.Hits) - 1; i >= 0; i-- {
			if snap.Hits[i].ID == dividerID {
				divider = snap.Hits[i].Bounds
				break
			}
		}
		center := divider.X + divider.Width/2
		if math.Abs(float64(center-want)) > 1 || left.Right() > divider.X+1 || right.X < divider.Right()-1 {
			t.Fatalf("want divider at %g between editor and preview, got %+v / %+v / %+v", want, left, divider, right)
		}
		assertZeroLayoutProblems(t, session, "Markdown preview")
	}
	checkSplit(x)
	if err := driver.Press(x, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	for _, target := range []float32{x - width/8, x + width/8} {
		if err := driver.Move(target, y); err != nil {
			t.Fatal(err)
		}
		checkSplit(target)
	}
	if err := driver.Release(x+width/8, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(x, y); err != nil {
		t.Fatal(err)
	}
	checkSplit(x + width/8)
	if err := driver.Resize(1024, 680); err != nil {
		t.Fatal(err)
	}
	left := mustHitBounds(t, driver, editorID).X
	right := mustHitBounds(t, driver, markdownPreviewID).Right()
	resized := left + (right-left)*0.625
	checkSplit(resized)
	if err := driver.Key(gfx.KeyLeft, 0); err != nil {
		t.Fatal(err)
	}
	checkSplit(resized - 16)
	clickID(t, driver, markdownPreviewOnlyID)
	full := mustHitBounds(t, driver, markdownPreviewID)
	if full.X != left || full.Right() != right || snapshotHasHit(driver.Snapshot(), dividerID) {
		t.Fatalf("preview only should fill the space between docks and hide the divider: %+v", full)
	}
	clickID(t, driver, markdownPreviewOnlyID)
	checkSplit(resized - 16)
	if state.splitEnabled || state.splitRatio != 0.4 {
		t.Fatalf("Markdown resize changed editor split: enabled=%v ratio=%g", state.splitEnabled, state.splitRatio)
	}
}

func TestMarkdownPreviewSplitAndClose(t *testing.T) {
	state, driver := startDriver(t)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	doc := state.space.Current()
	doc.Editor.Insert("# Heading\n\nSome **bold** text.\n\n- bullet one\n\n> quote note\n\n```go\nreturn\n```\n\n| A | B |\n| - | - |\n| 1 | 2 |\n")
	state.languages[doc] = ".md"

	state.command(markdownPreviewCommand)
	if !state.markdownPreviewOpen || !state.shouldShowMarkdownPreview(doc) {
		t.Fatal("expected Markdown preview active")
	}
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("markdown preview layout problems: %+v", problems)
	}

	snap := driver.Snapshot()
	found := false
	for _, h := range snap.Hits {
		if h.ID == markdownPreviewID {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("missing markdownPreviewID hit region")
	}

	state.chineseUI = true
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("markdown preview zh-CN layout problems: %+v", problems)
	}

	clickID(t, driver, markdownPreviewCloseID)
	if state.markdownPreviewOpen {
		t.Fatal("markdownPreviewCloseID did not close preview")
	}
}

func TestMarkdownPreviewOnlyHeaderRoundTrip(t *testing.T) {
	state := newModel()
	doc := state.space.Current()
	doc.Name = "README.md"
	state.languages[doc] = ".md"
	doc.Editor.Insert("# Overview\n\n| Name | Description |\n| --- | --- |\n| A | First |\n")
	session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	driver := session.Driver()
	for _, size := range []struct {
		width, height int
		chinese       bool
	}{{1280, 800, false}, {840, 580, true}} {
		state.chineseUI = size.chinese
		if err := session.Resize(size.width, size.height); err != nil {
			t.Fatal(err)
		}
		state.command(markdownPreviewCommand)
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		split := mustHitBounds(t, driver, markdownPreviewID)
		if !snapshotHasHit(driver.Snapshot(), editorID) || split.X < float32(size.width)/2 {
			t.Fatalf("preview did not open alongside the editor: %+v", split)
		}
		clickID(t, driver, markdownPreviewOnlyID)
		full := mustHitBounds(t, driver, markdownPreviewID)
		if full.X != 0 || full.Width != float32(size.width) || full.Height != split.Height || snapshotHasHit(driver.Snapshot(), editorID) {
			t.Fatalf("preview did not replace the source pane: %+v", full)
		}
		if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
			t.Fatalf("preview only at %dx%d: %+v", size.width, size.height, problems)
		}
		if err := driver.Type("hidden edit"); err != app.ErrNoTextInput {
			t.Fatalf("hidden editor accepted input: %v", err)
		}
		before := doc.Editor.String()
		if _, err := driver.ShortcutChord(primary(), 'd'); err != nil || doc.Editor.String() != before {
			t.Fatalf("duplicate line modified hidden Markdown: %v", err)
		}
		clickID(t, driver, markdownPreviewOnlyID)
		if got := mustHitBounds(t, driver, markdownPreviewID); got != split || !snapshotHasHit(driver.Snapshot(), editorID) {
			t.Fatalf("split not restored: got %+v, want %+v", got, split)
		}
		if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
			t.Fatalf("split at %dx%d: %+v", size.width, size.height, problems)
		}
		clickID(t, driver, markdownPreviewOnlyID)
		clickID(t, driver, markdownPreviewCloseID)
		if snapshotHasHit(driver.Snapshot(), markdownPreviewID) || !snapshotHasHit(driver.Snapshot(), editorID) {
			t.Fatal("closing preview only did not restore the editor")
		}
		if err := driver.Type("x"); err != nil {
			t.Fatalf("editor did not regain focus after closing: %v", err)
		}
	}
}

func TestMarkdownPreviewOnlyReading(t *testing.T) {
	state, driver := startDriver(t)
	openedURL := ""
	state.openURLFn = func(target string) error {
		openedURL = target
		return nil
	}
	doc := state.space.Current()
	state.languages[doc] = ".markdown"
	const url = "https://example.org/guide"
	paragraph := strings.Repeat("Read the rest of this paragraph before continuing. ", 6)
	source := "# Guide\n\n[Reference](" + url + ")\n\n" + strings.Repeat("## Topic\n\n"+paragraph+"\n\n", 40)
	doc.Editor.Insert(source)
	doc.Editor.MoveTo(0, false)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil || state.codeEditor().MaxScrollY() <= 0 {
		t.Fatalf("expected a scrollable source document: %v", err)
	}
	pressPaletteShortcut(t, driver, gfx.ModifierShift)
	if err := driver.Type("Markdown Preview Only"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if driver.Snapshot().Focused != markdownPreviewID || snapshotHasHit(driver.Snapshot(), editorID) {
		t.Fatal("palette command did not open and focus the full-width preview")
	}
	link := mustHitBounds(t, driver, markdownLinkScope.At(0))
	clickID(t, driver, markdownLinkScope.At(0))
	if openedURL != url {
		t.Fatalf("opened link = %q, want %q", openedURL, url)
	}
	if err := driver.Scroll(gfx.ScrollEvent{X: link.X + 2, Y: link.Y + 2, DeltaY: 120}); err != nil || state.markdownScrollY <= 0 {
		t.Fatalf("wheel over link did not scroll preview: %v", err)
	}
	if err := driver.Key(gfx.KeyHome, 0); err != nil || state.markdownScrollY != 0 {
		t.Fatalf("Home did not return to the top: %v", err)
	}
	bar := mustHitBounds(t, driver, markdownPreviewBarID)
	x, bottom := bar.X+bar.Width/2, bar.Y+bar.Height-1
	if err := driver.Press(x, bar.Y+5, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(x, bottom); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(x, bottom, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if state.markdownMaxScroll <= 0 || state.markdownScrollY != state.markdownMaxScroll {
		t.Fatalf("scrollbar did not reach bottom: %v of %v", state.markdownScrollY, state.markdownMaxScroll)
	}
	path := filepath.Join(t.TempDir(), "guide.html")
	if err := driver.QueueSaveFile(path, nil); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, markdownExportHTMLID)
	if data, err := os.ReadFile(path); err != nil || !strings.Contains(string(data), "<h1>Guide</h1>") {
		t.Fatalf("missing exported Markdown content: %v", err)
	}
	if doc.Editor.String() != source || doc.Editor.Caret() != 0 || state.codeEditor().ScrollY() != 0 {
		t.Fatal("reading the preview changed the source or its viewport")
	}
	clickID(t, driver, markdownPreviewOnlyID)
	if state.markdownScrollY != state.markdownMaxScroll {
		t.Fatalf("lost the end of the document after rewrapping: %v of %v", state.markdownScrollY, state.markdownMaxScroll)
	}
}

func TestMarkdownPreviewOnlyViewMenuAndOrdinarySplits(t *testing.T) {
	state, driver := startDriver(t)
	state.languages[state.space.Current()] = ".md"
	clickID(t, driver, menuScope.At(menuIndexView))
	index := viewCommandIndex(markdownPreviewOnlyCommand)
	revealViewMenuItem(t, driver, index)
	clickID(t, driver, menuItemScope.At(index))
	if !snapshotHasHit(driver.Snapshot(), markdownPreviewID) || snapshotHasHit(driver.Snapshot(), editorID) {
		t.Fatal("View menu did not enable preview only")
	}
	for _, command := range []string{"Split View", splitHorizontallyCommand} {
		state.command(command)
		state.command(markdownPreviewOnlyCommand)
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		snap := driver.Snapshot()
		if !snapshotHasHit(snap, editorID) || !snapshotHasHit(snap, rightEditorID) || snapshotHasHit(snap, markdownPreviewID) || state.splitHorizontal != (command == splitHorizontallyCommand) {
			t.Fatalf("preview interfered with %q", command)
		}
		state.command(command)
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if !snapshotHasHit(driver.Snapshot(), markdownPreviewID) || snapshotHasHit(driver.Snapshot(), editorID) {
			t.Fatalf("preview only did not resume after %q", command)
		}
	}
	state.command(markdownPreviewCommand)
	state.command(markdownPreviewCommand)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !snapshotHasHit(driver.Snapshot(), markdownPreviewID) || !snapshotHasHit(driver.Snapshot(), editorID) {
		t.Fatal("reopening the preview should restore the default split")
	}
}

func TestMarkdownPreviewOnlyLeavesOtherTabsEditable(t *testing.T) {
	state, driver := startDriver(t)
	plain := state.space.Current()
	plain.Name = "notes.txt"
	state.command(markdownPreviewOnlyCommand)
	if state.markdownPreviewOpen {
		t.Fatal("a non-Markdown document enabled preview")
	}
	md := state.space.NewDocument()
	md.Name = "guide.md"
	state.showInActivePane(md)
	state.command(markdownPreviewOnlyCommand)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, tabScope.At(state.tabHitIndex(plain)))
	if err := driver.Type("note"); err != nil || plain.Editor.String() != "note" {
		t.Fatalf("preview interfered with editing a plain text tab: %v", err)
	}
	clickID(t, driver, tabScope.At(state.tabHitIndex(md)))
	if driver.Snapshot().Focused != markdownPreviewID || snapshotHasHit(driver.Snapshot(), editorID) {
		t.Fatal("Markdown tab did not resume preview-only mode")
	}
}

func TestMarkdownPreviewOnlyKeepsPositionInWrappedParagraph(t *testing.T) {
	state, driver := startDriver(t)
	doc := state.space.Current()
	doc.Name = "notes.md"
	doc.Editor.Insert("# Notes\n\n" + strings.Repeat("A long paragraph with plenty of words to wrap. ", 250) + "\n")
	doc.Editor.MoveTo(0, false)
	state.command(markdownPreviewCommand)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, markdownSyncBtnID)
	body := mustHitBounds(t, driver, markdownPreviewID)
	if err := driver.Scroll(gfx.ScrollEvent{X: body.X + 40, Y: body.Y + 40, DeltaY: 1000, Precise: true}); err != nil {
		t.Fatal(err)
	}
	before := state.markdownScrollY
	clickID(t, driver, markdownPreviewOnlyID)
	if state.markdownScrollY < 200 || state.markdownScrollY >= before {
		t.Fatalf("expected to stay partway through the paragraph: %v -> %v", before, state.markdownScrollY)
	}
	clickID(t, driver, markdownPreviewOnlyID)
	if state.markdownSyncEnabled() || state.markdownScrollY < before-1 || state.markdownScrollY > before+1 {
		t.Fatalf("lost position or sync setting after round trip: %v -> %v", before, state.markdownScrollY)
	}
}
