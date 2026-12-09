package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"vivapad/internal/document"
)

func TestLongDocumentScrollbarVisibleWithoutHover(t *testing.T) {
	for _, theme := range []string{"Classic Light", "Modern Dark"} {
		t.Run(theme, func(t *testing.T) {
			state := newModel()
			state.command("Theme: " + theme)
			state.nativeMenuBar = runtime.GOOS == "darwin"
			state.space.Current().Editor.Insert(strings.Repeat("DOMAIN-SUFFIX,example.com,REJECT-DROP\n", 7000))
			state.space.Current().Editor.MoveTo(0, false)
			session, err := headless.Open(newNativeConfig(state), nil, headless.Options{Scale: 2})
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()
			bounds := scrollbarBounds(t, session, scrollbarID)
			if output := os.Getenv("VIVAPAD_SCROLLBAR_SHOTS"); output != "" {
				if err := os.MkdirAll(output, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := session.Screenshot(filepath.Join(output, strings.ReplaceAll(theme, " ", "-")+".png")); err != nil && !errors.Is(err, headless.ErrNoRenderer) {
					t.Fatal(err)
				}
			}
			picture, err := session.Image()
			if errors.Is(err, headless.ErrNoRenderer) {
				t.Skip(err)
			}
			if err != nil {
				t.Fatal(err)
			}
			x := int((bounds.X + bounds.Width/2) * 2)
			thumb := picture.RGBAAt(x, int((bounds.Y+8)*2))
			track := picture.RGBAAt(x, int((bounds.Y+bounds.Height/2)*2))
			contrast := 0
			for _, pair := range [][2]uint8{{thumb.R, track.R}, {thumb.G, track.G}, {thumb.B, track.B}} {
				contrast += max(int(pair[0]), int(pair[1])) - min(int(pair[0]), int(pair[1]))
			}
			if contrast < 30 {
				t.Fatalf("unhovered scrollbar is invisible: thumb=%v track=%v", thumb, track)
			}
		})
	}
}

func scrollbarBounds(t *testing.T, session *headless.Session, id gfx.ID) gfx.Rect {
	t.Helper()
	for _, hit := range session.Snapshot().Hits {
		if hit.ID == id {
			return hit.Bounds
		}
	}
	t.Fatalf("missing scrollbar %v", id)
	return gfx.Rect{}
}

func TestLongDocumentScrollbarCanDragToMiddleAndEnd(t *testing.T) {
	state, driver := startDriver(t)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	doc := state.space.Current()
	var value strings.Builder
	for i := range 7000 {
		fmt.Fprintf(&value, "DOMAIN-SUFFIX,example-%d.com,REJECT-DROP\n", i)
	}
	doc.Editor.Insert(value.String())
	doc.Editor.MoveTo(0, false)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	var bounds gfx.Rect
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == scrollbarID {
			bounds = hit.Bounds
		}
	}
	if bounds.Width <= 0 || bounds.Height <= 0 {
		t.Fatal("long document has no draggable vertical scrollbar")
	}
	x, y := bounds.X+bounds.Width/2, bounds.Y+4
	if err := driver.Press(x, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(x, bounds.Y+bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	if got, limit := state.codeEditor().ScrollY(), state.codeEditor().MaxScrollY(); got < limit*0.3 || got > limit*0.7 {
		t.Fatalf("middle drag: scroll=%v max=%v", got, limit)
	}
	if err := driver.Move(x, bounds.Y+bounds.Height-1); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(x, bounds.Y+bounds.Height-1, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if got, limit := state.codeEditor().ScrollY(), state.codeEditor().MaxScrollY(); got < limit*0.98 {
		t.Fatalf("end drag: scroll=%v max=%v", got, limit)
	}
	if issues := headless.CheckLayout(driver.Snapshot()); len(issues) != 0 {
		t.Fatalf("layout: %+v", issues)
	}
}

func TestLongDocumentScrollbarHeadlessModes(t *testing.T) {
	var value strings.Builder
	for i := range 7000 {
		fmt.Fprintf(&value, "%04d DOMAIN-SUFFIX,example-%d.com,REJECT-DROP %s\n", i, i, strings.Repeat("long domain rule ", 10))
	}
	path := filepath.Join(t.TempDir(), "rules.conf")
	if err := os.WriteFile(path, []byte(value.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"ordinary", "lightweight", "paged", "wrap", "split"} {
		t.Run(mode, func(t *testing.T) {
			state := newModel()
			state.nativeMenuBar = runtime.GOOS == "darwin"
			var doc *document.Document
			var err error
			if mode == "paged" {
				doc, err = document.OpenLarge(path)
			} else {
				threshold := document.LightweightThreshold
				if mode == "lightweight" {
					document.LightweightThreshold = 1
				}
				doc, err = document.Open(path)
				document.LightweightThreshold = threshold
			}
			if err != nil {
				t.Fatal(err)
			}
			if (mode == "lightweight") != doc.Lightweight() {
				t.Fatalf("unexpected document mode: lightweight=%v", doc.Lightweight())
			}
			state.space.Documents = []*document.Document{doc}
			state.space.Select(0)
			state.showInActivePane(doc)
			state.wrap = mode == "wrap"
			if mode == "split" {
				state.toggleSplit()
			}
			session, err := headless.Open(newNativeConfig(state), nil, headless.Options{Scale: 2})
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()
			driver := session.Driver()
			if mode == "paged" {
				deadline := time.Now().Add(3 * time.Second)
				for !doc.LargeProgress().Done && time.Now().Before(deadline) {
					if err := driver.Pump(); err != nil {
						t.Fatal(err)
					}
					time.Sleep(time.Millisecond)
				}
				if progress := doc.LargeProgress(); !progress.Done || progress.Err != nil {
					t.Fatalf("large file indexing: %+v", progress)
				}
			}
			for _, theme := range []string{"Classic Light", "Modern Dark"} {
				state.command("Theme: " + theme)
				for _, size := range [][2]int{{1280, 800}, {960, 640}} {
					if err := session.Resize(size[0], size[1]); err != nil {
						t.Fatal(err)
					}
					ids := []gfx.ID{scrollbarID}
					if mode == "split" {
						ids = append(ids, rightScrollbarID)
					}
					for pane, id := range ids {
						code := state.codeEditorForPane(pane)
						if mode == "paged" {
							state.largeView(doc, pane).move(1)
						} else {
							code.SetScrollY(0)
						}
						state.invalidator.Invalidate()
						if err := driver.Pump(); err != nil {
							t.Fatal(err)
						}
						bounds := scrollbarBounds(t, session, id)
						x := bounds.X + bounds.Width/2
						selection := doc.Editor.Selection()
						caret := doc.Editor.Caret()
						if err := driver.Press(x, bounds.Y+4, gfx.PointerButtonPrimary); err != nil {
							t.Fatal(err)
						}
						if err := driver.Move(x, bounds.Y+bounds.Height/2); err != nil {
							t.Fatal(err)
						}
						assertPosition := func(end bool) {
							t.Helper()
							var got, limit float32
							if mode == "paged" {
								view := state.largeView(doc, pane)
								got, limit = float32(view.top-1), float32(view.bottom(doc.LineCount())-1)
							} else {
								got, limit = code.ScrollY(), code.MaxScrollY()
							}
							if limit <= 0 || !end && (got < limit*0.3 || got > limit*0.7) || end && got < limit*0.98 {
								t.Fatalf("%s %s %v pane=%d end=%v: scroll=%v max=%v", mode, theme, size, pane, end, got, limit)
							}
							if mode != "paged" && (doc.Editor.Caret() != caret || doc.Editor.Selection() != selection) {
								t.Fatal("scrollbar drag changed editor caret or selection")
							}
						}
						assertPosition(false)
						if err := driver.Move(x, bounds.Y+bounds.Height-1); err != nil {
							t.Fatal(err)
						}
						if err := driver.Release(x, bounds.Y+bounds.Height-1, gfx.PointerButtonPrimary); err != nil {
							t.Fatal(err)
						}
						assertPosition(true)
					}
					if issues := headless.CheckLayout(session.Snapshot()); len(issues) != 0 {
						t.Fatalf("%s %s %v layout: %+v", mode, theme, size, issues)
					}
					if output := os.Getenv("VIVAPAD_SCROLLBAR_SHOTS"); output != "" {
						if err := os.MkdirAll(output, 0o755); err != nil {
							t.Fatal(err)
						}
						name := fmt.Sprintf("%s-%s-%dx%d.png", mode, strings.ReplaceAll(theme, " ", "-"), size[0], size[1])
						if err := session.Screenshot(filepath.Join(output, name)); err != nil && !errors.Is(err, headless.ErrNoRenderer) {
							t.Fatal(err)
						}
					}
				}
			}
		})
	}
}
