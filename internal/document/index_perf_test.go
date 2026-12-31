package document

import (
	"slices"
	"strings"
	"testing"

	"github.com/vivaui/viva/text"
)

func TestLineIndexBuildAllocationBound(t *testing.T) {
	value := strings.Repeat("log entry\n", 65536)
	got := testing.AllocsPerRun(5, func() {
		if idx := buildLineIndex(value); idx.totalLines != 65537 {
			t.Fatal(idx.totalLines)
		}
	})
	if got > 300 {
		t.Fatalf("65537 lines took %g allocations, want roughly one per 256-line chunk", got)
	}
}

func BenchmarkLineIndexBuild(b *testing.B) {
	for _, tc := range []struct{ name, value string }{
		{"single", strings.Repeat("a", 10<<20)},
		{"log", strings.Repeat("0123456789012345678901234567890123456789\n", 250000)},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = buildLineIndex(tc.value)
			}
		})
	}
}

func BenchmarkGoToLineNearEnd(b *testing.B) {
	doc := newDocument("mixed.txt", text.NewEditor(strings.Repeat("x😀中文\n", 200000)))
	doc.Position()
	b.ReportAllocs()
	for b.Loop() {
		if !doc.GoToLine(200000) || doc.Editor.Caret() != 999995 {
			b.Fatal("wrong target")
		}
		doc.Editor.MoveTo(0, false)
	}
}

func TestUniformEndingsAvoidExpandedLineTable(t *testing.T) {
	doc := newDocument("uniform", text.NewEditor(strings.Repeat("row\n", 4096)))
	if doc.MixedLineEndings() || doc.EOLSequence() != "" || len(doc.EOLLabels(nil)) != 0 {
		t.Fatalf("uniform endings expanded into %d redundant strings", len(doc.EOLLabels(nil)))
	}
	mixed := strings.Repeat("L", 4095) + "W"
	if err := doc.RestoreEOLSequence(mixed); err != nil {
		t.Fatal(err)
	}
	if !doc.MixedLineEndings() || doc.LineEndingAt(4095) != "\r\n" || doc.EOLSequence() != mixed {
		t.Fatal("mixed labels lost")
	}
	if err := doc.RestoreLineEndings(LF, ""); err != nil {
		t.Fatal(err)
	}
	if doc.MixedLineEndings() || doc.LineEndingAt(4095) != "\n" || len(doc.EOLLabels(nil)) != 0 {
		t.Fatal("mixed state survived return to LF")
	}
}

func BenchmarkNormalizeEndings(b *testing.B) {
	crlf := strings.Repeat("hello world\r\n", 200000)
	for _, tc := range []struct{ name, value string }{{"crlf", crlf}, {"late-mix", crlf + "x\ny\r"}} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_, _, _ = normalizeLineEndings(tc.value)
			}
		})
	}
}

func FuzzLineIndexNavigation(f *testing.F) {
	f.Add("a\r\n猫\né\n", "🙂\n", uint16(2), uint16(3))
	f.Add(strings.Repeat("文\n", 513), "\n", uint16(510), uint16(515))
	f.Add("", "", uint16(0), uint16(0))
	f.Fuzz(func(t *testing.T, source, insert string, a, z uint16) {
		if len(source)+len(insert) > 4096 {
			return
		}
		doc := newDocument("positions", text.NewEditor(source))
		check := func() {
			t.Helper()
			value := doc.Editor.String()
			starts := []int{0}
			for i, c := range value {
				if c == '\n' {
					starts = append(starts, i+1)
				}
			}
			if got := doc.LineCount(); got != len(starts) {
				t.Fatalf("count %d want %d", got, len(starts))
			}
			for _, i := range []int{0, int(a) % len(starts), int(z) % len(starts), len(starts) - 1} {
				if !doc.GoToLine(i+1) || doc.Editor.ByteOffset(doc.Editor.Caret()) != starts[i] {
					t.Fatalf("line %d offset, want %d", i+1, starts[i])
				}
				if got := doc.LineAtByte(starts[i]); got != i+1 {
					t.Fatalf("at byte %d got %d want %d", starts[i], got, i+1)
				}
				if line, col := doc.Position(); line != i+1 || col != 1 {
					t.Fatalf("position %d,%d want %d,1", line, col, i+1)
				}
			}
			if doc.GoToLine(0) || doc.GoToLine(len(starts)+1) || doc.LineAtByte(-1) != 1 || doc.LineAtByte(len(value)+1) != len(starts) {
				t.Fatal("outside document")
			}
		}
		check()
		n := doc.Editor.RuneCount() + 1
		doc.Editor.SetSelection(text.Range{Start: int(a) % n, End: int(z) % n})
		doc.Editor.Insert(insert)
		check()
		if doc.Editor.Undo() {
			check()
			if !doc.Editor.Redo() {
				t.Fatal("lost redo")
			}
			check()
		}
		doc.Editor = text.NewEditor(insert)
		check()
	})
}

func FuzzNormalizedLineEndingsRoundTrip(f *testing.F) {
	for _, s := range []string{"", "a\r\nb\rc\n", "a\r\r\n\n文", "\r\n\r\n", "\n\n\r\n", "x\ry\rz"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, original string) {
		if len(original) > 65536 {
			return
		}
		normalized, def, breaks := normalizeLineEndings(original)
		var b strings.Builder
		if strings.Contains(normalized, "\r") {
			t.Fatal("unconverted CR")
		}
		lines := strings.Split(normalized, "\n")
		if len(breaks) > 0 && (len(breaks) != len(lines)-1 || slices.IndexFunc(breaks, func(eol string) bool { return eol != def }) < 0 || def != breaks[0]) {
			t.Fatalf("inconsistent newline labels %q", breaks)
		}
		for i, line := range lines {
			if i > 0 {
				eol := def
				if len(breaks) > 0 {
					eol = breaks[i-1]
				}
				b.WriteString(eol)
			}
			b.WriteString(line)
		}
		if b.String() != original {
			t.Fatalf("normalization changed bytes from %q to %q", original, b.String())
		}
	})
}

func TestMixedLabelsRemainExactAfterDefaultChanges(t *testing.T) {
	doc := newDocument("mixed", text.NewEditor("文\na\n🙂\n"))
	for _, tc := range []struct {
		seq, want string
		mixed     bool
		bytes     int
	}{
		{"WML", "文\r\na\r🙂\n", true, 12},
		{"WWW", "文\r\na\r\n🙂\r\n", false, 14},
		{"LLL", "文\na\n🙂\n", false, 11},
	} {
		if err := doc.RestoreEOLSequence(tc.seq); err != nil {
			t.Fatal(err)
		}
		if got := doc.MixedLineEndings(); got != tc.mixed {
			t.Fatalf("%q mixed %v", tc.seq, got)
		}
		value, err := doc.physicalValue(doc.Editor.String())
		if err != nil || value != tc.want {
			t.Fatalf("sequence %s gives %q, %v", tc.seq, value, err)
		}
		if got := doc.SummaryCounts(0, doc.Editor.RuneCount()); got.Bytes != tc.bytes || got.SelectedBytes != tc.bytes {
			t.Fatalf("wrong counts for %s: %+v", tc.seq, got)
		}
		labels := doc.EOLLabels(nil)
		if tc.seq == "LLL" && len(labels) != 0 || tc.seq != "LLL" && len(labels) != 3 {
			t.Fatalf("%s labels %v", tc.seq, labels)
		}
	}
}
