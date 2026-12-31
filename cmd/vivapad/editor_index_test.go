package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
)

func TestDocumentTextFollowsEditorAtSameRevision(t *testing.T) {
	state := newModel()
	doc := state.space.Current()
	doc.Editor = text.NewEditor("first")
	if got := state.cachedDocText(doc); got != "first" {
		t.Fatal(got)
	}
	doc.Editor = text.NewEditor("other")
	if got := state.cachedDocText(doc); got != "other" {
		t.Fatalf("replaced editor shows %q", got)
	}
}

func TestOverviewRulerUsesLogicalLinesForUnevenText(t *testing.T) {
	state := newModel()
	doc := state.space.Current()
	state.changeHistoryView = "off"
	value := strings.Repeat("界", 200000) + "\nneedle\nend"
	doc.Editor.Insert(value)
	state.markedDocument = doc
	start := strings.Index(value, "needle")
	state.markedSpans = []text.Span{{Start: start, End: start + 6}}
	var canvas gfx.Canvas
	bounds := gfx.Rect{Width: 8, Height: 303}
	state.paintOverviewRuler(&canvas, bounds, 0, doc, components.CodeEditorSnapshot{}, nil)
	for _, rect := range canvas.Rectangles() {
		if rect.Color == state.palette().accent {
			if rect.Bounds.Y != 100 {
				t.Fatalf("second of three lines painted at y=%g, want 100", rect.Bounds.Y)
			}
			return
		}
	}
	t.Fatal("missing search tick")
}

func TestSingleEditClassificationAvoidsJournalAllocation(t *testing.T) {
	e := text.NewEditor("demo")
	cursor := e.TrackEdits()
	e.Insert("new")
	rev, value := e.TrackEdits(), e.String()
	if allocs := testing.AllocsPerRun(100, func() {
		inserted, ok := singleEditBytes(e, cursor, rev, value)
		if !lightweightPlainASCII(inserted) || !ok {
			t.Fatal("plain edit misclassified")
		}
	}); allocs != 0 {
		t.Fatalf("checking one edit allocated %g times", allocs)
	}
}

func BenchmarkPaneOpenMultilingual(b *testing.B) {
	base := strings.Repeat("中日한글, plain text με ελληνικά 😄 hello world.\n", 16000)
	s := newModel()
	doc := s.space.Current()
	doc.Name = "article.txt"
	doc.Editor.Insert(base)
	doc.Editor.MoveTo(0, false)
	s.wrap = true
	var canvas gfx.Canvas
	bounds := gfx.Rect{Width: 1100, Height: 750}
	s.paintPane(&canvas, bounds, 0, doc)
	b.ReportAllocs()
	for b.Loop() {
		*s.codeEditorForPane(0) = components.CodeEditor{}
		delete(s.lightweightPlainCache, doc)
		canvas.Reset()
		s.paintPane(&canvas, bounds, 0, doc)
	}
}

func TestEditorPresentationPreservesUnicodeAndControls(t *testing.T) {
	state := newModel()
	doc := state.space.Current()
	state.fontLigatures = false
	check := func(shape, substitute bool) {
		t.Helper()
		got, reps := state.editorPresentation(doc, doc.Editor.String())
		if got != shape || (len(reps) > 0) != substitute {
			t.Fatalf("text %q, shape %t, representations %d", doc.Editor.String(), got, len(reps))
		}
	}
	doc.Editor.Insert("中文한글 קוד 👩‍💻")
	check(true, false)
	state.showNonPrinting = true
	state.representationsReady = false
	check(true, true)
	state.showNonPrinting = false
	state.representationsReady = false
	check(true, false)
	for _, item := range controlUnicodeCharacters {
		doc.Editor.Paste(string(item.character))
		check(true, true)
		if !doc.Editor.Undo() {
			t.Fatal("undo control")
		}
		check(true, false)
	}
	doc.Editor.MoveTo(0, false)
	doc.Editor.Insert("a")
	doc.Editor.Insert("\x01")
	check(true, true)
	doc.Editor = text.NewEditor("plain")
	check(false, false)
	doc.RTL = true
	check(true, false)
}

func FuzzEditorPresentation(f *testing.F) {
	f.Add("abc", "界", uint16(1))
	f.Add("a\u2029b", "\u0080", uint16(2))
	f.Add("x\t\ny", "👩‍💻", uint16(3))
	f.Fuzz(func(t *testing.T, base, insert string, index uint16) {
		if len(base)+len(insert) > 8192 {
			return
		}
		s := new(model)
		doc := document.New("test.txt")
		check := func() {
			t.Helper()
			value := doc.Editor.String()
			shaped, reps := s.editorPresentation(doc, value)
			needed := false
			for _, entry := range s.codeRepresentations() {
				if strings.ContainsRune(value, entry.Character) {
					needed = true
					break
				}
			}
			if needed != (len(reps) != 0) || shaped == lightweightPlainASCII(value) {
				t.Fatalf("text %q, shaped %t, controls %t, reps %d", value, shaped, needed, len(reps))
			}
		}
		doc.Editor.Insert(base)
		check()
		doc.Editor.MoveTo(int(index)%(doc.Editor.RuneCount()+1), false)
		doc.Editor.Paste(insert)
		check()
		doc.Editor.DeleteBackward()
		check()
		doc.Editor.Undo()
		check()
	})
}

