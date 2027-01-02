package largefile

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/dlclark/regexp2/v2"
)

func TestIsLineScopedPCRE(t *testing.T) {
	for _, ok := range []string{
		`foo(?=bar)`, `foo(?=success)`, `bar(?!skip)`, `(?<status>\d+)`, `(?<=status=)\w+`,
		`(\w+)-\1`, `(?i)error`, `(?-s)foo.bar`, `(?im:warn)`,
	} {
		if !IsLineScopedPCRE(ok) {
			t.Fatalf("expected %q to be line-scoped", ok)
		}
	}
	for _, bad := range []string{`foo\nbar`, `a\rb`, "literal\nnewline", `foo\x0abar`, `foo\u000abar`, `(?s)foo.*bar`, `(?is:foo.*bar)`, `[\s\S]+`, `foo\Rbar`} {
		if IsLineScopedPCRE(bad) {
			t.Fatalf("expected %q NOT to be line-scoped", bad)
		}
	}
}

func TestSearchLinePCRELookaroundAndBackrefAcrossChunks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "big.log")
	var b strings.Builder
	// Generate > 1.2 MiB so multiple chunks execute in parallel.
	filler := "2026-12-06T08:00:00Z INFO normal=ok payload=0123456789abcdef0123456789abcdef\n"
	b.WriteString("2026-12-06T08:00:00Z ERROR user=alice token=foo-foo ok\n")
	for b.Len() < 1_300_000 {
		b.WriteString(filler)
	}
	b.WriteString("2026-12-06T08:59:59Z ERROR user=bob token=bar-bar ok\n")
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}

	lf, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer lf.Close()

	// Positive lookbehind + backreference (true PCRE syntax rejected by RE2).
	res, err := lf.SearchLinePCRE(context.Background(), `(?<=token=)(\w+)-\1`, SearchOptions{Regex: true, MatchCase: true}, 10)
	if err != nil {
		t.Fatalf("SearchLinePCRE: %v", err)
	}
	if len(res.Matches) != 2 {
		t.Fatalf("got %d matches, want 2: %+v", len(res.Matches), res.Matches)
	}
	if res.Matches[0].Line != 1 || res.Matches[1].Line <= 10000 {
		t.Fatalf("unexpected line numbers: %+v", res.Matches)
	}

	// Multiline PCRE rejected cleanly without leaking input text.
	if _, err := lf.SearchLinePCRE(context.Background(), `(?s)alice.*bob`, SearchOptions{Regex: true}, 10); !errors.Is(err, ErrPCREMultilineUnsupported) {
		t.Fatalf("expected ErrPCREMultilineUnsupported, got %v", err)
	}

	// Cancelled caller context must return context.Canceled rather than partial nil-error results.
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := lf.SearchLinePCRE(cctx, `(?<=user=)\w+`, SearchOptions{Regex: true}, 10); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

// Hold chunk zero until a later worker signals the failure. An internal
// cancellation must not replace the original read error in the result.
type failingPCREReader struct {
	*strings.Reader
	failed chan struct{}
	cause  error
}

func (r *failingPCREReader) ReadAt(p []byte, off int64) (int, error) {
	if off == 0 {
		select {
		case <-r.failed:
			time.Sleep(10 * time.Millisecond)
		case <-time.After(3 * time.Second):
			return 0, errors.New("second worker did not run")
		}
	} else if len(p) > 4096 {
		close(r.failed)
		return 0, r.cause
	}
	return r.Reader.ReadAt(p, off)
}

func TestPCREParallelScanPreservesFirstFailure(t *testing.T) {
	if runtime.NumCPU() < 2 {
		t.Skip("requires two reader workers")
	}
	data := strings.Repeat("abc\n", 400000)
	cause := errors.New("snapshot read failed")
	reader := &failingPCREReader{strings.NewReader(data), make(chan struct{}), cause}
	_, err := SearchLinePCREReaderAt(context.Background(), reader, int64(len(data)), "a(?=b)", SearchOptions{Regex: true}, 5)
	if !errors.Is(err, cause) {
		t.Fatalf("got %v, want original error %v", err, cause)
	}
}

func TestPCRERejectsTruncatedSnapshot(t *testing.T) {
	const body = "line 1\nline 2\n"
	got, err := SearchLinePCREReaderAt(context.Background(), strings.NewReader(body), int64(len(body)+1), "line(?= )", SearchOptions{Regex: true}, 10)
	if !errors.Is(err, io.ErrUnexpectedEOF) || len(got.Matches) != 0 {
		t.Fatalf("partial snapshot returned %v, %v", got, err)
	}
}

