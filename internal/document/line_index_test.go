package document

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/vivaui/viva/text"
)

// naivePosition is the definition Position must preserve: lines are separated
// only by '\n', '\r' is an ordinary rune, and columns count runes.
func naivePosition(value string, caret int) (line, column int) {
	editor := text.NewEditor(value)
	offset := editor.ByteOffset(caret)
	prefix := value[:offset]
	lineStart := strings.LastIndexByte(prefix, '\n') + 1
	line = strings.Count(prefix, "\n") + 1
	column = utf8.RuneCountInString(prefix[lineStart:]) + 1
	return line, column
}

func randomText(rng *rand.Rand, maxRunes int) string {
	alphabet := []string{
		"a", "Z", "9", " ", "_",
		"\n", "\r", "\r\n",
		"中", "文", "😀", "é", "\u0301",
	}
	var b strings.Builder
	n := rng.Intn(maxRunes + 1)
	for i := 0; i < n; i++ {
		b.WriteString(alphabet[rng.Intn(len(alphabet))])
	}
	return b.String()
}

func checkPosition(t *testing.T, doc *Document, step string) {
	t.Helper()
	value := doc.Editor.String()
	caret := doc.Editor.Caret()
	wantLine, wantColumn := naivePosition(value, caret)
	line, column := doc.Position()
	if line != wantLine || column != wantColumn {
		t.Fatalf("%s: Position() = %d:%d, want %d:%d (caret %d, text %q)",
			step, line, column, wantLine, wantColumn, caret, value)
	}
}

func TestPositionMatchesNaiveAcrossRandomEdits(t *testing.T) {
	for seed := int64(0); seed < 12; seed++ {
		t.Run(fmt.Sprintf("seed-%d", seed), func(t *testing.T) {
			rng := rand.New(rand.NewSource(seed))
			doc := New("random.txt")
			doc.Editor.Insert(randomText(rng, 40))
			checkPosition(t, doc, "initial")

			for step := 0; step < 600; step++ {
				runes := doc.Editor.RuneCount()
				switch rng.Intn(10) {
				case 0, 1, 2:
					doc.Editor.MoveTo(rng.Intn(runes+1), false)
					doc.Editor.Insert(randomText(rng, 6))
					doc.Editor.BreakUndoGroup()
				case 3, 4:
					doc.Editor.MoveTo(rng.Intn(runes+1), false)
					doc.Editor.DeleteBackward()
				case 5:
					doc.Editor.MoveTo(rng.Intn(runes+1), false)
					doc.Editor.DeleteForward()
				case 6:
					start := rng.Intn(runes + 1)
					end := start + rng.Intn(runes-start+1)
					doc.Editor.ReplaceRange(text.Range{Start: start, End: end}, randomText(rng, 5))
					doc.Editor.BreakUndoGroup()
				case 7:
					doc.Editor.Undo()
				case 8:
					doc.Editor.Redo()
				case 9:
					// Batched, possibly disjoint replacements in one revision.
					var edits []text.Replacement
					attempts := 1 + rng.Intn(3)
					for i := 0; i < attempts && doc.Editor.RuneCount() > 0; i++ {
						total := doc.Editor.RuneCount()
						s := rng.Intn(total + 1)
						e := s + rng.Intn(min(4, total-s)+1)
						edits = append(edits, text.Replacement{Range: text.Range{Start: s, End: e}, Text: randomText(rng, 3)})
					}
					if len(edits) > 0 {
						_ = doc.Editor.ReplaceRanges(edits)
						doc.Editor.BreakUndoGroup()
					}
				}
				checkPosition(t, doc, fmt.Sprintf("step %d", step))
			}

			// Exercise the whole document end and the empty boundary.
			doc.Editor.MoveTo(doc.Editor.RuneCount(), false)
			checkPosition(t, doc, "eof")
			doc.Editor.MoveTo(0, false)
			checkPosition(t, doc, "start")
		})
	}
}

