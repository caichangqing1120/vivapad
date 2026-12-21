package largefile

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
)

// serialOverlaySearch is the pre-parallel reference implementation: a single
// sequential line scan over a materialized snapshot of the edited overlay.
func serialOverlaySearch(t *testing.T, o *Overlay, query string, options SearchOptions, limit int) SearchResult {
	t.Helper()
	data := overlayBytes(t, o)
	check := func() error { return nil }
	var result SearchResult
	err := scanMatchesWithGroupsSource(check, bytes.NewReader(data), int64(len(data)), query, options, true,
		func(hit Match, _ []int, _ int64) bool {
			if hit.Offset == hit.End {
				return true
			}
			if len(result.Matches) == limit {
				result.Truncated = true
				return false
			}
			result.Matches = append(result.Matches, hit)
			return true
		})
	if err != nil {
		t.Fatalf("serial search %q: %v", query, err)
	}
	return result
}

func serialOverlayFind(t *testing.T, o *Overlay, query string, options SearchOptions, boundary int64, backward bool) (Match, bool) {
	t.Helper()
	data := overlayBytes(t, o)
	check := func() error { return nil }
	reader := bytes.NewReader(data)
	hit, found, err := findInScan(query, options, boundary, backward,
		func(visit func(Match, []int, int64) bool) error {
			return scanMatchesWithGroupsSource(check, reader, int64(len(data)), query, options, false, visit)
		},
		func(start, end int64) (int, error) {
			return countRunesFromReader(check, reader, start, end)
		})
	if err != nil {
		t.Fatalf("serial find %q: %v", query, err)
	}
	return hit, found
}

func compareSearchResults(t *testing.T, label string, got, want SearchResult) {
	t.Helper()
	if got.Truncated != want.Truncated || len(got.Matches) != len(want.Matches) {
		t.Fatalf("%s: got %d matches (truncated=%v), want %d (truncated=%v)",
			label, len(got.Matches), got.Truncated, len(want.Matches), want.Truncated)
	}
	for i := range want.Matches {
		g, w := got.Matches[i], want.Matches[i]
		if g.Offset != w.Offset || g.End != w.End || g.Line != w.Line || g.Column != w.Column {
			t.Fatalf("%s match %d: got %+v, want %+v", label, i, g, w)
		}
		if g.Preview != w.Preview {
			t.Fatalf("%s match %d preview: got %q, want %q", label, i, g.Preview, w.Preview)
		}
	}
}

func compareFind(t *testing.T, label string, got Match, gotFound bool, want Match, wantFound bool) {
	t.Helper()
	if gotFound != wantFound {
		t.Fatalf("%s: found = %v, want %v", label, gotFound, wantFound)
	}
	if !wantFound {
		return
	}
	if got.Offset != want.Offset || got.End != want.End || got.Line != want.Line || got.Column != want.Column {
		t.Fatalf("%s: got %+v, want %+v", label, got, want)
	}
}

func buildParallelOverlayFixture(t *testing.T) *Overlay {
	t.Helper()
	var b strings.Builder
	line := "2026-12-20T00:00:00Z INFO service=gateway row=%06d token=tokA42 payload=abcdefghijklmnop\n"
	for b.Len() < 5<<20 {
		fmt.Fprintf(&b, line, b.Len()/len(line))
	}
	b.WriteString("suffix alpha7-7 occurrence\n")
	o, _ := openOverlay(t, []byte(b.String()))

	// Piece boundaries, cross-chunk hits and explicit insert/delete edges.
	if err := o.Insert(2<<20, []byte("INSERTED_NEEDLE_ALPHA\n")); err != nil {
		t.Fatal(err)
	}
	if err := o.Delete(1<<20, 1<<20+97); err != nil {
		t.Fatal(err)
	}
	if err := o.Replace(o.Len()/2, o.Len()/2+12, []byte("REPLACED_NEEDLE_BETA")); err != nil {
		t.Fatal(err)
	}
	// A literal match that straddles the parallel 4 MiB chunk boundary.
	if err := o.Insert(4<<20-8, []byte("CROSS_BOUNDARY_NEEDLE")); err != nil {
		t.Fatal(err)
	}
	// An insert followed by a delete inside the inserted text joins the two
	// surviving ends across a deletion boundary ("DELETE" + "_NEEDLE").
	if err := o.Insert(512<<10, []byte("DELETE_JOIN_NEEDLE")); err != nil {
		t.Fatal(err)
	}
	if err := o.Delete(512<<10+6, 512<<10+11); err != nil {
		t.Fatal(err)
	}
	if err := o.Insert(o.Len(), []byte("\nTAIL_NEEDLE_EOF\n")); err != nil {
		t.Fatal(err)
	}
	return o
}