func TestIndexedEditorNavigationHeadless(t *testing.T) {
	for _, tc := range []struct {
		theme         string
		width, height int
	}{
		{"Classic Light", 860, 640}, {"Modern Dark", 1280, 800},
	} {
		t.Run(tc.theme, func(t *testing.T) {
			state := newModel()
			state.preferencesPath = filepath.Join(t.TempDir(), "preferences.json")
			state.command("Theme: " + tc.theme)
			state.smoothWheel = false
			doc := state.space.Current()
			doc.Name = "multilingual.txt"
			doc.Editor.Insert(strings.Repeat("Log entry  中文  한글  café  رحلة\n", 600) + "end")
			doc.Editor.MoveTo(0, false)
			session := openUXSession(t, state, tc.width, tc.height)
			driver := session.Driver()
			clickID(t, driver, editorID)
			if _, err := driver.ShortcutChord(primary(), 'g'); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, goToFieldID)
			if err := driver.Type("515"); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, goToButtonID)
			if ln, col := doc.Position(); ln != 515 || col != 1 {
				t.Fatalf("jump %d:%d", ln, col)
			}
			if err := driver.Type("新😀"); err != nil {
				t.Fatal(err)
			}
			if err := driver.Key(gfx.KeyLeft, gfx.ModifierShift); err != nil {
				t.Fatal(err)
			}
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			if ln, col := doc.Position(); ln != 515 || col != 2 {
				t.Fatalf("after selection %d:%d", ln, col)
			}
			if got := doc.Editor.Selection(); got.End-got.Start != 1 {
				t.Fatalf("selection %+v", got)
			}
			assertZeroLayoutProblems(t, session, "unicode selection")
			saveUXShot(t, session, fmt.Sprintf("index-selection-%d.png", tc.width))
			bounds := scrollbarBounds(t, session, editorID)
			ed := state.codeEditorForPane(0)
			before := ed.ScrollY()
			if err := driver.Scroll(gfx.ScrollEvent{X: bounds.X + bounds.Width/2, Y: bounds.Y + bounds.Height/2, DeltaY: 100, Precise: true}); err != nil {
				t.Fatal(err)
			}
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			if ed.ScrollY() == before {
				t.Fatal("wheel did not move viewport")
			}
			ruler := scrollbarBounds(t, session, leftOverviewRulerID)
			if err := driver.Click(ruler.X+ruler.Width/2, ruler.Y+ruler.Height/2); err != nil {
				t.Fatal(err)
			}
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			if ln, col := doc.Position(); ln != 301 || col != 1 {
				t.Fatalf("ruler jump %d:%d", ln, col)
			}
			assertZeroLayoutProblems(t, session, "ruler navigation")
			saveUXShot(t, session, fmt.Sprintf("index-ruler-%d.png", tc.width))
		})
	}
}

func TestGoToInvalidLineKeepsInputForCorrection(t *testing.T) {
	for _, action := range []string{"click", "enter"} {
		t.Run(action, func(t *testing.T) {
			s, driver := startDriver(t)
			clickID(t, driver, editorID)
			if _, err := driver.ShortcutChord(primary(), 'g'); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, goToFieldID)
			if err := driver.Type("99"); err != nil {
				t.Fatal(err)
			}
			if action == "click" {
				clickID(t, driver, goToButtonID)
			} else if err := driver.Key(gfx.KeyEnter, 0); err != nil {
				t.Fatal(err)
			}
			if !s.goToOpen || driver.Snapshot().Focused != goToFieldID {
				t.Fatalf("invalid line lost focus: %v", driver.Snapshot().Focused)
			}
			if err := driver.Type("1"); err != nil {
				t.Fatal(err)
			}
			if s.space.Current().Editor.String() != "" || s.goToField.String() != "991" {
				t.Fatal("correction went to the document")
			}
			clickID(t, driver, goToCloseID)
			if err := driver.Type("ok"); err != nil {
				t.Fatal(err)
			}
			if s.space.Current().Editor.String() != "ok" {
				t.Fatal("typing after close lost")
			}
		})
	}
}

func TestIndexedPreeditFollowsVisibleLinesAndRestoresOnCancel(t *testing.T) {
	s := newModel()
	doc := s.space.Current()
	doc.Editor.Insert("alpha\nend")
	doc.Editor.MoveTo(5, false)
	doc.Editor.ClearHistory()
	input := liveDocumentCompositionInput(t, s, 0)
	check := func(want string) {
		t.Helper()
		value := s.cachedDocText(doc)
		if value != want {
			t.Fatalf("visible value %q, want %q", value, want)
		}
		if n := doc.LineCount(); n != 1+strings.Count(value, "\n") {
			t.Fatalf("line count %d in %q", n, value)
		}
		for i := range value {
			if doc.LineAtByte(i) != 1+strings.Count(value[:i], "\n") {
				t.Fatalf("line at byte %d in %q", i, value)
			}
		}
		prefix := value[:doc.Editor.ByteOffset(doc.Editor.Caret())]
		ln, col := doc.Position()
		if ln != 1+strings.Count(prefix, "\n") || col != 1+len([]rune(prefix[strings.LastIndexByte(prefix, '\n')+1:])) {
			t.Fatalf("caret %d:%d after %q", ln, col, prefix)
		}
		flags := s.editorTextFlags(doc, value)
		if flags.plain != lightweightPlainASCII(value) || flags.controls != hasEditorControls(value) {
			t.Fatalf("presentation %+v for %q", flags, value)
		}
	}
	check("alpha\nend")
	sendComposition(t, input, text.CompositionUpdate, "中\n🙂")
	check("alpha中\n🙂\nend")
	sendComposition(t, input, text.CompositionUpdate, "\x01x")
	check("alpha\x01x\nend")
	sendComposition(t, input, text.CompositionCancel, "")
	check("alpha\nend")
	sendComposition(t, input, text.CompositionUpdate, "\n中")
	sendComposition(t, input, text.CompositionResult, "\n文")
	check("alpha\n文\nend")
	if !doc.Editor.Undo() {
		t.Fatal("composition was not undoable")
	}
	check("alpha\nend")
}
