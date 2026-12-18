package document

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vivaui/viva/text"
)

func TestDocumentCapturesLineFactsBeforeFirstBookmark(t *testing.T) {
	for _, opened := range []bool{false, true} {
		name := "new"
		if opened {
			name = "open"
		}
		t.Run(name, func(t *testing.T) {
			doc := New("history.txt")
			if opened {
				path := filepath.Join(t.TempDir(), "history.txt")
				if err := os.WriteFile(path, []byte("aa\nbb"), 0600); err != nil {
					t.Fatal(err)
				}
				var err error
				doc, err = Open(path)
				if err != nil {
					t.Fatal(err)
				}
			} else {
				doc.Editor.Insert("aa\nbb")
			}
			doc.Editor.ClearHistory()
			if err := doc.Editor.Transact(func(draft *text.Editor) error {
				draft.ReplaceRange(text.Range{Start: 2, End: 3}, "")
				draft.ReplaceRange(text.Range{Start: 1, End: 1}, "\n")
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			cursor := doc.Editor.TrackLineEdits()
			if !doc.Editor.Undo() || doc.Editor.String() != "aa\nbb" {
				t.Fatal("transaction did not undo")
			}
			edits, next, complete := doc.Editor.LineEditsSince(cursor, nil)
			want := []text.LineEdit{
				{Edit: text.Edit{Start: 1, Removed: 1}, Line: 0, RemovedLines: 1},
				{Edit: text.Edit{Start: 2, Inserted: 1}, Line: 0, InsertedLines: 1, InsertedLF: true},
			}
			if !complete || next != cursor+2 || !slices.Equal(edits, want) {
				t.Fatalf("early history line facts = %v, cursor %d, complete %v; want %v", edits, next, complete, want)
			}
		})
	}
}

func TestDocumentLineCountIncrementalAndFallback(t *testing.T) {
	check := func(t *testing.T, doc *Document, step string) {
		t.Helper()
		want := strings.Count(doc.Editor.String(), "\n") + 1
		if got := doc.LineCount(); got != want {
			t.Fatalf("%s: LineCount() = %d, want %d (text=%q)", step, got, want, doc.Editor.String())
		}
	}

	path := filepath.Join(t.TempDir(), "sample.txt")
	if err := os.WriteFile(path, []byte("alpha\r\nbeta\r\ngamma"), 0o600); err != nil {
		t.Fatal(err)
	}
	doc, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	check(t, doc, "after open")

	doc.Editor.Insert("x")
	check(t, doc, "single char insert")

	doc.Editor.Insert("\nline2\nline3")
	check(t, doc, "multi-newline insert")

	doc.Editor.SetSelection(text.Range{Start: 0, End: 10})
	doc.Editor.Insert("replaced")
	check(t, doc, "replace crossing newline")

	if !doc.Editor.Undo() {
		t.Fatal("expected Undo to succeed")
	}
	check(t, doc, "after undo")

	if !doc.Editor.Redo() {
		t.Fatal("expected Redo to succeed")
	}
	check(t, doc, "after redo")

	// Force ring-buffer overflow so LineEditsSince returns complete=false and
	// LineCount falls back to an exact full scan and re-syncs the cursor.
	for i := 0; i < 600; i++ {
		if i%2 == 0 {
			doc.Editor.Insert("a\n")
		} else {
			doc.Editor.Insert("b")
		}
		doc.Editor.BreakUndoGroup()
	}
	check(t, doc, "after ring overflow fallback")

	doc.Editor.Insert("\npost-resync")
	check(t, doc, "incremental after resync")

	// Replaced editor must invalidate prior cache and resync cleanly.
	doc.Editor = text.NewEditor("one\ntwo")
	check(t, doc, "after editor replacement")
	doc.Editor.Insert("\nthree")
	check(t, doc, "incremental on replaced editor")
}
