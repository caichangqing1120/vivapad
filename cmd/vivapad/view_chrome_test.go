package main

import (
	"reflect"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

func TestToolbarLeftBilingualTooltipsAndNoStatusPollution(t *testing.T) {
	for _, tc := range []struct {
		name      string
		chineseUI bool
		id        gfx.ID
		wantLabel string
	}{
		{"en-new", false, newID, "New"},
		{"zh-new", true, newID, "新建"},
		{"en-find", false, searchID, "Find"},
		{"zh-find", true, searchID, "查找"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state, driver := startDriver(t)
			state.chineseUI = tc.chineseUI
			if err := driver.Resize(1280, 800); err != nil {
				t.Fatal(err)
			}
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			var target gfx.Rect
			for _, h := range driver.Snapshot().Hits {
				if h.ID == tc.id {
					target = h.Bounds
					break
				}
			}
			if target.Width == 0 {
				t.Fatalf("missing toolbar button %v", tc.id)
			}
			if err := driver.Move(target.X+target.Width/2, target.Y+target.Height/2); err != nil {
				t.Fatal(err)
			}
			snap := driver.Snapshot()
			foundTooltip := false
			for _, label := range snap.Texts {
				if label.Value == tc.wantLabel {
					// Tooltip sits directly below the toolbar (y < 140), NOT in the bottom status bar (y > 760).
					if label.Bounds.Y > 700 {
						t.Fatalf("toolbar hover polluted bottom status bar with %q at Y=%v", label.Value, label.Bounds.Y)
					}
					if label.Bounds.X < 8 {
						t.Fatalf("toolbar tooltip clipped left edge: bounds=%+v", label.Bounds)
					}
					foundTooltip = true
				}
			}
			if !foundTooltip {
				t.Fatalf("missing floating bilingual tooltip %q on toolbar hover", tc.wantLabel)
			}
			if problems := headless.CheckLayout(snap); len(problems) != 0 {
				t.Fatalf("toolbar tooltip layout issues: %+v", problems)
			}
		})
	}
}

func TestToolbarDeduplicatesCSVAndOutlineIcons(t *testing.T) {
	if reflect.DeepEqual(csvTableIcon, codeIcon) {
		t.Fatal("csvTableIcon must not reuse codeIcon")
	}
	if reflect.DeepEqual(outlineTreeIcon, codeIcon) {
		t.Fatal("outlineTreeIcon must not reuse codeIcon")
	}
	if reflect.DeepEqual(csvTableIcon, outlineTreeIcon) {
		t.Fatal("csvTableIcon and outlineTreeIcon must be visually distinct")
	}

	state, driver := startDriver(t)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	doc := state.space.Current()
	doc.Name = "data.csv"
	doc.Editor.Insert("a,b\n1,2\n")
	state.languages[doc] = ".csv"
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !snapshotHasHit(driver.Snapshot(), toolbarContextModeID) {
		t.Fatal("expected CSV table toggle on toolbar")
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("CSV toolbar layout issues: %+v", problems)
	}

	doc.Name = "config.json"
	state.languages[doc] = ".json"
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !snapshotHasHit(driver.Snapshot(), toolbarContextModeID) {
		t.Fatal("expected Outline toggle on toolbar")
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("Outline toolbar layout issues: %+v", problems)
	}
}
