package fastsearch

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"unicode/utf8"

	"vivapad/internal/searchspec"
)

func TestSearchReaderAtBoundaryOverlapAndPrefilter(t *testing.T) {
	// Place a literal token directly across the 64-byte chunk boundary.
	var b strings.Builder
	b.WriteString(strings.Repeat("x", 60))
	b.WriteString("BOUNDARY_TOKEN")
	b.WriteString("\nline2 foo=bar\nline3 BOUNDARY_TOKEN\n")
	data := []byte(b.String())
	r := bytes.NewReader(data)

	var streamed atomic.Int32
	res, err := SearchReaderAt(context.Background(), r, int64(len(data)), "BOUNDARY_TOKEN", Options{
		MatchCase:  true,
		ChunkBytes: 64,
		Workers:    4,
	}, func(Match) { streamed.Add(1) })
	if err != nil {
		t.Fatalf("SearchReaderAt: %v", err)
	}
	if len(res.Matches) != 2 || streamed.Load() != 2 {
		t.Fatalf("got %d matches (streamed %d), want 2: %+v", len(res.Matches), streamed.Load(), res.Matches)
	}
	if res.Matches[0].Offset != 60 || res.Matches[0].Line != 1 || res.Matches[1].Line != 3 {
		t.Fatalf("unexpected match locations: %+v", res.Matches)
	}

	// Required literal extraction + regex search.
	if lit := ExtractRequiredLiteral(`ERROR:\s+trace_id=[0-9a-f]+`); lit != "trace_id=" {
		t.Fatalf("ExtractRequiredLiteral = %q, want trace_id=", lit)
	}
	rRes, err := SearchReaderAt(context.Background(), r, int64(len(data)), `line\d+\s+BOUNDARY`, Options{
		Regex:      true,
		MatchCase:  true,
		ChunkBytes: 64,
		Workers:    2,
	}, nil)
	if err != nil || len(rRes.Matches) != 1 || rRes.Matches[0].Line != 3 {
		t.Fatalf("regex search unexpected: err=%v res=%+v", err, rRes)
	}
}

