package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
)

func lightweightPaintDocument(t *testing.T) (*model, *document.Document, *gfx.Canvas) {
	t.Helper()
	oldThreshold := document.LightweightThreshold
	document.LightweightThreshold = 128
	t.Cleanup(func() { document.LightweightThreshold = oldThreshold })
	path := filepath.Join(t.TempDir(), "lightweight.txt")
	if err := os.WriteFile(path, []byte(strings.Repeat("x", 256)), 0600); err != nil {
		t.Fatal(err)
	}
	state := newModel()
	if !state.openDocumentPaths([]string{path}) {
		t.Fatal(state.notice)
	}
	doc := state.space.Current()
	if !doc.Lightweight() {
		t.Fatal("fixture did not open in lightweight mode")
	}
	return state, doc, &gfx.Canvas{}
}

func paintLightweightForTest(state *model, doc *document.Document, canvas *gfx.Canvas) {
	canvas.Reset()
	state.paintPane(canvas, gfx.Rect{Width: 800, Height: 600}, 0, doc)
}

func TestLightweightPlainCacheTracksControlUndoAndClose(t *testing.T) {
	state, doc, canvas := lightweightPaintDocument(t)
	paintLightweightForTest(state, doc, canvas)
	initial := state.lightweightPlainCache[doc]
	if !initial.plain || initial.revision != doc.Editor.TrackEdits() {
		t.Fatalf("plain text was not cached at its revision: %+v", initial)
	}
	paintLightweightForTest(state, doc, canvas)
	if cached := state.lightweightPlainCache[doc]; cached != initial {
		t.Fatalf("unchanged paint moved cache: before %+v, after %+v", initial, cached)
	}

	doc.Editor.Insert("\x01")
	paintLightweightForTest(state, doc, canvas)
	withControl := state.lightweightPlainCache[doc]
	if withControl.plain || withControl.revision == initial.revision {
		t.Fatalf("control insertion retained stale plain cache: %+v", withControl)
	}
	if !doc.Editor.Undo() {
		t.Fatal("control insertion could not be undone")
	}
	paintLightweightForTest(state, doc, canvas)
	undone := state.lightweightPlainCache[doc]
	if !undone.plain || undone.revision == withControl.revision {
		t.Fatalf("undo retained stale control cache: %+v", undone)
	}
	state.closeTab(state.space.Active)
	if _, exists := state.lightweightPlainCache[doc]; exists {
		t.Fatal("closed document retained a lightweight representation cache entry")
	}
}

func TestLightweightPlainCacheDoesNotStoreCompositionPreedit(t *testing.T) {
	state, doc, canvas := lightweightPaintDocument(t)
	paintLightweightForTest(state, doc, canvas)
	input := liveDocumentCompositionInput(t, state, 0)
	sendComposition(t, input, text.CompositionUpdate, "\x01")
	if state.provisional.doc != doc {
		t.Fatal("fixture did not start provisional composition")
	}
	paintLightweightForTest(state, doc, canvas)
	if state.editorTextFlags(doc, doc.Editor.String()).plain {
		t.Fatal("provisional control character reused the committed plain cache")
	}
	if _, cached := state.lightweightPlainCache[doc]; cached {
		t.Fatal("preedit retained the committed cache entry")
	}

	sendComposition(t, input, text.CompositionCancel, "")
	paintLightweightForTest(state, doc, canvas)
	if !state.lightweightPlainCache[doc].plain {
		t.Fatal("cancel did not restore plain committed text")
	}
	sendComposition(t, input, text.CompositionUpdate, "\x7f")
	paintLightweightForTest(state, doc, canvas)
	if state.editorTextFlags(doc, doc.Editor.String()).plain {
		t.Fatal("second preedit reused stale committed classification")
	}
	sendComposition(t, input, text.CompositionResult, "\x7f")
	paintLightweightForTest(state, doc, canvas)
	if state.lightweightPlainCache[doc].plain {
		t.Fatal("committed control character did not refresh cache")
	}
	if !doc.Editor.Undo() {
		t.Fatal("committed composition could not be undone")
	}
	paintLightweightForTest(state, doc, canvas)
	if !state.lightweightPlainCache[doc].plain {
		t.Fatal("undo of committed composition retained control classification")
	}
}

func TestLightweightPlainCacheDoesNotStoreLegacyMarkedText(t *testing.T) {
	state, doc, canvas := lightweightPaintDocument(t)
	paintLightweightForTest(state, doc, canvas)
	doc.Editor.SetMarkedText("\x01", text.Range{Start: 1, End: 1})
	if _, composing := doc.Editor.Composition(); !composing || state.provisional.doc != nil {
		t.Fatal("fixture did not start legacy marked text")
	}
	paintLightweightForTest(state, doc, canvas)
	if state.editorTextFlags(doc, doc.Editor.String()).plain {
		t.Fatal("legacy marked control character reused committed cache")
	}
	if _, cached := state.lightweightPlainCache[doc]; cached {
		t.Fatal("legacy preedit retained the committed cache entry")
	}
	if !doc.Editor.CancelComposition() {
		t.Fatal("legacy marked text could not be canceled")
	}
	paintLightweightForTest(state, doc, canvas)
	if !state.lightweightPlainCache[doc].plain {
		t.Fatal("legacy cancel did not restore plain classification")
	}
}

