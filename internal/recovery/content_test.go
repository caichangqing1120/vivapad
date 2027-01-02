package recovery

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func FuzzRecoveryContentLimits(f *testing.F) {
	f.Add("猫🙂\n\t<&>\u2028\u2029\u0001", "abc", uint16(2), uint16(4))
	f.Add("a\xff", "", uint16(0), uint16(1))
	f.Add("", "a\n\r\x00\\\"", uint16(0), uint16(1))
	f.Fuzz(func(t *testing.T, a, b string, left, right uint16) {
		if len(a)+len(b) > 8192 {
			return
		}
		start, end := int(left)%(len(a)+2), int(right)%(len(a)+2)
		tab := Tab{Name: "test", Content: a, SelectionStart: start, SelectionEnd: end}
		valid := utf8.ValidString(a) && max(start, end) <= utf8.RuneCountInString(a)
		if (validateTabFields(tab, false) == nil) != valid {
			t.Fatalf("selection %d:%d in %q", start, end, a)
		}
		if !utf8.ValidString(a) || !utf8.ValidString(b) {
			return
		}
		x, _ := json.Marshal(a)
		y, _ := json.Marshal(b)
		encoded := len(x) + len(y)
		tabs := []Tab{tab, {Content: b}}
		if !encodedContentsFit(tabs, encoded) || encodedContentsFit(tabs, encoded-1) {
			t.Fatalf("encoded length for %q and %q, want %d", a, b, encoded)
		}
	})
}

func FuzzRecoveryShardEncoding(f *testing.F) {
	f.Add("draft", "猫🙂\n\t<&>\u2028\u2029\u0001")
	f.Add("field: \"content\":\"\"", "")
	f.Add("draft", strings.Repeat("x", (64<<10)-1)+"🙂中\u2029\n\\\"")
	f.Add("中文", strings.Repeat("\r\n", 32768)+"🚀")
	f.Fuzz(func(t *testing.T, name, content string) {
		if len(name)+len(content) > 256<<10 || !utf8.ValidString(content) {
			return
		}
		tab := Tab{Name: name, Content: content, FoldedHeaders: []int{0}, Pinned: true}
		want, err := json.Marshal(tabShard{Version: version, Tab: tab})
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		buf.WriteString("old draft")
		if err := encodeTabShard(&buf, tab); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(buf.Bytes(), want) {
			t.Fatalf("encoded bytes differ from version %d JSON for %d bytes of text", version, len(content))
		}
	})
}

func TestInvalidRecoverySelectionPreservesDraft(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery.json")
	valid := Tab{Name: "draft", Content: "猫🙂\nabc", FoldedHeaders: []int{1}, LineEndings: "W", SelectionStart: 6, SelectionEnd: 1}
	save := func(tab Tab) error { return Save(path, State{Active: 0, Tabs: []Tab{tab}}) }
	if err := save(valid); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []Tab{
		{Name: "draft", Content: valid.Content, SelectionStart: 7},
		{Name: "draft", Content: valid.Content, SelectionEnd: 7},
		{Name: "draft", Content: valid.Content, SelectionEnd: -1},
		{Name: "draft", Content: valid.Content, FoldedHeaders: []int{2}},
		{Name: "draft", Content: valid.Content, LineEndings: "LW"},
		{Name: "draft", Content: "\xff"},
	} {
		if err := save(bad); err == nil {
			t.Fatalf("accepted invalid editor state: %+v", bad)
		}
		got, err := Load(path)
		if err != nil || len(got.Tabs) != 1 || got.Tabs[0].Content != valid.Content || got.Tabs[0].LineEndings != "W" || got.Tabs[0].SelectionStart != 6 || got.Tabs[0].SelectionEnd != 1 {
			t.Fatalf("backup changed: %+v, %v", got, err)
		}
	}
}

func BenchmarkRecoveryTextChecks(b *testing.B) {
	for _, tc := range []struct{ name, line string }{
		{"code", "package main\n// sample for syntax highlighting\nfunc call(x int) int { return x + 1 }\n"},
		{"cjk", "中文文本与方向键编辑\n"},
		{"escape", "<>&\x00\u2028\u2029"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			tab := Tab{Name: "draft", Content: strings.Repeat(tc.line, (10<<20)/len(tc.line)), SelectionStart: 2, SelectionEnd: 5}
			b.ReportAllocs()
			for b.Loop() {
				if err := validateTabFields(tab, false); err != nil {
					b.Fatal(err)
				}
				_ = tabFitsLimit(tab, maxBytes)
			}
		})
	}
}

func TestRecoveryReusesScratchAcrossDifferentDrafts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	var buf bytes.Buffer
	for _, content := range []string{strings.Repeat("draft\n", 8192), "猫", "", "\u2028\n<text>\t", strings.Repeat("新", 2048)} {
		s := State{Tabs: []Tab{{Name: "draft", Content: content}, {Name: "second", Content: "other"}}}
		if err := save(path, s, &buf); err != nil {
			t.Fatal(err)
		}
		got, err := Load(path)
		if err != nil || len(got.Tabs) != 2 || got.Tabs[0].Content != content || got.Tabs[1].Content != "other" {
			t.Fatalf("restored content differs after %d bytes, %v", len(content), err)
		}
	}
}

func BenchmarkRecoveryDraftBurst(b *testing.B) {
	path := filepath.Join(b.TempDir(), "state.json")
	line := "package main\n// sample for syntax highlighting\nfunc call(x int) int { return x + 1 }\n"
	s := State{Tabs: []Tab{{Name: "draft", Content: strings.Repeat(line, (10<<20)/len(line))}}}
	var buf bytes.Buffer
	b.ReportAllocs()
	for b.Loop() {
		s.Tabs[0].SelectionStart++
		if err := save(path, s, &buf); err != nil {
			b.Fatal(err)
		}
	}
}