func TestSearchReaderAtUnicodeFoldEarlyCutoffAndCancel(t *testing.T) {
	// 'İ' (U+0130, 2 UTF-8 bytes) folds differently in bytes.ToLower; verify exact byte offsets and valid UTF-8 preview.
	prefix := strings.Repeat("İ", 30) + " "
	line := prefix + strings.Repeat("中文日志内容", 40) + " ÜNİCODE_KEY\n"
	data := []byte(line)
	res, err := SearchReaderAt(context.Background(), bytes.NewReader(data), int64(len(data)), "üni\u0307code_key", Options{
		MatchCase: false,
	}, nil)
	if err != nil {
		t.Fatalf("unicode fold search failed: %v", err)
	}
	// Also search exact case-folded ASCII+Unicode mix ('K' Kelvin sign U+212A == 'k' under Unicode fold).
	kelvin := []byte(strings.Repeat("İ", 25) + " KEY_TOKEN end\n")
	kRes, err := SearchReaderAt(context.Background(), bytes.NewReader(kelvin), int64(len(kelvin)), "key_token", Options{
		MatchCase: false,
	}, nil)
	if err != nil || len(kRes.Matches) != 1 {
		t.Fatalf("kelvin fold search: err=%v res=%+v", err, kRes)
	}
	gotSlice := string(kelvin[kRes.Matches[0].Offset:kRes.Matches[0].End])
	if gotSlice != "KEY_TOKEN" {
		t.Fatalf("byte offset mismatch: got %q, want %q", gotSlice, "KEY_TOKEN")
	}
	if len(res.Matches) > 0 && !utf8.ValidString(res.Matches[0].Preview) {
		t.Fatalf("invalid UTF-8 preview: %q", res.Matches[0].Preview)
	}
	cjkLine := []byte(strings.Repeat("中", 90) + " TARGET\n")
	cRes, err := SearchReaderAt(context.Background(), bytes.NewReader(cjkLine), int64(len(cjkLine)), "TARGET", Options{MatchCase: true}, nil)
	if err != nil || len(cRes.Matches) != 1 || !utf8.ValidString(cRes.Matches[0].Preview) {
		t.Fatalf("CJK preview truncation broke UTF-8: err=%v res=%+v", err, cRes)
	}

	// Early cutoff when chunk 0 fills MaxMatches.
	dense := bytes.Repeat([]byte("hit\n"), 2000)
	dRes, err := SearchReaderAt(context.Background(), bytes.NewReader(dense), int64(len(dense)), "hit", Options{
		MatchCase:  true,
		ChunkBytes: 256,
		MaxMatches: 5,
		Workers:    4,
	}, nil)
	if err != nil || len(dRes.Matches) != 5 || !dRes.Truncated || dRes.Matches[0].Line != 1 || dRes.Matches[4].Line != 5 {
		t.Fatalf("early cutoff unexpected: err=%v res=%+v", err, dRes)
	}

	// Caller context cancellation propagates error.
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := SearchReaderAt(cctx, bytes.NewReader(dense), int64(len(dense)), "hit", Options{}, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestSearchReaderAtWholeWordParityWithDocumentSearch(t *testing.T) {
	corpus := strings.Join([]string{
		"这是测试文本 这是 测试 文本 foo(测试) 测试_后缀",
		"foo foo_bar _foo foo123 (foo) foo-bar 中文foo foo中文 FOO",
		"a==b == === !== ==c",
		"cafe\u0301 cafe (cafe) Key Key_token (KEY)",
		"xa b a b a",
		"alpha_beta beta (beta) βeta 测试beta",
	}, "\n") + "\n"

	cases := []struct {
		name      string
		query     string
		matchCase bool
		regex     bool
	}{
		{"CJK literal case-sensitive", "测试", true, false},
		{"CJK literal case-insensitive", "测试", false, false},
		{"CJK regex", "测试", true, true},
		{"English+underscore literal case-sensitive", "foo", true, false},
		{"English+underscore literal case-insensitive", "foo", false, false},
		{"English regex", "foo", false, true},
		{"Punctuation literal", "==", true, false},
		{"Punctuation regex", "==", true, true},
		{"Combining mark boundary", "cafe", true, false},
		{"Unicode Kelvin fold", "key", false, false},
		{"Overlapping multi-word literal", "a b a", true, false},
		{"Greek/CJK neighbor boundary", "beta", true, false},
		{"Anchored regex whole word", `(?m)^foo`, true, true},
	}

	data := []byte(corpus)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			docSpans, err := searchspec.FindAllString(corpus, tc.query, searchspec.Options{
				MatchCase: tc.matchCase,
				WholeWord: true,
				Regex:     tc.regex,
			})
			if err != nil {
				t.Fatalf("searchspec.FindAllString: %v", err)
			}
			var want [][2]int64
			for _, sp := range docSpans {
				want = append(want, [2]int64{int64(sp.Start), int64(sp.End)})
			}

			// Test across multiple small chunk sizes to exercise cross-chunk whole-word edges.
			for _, chunkBytes := range []int64{0, 17, 32, 64} {
				res, err := SearchReaderAt(context.Background(), bytes.NewReader(data), int64(len(data)), tc.query, Options{
					MatchCase:  tc.matchCase,
					WholeWord:  true,
					Regex:      tc.regex,
					ChunkBytes: chunkBytes,
					Workers:    4,
				}, nil)
				if err != nil {
					t.Fatalf("SearchReaderAt(chunk=%d): %v", chunkBytes, err)
				}
				var got [][2]int64
				for _, m := range res.Matches {
					got = append(got, [2]int64{m.Offset, m.End})
				}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("chunk=%d mismatch:\n got=%v\nwant=%v", chunkBytes, got, want)
				}
			}
		})
	}
}

func TestSearchReaderAtWholeWordRegexRejectedBeforeLimit(t *testing.T) {
	// Many non-whole-word occurrences followed by valid whole-word hits must not be cut off by limit.
	text := strings.Repeat("foobar ", 50) + "foo " + strings.Repeat("barfoo ", 50) + "foo\n"
	data := []byte(text)
	res, err := SearchReaderAt(context.Background(), bytes.NewReader(data), int64(len(data)), "foo", Options{
		MatchCase:  true,
		WholeWord:  true,
		Regex:      true,
		MaxMatches: 2,
	}, nil)
	if err != nil {
		t.Fatalf("SearchReaderAt: %v", err)
	}
	if len(res.Matches) != 2 || res.Truncated {
		t.Fatalf("got %d matches (truncated=%v), want 2 non-truncated: %+v", len(res.Matches), res.Truncated, res.Matches)
	}
}
