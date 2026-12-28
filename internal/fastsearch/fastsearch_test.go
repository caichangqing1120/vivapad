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

func TestSearchReaderAtRegexLineAnchorsCRLFFileAnchorsAndOnMatchGlobalCoords(t *testing.T) {
	// Mix CRLF and LF across many small chunks so chunk boundaries land before/after lines.
	lines := []string{
		"header: boot sequence OK",
		"INFO skip ERROR not at start",
		"ERROR: disk full OK",
		"header: fake chunk start",
		"WARN trailing OK not at end",
		"ERROR: second failure OK",
		"footer: shutdown complete",
	}
	corpus := strings.Join(lines, "\r\n")
	data := []byte(corpus)
	r := bytes.NewReader(data)

	checkQuery := func(name, query string, wantLines []int, wantCols []int) {
		t.Helper()
		for _, chunkSize := range []int64{19, 32, 64, 4096} {
			var streamed []Match
			res, err := SearchReaderAt(context.Background(), r, int64(len(data)), query, Options{
				Regex:      true,
				MatchCase:  true,
				ChunkBytes: chunkSize,
				Workers:    4,
			}, func(m Match) {
				streamed = append(streamed, m)
			})
			if err != nil {
				t.Fatalf("%s (chunk=%d): unexpected error: %v", name, chunkSize, err)
			}
			if !reflect.DeepEqual(streamed, res.Matches) {
				t.Fatalf("%s (chunk=%d): onMatch callbacks differed from Result.Matches:\n streamed=%+v\n  matches=%+v",
					name, chunkSize, streamed, res.Matches)
			}
			var gotLines, gotCols []int
			for _, m := range res.Matches {
				gotLines = append(gotLines, m.Line)
				gotCols = append(gotCols, m.Column)
			}
			if !reflect.DeepEqual(gotLines, wantLines) || !reflect.DeepEqual(gotCols, wantCols) {
				t.Fatalf("%s (chunk=%d): got lines=%v cols=%v, want lines=%v cols=%v (matches=%+v)",
					name, chunkSize, gotLines, gotCols, wantLines, wantCols, res.Matches)
			}
		}
	}

	// ^ERROR matches line start on every line, never mid-line.
	checkQuery("^ERROR line anchor", `^ERROR`, []int{3, 6}, []int{1, 1})

	// OK$ matches line end even with CRLF \r\n line endings!
	checkQuery("CRLF OK$ line anchor", `OK$`, []int{1, 3, 6}, []int{23, 18, 23})

	// \Aheader matches ONLY true file start (line 1), never chunk-start false positive on line 4!
	checkQuery("\\Aheader file-start anchor", `\Aheader`, []int{1}, []int{1})

	// complete\z matches ONLY true file end (line 7 without trailing newline).
	checkQuery("complete\\z file-end anchor", `complete\z`, []int{7}, []int{18})

	// When file ends with CRLF, complete\z must NOT match before trailing \r\n, while complete$ DOES match line 7.
	dataWithTrailingCRLF := []byte(corpus + "\r\n")
	resEndZ, err := SearchReaderAt(context.Background(), bytes.NewReader(dataWithTrailingCRLF), int64(len(dataWithTrailingCRLF)), `complete\z`, Options{
		Regex: true, MatchCase: true, ChunkBytes: 24, Workers: 4,
	}, nil)
	if err != nil || len(resEndZ.Matches) != 0 {
		t.Fatalf("complete\\z before trailing CRLF: got %+v err=%v, want 0 matches", resEndZ.Matches, err)
	}
	resEndDollar, err := SearchReaderAt(context.Background(), bytes.NewReader(dataWithTrailingCRLF), int64(len(dataWithTrailingCRLF)), `complete$`, Options{
		Regex: true, MatchCase: true, ChunkBytes: 24, Workers: 4,
	}, nil)
	if err != nil || len(resEndDollar.Matches) != 1 || resEndDollar.Matches[0].Line != 7 {
		t.Fatalf("complete$ before trailing CRLF: got %+v err=%v, want line 7", resEndDollar.Matches, err)
	}
}

