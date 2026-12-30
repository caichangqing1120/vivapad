package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

func TestEditorControlWheelZoom(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.json")
	state := newStartupModel(nil, path)
	state.forceSmoothWheel = true
	doc := state.space.Current()
	doc.Editor.Insert(strings.Repeat("VivaPad   ·   Ctrl + Mouse Wheel   ·   缩放字号\n", 150))
	doc.Editor.MoveTo(0, false)
	session := openUXSession(t, state, 800, 600)
	driver := session.Driver()
	clickID(t, driver, editorID)
	point := moveToHitCenter(t, driver, editorID)
	ed := state.codeEditorForPane(0)
	ed.SetScrollY(200)
	before, selection := ed.ScrollY(), doc.Editor.Selection()
	for _, step := range []struct {
		delta float32
		want  int
	}{{-48, 14}, {48, 13}} {
		if err := driver.Scroll(gfx.ScrollEvent{X: point.X, Y: point.Y, DeltaY: step.delta, Modifiers: gfx.ModifierControl}); err != nil {
			t.Fatal(err)
		}
		if state.fontSize != step.want || ed.ScrollY() != before || state.wheelSmooth[0].Active() || doc.Editor.Selection() != selection {
			t.Fatalf("delta %g: size=%d, want %d, scroll=%g, want %g, selection=%v", step.delta, state.fontSize, step.want, ed.ScrollY(), before, doc.Editor.Selection())
		}
		if got := newStartupModel(nil, path).fontSize; got != step.want {
			t.Fatalf("restored font size = %d, want %d", got, step.want)
		}
		if issues := headless.CheckLayout(driver.Snapshot()); len(issues) != 0 {
			t.Fatalf("layout: %+v", issues)
		}
		saveUXShot(t, session, fmt.Sprintf("wheel-zoom-%d.png", step.want))
	}
}

func TestEditorWheelZoomTargetsHoveredSplit(t *testing.T) {
	state := newModel()
	state.preferencesPath = filepath.Join(t.TempDir(), "preferences.json")
	state.space.Current().Editor.Insert(strings.Repeat("VivaPad   ·   Split view   ·   分屏缩放\n", 50))
	state.toggleSplit()
	session := openUXSession(t, state, 1280, 800)
	driver := session.Driver()
	clickID(t, driver, editorID)
	point := moveToHitCenter(t, driver, rightEditorID)
	wheel := gfx.ScrollEvent{X: point.X, Y: point.Y, DeltaY: -48, Modifiers: primary()}
	if err := driver.Scroll(wheel); err != nil {
		t.Fatal(err)
	}
	if state.activePane != 0 || state.fontSize != 13 || state.subFontSize != 14 {
		t.Fatalf("active=%d, sizes=%d/%d, want left active and 13/14", state.activePane, state.fontSize, state.subFontSize)
	}
	if issues := headless.CheckLayout(driver.Snapshot()); len(issues) != 0 {
		t.Fatalf("split layout: %+v", issues)
	}
	saveUXShot(t, session, "wheel-zoom-split.png")
	state.command("Synchronize Zoom Across Views")
	if err := driver.Scroll(wheel); err != nil {
		t.Fatal(err)
	}
	if state.fontSize != 14 || state.subFontSize != 14 {
		t.Fatalf("synchronized sizes=%d/%d, want 14/14", state.fontSize, state.subFontSize)
	}
}

func TestEditorControlWheelZoomLargeFile(t *testing.T) {
	state, driver, doc := largeInputFixture(t, strings.Repeat("large file\n", 200), false)
	state.preferencesPath = filepath.Join(t.TempDir(), "preferences.json")
	point := moveToHitCenter(t, driver, editorID)
	view := state.largeView(doc, 0)
	top := view.top
	if err := driver.Scroll(gfx.ScrollEvent{X: point.X, Y: point.Y, DeltaY: 48, Modifiers: gfx.ModifierControl}); err != nil {
		t.Fatal(err)
	}
	if state.fontSize != 12 || view.top != top || view.fraction != 0 {
		t.Fatalf("large file size=%d, top=%d+%g, want 12 and top=%d", state.fontSize, view.top, view.fraction, top)
	}
}

func TestEditorWheelZoomLimitsAndMomentum(t *testing.T) {
	state := newModel()
	state.preferencesPath = filepath.Join(t.TempDir(), "preferences.json")
	state.wheelSmooth[0].Push(120)
	for _, test := range []struct {
		size    int
		delta   float32
		precise bool
		want    int
	}{
		{24, -48, false, 24},
		{9, 48, false, 9},
		{13, 24, true, 13},
		{13, -24, true, 13},
		{13, -24, true, 14},
	} {
		state.fontSize = test.size
		result := state.handleScroll(gfx.ScrollEvent{Target: editorID, Modifiers: gfx.ModifierControl, DeltaY: test.delta, Precise: test.precise})
		if !result.Handled || state.wheelSmooth[0].Active() || state.fontSize != test.want {
			t.Fatalf("%+v: handled=%v, momentum=%v, size=%d", test, result.Handled, state.wheelSmooth[0].Active(), state.fontSize)
		}
	}
}