func serialOverlayPCRE(t *testing.T, o *Overlay, query string, options SearchOptions, limit int) SearchResult {
	t.Helper()
	data := overlayBytes(t, o)
	res, err := SearchLinePCREReaderAt(context.Background(), bytes.NewReader(data), int64(len(data)), query, options, limit)
	if err != nil {
		t.Fatalf("serial PCRE %q: %v", query, err)
	}
	return res
}

func TestOverlaySearchMatchesSerialReference(t *testing.T) {
	o := buildParallelOverlayFixture(t)
	if o.Len() < 4<<20 {
		t.Fatalf("fixture too small: %d", o.Len())
	}
	ctx := context.Background()
	cases := []struct {
		name    string
		query   string
		options SearchOptions
		pcre    bool
	}{
		{"literal-cross-boundary", "CROSS_BOUNDARY_NEEDLE", SearchOptions{MatchCase: true}, false},
		{"literal-inserted", "INSERTED_NEEDLE_ALPHA", SearchOptions{MatchCase: true}, false},
		{"literal-replaced", "REPLACED_NEEDLE_BETA", SearchOptions{MatchCase: true}, false},
		{"literal-delete-boundary", "DELETE_NEEDLE", SearchOptions{MatchCase: true}, false},
		{"literal-tail", "TAIL_NEEDLE_EOF", SearchOptions{MatchCase: true}, false},
		{"literal-folded", "inserted_needle_alpha", SearchOptions{}, false},
		{"literal-common", "token=tokA42", SearchOptions{}, false},
		{"literal-whole-word", "token", SearchOptions{WholeWord: true}, false},
		{"regex", `alpha(\d+)-`, SearchOptions{Regex: true, MatchCase: true}, false},
		{"regex-folded", `INSERTED_NEEDLE_\w+`, SearchOptions{Regex: true}, false},
		{"pcre-backref", `alpha(\d+)-\1`, SearchOptions{Regex: true, MatchCase: true}, true},
		{"pcre-lookbehind", `(?<=alpha)(\d+)-\1`, SearchOptions{Regex: true, MatchCase: true}, true},
		{"anchored", `\A2026-12-20T00:00:00Z`, SearchOptions{Regex: true, MatchCase: true}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var want SearchResult
			if tc.pcre {
				want = serialOverlayPCRE(t, o, tc.query, tc.options, 32)
			} else {
				want = serialOverlaySearch(t, o, tc.query, tc.options, 32)
			}
			got, err := o.Search(ctx, tc.query, tc.options, 32)
			if err != nil {
				t.Fatalf("parallel Search: %v", err)
			}
			compareSearchResults(t, tc.name, got, want)
		})
	}
}

func TestOverlaySearchTruncatesAtLimitLikeSerial(t *testing.T) {
	o := buildParallelOverlayFixture(t)
	for _, limit := range []int{1, 5, 32} {
		for _, tc := range []struct {
			query   string
			options SearchOptions
			pcre    bool
		}{
			{"token=tokA42", SearchOptions{}, false},
			{`alpha(\d+)-`, SearchOptions{Regex: true, MatchCase: true}, false},
			{`alpha(\d+)-\1`, SearchOptions{Regex: true, MatchCase: true}, true},
		} {
			var want SearchResult
			if tc.pcre {
				want = serialOverlayPCRE(t, o, tc.query, tc.options, limit)
			} else {
				want = serialOverlaySearch(t, o, tc.query, tc.options, limit)
			}
			got, err := o.Search(context.Background(), tc.query, tc.options, limit)
			if err != nil {
				t.Fatalf("limit %d query %q: %v", limit, tc.query, err)
			}
			compareSearchResults(t, fmt.Sprintf("limit=%d %q", limit, tc.query), got, want)
			if len(got.Matches) > limit {
				t.Fatalf("limit %d query %q returned %d matches", limit, tc.query, len(got.Matches))
			}
		}
	}
}

