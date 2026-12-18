package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"vivapad/internal/document"
	"vivapad/internal/largefile"
)

// TestPerfBenchSuite is invoked by `go run ./tools/perfbench` with VIVAPAD_PERFBENCH_OUT set.
// During regular `go test ./...`, it skips immediately.
func TestPerfBenchSuite(t *testing.T) {
	outPath := os.Getenv("VIVAPAD_PERFBENCH_OUT")
	if outPath == "" {
		t.Skip("set VIVAPAD_PERFBENCH_OUT or run `go run ./tools/perfbench -quick`")
	}
	mode := os.Getenv("VIVAPAD_PERFBENCH_MODE")
	if mode == "" {
		mode = "quick"
	}
	dir := t.TempDir()
	metrics := make(map[string]float64)

	// 1. Cold start to first paint
	t0 := time.Now()
	st := newStartupModelMode(nil, filepath.Join(dir, "step-cold", "session.json"), false)
	sess, err := headless.Open(newConfig(st), nil, headless.Options{Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := sess.Driver().Pump(); err != nil {
		t.Fatal(err)
	}
	metrics["cold_start_ms"] = float64(time.Since(t0).Microseconds()) / 1000.0
	runtime.GC()
	metrics["idle_rss_mb"] = sampleProcessRSSMB()
	sess.Close()
	closeBenchModel(st)

	// 2. Keypress-to-repaint p99 on 10 MB Go file (scaled in quick mode to 2 MB / 30 keys)
	size10 := 10 << 20
	keyIters := 120
	if mode == "quick" {
		size10 = 2 << 20
		keyIters = 30
	}
	goFile := filepath.Join(dir, "bench.go")
	writeRepeatingFixture(t, goFile, "package bench\n// sample line for syntax highlight and edit latency\nfunc Handle(x int) int { return x + 1 }\n", size10)
	metrics["key_10mb_p99_ms"] = measureKeypressP99(t, goFile, filepath.Join(dir, "step-10mb", "session.json"), keyIters)

	// 3. Keypress-to-repaint p99 on 30 MB JSON (lightweight 16-64 MiB tier; 18 MB / 20 keys in quick mode)
	size30 := 30 << 20
	key30 := 60
	if mode == "quick" {
		size30 = 18 << 20
		key30 = 20
	}
	jsonFile := filepath.Join(dir, "bench30.json")
	writeRepeatingFixture(t, jsonFile, `{"ts":"2026-12-06T08:00:00Z","level":"INFO","service":"gateway","latency_ms":12}`+"\n", size30)
	metrics["key_30mb_p99_ms"] = measureKeypressP99(t, jsonFile, filepath.Join(dir, "step-30mb", "session.json"), key30)

	// 4. 1 GB sparse file first paint
	sparsePath := filepath.Join(dir, "sparse-1gb.log")
	sf, err := os.Create(sparsePath)
	if err != nil {
		t.Fatal(err)
	}
	header := []byte("2026-12-06T00:00:01Z INFO boot sequence started\n")
	if _, err := sf.Write(header); err != nil {
		t.Fatal(err)
	}
	if err := sf.Truncate(1 << 30); err != nil {
		t.Fatal(err)
	}
	_ = sf.Close()
	tSparse := time.Now()
	stLarge := newStartupModelMode([]string{sparsePath}, filepath.Join(dir, "step-sparse", "session.json"), false)
	sessLarge, err := headless.Open(newConfig(stLarge), nil, headless.Options{Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := sessLarge.Driver().Pump(); err != nil {
		t.Fatal(err)
	}
	metrics["open_1gb_sparse_ms"] = float64(time.Since(tSparse).Microseconds()) / 1000.0
	sessLarge.Close()
	closeBenchModel(stLarge)

	// 5. Large log scroll frame p95 (quick: 120k lines / 40 frames; full: 1M lines / 120 frames)
	lineCount := 1_000_000
	scrollFrames := 120
	if mode == "quick" {
		lineCount = 120_000
		scrollFrames = 40
	}
	logPath := filepath.Join(dir, "scroll.log")
	writeLogFixture(t, logPath, lineCount)
	var stScroll *model
	if mode == "quick" {
		withLargeFileThreshold(1<<20, func() {
			stScroll = newStartupModelMode([]string{logPath}, filepath.Join(dir, "step-scroll", "session.json"), false)
		})
	} else {
		stScroll = newStartupModelMode([]string{logPath}, filepath.Join(dir, "step-scroll", "session.json"), false)
	}
	sessScroll, err := headless.Open(newConfig(stScroll), nil, headless.Options{Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	_ = sessScroll.Driver().Pump()
	scrollTimes := make([]float64, 0, scrollFrames)
	for i := 0; i < scrollFrames; i++ {
		ts := time.Now()
		_ = sessScroll.Driver().Scroll(gfx.ScrollEvent{X: 400, Y: 400, DeltaY: 120})
		_ = sessScroll.Driver().Pump()
		scrollTimes = append(scrollTimes, float64(time.Since(ts).Microseconds())/1000.0)
	}
	sort.Float64s(scrollTimes)
	metrics["scroll_1m_p95_ms"] = benchPct(scrollTimes, 0.95)
	sessScroll.Close()
	closeBenchModel(stScroll)

	// 6. Large literal search (64 MB quick, 256 MB full)
	searchBytes := 256 << 20
	if mode == "quick" {
		searchBytes = 64 << 20
	}
	searchFile := filepath.Join(dir, "search.log")
	writeRepeatingFixture(t, searchFile, "2026-12-06T08:01:02Z INFO worker=7 status=ok duration=3ms\n", searchBytes)
	f, err := os.OpenFile(searchFile, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("2026-12-06T08:59:59Z ERROR NEEDLE_CRITICAL_FAULT trace=xyz\n")
	_ = f.Close()
	lf, err := largefile.Open(searchFile)
	if err != nil {
		t.Fatal(err)
	}
	tSearch := time.Now()
	_, _, _ = lf.Find(context.Background(), "NEEDLE_CRITICAL_FAULT", largefile.SearchOptions{MatchCase: true}, 0, true)
	metrics["search_literal_ms"] = float64(time.Since(tSearch).Microseconds()) / 1000.0
	_ = lf.Close()

	// 7. Crash recovery flush latency
	stRec := newStartupModelMode(nil, filepath.Join(dir, "step-recovery", "session.json"), false)
	stRec.space.Current().Editor.Insert(string(bytes.Repeat([]byte("recovery payload line\n"), 2048)))
	tRec := time.Now()
	stRec.queueRecovery(false)
	if err := stRec.recoveryWriter.Wait(); err != nil {
		t.Fatal(err)
	}
	metrics["recovery_flush_ms"] = float64(time.Since(tRec).Microseconds()) / 1000.0
	closeBenchModel(stRec)

	encoded, err := json.Marshal(metrics)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outPath, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
}

func closeBenchModel(st *model) {
	if st == nil {
		return
	}
	for _, doc := range st.space.Documents {
		st.dropDocPerfCaches(doc)
		if async := st.asyncHighlighters[doc]; async != nil {
			async.Close()
			delete(st.asyncHighlighters, doc)
		}
		if lf := doc.LargeFile(); lf != nil {
			_ = lf.Close()
		}
	}
	if st.recoveryWriter != nil {
		_ = st.recoveryWriter.Wait()
	}
	if st.unregisterCrashHook != nil {
		st.unregisterCrashHook()
	}
}

func measureKeypressP99(t *testing.T, filePath, sessionPath string, iters int) float64 {
	t.Helper()
	st := newStartupModelMode([]string{filePath}, sessionPath, false)
	defer closeBenchModel(st)
	sess, err := headless.Open(newConfig(st), nil, headless.Options{Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	drv := sess.Driver()
	if err := drv.Pump(); err != nil {
		t.Fatal(err)
	}
	samples := make([]float64, 0, iters)
	doc := st.space.Current()
	for i := 0; i < iters; i++ {
		t0 := time.Now()
		doc.Editor.Insert("a")
		st.invalidator.Invalidate()
		if err := drv.Pump(); err != nil {
			t.Fatal(err)
		}
		samples = append(samples, float64(time.Since(t0).Microseconds())/1000.0)
	}
	sort.Float64s(samples)
	return benchPct(samples, 0.99)
}

func writeRepeatingFixture(t *testing.T, path, chunk string, totalBytes int) {
	t.Helper()
	block := bytes.Repeat([]byte(chunk), max(1, (256<<10)/len(chunk)))
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	written := 0
	for written < totalBytes {
		n := len(block)
		if totalBytes-written < n {
			n = totalBytes - written
		}
		if _, err := f.Write(block[:n]); err != nil {
			t.Fatal(err)
		}
		written += n
	}
}

func writeLogFixture(t *testing.T, path string, lines int) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var buf bytes.Buffer
	levels := [...]string{"INFO", "INFO", "DEBUG", "WARN", "ERROR"}
	for i := 0; i < lines; i++ {
		fmt.Fprintf(&buf, "2026-12-06T08:%02d:%02d.%03dZ %s service=api req=%d ok\n",
			(i/60000)%60, (i/1000)%60, i%1000, levels[i%len(levels)], i)
		if buf.Len() >= 256<<10 {
			if _, err := f.Write(buf.Bytes()); err != nil {
				t.Fatal(err)
			}
			buf.Reset()
		}
	}
	if buf.Len() > 0 {
		_, _ = f.Write(buf.Bytes())
	}
}

func benchPct(sorted []float64, q float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(math.Ceil(q*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

func fallbackMemStatsMB() float64 {
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	if mem.HeapInuse > 0 {
		return float64(mem.HeapInuse+mem.StackInuse) / (1024 * 1024)
	}
	return float64(mem.Sys) / (1024 * 1024)
}

func withLargeFileThreshold(threshold int64, fn func()) {
	oldThr := document.LargeFileThreshold
	document.LargeFileThreshold = threshold
	defer func() {
		document.LargeFileThreshold = oldThr
	}()
	fn()
}

func TestPerfBenchRSSSamplingAndThresholdRestore(t *testing.T) {
	rss := sampleProcessRSSMB()
	if rss <= 0 || math.IsNaN(rss) || math.IsInf(rss, 0) {
		t.Fatalf("sampleProcessRSSMB() = %v, want finite positive MiB", rss)
	}
	orig := document.LargeFileThreshold
	func() {
		defer func() {
			if r := recover(); r == nil {
				t.Fatal("expected panic inside withLargeFileThreshold")
			}
		}()
		withLargeFileThreshold(1<<20, func() {
			if document.LargeFileThreshold != 1<<20 {
				t.Fatalf("threshold inside callback = %d, want %d", document.LargeFileThreshold, 1<<20)
			}
			panic("simulated failure")
		})
	}()
	if document.LargeFileThreshold != orig {
		t.Fatalf("document.LargeFileThreshold = %d after panic, want restored %d", document.LargeFileThreshold, orig)
	}
}
