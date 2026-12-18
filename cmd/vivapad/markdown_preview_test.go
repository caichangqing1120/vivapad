package main

import (
	"math"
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