func TestOverlayFindMatchesSerialReference(t *testing.T) {
	o := buildParallelOverlayFixture(t)
	ctx := context.Background()
	size := o.Len()
	boundaries := []int64{0, 1, 512 << 10, 1 << 20, size / 3, size / 2, 4 << 20, size - 1, size}
	queries := []struct {
		query   string
		options SearchOptions
		pcre    bool
	}{
		{"CROSS_BOUNDARY_NEEDLE", SearchOptions{MatchCase: true}, false},
		{"DELETE_NEEDLE", SearchOptions{MatchCase: true}, false},
		{"token=tokA42", SearchOptions{}, false},
		{"token", SearchOptions{WholeWord: true}, false},
		{`alpha(\d+)-`, SearchOptions{Regex: true, MatchCase: true}, false},
		{`alpha(\d+)-\1`, SearchOptions{Regex: true, MatchCase: true}, true},
		{`(?<=alpha)(\d+)-\1`, SearchOptions{Regex: true, MatchCase: true}, true},
		{`\A2026-12-20T00:00:00Z`, SearchOptions{Regex: true, MatchCase: true}, false},
	}
	for _, q := range queries {
		// Every boundary uses the same immutable reference result.
		var reference []Match
		if q.pcre {
			reference = serialOverlayPCRE(t, o, q.query, q.options, MaxMatches).Matches
		}
		for _, boundary := range boundaries {
			for _, backward := range []bool{false, true} {
				label := fmt.Sprintf("%q boundary=%d backward=%v", q.query, boundary, backward)
				var want Match
				var wantFound bool
				if q.pcre {
					want, wantFound = pickDirectionalLargeMatch(reference, boundary, backward)
				} else {
					want, wantFound = serialOverlayFind(t, o, q.query, q.options, boundary, backward)
				}
				got, gotFound, err := o.Find(ctx, q.query, q.options, boundary, backward)
				if err != nil {
					t.Fatalf("%s: %v", label, err)
				}
				compareFind(t, label, got, gotFound, want, wantFound)
			}
		}
	}
}

func TestOverlaySearchDoesNotPolluteViewportCache(t *testing.T) {
	o := buildParallelOverlayFixture(t)
	// Warm the renderer's viewport cache.
	if _, err := o.base.Window(1, 20, 0, 0); err != nil {
		t.Fatal(err)
	}
	before := o.base.CacheBytes()
	if before == 0 {
		t.Skip("viewport cache did not warm")
	}
	if _, err := o.Search(context.Background(), "token=tokA42", SearchOptions{}, 32); err != nil {
		t.Fatal(err)
	}
	if _, _, err := o.Find(context.Background(), "CROSS_BOUNDARY_NEEDLE", SearchOptions{MatchCase: true}, 0, false); err != nil {
		t.Fatal(err)
	}
	if after := o.base.CacheBytes(); after != before {
		t.Fatalf("search changed viewport cache: %d -> %d bytes", before, after)
	}
}

func TestOverlaySearchCancellationAndStaleEdit(t *testing.T) {
	o := buildParallelOverlayFixture(t)

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := o.Search(canceled, "token=tokA42", SearchOptions{}, 32); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled search err = %v, want context.Canceled", err)
	}
	if _, _, err := o.Find(canceled, "token=tokA42", SearchOptions{}, 0, false); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled find err = %v, want context.Canceled", err)
	}

	// Deterministically edit the overlay from inside the first snapshot read.
	var once sync.Once
	overlaySearchReadHook = func() {
		once.Do(func() {
			_ = o.Insert(0, []byte("concurrent-edit "))
		})
	}
	defer func() { overlaySearchReadHook = nil }()
	_, err := o.Search(context.Background(), "CROSS_BOUNDARY_NEEDLE", SearchOptions{MatchCase: true}, 32)
	if !errors.Is(err, ErrOverlayStaleSearch) {
		t.Fatalf("search during edit err = %v, want ErrOverlayStaleSearch", err)
	}
}