func TestSingleEditPlainASCIIUsesFinalInsertedBytesOnly(t *testing.T) {
	for _, scenario := range []struct {
		name   string
		change func(*text.Editor)
		plain  bool
	}{
		{name: "ASCII insert", change: func(editor *text.Editor) { editor.Insert("z") }, plain: true},
		{name: "control insert", change: func(editor *text.Editor) { editor.Insert("\x01") }},
		{name: "Unicode insert", change: func(editor *text.Editor) { editor.Insert("界") }},
		{name: "deletion", change: func(editor *text.Editor) {
			editor.SetSelection(text.Range{Start: 1, End: 2})
			editor.Insert("")
		}, plain: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			editor := text.NewEditor("abc")
			cursor := editor.TrackEdits()
			scenario.change(editor)
			inserted, usable := singleEditBytes(editor, cursor, editor.TrackEdits(), editor.String())
			if plain := lightweightPlainASCII(inserted); !usable || plain != scenario.plain {
				t.Fatalf("classification = %t, usable = %t, want %t, true", plain, usable, scenario.plain)
			}
		})
	}

	editor := text.NewEditor("abc")
	cursor := editor.TrackEdits()
	editor.Insert("z")
	cursor = editor.TrackEdits()
	if !editor.Undo() {
		t.Fatal("single ASCII edit was not undoable")
	}
	if inserted, usable := singleEditBytes(editor, cursor, editor.TrackEdits(), editor.String()); !usable || !lightweightPlainASCII(inserted) {
		t.Fatalf("Undo deletion = %q, usable = %t", inserted, usable)
	}
}

func TestSingleEditPlainASCIIRejectsMultipleChanges(t *testing.T) {
	editor := text.NewEditor("abcd")
	cursor := editor.TrackEdits()
	if err := editor.ReplaceRanges([]text.Replacement{
		{Range: text.Range{Start: 0, End: 1}, Text: "A"},
		{Range: text.Range{Start: 2, End: 3}, Text: "\x01"},
	}); err != nil {
		t.Fatal(err)
	}
	if inserted, usable := singleEditBytes(editor, cursor, editor.TrackEdits(), editor.String()); usable {
		t.Fatalf("multi-selection edit used single-edit path: inserted = %q", inserted)
	}

	editor = text.NewEditor("abc")
	cursor = editor.TrackEdits()
	editor.Insert("x")
	editor.Insert("\x01")
	if inserted, usable := singleEditBytes(editor, cursor, editor.TrackEdits(), editor.String()); usable {
		t.Fatalf("two unpainted edits used single-edit path: inserted = %q", inserted)
	}

	editor = text.NewEditor("abc")
	cursor = editor.TrackEdits()
	for range text.EditJournalLimit + 1 {
		editor.Insert("x")
	}
	if inserted, usable := singleEditBytes(editor, cursor, editor.TrackEdits(), editor.String()); usable {
		t.Fatalf("expired edit journal used single-edit path: inserted = %q", inserted)
	}
}

func TestLightweightPlainCacheSingleEditThenMultiEdit(t *testing.T) {
	state, doc, canvas := lightweightPaintDocument(t)
	paintLightweightForTest(state, doc, canvas)
	previous := state.lightweightPlainCache[doc]
	doc.Editor.Insert("x")
	paintLightweightForTest(state, doc, canvas)
	current := state.lightweightPlainCache[doc]
	if !current.plain || current.revision <= previous.revision {
		t.Fatalf("single ASCII insertion was not cached: %+v", current)
	}
	doc.Editor.Insert("y")
	doc.Editor.Insert("\x01")
	paintLightweightForTest(state, doc, canvas)
	if state.lightweightPlainCache[doc].plain {
		t.Fatal("control in second unpainted edit was classified as plain")
	}
}

func TestLightweightPlainCacheFallsBackAfterNonPlainAndMultipleEdits(t *testing.T) {
	state, doc, canvas := lightweightPaintDocument(t)
	paintLightweightForTest(state, doc, canvas)
	doc.Editor.MoveTo(doc.Editor.RuneCount(), false)
	doc.Editor.Insert("\x01")
	paintLightweightForTest(state, doc, canvas)
	if state.lightweightPlainCache[doc].plain {
		t.Fatal("control text was classified as plain")
	}
	doc.Editor.Insert("x")
	paintLightweightForTest(state, doc, canvas)
	if state.lightweightPlainCache[doc].plain {
		t.Fatal("ASCII inserted into non-plain source hid existing control")
	}
	if err := doc.Editor.ReplaceRanges([]text.Replacement{
		{Range: text.Range{Start: 0, End: 1}, Text: "A"},
		{Range: text.Range{Start: 2, End: 3}, Text: "B"},
	}); err != nil {
		t.Fatal(err)
	}
	paintLightweightForTest(state, doc, canvas)
	if state.lightweightPlainCache[doc].plain {
		value := doc.Editor.String()
		t.Fatalf("multi-selection edit hid existing control: tail=%q", value[max(0, len(value)-16):])
	}
}
