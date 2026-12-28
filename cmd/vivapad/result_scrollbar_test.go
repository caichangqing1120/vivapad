package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"vivapad/internal/preferences"
)

func TestResultPaneScrollbar(t *testing.T) {
	state := newModel()
	doc := state.space.Current()
	doc.Editor.Insert(strings.Repeat("INFO request accepted\nERROR request timed out\n", 1001))
	state.query.Insert("request")
	state.findAllCurrent()
	session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	driver := session.Driver()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	layout := func(name string) {
		t.Helper()
		if issues := headless.CheckLayout(session.Snapshot()); len(issues) > 0 {
			t.Fatalf("%s layout: %+v", name, issues)
		}
		if dir := os.Getenv("VIVAPAD_SCROLLBAR_SHOTS"); dir != "" {
			check(os.MkdirAll(dir, 0o755))
			check(session.Screenshot(filepath.Join(dir, "results-"+name+".png")))
		}
	}

	state.themeChoice = preferences.ClassicLight
	check(session.Resize(1280, 800))
	clickID(t, driver, state.resultRowID(0))
	selection, scroll := doc.Editor.Selection(), state.codeEditor().ScrollY()
	bar := scrollbarBounds(t, session, resultsScrollbarID)
	row := mustHitBounds(t, driver, state.resultRowID(0))
	if row.X+row.Width > bar.X || bar.Y < row.Y {
		t.Fatalf("scrollbar overlaps result content: row=%v bar=%v", row, bar)
	}
	layout("plain")
	x, bottom := bar.X+bar.Width/2, bar.Y+bar.Height-1
	check(driver.Press(x, bar.Y+6, gfx.PointerButtonPrimary))
	check(driver.Move(x, bar.Y+bar.Height/2))
	if state.resultOffset < 800 || state.resultOffset > 1200 {
		t.Fatalf("middle of 2000 results: offset=%d", state.resultOffset)
	}
	check(driver.Move(x-40, bottom))
	check(driver.Release(x-40, bottom, gfx.PointerButtonPrimary))
	if state.resultOffset != 2000-state.resultVisible || !snapshotHasHit(driver.Snapshot(), state.resultRowID(1999)) {
		t.Fatalf("drag missed last result: offset=%d", state.resultOffset)
	}
	if state.resultSelected != 0 || doc.Editor.Selection() != selection || state.codeEditor().ScrollY() != scroll {
		t.Fatal("drag changed the selection or scrolled the document")
	}
	check(driver.Scroll(gfx.ScrollEvent{X: x, Y: bottom, DeltaY: -120}))
	if state.resultOffset != 2000-state.resultVisible-1 {
		t.Fatal("wheel over scrollbar did not scroll results")
	}
	check(driver.Key(gfx.KeyDown, 0))
	if state.resultSelected != 1 || state.resultOffset != 1 {
		t.Fatalf("lost keyboard navigation: selection=%d offset=%d", state.resultSelected, state.resultOffset)
	}

	state.themeChoice = preferences.ModernDark
	check(session.Resize(960, 640))
	clickID(t, driver, resultsFilterID)
	check(driver.Type("ERROR"))
	bar = scrollbarBounds(t, session, resultsScrollbarID)
	x, bottom = bar.X+bar.Width/2, bar.Y+bar.Height-1
	check(driver.Click(x, bottom))
	if state.resultOffset != 1000-state.resultVisible || !snapshotHasHit(driver.Snapshot(), state.resultRowID(1999)) {
		t.Fatalf("track click ignored filter: offset=%d", state.resultOffset)
	}
	layout("filtered")
	clickID(t, driver, resultsGroupToggleID)
	check(driver.Click(x, bottom))
	if state.resultOffset != 1001-state.resultVisible {
		t.Fatalf("group header missing from scroll range: offset=%d", state.resultOffset)
	}
	check(driver.Click(x, bar.Y+2))
	layout("grouped")
	clickID(t, driver, resultsGroupHeaderScope.At(0))
	check(driver.Pump())
	if state.resultOffset != 0 || snapshotHasHit(driver.Snapshot(), resultsScrollbarID) {
		t.Fatal("collapsed group still scrolls")
	}
	layout("collapsed")
}

func TestResultPaneScrollbarIgnoresUnrelatedDrags(t *testing.T) {
	for _, button := range []gfx.PointerButton{gfx.PointerButtonPrimary, gfx.PointerButtonSecondary} {
		state, driver := startDriver(t)
		state.space.Current().Editor.Insert(strings.Repeat("cat dog\n", 100))
		state.query.Insert("cat")
		state.findAllCurrent()
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		bar := mustHitBounds(t, driver, resultsScrollbarID)
		x, bottom := bar.X+bar.Width/2, bar.Y+bar.Height-1
		if err := driver.Press(x, bar.Y+6, button); err != nil {
			t.Fatal(err)
		}
		if button == gfx.PointerButtonPrimary {
			// A replacement result set must not inherit the old thumb drag.
			state.query.Insert(" dog")
			state.findAllCurrent()
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
		}
		if err := driver.Move(x, bottom); err != nil {
			t.Fatal(err)
		}
		if err := driver.Release(x, bottom, button); err != nil {
			t.Fatal(err)
		}
		if state.resultOffset != 0 {
			t.Errorf("button %v scrolled unrelated results to %d", button, state.resultOffset)
		}
	}
}