func TestPositionSurvivesJournalOverflow(t *testing.T) {
	doc := New("overflow.txt")
	doc.Editor.Insert("line\n")
	doc.Editor.MoveTo(doc.Editor.RuneCount(), false)
	checkPosition(t, doc, "before overflow")
	// More primitive edits than the 1024-entry line journal retains.
	for i := 0; i < 2500; i++ {
		doc.Editor.Insert("x")
		doc.Editor.BreakUndoGroup()
		if i%3 == 0 {
			doc.Editor.Insert("\n")
			doc.Editor.BreakUndoGroup()
		}
	}
	checkPosition(t, doc, "after overflow")
	doc.Editor.Insert("tail\n中")
	checkPosition(t, doc, "after overflow edit")
}

func TestPositionSurvivesEditorReplacement(t *testing.T) {
	doc := New("replace.txt")
	doc.Editor.Insert("one\ntwo\nthree")
	checkPosition(t, doc, "first editor")

	doc.Editor = text.NewEditor("α\nβ\n中😀\r\nend")
	doc.Editor.MoveTo(doc.Editor.RuneCount(), false)
	checkPosition(t, doc, "replacement editor")
	doc.Editor.MoveTo(0, false)
	checkPosition(t, doc, "replacement start")
}

func TestPositionEmptyAndOnlyNewlines(t *testing.T) {
	for _, value := range []string{"", "\n", "\n\n\n", "\r", "\r\n", "\r\n\r\n"} {
		doc := New("edge.txt")
		doc.Editor.Insert(value)
		for caret := 0; caret <= doc.Editor.RuneCount(); caret++ {
			doc.Editor.MoveTo(caret, false)
			checkPosition(t, doc, fmt.Sprintf("%q caret %d", value, caret))
		}
	}
}

func TestPositionMixedLineEndingsEveryCaret(t *testing.T) {
	value := "a\r\nb\rc\nd中\r\n😀\r\n\r\nend\n中😀é\u0301"
	doc := New("mixed.txt")
	doc.Editor.Insert(value)
	for caret := 0; caret <= doc.Editor.RuneCount(); caret++ {
		doc.Editor.MoveTo(caret, false)
		checkPosition(t, doc, fmt.Sprintf("mixed caret %d", caret))
	}
}

func TestPositionBatchReplaceWithNewlines(t *testing.T) {
	doc := New("batch.txt")
	var b strings.Builder
	for i := 0; i < 80; i++ {
		fmt.Fprintf(&b, "line %d 中文 😀\n", i)
	}
	doc.Editor.Insert(b.String())
	doc.Editor.MoveTo(doc.Editor.RuneCount(), false)
	checkPosition(t, doc, "before batch")

	// Multiple disjoint replacements including CRLF, CR, CJK and emoji, applied
	// both last-to-first (default) and forward in separate revisions.
	for _, forward := range []bool{false, true} {
		runes := doc.Editor.RuneCount()
		edits := []text.Replacement{
			{Range: text.Range{Start: 4, End: 8}, Text: "\r\n新\n"},
			{Range: text.Range{Start: runes / 3, End: runes/3 + 3}, Text: "\r"},
			{Range: text.Range{Start: runes / 2, End: runes/2 + 5}, Text: "中文😀\n\n"},
			{Range: text.Range{Start: runes - 3, End: runes}, Text: "\r\n尾\n"},
		}
		if err := doc.Editor.ReplaceRangesWith(edits, text.ReplaceRangesOptions{Forward: forward}); err != nil {
			t.Fatalf("ReplaceRangesWith(forward=%v): %v", forward, err)
		}
		doc.Editor.BreakUndoGroup()
		doc.Editor.MoveTo(doc.Editor.RuneCount(), false)
		checkPosition(t, doc, fmt.Sprintf("after batch forward=%v", forward))
		for caret := 0; caret <= doc.Editor.RuneCount(); caret += 17 {
			doc.Editor.MoveTo(caret, false)
			checkPosition(t, doc, fmt.Sprintf("forward=%v caret %d", forward, caret))
		}
		if !doc.Editor.Undo() {
			t.Fatalf("undo forward=%v failed", forward)
		}
		doc.Editor.MoveTo(doc.Editor.RuneCount(), false)
		checkPosition(t, doc, fmt.Sprintf("after undo forward=%v", forward))
		if !doc.Editor.Redo() {
			t.Fatalf("redo forward=%v failed", forward)
		}
		doc.Editor.MoveTo(doc.Editor.RuneCount(), false)
		checkPosition(t, doc, fmt.Sprintf("after redo forward=%v", forward))
	}
}