func TestPCRESparseLookbehindSkipsUnrelatedLines(t *testing.T) {
	const query = `(?<=alpha)(\d+)-\1`
	allocs := func(lines int) float64 {
		data := strings.Repeat("2026-12-20T00:00:00Z INFO service=gateway token=tokA42\r\n", lines) + "中文 alpha7-7"
		return testing.AllocsPerRun(5, func() {
			res, err := SearchLinePCREReaderAt(context.Background(), strings.NewReader(data), int64(len(data)), query, SearchOptions{MatchCase: true}, 5)
			if err != nil || len(res.Matches) != 1 || res.Matches[0].Line != lines+1 || res.Matches[0].Column != 9 || res.Matches[0].Offset != int64(len(data)-3) {
				t.Fatalf("wrong sparse result: %+v, %v", res, err)
			}
		})
	}
	// Both inputs fit in one chunk. Unrelated rows must not allocate per row.
	if short, long := allocs(16), allocs(2048); long > short+64 {
		t.Fatalf("unrelated lines added allocations: 16 lines %.0f, 2048 lines %.0f", short, long)
	}
}

func BenchmarkPCRESparseLog(b *testing.B) {
	body := strings.Repeat("2026-12-20T00:00:00Z INFO service=gateway token=tokA42 payload=abcdefghijklmnop\n", 65536) + "suffix alpha7-7 occurrence\n"
	for _, pattern := range []string{`(?<=alpha)(\d+)-\1`, `(?<=a)(\d+)-\1`} {
		b.Run(pattern, func(b *testing.B) {
			b.SetBytes(int64(len(body)))
			b.ReportAllocs()
			for b.Loop() {
				m, ok, err := findLinePCRE(b.Context(), strings.NewReader(body), int64(len(body)), pattern, SearchOptions{MatchCase: true}, 0, false)
				if err != nil || !ok || m.Line != 65537 {
					b.Fatalf("%+v, %v, %v", m, ok, err)
				}
			}
		})
	}
}

func TestPCRETimeoutAndCancellation(t *testing.T) {
	body := strings.Repeat("a", 128) + "private data"
	_, err := SearchLinePCREReaderAt(t.Context(), strings.NewReader(body), int64(len(body)), "^(a+)+$", SearchOptions{MatchCase: true}, 5)
	if err != ErrPCRELineTimeout {
		t.Fatalf("want sanitized timeout, got %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	_, err = searchLinePCRE(ctx, strings.NewReader(body), int64(len(body)), "a(?=a)", SearchOptions{}, 5, nil, func(Match) {
		calls++
		cancel()
	})
	if !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("canceled scan called visitor %d times, returned %v", calls, err)
	}
}

func FuzzPCRELineMatchesUnfiltered(f *testing.F) {
	patterns := []string{
		"(?<=alpha)(\\d+)-\\1", "(?i:alpha)(?=7)", "(?:alpha|beta)(?=7)",
		"(?<!alpha)7", "(?:alpha)?7", "(?=a)|7", "(?<=文🙂)猫", "�a(?=7)",
		"(?<=a)(\\d+)-\\1", "(?=abc)ab", "(?<=ab(cd))ef", "(?>foo|bar)7",
	}
	for i := range patterns {
		for _, fold := range []bool{false, true} {
			f.Add("alpha7-7 ALPHA7 beta7 7 文🙂猫 \xffa7 a11-11 abcdef bar7", uint8(i), fold)
		}
	}
	f.Fuzz(func(t *testing.T, input string, index uint8, fold bool) {
		if len(input) > 1024 || strings.ContainsAny(input, "\r\n") {
			t.Skip()
		}
		query := patterns[int(index)%len(patterns)]
		opts := SearchOptions{MatchCase: !fold}
		got, err := SearchLinePCREReaderAt(t.Context(), strings.NewReader(input), int64(len(input)), query, opts, MaxMatches)
		if err != nil {
			t.Fatal(err)
		}
		flags := regexp2.RegexOptions(regexp2.None)
		if fold {
			flags |= regexp2.IgnoreCase
		}
		re := regexp2.MustCompile(query, flags)
		offsets := make([]int, 0, len(input)+1)
		for at := range input {
			offsets = append(offsets, at)
		}
		offsets = append(offsets, len(input))
		var want SearchResult
		m, err := re.FindStringMatch(input)
		for m != nil && err == nil {
			if m.RuneLength > 0 {
				end := min(len(input), 200)
				for end < len(input) && end > 0 && !utf8.RuneStart(input[end]) {
					end--
				}
				want.Matches = append(want.Matches, Match{
					Line: 1, Column: m.RuneIndex + 1, Offset: int64(offsets[m.RuneIndex]),
					End: int64(offsets[m.RuneIndex+m.RuneLength]), Preview: input[:end],
				})
			}
			m, err = re.FindNextMatch(m)
		}
		if err != nil {
			t.Fatal(err)
		}
		compareSearchResults(t, query, got, want)
	})
}