func TestOverlaySnapshotReadAtConcurrentEdits(t *testing.T) {
	o := buildParallelOverlayFixture(t)
	snapshot, err := o.SnapshotReaderAt()
	if err != nil {
		t.Fatal(err)
	}
	defer snapshot.Close()
	want := overlayBytes(t, o)

	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			buf := make([]byte, 64<<10)
			for off := int64(0); off < snapshot.Size(); off += int64(len(buf)) {
				length := min(int64(len(buf)), snapshot.Size()-off)
				if _, err := snapshot.ReadAt(buf[:length], off); err != nil {
					t.Errorf("snapshot read at %d: %v", off, err)
					return
				}
			}
		}()
	}
	// Concurrent edits must not disturb an already captured snapshot.
	for i := 0; i < 20; i++ {
		if err := o.Insert(o.Len(), []byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	wg.Wait()
	got := make([]byte, snapshot.Size())
	if _, err := snapshot.ReadAt(got, 0); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("snapshot content changed after concurrent edits")
	}
}
func TestStabilityPCRENext(t *testing.T) {
	o, _ := openOverlay(t, []byte(strings.Repeat("ab\n", 2200)))
	if e := o.Insert(0, []byte("xx\n")); e != nil {
		t.Fatal(e)
	}
	for _, b := range []int64{3 * 2001, 3 * 2101} {
		h, ok, e := o.Find(context.Background(), "a(?=b)", SearchOptions{Regex: true}, b, false)
		if e != nil || !ok || h.Offset != b {
			t.Errorf("boundary %d => match %+v ok=%t e=%v", b, h, ok, e)
		}
	}
}
func TestStabilityOverlayCR(t *testing.T) {
	for _, term := range []string{"\r", "\n", "\r\n"} {
		o, _ := openOverlay(t, []byte(strings.Repeat("abc"+term, (2<<20)/4+8)+"needle"))
		if e := o.Insert(0, []byte("xx"+term)); e != nil {
			t.Fatal(e)
		}
		for _, regex := range []bool{false, true} {
			opt := SearchOptions{Regex: regex, MatchCase: true}
			r, e := o.Search(context.Background(), "needle", opt, 5)
			w := serialOverlaySearch(t, o, "needle", opt, 5)
			if e != nil || len(r.Matches) != 1 || r.Matches[0].Line != w.Matches[0].Line || r.Matches[0].Column != w.Matches[0].Column {
				t.Errorf("eol=%q regex=%t results=%+v serial=%+v err=%v", term, regex, r, w, e)
			}
		}
	}
}
func TestStabilityOverlayChunk(t *testing.T) {
	o, _ := openOverlay(t, []byte(strings.Repeat("x", (4<<20)-2)+"aaaaa\n"))
	if e := o.Insert(0, []byte("x")); e != nil {
		t.Fatal(e)
	}
	opt := SearchOptions{MatchCase: true}
	r, e := o.Search(context.Background(), "aa", opt, 5)
	w := serialOverlaySearch(t, o, "aa", opt, 5)
	if e != nil {
		t.Fatal(e)
	}
	compareSearchResults(t, "spanning chunk", r, w)
}
func TestStabilityPCREBackwardBeyondLimit(t *testing.T) {
	o, _ := openOverlay(t, []byte(strings.Repeat("ab\n", 2200)))
	for _, b := range []int64{0, o.Len()} {
		h, ok, e := o.Find(context.Background(), "a(?=b)", SearchOptions{Regex: true}, b, true)
		if e != nil || !ok || h.Line != 2200 {
			t.Errorf("backward boundary %d => %+v %v %v", b, h, ok, e)
		}
	}
}
