package searchspec

import (
	"reflect"
	"testing"
)

func TestClassifyRuneAndWholeWordUnicodeSemantics(t *testing.T) {
	cases := []struct {
		name  string
		value string
		query string
		opts  Options
		want  []string
	}{
		{
			name:  "CJK whole word surrounded by spaces and punctuation",
			value: "这是测试文本 这是 测试 文本 foo(测试) 测试_后缀",
			query: "测试",
			opts:  Options{MatchCase: true, WholeWord: true},
			want:  []string{"测试", "测试"},
		},
		{
			name:  "CJK regex whole word matches standalone tokens",
			value: "日志: 中文模式 嵌套中文模式版 (中文模式)",
			query: "中文模式",
			opts:  Options{MatchCase: true, WholeWord: true, Regex: true},
			want:  []string{"中文模式", "中文模式"},
		},
		{
			name:  "English and underscore whole word",
			value: "foo foo_bar _foo foo123 (foo) foo-bar 中文foo foo中文",
			query: "foo",
			opts:  Options{MatchCase: true, WholeWord: true},
			want:  []string{"foo", "foo", "foo"},
		},
		{
			name:  "Punctuation whole word operator boundaries",
			value: "a==b == === !==",
			query: "==",
			opts:  Options{MatchCase: true, WholeWord: true},
			want:  []string{"==", "=="},
		},
		{
			name:  "Combining mark stays attached to word",
			value: "cafe\u0301 cafe (cafe)",
			query: "cafe",
			opts:  Options{MatchCase: true, WholeWord: true},
			want:  []string{"cafe", "cafe"},
		},
		{
			name:  "Leading or trailing whitespace never matches whole word",
			value: " foo ",
			query: " foo",
			opts:  Options{MatchCase: true, WholeWord: true},
			want:  nil,
		},
		{
			name:  "Case-insensitive Unicode whole word",
			value: "Key_token Key KEY (key)",
			query: "key",
			opts:  Options{MatchCase: false, WholeWord: true},
			want:  []string{"Key", "KEY", "key"},
		},
		{
			name:  "Overlapping multi-word literal whole word",
			value: "xa b a b a",
			query: "a b a",
			opts:  Options{MatchCase: true, WholeWord: true},
			want:  []string{"a b a"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spans, err := FindAllString(tc.value, tc.query, tc.opts)
			if err != nil {
				t.Fatalf("FindAllString failed: %v", err)
			}
			var got []string
			for _, sp := range spans {
				got = append(got, tc.value[sp.Start:sp.End])
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %q, want %q (spans=%+v)", got, tc.want, spans)
			}
		})
	}
}

func TestIsWholeWordBytesWithContextAcrossChunkEdges(t *testing.T) {
	buf := []byte("测试")
	if !IsWholeWordBytesWithContext(buf, 0, len(buf), ' ', true, ' ', true) {
		t.Fatal("expected match surrounded by spaces across chunk edges")
	}
	if IsWholeWordBytesWithContext(buf, 0, len(buf), '中', true, ' ', true) {
		t.Fatal("unexpected match when preceding chunk ends with CJK word rune")
	}
	if IsWholeWordBytesWithContext(buf, 0, len(buf), ' ', true, '_', true) {
		t.Fatal("unexpected match when next chunk starts with underscore")
	}
	if !IsWholeWordBytesWithContext(buf, 0, len(buf), '(', true, ')', true) {
		t.Fatal("expected match bounded by punctuation across chunk edges")
	}
}

func TestValidateAndPatternHelpers(t *testing.T) {
	if err := Validate("", Options{Regex: true}); err != nil {
		t.Fatalf("empty query rejected: %v", err)
	}
	if err := Validate("[invalid", Options{Regex: true}); err == nil {
		t.Fatal("invalid regex accepted")
	}
	if err := Validate(string([]byte{0xff, 0xfe}), Options{}); err == nil {
		t.Fatal("invalid UTF-8 query accepted")
	}
	if got := BuildPattern("测试", Options{WholeWord: true, MatchCase: false}); got != "(?i)测试" {
		t.Fatalf("BuildPattern injected unexpected boundary: %q", got)
	}
	if lit := ExtractRequiredLiteral(`ERROR:\s+trace_id=[0-9a-f]+`); lit != "trace_id=" {
		t.Fatalf("ExtractRequiredLiteral = %q, want trace_id=", lit)
	}
	reAnchor, _ := CompileRegexp(`^foo`, Options{Regex: true, MatchCase: true})
	if RegexCanResumeOnSuffix(reAnchor) {
		t.Fatal("anchored regex reported resumable on suffix")
	}
	rePlain, _ := CompileRegexp(`foo\d+`, Options{Regex: true, MatchCase: true})
	if !RegexCanResumeOnSuffix(rePlain) {
		t.Fatal("plain consuming regex reported non-resumable on suffix")
	}
	if got := BuildPattern(`^ERROR`, Options{Regex: true, MatchCase: true}); got != `(?m)^ERROR` {
		t.Fatalf("BuildPattern regex = %q, want (?m)^ERROR", got)
	}
	if b, e := InspectFileAnchors(reAnchor); b || e {
		t.Fatalf("line anchor ^foo reported as file anchor: begin=%v end=%v", b, e)
	}
	reFileAnchor, _ := CompileRegexp(`\Aheader.*footer\z`, Options{Regex: true, MatchCase: true})
	if b, e := InspectFileAnchors(reFileAnchor); !b || !e {
		t.Fatalf("InspectFileAnchors(\\A...\\z) = (%v, %v), want (true, true)", b, e)
	}
}