func TestPositionLineIndexRebuildsAfterUndoOfLargeDeletion(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 400; i++ {
		b.WriteString("row ")
		b.WriteString(fmt.Sprint(i))
		b.WriteByte('\n')
	}
	doc := New("undo.txt")
	doc.Editor.Insert(b.String())
	doc.Editor.MoveTo(doc.Editor.RuneCount(), false)
	checkPosition(t, doc, "built")

	// Remove everything from the middle line to EOF in one range.
	value := doc.Editor.String()
	startByte := strings.Index(value, "row 200")
	startRune := utf8.RuneCountInString(value[:startByte])
	doc.Editor.ReplaceRange(text.Range{Start: startRune, End: doc.Editor.RuneCount()}, "")
	doc.Editor.BreakUndoGroup()
	checkPosition(t, doc, "deleted tail")

	if !doc.Editor.Undo() {
		t.Fatal("undo failed")
	}
	checkPosition(t, doc, "undo restored")
	if !doc.Editor.Redo() {
		t.Fatal("redo failed")
	}
	checkPosition(t, doc, "redo deleted")
}

func BenchmarkPositionIncrementalEditAtEOF(b *testing.B) {
	const lines = 160_000
	doc := New("bench.txt")
	doc.Editor.Insert(strings.Repeat("sample text 中😀 and a line break\n", lines))
	doc.Editor.MoveTo(doc.Editor.RuneCount(), false)
	doc.Position()
	b.ReportAllocs()
	for b.Loop() {
		doc.Editor.Insert("a")
		doc.Editor.MoveTo(doc.Editor.RuneCount(), false)
		if line, _ := doc.Position(); line != lines+1 {
			b.Fatalf("line = %d", line)
		}
	}
}

// BenchmarkNaivePositionPrefixScan measures the pre-incremental implementation:
// one strings.Count and one rune count over the whole prefix on every call.
func BenchmarkNaivePositionPrefixScan(b *testing.B) {
	const lines = 160_000
	value := strings.Repeat("sample text 中😀 and a line break\n", lines) + "tail"
	editor := text.NewEditor(value)
	editor.MoveTo(editor.RuneCount(), false)
	b.SetBytes(int64(len(value)))
	b.ReportAllocs()
	for b.Loop() {
		offset := editor.ByteOffset(editor.Caret())
		prefix := value[:offset]
		lineStart := strings.LastIndexByte(prefix, '\n') + 1
		_ = strings.Count(prefix, "\n") + 1
		_ = utf8.RuneCountInString(prefix[lineStart:]) + 1
	}
}

// BenchmarkNaivePositionPerEditPrefixScan includes one keystroke per iteration,
// matching BenchmarkPositionIncrementalEditAtEOF's workload.
func BenchmarkNaivePositionPerEditPrefixScan(b *testing.B) {
	const lines = 160_000
	value := strings.Repeat("sample text 中😀 and a line break\n", lines)
	editor := text.NewEditor(value)
	editor.MoveTo(editor.RuneCount(), false)
	b.ReportAllocs()
	for b.Loop() {
		editor.Insert("a")
		editor.MoveTo(editor.RuneCount(), false)
		current := editor.String()
		offset := editor.ByteOffset(editor.Caret())
		prefix := current[:offset]
		lineStart := strings.LastIndexByte(prefix, '\n') + 1
		_ = strings.Count(prefix, "\n") + 1
		_ = utf8.RuneCountInString(prefix[lineStart:]) + 1
	}
}