func TestEditorPreciseWheelZoomKeepsOvershoot(t *testing.T) {
	state := newModel()
	state.preferencesPath = filepath.Join(t.TempDir(), "preferences.json")
	result := state.handleScroll(gfx.ScrollEvent{Target: editorID, Modifiers: gfx.ModifierControl, DeltaY: 60, Precise: true})
	if !result.Handled || state.fontSize != 12 || state.wheelZoomDelta[0] != 12 {
		t.Fatalf("first precise zoom: handled=%v size=%d remainder=%g", result.Handled, state.fontSize, state.wheelZoomDelta[0])
	}
	result = state.handleScroll(gfx.ScrollEvent{Target: editorID, Modifiers: gfx.ModifierControl, DeltaY: 36, Precise: true})
	if !result.Handled || state.fontSize != 11 || state.wheelZoomDelta[0] != 0 {
		t.Fatalf("second precise zoom: handled=%v size=%d remainder=%g", result.Handled, state.fontSize, state.wheelZoomDelta[0])
	}
}

func TestEditorWheelPreservesPixelDistance(t *testing.T) {
	for _, theme := range []string{"Classic Light", "Modern Dark"} {
		for _, size := range []gfx.Size{{Width: 800, Height: 600}, {Width: 1280, Height: 800}} {
			t.Run(fmt.Sprintf("%s/%gx%g", theme, size.Width, size.Height), func(t *testing.T) {
				state := newModel()
				state.preferencesPath = filepath.Join(t.TempDir(), "preferences.json")
				state.command("Theme: " + theme)
				state.wrap = true
				state.forceSmoothWheel = true
				doc := state.space.Current()
				doc.Editor.Insert(strings.Repeat(strings.Repeat("中篇小说 wrapped text ", 20)+"\n", 100))
				doc.Editor.MoveTo(0, false)
				now := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
				state.clock = func() time.Time {
					now = now.Add(16 * time.Millisecond)
					return now
				}
				session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 2})
				if err != nil {
					t.Fatal(err)
				}
				defer session.Close()
				driver := session.Driver()
				if err := driver.Resize(int(size.Width), int(size.Height)); err != nil {
					t.Fatal(err)
				}
				ed := state.codeEditorForPane(0)
				for _, test := range []struct {
					name            string
					delta           float32
					precise, smooth bool
				}{
					{"Windows notch", 48, false, true},
					{"multiple notches", 144, false, true},
					{"reverse notch", -48, false, true},
					{"trackpad", 48, true, true},
					{"smooth disabled", 48, false, false},
				} {
					t.Run(test.name, func(t *testing.T) {
						state.smoothWheel = test.smooth
						ed.SetScrollY(500)
						state.invalidator.Invalidate()
						if err := driver.Pump(); err != nil {
							t.Fatal(err)
						}
						content := scrollbarBounds(t, session, editorID)
						before := ed.ScrollY()
						if err := driver.Scroll(gfx.ScrollEvent{X: content.X + content.Width/2, Y: content.Y + content.Height/2, DeltaY: test.delta, Precise: test.precise}); err != nil {
							t.Fatal(err)
						}
						for frame := 0; state.wheelSmooth[0].Active() && frame < 60; frame++ {
							state.invalidator.Invalidate()
							if err := driver.Pump(); err != nil {
								t.Fatal(err)
							}
						}
						if got := ed.ScrollY() - before; state.wheelSmooth[0].Active() || math.Abs(float64(got-test.delta)) > 0.1 {
							t.Fatalf("wheel moved %g pixels, want %g; animation active=%v", got, test.delta, state.wheelSmooth[0].Active())
						}
					})
				}
				state.smoothWheel = true
				ed.SetScrollY(500)
				content := scrollbarBounds(t, session, editorID)
				if err := driver.Scroll(gfx.ScrollEvent{X: content.X + content.Width/2, Y: content.Y + content.Height/2, DeltaY: size.Height, Pages: 1}); err != nil {
					t.Fatal(err)
				}
				if moved := ed.ScrollY() - 500; state.wheelSmooth[0].Active() || moved < content.Height*0.75 || moved > content.Height {
					t.Fatalf("system page scroll moved %g, viewport=%g, animation active=%v", moved, content.Height, state.wheelSmooth[0].Active())
				}
				if doc.Editor.Caret() != 0 || doc.Editor.Selection().Start != doc.Editor.Selection().End {
					t.Fatal("wheel changed the caret or selection")
				}
				if issues := headless.CheckLayout(driver.Snapshot()); len(issues) != 0 {
					t.Fatalf("layout: %+v", issues)
				}
				if output := os.Getenv("VIVAPAD_WHEEL_SHOTS"); output != "" {
					if err := os.MkdirAll(output, 0o755); err != nil {
						t.Fatal(err)
					}
					name := fmt.Sprintf("%s-%gx%g.png", strings.ReplaceAll(theme, " ", "-"), size.Width, size.Height)
					if err := session.Screenshot(filepath.Join(output, name)); err != nil {
						t.Fatal(err)
					}
				}
			})
		}
	}
}

