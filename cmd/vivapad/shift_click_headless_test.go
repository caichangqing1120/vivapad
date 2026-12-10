package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
)

func TestEditorShiftClickExtendsFromOriginalAnchor(t *testing.T) {
	const content = "alpha 文\nbravo test\ncharlie\n"
	for _, fixture := range []struct {
		name          string
		width, height int
		start, end    int
	}{
		{"forward", 1280, 800, 3, 22},
		{"backward", 900, 650, 22, 3},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			state := newModel()
			doc := state.space.Current()
			doc.Editor.Insert(content)
			doc.Editor.ClearHistory()
			session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 2})
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()
			if err := session.Resize(fixture.width, fixture.height); err != nil {
				t.Fatal(err)
			}
			driver := session.Driver()
			pointAt := func(index int) gfx.Point {
				t.Helper()
				doc.Editor.MoveTo(index, false)
				state.invalidator.Invalidate()
				if err := driver.Pump(); err != nil {
					t.Fatal(err)
				}
				caret, ok := state.codeEditor().CaretBounds()
				if !ok {
					t.Fatalf("caret %d has no bounds", index)
				}
				return gfx.Point{X: caret.X + 0.1, Y: caret.Y + caret.Height/2}
			}
			const middle = 11
			start, end, mid := pointAt(fixture.start), pointAt(fixture.end), pointAt(middle)
			click := func(point gfx.Point) {
				t.Helper()
				if err := driver.Click(point.X, point.Y); err != nil {
					t.Fatal(err)
				}
			}
			checkSelection := func(anchor, caret int) {
				t.Helper()
				want := text.Range{Start: min(anchor, caret), End: max(anchor, caret)}
				if got := doc.Editor.Selection(); got != want || doc.Editor.Caret() != caret {
					t.Fatalf("selection = %+v, caret = %d, want %+v with caret %d", got, doc.Editor.Caret(), want, caret)
				}
			}
			click(start)
			checkSelection(fixture.start, fixture.start)
			if err := driver.KeyDown(gfx.KeyShiftLeft, ""); err != nil {
				t.Fatal(err)
			}
			click(end)
			checkSelection(fixture.start, fixture.end)
			click(mid)
			checkSelection(fixture.start, middle)
			if err := driver.KeyUp(gfx.KeyShiftLeft, ""); err != nil {
				t.Fatal(err)
			}
			if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
				t.Fatalf("layout: %+v", problems)
			}
			if dir := os.Getenv("VIVAPAD_SHIFT_CLICK_SHOTS"); dir != "" {
				if err := session.Screenshot(filepath.Join(dir, fixture.name+".png")); err != nil {
					t.Fatal(err)
				}
			}
			click(end)
			checkSelection(fixture.end, fixture.end)
			if err := driver.KeyDown(gfx.KeyShiftLeft, ""); err != nil {
				t.Fatal(err)
			}
			if err := driver.Press(mid.X, mid.Y, gfx.PointerButtonPrimary); err != nil {
				t.Fatal(err)
			}
			if err := driver.Move(start.X, start.Y); err != nil {
				t.Fatal(err)
			}
			if err := driver.Release(start.X, start.Y, gfx.PointerButtonPrimary); err != nil {
				t.Fatal(err)
			}
			if err := driver.KeyUp(gfx.KeyShiftLeft, ""); err != nil {
				t.Fatal(err)
			}
			checkSelection(fixture.end, fixture.start)
			if doc.Editor.String() != content || doc.Editor.CanUndo() {
				t.Fatal("pointer selection changed the document or undo history")
			}
		})
	}
}
