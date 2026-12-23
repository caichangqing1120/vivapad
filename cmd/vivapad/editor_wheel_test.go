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
