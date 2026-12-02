package largefile

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

const (
	perfLineBytes   = 128
	perfWindowLines = 300
	perfNeedle      = "PERF_UNIQUE_ERROR"
	// M12's 200 MiB viewer budget. TotalAlloc below is a conservative upper
	// bound on additional live heap, including allocations freed between samples.
	perfHeapLimit = 40 << 20
	// Go 1.26.11, darwin/arm64 baselines: 631 allocs for open/first screen/full
	// index/close, 48,240 for 80 scrolling windows, 30 for a full-file search.
	// Rounded to about 2x to allow compiler/platform variation without timing gates.
	perfOpenAllocsLimit   = 1300
	perfScrollAllocsLimit = 97000
	perfSearchAllocsLimit = 64
)

// Stream a reusable 1 MiB block rather than retaining the whole fixture in heap.
// A single marker near EOF makes search scan the entire file and return a hit.
func perfLogFixture(t *testing.T, size int64) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "synthetic.log")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })
	line := bytes.Repeat([]byte{'x'}, perfLineBytes)
	copy(line, "2026-12-02T12:00:00Z INFO request completed ")
	line[len(line)-1] = '\n'
	block := bytes.Repeat(line, (1<<20)/len(line))
	for left := size; left > 0; {
		chunk := block[:min(int64(len(block)), left)]
		if _, err := file.Write(chunk); err != nil {
			t.Fatal(err)
		}
		left -= int64(len(chunk))
	}
	if _, err := file.WriteAt([]byte(perfNeedle), size-perfLineBytes); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func perfWindow(t *testing.T, file *File, first int) {
	t.Helper()
	lines, err := file.Window(first, perfWindowLines, 0, 0)
	if err != nil || len(lines) != perfWindowLines {
		t.Fatalf("window at %d: %d lines, %v", first, len(lines), err)
	}
	for index, line := range lines {
		if line.Number != first+index || line.Offset != int64(first+index-1)*perfLineBytes || len(line.Text) != perfLineBytes-1 || line.Clipped {
			t.Fatalf("window at %d: unexpected line %+v", first, line)
		}
	}
}

func TestPerfOpenFirstScreenAndHeap200MiB(t *testing.T) {
	const size = 200 << 20
	path := perfLogFixture(t, size)
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	var sampledPeak uint64
	sample := func() {
		runtime.ReadMemStats(&after)
		if after.HeapAlloc > before.HeapAlloc {
			sampledPeak = max(sampledPeak, after.HeapAlloc-before.HeapAlloc)
		}
	}
	start := time.Now()
	file, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	perfWindow(t, file, 1)
	firstScreen := time.Since(start)
	sample()
	progress := indexed(t, file)
	sample()
	if progress.Size != size || progress.Lines != size/perfLineBytes+1 {
		t.Fatalf("index: %+v", progress)
	}
	// Touch more than cachePages distinct pages to include cache fill/eviction.
	for page := range 64 {
		first := 1 + page*(progress.Lines-perfWindowLines-1)/63
		perfWindow(t, file, first)
		sample()
	}
	allocated := after.TotalAlloc - before.TotalAlloc
	t.Logf("200 MiB: open + first %d lines = %s; sampled additional heap = %.3f MiB; peak additional heap upper bound (TotalAlloc delta) = %.3f MiB; cache = %.3f MiB",
		perfWindowLines, firstScreen, float64(sampledPeak)/(1<<20), float64(allocated)/(1<<20), float64(file.CacheBytes())/(1<<20))
	if allocated >= perfHeapLimit {
		t.Fatalf("additional heap upper bound = %d bytes, want < %d", allocated, perfHeapLimit)
	}
	// Include the complete background index and join it before each run ends,
	// so scheduling cannot move index allocations outside the measured operation.
	allocs := testing.AllocsPerRun(5, func() {
		file, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		perfWindow(t, file, 1)
		indexed(t, file)
	})
	t.Logf("200 MiB open + first screen + full index + close: %.0f allocs/op", allocs)
	if allocs > perfOpenAllocsLimit {
		t.Fatalf("open allocs/op = %.0f, want <= %d", allocs, perfOpenAllocsLimit)
	}
}

func TestPerfScrollAndSearch10MiB(t *testing.T) {
	const size = 10 << 20
	file, err := Open(perfLogFixture(t, size))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	indexed(t, file)
	// Read 80 successive pages, covering the 10 MiB file and exceeding the LRU.
	scroll := func() {
		for page := range size / pageSize {
			perfWindow(t, file, 1+page*pageSize/perfLineBytes)
		}
	}
	start := time.Now()
	scroll()
	scrollTime := time.Since(start)
	scrollAllocs := testing.AllocsPerRun(5, scroll)
	search := func() {
		result, err := file.Search(context.Background(), perfNeedle, SearchOptions{MatchCase: true}, MaxMatches)
		if err != nil || len(result.Matches) != 1 || result.Truncated {
			t.Fatalf("search: %+v, %v", result, err)
		}
		hit := result.Matches[0]
		if hit.Offset != size-perfLineBytes || hit.Line != size/perfLineBytes || hit.Column != 1 || hit.End != hit.Offset+int64(len(perfNeedle)) {
			t.Fatalf("search hit: %+v", hit)
		}
	}
	start = time.Now()
	search()
	searchTime := time.Since(start)
	searchAllocs := testing.AllocsPerRun(5, search)
	t.Logf("10 MiB: scroll 80 pages = %s, %.0f allocs/op; full-file search with EOF hit = %s, %.0f allocs/op",
		scrollTime, scrollAllocs, searchTime, searchAllocs)
	if scrollAllocs > perfScrollAllocsLimit {
		t.Errorf("scroll allocs/op = %.0f, want <= %d", scrollAllocs, perfScrollAllocsLimit)
	}
	if searchAllocs > perfSearchAllocsLimit {
		t.Errorf("search allocs/op = %.0f, want <= %d", searchAllocs, perfSearchAllocsLimit)
	}
}