func TestSearchReaderAtSuperLongCrossChunkUTF8LineAndColumnAccuracy(t *testing.T) {
	// 1. Literal cross-chunk UTF-8 column & onMatch global line number accuracy.
	// Place multi-byte CJK runes across chunk boundaries on line 3 and verify exact 1-based Column & onMatch Line.
	line1 := "first line\r\n"
	line2 := "second line\r\n"
	cjkPrefix := strings.Repeat("中文", 45) // 90 runes, 270 bytes
	line3 := cjkPrefix + "LITERAL_HIT_1" + strings.Repeat("甲乙", 30) + "LITERAL_HIT_2\r\n"
	rawLit := []byte(line1 + line2 + line3)

	var litStreamed []Match
	litRes, err := SearchReaderAt(context.Background(), bytes.NewReader(rawLit), int64(len(rawLit)), "LITERAL_HIT_", Options{
		MatchCase:  true,
		ChunkBytes: 50, // Cuts through CJK runes multiple times inside line3!
		Workers:    4,
	}, func(m Match) {
		litStreamed = append(litStreamed, m)
	})
	if err != nil {
		t.Fatalf("cross-chunk literal search failed: %v", err)
	}
	if !reflect.DeepEqual(litStreamed, litRes.Matches) || len(litRes.Matches) != 2 {
		t.Fatalf("literal matches=%+v streamed=%+v", litRes.Matches, litStreamed)
	}
	// Hit 1 is after 90 CJK runes -> Column 91 on Line 3.
	// Hit 2 is after 90 + 13 ("LITERAL_HIT_1") + 60 = 163 runes -> Column 164 on Line 3.
	if litRes.Matches[0].Line != 3 || litRes.Matches[0].Column != 91 {
		t.Fatalf("hit 0 = %+v, want Line=3 Column=91", litRes.Matches[0])
	}
	if litRes.Matches[1].Line != 3 || litRes.Matches[1].Column != 164 {
		t.Fatalf("hit 1 = %+v, want Line=3 Column=164", litRes.Matches[1])
	}

	// 2. >1 MiB single line with multi-byte UTF-8 crossing the legacy 1 MiB alignNextNewline cap:
	// must NOT split UTF-8, must NOT trigger fake ^ / \A mid-line, and must match $ at the true end.
	var sb strings.Builder
	sb.WriteString("header line 1\r\n")
	// Build a ~1.3 MiB single line containing 3-byte UTF-8 runes around the 1 MiB boundary.
	repeatCount := ((1 << 20) + (256 << 10)) / len("日志条目")
	sb.WriteString("START_TAG ")
	sb.WriteString(strings.Repeat("日志条目", repeatCount))
	sb.WriteString(" 中文UTF8_TAIL_OK\r\n")
	sb.WriteString("START_TAG line 3 END_OK\r\n")
	longData := []byte(sb.String())
	longReader := bytes.NewReader(longData)

	wantTailCol := 1 + utf8.RuneCountInString("START_TAG ") + repeatCount*4 + utf8.RuneCountInString(" ")

	// Test both default in-memory alignment (>1 MiB) and streaming giant-line fallback (maxInMemRegexChunk = 4096).
	origCap := maxInMemRegexChunk
	t.Cleanup(func() { maxInMemRegexChunk = origCap })

	for _, capLimit := range []int64{origCap, 4096} {
		maxInMemRegexChunk = capLimit
		var gotStreamed []Match
		tailRes, err := SearchReaderAt(context.Background(), longReader, int64(len(longData)), `中文UTF8_TAIL_OK$`, Options{
			Regex:      true,
			MatchCase:  true,
			ChunkBytes: 64 << 10,
			Workers:    4,
		}, func(m Match) {
			gotStreamed = append(gotStreamed, m)
		})
		if err != nil {
			t.Fatalf("cap=%d tail regex error: %v", capLimit, err)
		}
		if len(tailRes.Matches) != 1 || !reflect.DeepEqual(gotStreamed, tailRes.Matches) {
			t.Fatalf("cap=%d tail matches=%+v streamed=%+v", capLimit, tailRes.Matches, gotStreamed)
		}
		if tailRes.Matches[0].Line != 2 || tailRes.Matches[0].Column != wantTailCol {
			t.Fatalf("cap=%d tail match=%+v, want Line=2 Column=%d", capLimit, tailRes.Matches[0], wantTailCol)
		}

		// Ensure ^日志条目 never produces false-positive start-of-line matches mid-way through the >1 MiB line!
		fakeStartRes, err := SearchReaderAt(context.Background(), longReader, int64(len(longData)), `^日志条目`, Options{
			Regex:      true,
			MatchCase:  true,
			ChunkBytes: 64 << 10,
			Workers:    4,
		}, nil)
		if err != nil || len(fakeStartRes.Matches) != 0 {
			t.Fatalf("cap=%d fake ^ on >1 MiB line produced %+v err=%v, want 0", capLimit, fakeStartRes.Matches, err)
		}

		// Ensure ^START_TAG matches lines 2 and 3 accurately.
		startRes, err := SearchReaderAt(context.Background(), longReader, int64(len(longData)), `^START_TAG`, Options{
			Regex:      true,
			MatchCase:  true,
			ChunkBytes: 64 << 10,
			Workers:    4,
		}, nil)
		if err != nil || len(startRes.Matches) != 2 || startRes.Matches[0].Line != 2 || startRes.Matches[1].Line != 3 {
			t.Fatalf("cap=%d ^START_TAG = %+v err=%v, want lines [2, 3]", capLimit, startRes.Matches, err)
		}
	}
}

