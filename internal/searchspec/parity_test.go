package searchspec_test

import (
	"bytes"
	"context"
	"reflect"
	"strings"
	"testing"

	"vivapad/internal/document"
	"vivapad/internal/fastsearch"
	"vivapad/internal/searchspec"
)

func TestWholeWordParityAcrossDocumentFastsearchAndSearchspec(t *testing.T) {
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
			docSpans, _, err := document.MatchesInTextWithLimit(context.Background(), corpus, tc.query, document.SearchOptions{
				MatchCase: tc.matchCase,
				WholeWord: true,
				Regex:     tc.regex,
			}, 1000)
			if err != nil {
				t.Fatalf("document.MatchesInTextWithLimit: %v", err)
			}
			var want [][2]int
			for _, sp := range docSpans {
				want = append(want, [2]int{sp.Start, sp.End})
			}

			specSpans, err := searchspec.FindAllString(corpus, tc.query, searchspec.Options{
				MatchCase: tc.matchCase,
				WholeWord: true,
				Regex:     tc.regex,
			})
			if err != nil {
				t.Fatalf("searchspec.FindAllString: %v", err)
			}
			var gotSpec [][2]int
			for _, sp := range specSpans {
				gotSpec = append(gotSpec, [2]int{sp.Start, sp.End})
			}
			if !reflect.DeepEqual(gotSpec, want) {
				t.Fatalf("searchspec mismatch vs document:\n got=%v\nwant=%v", gotSpec, want)
			}

			for _, chunkBytes := range []int64{0, 17, 32, 64} {
				fRes, err := fastsearch.SearchReaderAt(context.Background(), bytes.NewReader(data), int64(len(data)), tc.query, fastsearch.Options{
					MatchCase:  tc.matchCase,
					WholeWord:  true,
					Regex:      tc.regex,
					ChunkBytes: chunkBytes,
					Workers:    4,
				}, nil)
				if err != nil {
					t.Fatalf("fastsearch(chunk=%d): %v", chunkBytes, err)
				}
				var gotFast [][2]int
				for _, m := range fRes.Matches {
					gotFast = append(gotFast, [2]int{int(m.Offset), int(m.End)})
				}
				if !reflect.DeepEqual(gotFast, want) {
					t.Fatalf("fastsearch(chunk=%d) mismatch vs document:\n got=%v\nwant=%v", chunkBytes, gotFast, want)
				}
			}
		})
	}
}