func TestEditorShiftWheelSmoothScrollPreservesHorizontalDirection(t *testing.T) {
	state := newModel()
	state.preferencesPath = filepath.Join(t.TempDir(), "preferences.json")
	state.forceSmoothWheel = true
	doc := state.space.Current()
	doc.Editor.Insert(strings.Repeat(strings.Repeat("long horizontal content ", 20)+"\n", 200))
	doc.Editor.MoveTo(0, false)

	now := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	state.clock = func() time.Time {
		now = now.Add(16 * time.Millisecond)
		return now
	}
	session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	driver := session.Driver()
	if err := driver.Resize(1000, 700); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	ed := state.codeEditorForPane(0)
	ed.SetScrollX(0)
	ed.SetScrollY(300)
	beforeX, beforeY := ed.ScrollX(), ed.ScrollY()
	res := newConfig(state).OnScroll(gfx.ScrollEvent{
		Target:    editorID,
		DeltaY:    120,
		Modifiers: gfx.ModifierShift,
	})
	if !res.Handled || !res.Repaint || !state.wheelSmooth[0].Active() {
		t.Fatalf("expected shifted discrete wheel to arm smoother: res=%+v active=%v", res, state.wheelSmooth[0].Active())
	}
	if ed.ScrollY() != beforeY || ed.ScrollX() <= beforeX {
		t.Fatalf("initial shifted wheel moved x=%v y=%v, want x>%v and y=%v", ed.ScrollX(), ed.ScrollY(), beforeX, beforeY)
	}

	for frame := 0; state.wheelSmooth[0].Active() && frame < 60; frame++ {
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	if state.wheelSmooth[0].Active() {
		t.Fatal("smooth shifted wheel did not settle")
	}
	if ed.ScrollY() != beforeY {
		t.Fatalf("smooth shifted wheel moved vertically from %v to %v", beforeY, ed.ScrollY())
	}
	if got := ed.ScrollX() - beforeX; math.Abs(float64(got-120)) > 0.1 {
		t.Fatalf("smooth shifted wheel moved horizontally %v pixels, want 120", got)
	}
}

func TestEditorSmoothWheelDoesNotRedirectPendingMomentumAcrossModifiers(t *testing.T) {
	state := newModel()
	state.preferencesPath = filepath.Join(t.TempDir(), "preferences.json")
	state.forceSmoothWheel = true
	doc := state.space.Current()
	doc.Editor.Insert(strings.Repeat(strings.Repeat("long horizontal content ", 20)+"\n", 200))
	doc.Editor.MoveTo(0, false)

	now := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	state.clock = func() time.Time {
		now = now.Add(16 * time.Millisecond)
		return now
	}
	session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	driver := session.Driver()
	if err := driver.Resize(1000, 700); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	ed := state.codeEditorForPane(0)
	ed.SetScrollX(0)
	ed.SetScrollY(300)
	beforeX, beforeY := ed.ScrollX(), ed.ScrollY()
	plain := newConfig(state).OnScroll(gfx.ScrollEvent{Target: editorID, DeltaY: 120})
	if !plain.Handled || !state.wheelSmooth[0].Active() {
		t.Fatalf("expected plain wheel to arm smoother: res=%+v active=%v", plain, state.wheelSmooth[0].Active())
	}
	afterPlainY := ed.ScrollY()
	shifted := newConfig(state).OnScroll(gfx.ScrollEvent{Target: editorID, DeltaY: 120, Modifiers: gfx.ModifierShift})
	if !shifted.Handled || !shifted.Repaint || !state.wheelSmooth[0].Active() {
		t.Fatalf("expected shifted wheel to replace smoother: res=%+v active=%v", shifted, state.wheelSmooth[0].Active())
	}
	if ed.ScrollY() != afterPlainY || ed.ScrollX() <= beforeX {
		t.Fatalf("shifted wheel redirected pending momentum: x=%v y=%v, want x>%v y=%v", ed.ScrollX(), ed.ScrollY(), beforeX, afterPlainY)
	}

	for frame := 0; state.wheelSmooth[0].Active() && frame < 60; frame++ {
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	if state.wheelSmooth[0].Active() {
		t.Fatal("mixed-modifier smooth wheel did not settle")
	}
	if ed.ScrollY() != afterPlainY || math.Abs(float64(ed.ScrollX()-beforeX-120)) > 0.1 {
		t.Fatalf("mixed-modifier wheel settled on wrong axes: x=%v y=%v, want x=%v y=%v", ed.ScrollX(), ed.ScrollY(), beforeX+120, afterPlainY)
	}
	if afterPlainY == beforeY {
		t.Fatal("plain wheel did not move vertically before modifier change")
	}
}