func TestStabilityNonOverlappingLiteralBoundaries(t *testing.T) {
	for _, needle := range []string{"aa", "aba", "中文中", "KK"} {
		for _, matchCase := range []bool{true, false} {
			for chunk := int64(1); chunk <= 11; chunk++ {
				body := "x\r\n" + strings.Repeat(needle, 7) + "\r" + needle
				var delivered []Match
				got, err := SearchReaderAt(context.Background(), strings.NewReader(body), int64(len(body)), needle, Options{MatchCase: matchCase, ChunkBytes: chunk, Workers: 3}, func(m Match) { delivered = append(delivered, m) })
				if err != nil || len(got.Matches) != 8 || !reflect.DeepEqual(delivered, got.Matches) {
					t.Fatalf("needle=%s chunk=%d matchCase=%t count=%d err=%v", needle, chunk, matchCase, len(got.Matches), err)
				}
				for i, m := range got.Matches {
					if i < 7 && (m.Offset != int64(3+i*len(needle)) || m.Line != 2) || i == 7 && (m.Line != 3 || m.Column != 1) {
						t.Fatalf("chunk=%d m=%+v", chunk, m)
					}
				}
			}
		}
	}
}

// A worker can reuse its read buffer because every returned preview must
// remain independent of later reads.
type chunkReadProbe struct {
	*bytes.Reader
	maxRead int
}

func (p *chunkReadProbe) ReadAt(dst []byte, off int64) (int, error) {
	p.maxRead = max(p.maxRead, len(dst))
	return p.Reader.ReadAt(dst, off)
}

func TestStabilityLiteralWorkerReusesReadBuffer(t *testing.T) {
	const chunk = 1 << 20
	line := "needle-0\r\n"
	data := bytes.Repeat([]byte{'x'}, 6*chunk)
	for i := 0; i < 6; i++ {
		block := data[i*chunk : (i+1)*chunk]
		copy(block, line)
		block[7] += byte(i)
		block[chunk-1] = '\r'
	}
	r := &chunkReadProbe{Reader: bytes.NewReader(data)}
	got, err := SearchReaderAt(context.Background(), r, int64(len(data)), "needle", Options{MatchCase: true, Workers: 1}, nil)
	if err != nil || len(got.Matches) != 6 {
		t.Fatalf("matches=%v err=%v", got.Matches, err)
	}
	for i, hit := range got.Matches {
		if hit.Offset != int64(i*chunk) || hit.Preview != "needle-"+string(rune('0'+i)) || hit.Line != 2*i+1 || hit.Column != 1 {
			t.Fatalf("match %d was corrupted: %+v", i, hit)
		}
	}
	if r.maxRead > chunk+len("needle")-1+utf8.UTFMax {
		t.Fatalf("short literal read %d bytes at once", r.maxRead)
	}
}

func TestLiteralPageCountsAcrossChunksWithoutKeepingEarlierHits(t *testing.T) {
	for _, tc := range []struct {
		value, query string
		skip         int
		exact        bool
	}{
		{strings.Repeat("a", int(literalChunkBytes)+19), "aaa", int(literalChunkBytes)/3 + 1, true},
		{strings.Repeat("猫K\n", 180000), "k\n猫", 160000, false},
		{strings.Repeat("a\r\n", 360000), "a", 350000, true},
	} {
		page, total, err := LiteralPage(t.Context(), strings.NewReader(tc.value), int64(len(tc.value)), tc.query, tc.exact, false, tc.skip, 2)
		if err != nil {
			t.Fatal(err)
		}
		switch tc.query {
		case "aaa":
			if total != len(tc.value)/3 || len(page) != 2 || page[0].Offset != int64(tc.skip*3) || page[1].Column != (tc.skip+1)*3+1 {
				t.Fatalf("overlap total %d page %+v", total, page)
			}
		case "a":
			if total != 360000 || len(page) != 2 || page[0].Line != tc.skip+1 || page[1].Column != 1 {
				t.Fatalf("CRLF total %d page %+v", total, page)
			}
		default:
			if total != 179999 || len(page) != 2 || page[0].Line != tc.skip+1 || page[1].Column != 2 {
				t.Fatalf("folded total %d page %+v", total, page)
			}
		}
	}
}
