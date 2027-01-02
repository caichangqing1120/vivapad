package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"vivapad/internal/document"
	"vivapad/internal/largefile"
)

type perfBenchCaseResult struct {
	Metrics   map[string]float64 `json:"metrics"`
	PeakRSSMB float64            `json:"peak_rss_mb"`
}

var perfBenchCaseOrder = []string{
	"cold_start",
	// Measure the small fsync before writing hundreds of MiB of fixtures.
	"recovery_flush",
	"key_10mb",
	"key_30mb",
	"key_eof_cjk_wrap",
	"open_1gb_sparse",
	"open_multiline_64mb",
	"single_long_line_10mb",
	"scroll_1m",
	"search_literal",
}

// TestPerfBenchSuite is invoked by `go run ./tools/perfbench` with VIVAPAD_PERFBENCH_OUT set.
// During regular `go test ./...`, it skips immediately.
//
// When VIVAPAD_PERFBENCH_CASE is unset, it spawns an isolated child subprocess per benchmark
// scenario so process-lifetime RSS high-water marks (macOS ru_maxrss, Linux VmHWM, Windows
// working set) cannot leak from earlier scenarios into later ones.
func TestPerfBenchSuite(t *testing.T) {
	outPath := os.Getenv("VIVAPAD_PERFBENCH_OUT")
	if outPath == "" {
		t.Skip("set VIVAPAD_PERFBENCH_OUT or run `go run ./tools/perfbench -quick`")
	}
	mode := os.Getenv("VIVAPAD_PERFBENCH_MODE")
	if mode == "" {
		mode = "quick"
	}
	if caseName := os.Getenv("VIVAPAD_PERFBENCH_CASE"); caseName != "" {
		// Let the A/B driver pair identical isolated cases in this order.
		var res any = perfBenchCaseOrder
		if caseName != "list" {
			res = runPerfBenchCase(t, caseName, mode)
		}
		encoded, err := json.Marshal(res)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(outPath, encoded, 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}

	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("resolve test executable: %v", err)
	}
	metrics := make(map[string]float64)
	var maxPeakRSSMB float64
	workRoot := t.TempDir()

	for _, caseName := range perfBenchCaseOrder {
		caseDir := filepath.Join(workRoot, "case-"+caseName)
		if err := os.MkdirAll(caseDir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", caseDir, err)
		}
		caseOut := filepath.Join(caseDir, "result.json")
		timeout := "180s"
		if mode == "full" {
			timeout = "300s"
		}
		cmd := exec.Command(exe, "-test.run=^TestPerfBenchSuite$", "-test.count=1", "-test.timeout="+timeout)
		cmd.Env = withEnvOverrides(os.Environ(), map[string]string{
			"TMPDIR":                 caseDir,
			"TEMP":                   caseDir,
			"TMP":                    caseDir,
			"VIVAPAD_PERFBENCH_OUT":  caseOut,
			"VIVAPAD_PERFBENCH_MODE": mode,
			"VIVAPAD_PERFBENCH_CASE": caseName,
		})
		out, err := cmd.CombinedOutput()
		if err != nil {
			_ = os.RemoveAll(caseDir)
			t.Fatalf("perfbench case %q failed: %v\n%s", caseName, err, string(out))
		}
		raw, err := os.ReadFile(caseOut)
		_ = os.RemoveAll(caseDir)
		if err != nil {
			t.Fatalf("read perfbench case %q output: %v", caseName, err)
		}
		var res perfBenchCaseResult
		if err := json.Unmarshal(raw, &res); err != nil {
			t.Fatalf("parse perfbench case %q output: %v", caseName, err)
		}
		for k, v := range res.Metrics {
			if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
				t.Fatalf("perfbench case %q emitted invalid metric %q=%v", caseName, k, v)
			}
			metrics[k] = v
		}
		if res.PeakRSSMB > maxPeakRSSMB {
			maxPeakRSSMB = res.PeakRSSMB
		}
	}
	if maxPeakRSSMB <= 0 || math.IsNaN(maxPeakRSSMB) || math.IsInf(maxPeakRSSMB, 0) {
		t.Fatalf("invalid aggregated peak_rss_mb: %v", maxPeakRSSMB)
	}
	metrics["peak_rss_mb"] = maxPeakRSSMB

	encoded, err := json.Marshal(metrics)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outPath, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
}

func runPerfBenchCase(t *testing.T, caseName, mode string) perfBenchCaseResult {
	t.Helper()
	dir := t.TempDir()
	res := perfBenchCaseResult{Metrics: make(map[string]float64)}

	switch caseName {
	case "cold_start":
		// 1. Cold start to first paint + idle RSS in a clean process.
		t0 := time.Now()
		st := newStartupModelMode(nil, filepath.Join(dir, "step-cold", "session.json"), false)
		sess, err := headless.Open(newConfig(st), nil, headless.Options{Scale: 1})
		if err != nil {
			t.Fatal(err)
		}
		if err := sess.Driver().Pump(); err != nil {
			t.Fatal(err)
		}
		res.Metrics["cold_start_ms"] = elapsedMs(t0)
		res.PeakRSSMB = samplePeakRSSMB(res.PeakRSSMB)
		runtime.GC()
		res.Metrics["idle_rss_mb"] = sampleProcessRSSMB()
		res.PeakRSSMB = samplePeakRSSMB(res.PeakRSSMB)
		sess.Close()
		closeBenchModel(st)

	case "key_10mb":
		// 2. Keypress-to-repaint p99 on 10 MB Go file (scaled in quick mode to 2 MB / 30 keys).
		size10 := 10 << 20
		keyIters := 120
		if mode == "quick" {
			size10 = 2 << 20
			keyIters = 30
		}
		goFile := filepath.Join(dir, "bench.go")
		writeRepeatingFixture(t, goFile, "package bench\n// sample line for syntax highlight and edit latency\nfunc Handle(x int) int { return x + 1 }\n", size10)
		p99, peak := measureKeypressP99(t, goFile, filepath.Join(dir, "step-10mb", "session.json"), keyIters)
		res.Metrics["key_10mb_p99_ms"] = p99
		res.PeakRSSMB = peak

	case "key_30mb":
		// 3. Keypress-to-repaint p99 on 30 MB JSON (lightweight 16-64 MiB tier; 18 MB / 20 keys in quick mode).
		size30 := 30 << 20
		key30 := 60
		if mode == "quick" {
			size30 = 18 << 20
			key30 = 20
		}
		jsonFile := filepath.Join(dir, "bench30.json")
		writeRepeatingFixture(t, jsonFile, `{"ts":"2026-12-06T08:00:00Z","level":"INFO","service":"gateway","latency_ms":12}`+"\n", size30)
		p99, peak := measureKeypressP99(t, jsonFile, filepath.Join(dir, "step-30mb", "session.json"), key30)
		res.Metrics["key_30mb_p99_ms"] = p99
		res.PeakRSSMB = peak

	case "key_eof_cjk_wrap":
		// 4. Keypress insert + arrow movement p99 at EOF on multiline CJK doc with Word Wrap enabled.
		// Full: 10 MB CJK / 15 edit+arrow cycles; Quick: 10 MB CJK / 8 edit+arrow cycles
		// (10 MB stays above SavedSnapshotByteLimit so quick mode exercises the true large-doc EOF path).
		sizeCJK := 10 << 20
		cycles := 15
		if mode == "quick" {
			cycles = 8
		}
		cjkFile := filepath.Join(dir, "bench_cjk_wrap.txt")
		tailSentinel := "【结尾定位标记】中文自动换行文档末尾编辑与方向键移动基准测试段落，确保超出一屏宽度触发真实软换行布局与视口滚动计算。CJK_EOF_SENTINEL"
		writeCJKMultilineFixture(t, cjkFile, sizeCJK, tailSentinel)
		p99, peak := measureKeyEOFCJKWrapP99(t, cjkFile, filepath.Join(dir, "step-cjk-wrap", "session.json"), cycles, tailSentinel)
		res.Metrics["key_eof_cjk_wrap_p99_ms"] = p99
		res.Metrics["key_eof_cjk_wrap_rss_mb"] = peak
		res.PeakRSSMB = peak

	case "open_1gb_sparse":
		// 5. 1 GB sparse file first paint.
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
		res.Metrics["open_1gb_sparse_ms"] = elapsedMs(tSparse)
		if doc := stLarge.space.Current(); doc == nil || doc.LargeFile() == nil {
			t.Fatal("open_1gb_sparse did not open in large-file mode")
		}
		res.PeakRSSMB = samplePeakRSSMB(res.PeakRSSMB)
		sessLarge.Close()
		closeBenchModel(stLarge)

	case "open_multiline_64mb":
		// 6. Real multiline log file (non-sparse) open + full line index completion.
		// Full & Quick both exceed LargeFileThreshold (64 MiB) with real disk-backed multiline logs
		// so true disk reads and background line-checkpoint indexing are measured without threshold mocking.
		targetBytes := 64 << 20
		if mode == "quick" {
			targetBytes = 64 << 20
		}
		firstLine := "2026-12-06T00:00:00.000Z INFO service=boot msg=MULTILINE_FIRST_SENTINEL req=0"
		lastLine := "2026-12-06T23:59:59.999Z ERROR service=shutdown msg=MULTILINE_LAST_SENTINEL req=final"
		multiPath := filepath.Join(dir, "multiline-64mb.log")
		expectedLines, fileBytes := writeRealMultilineLogFixture(t, multiPath, targetBytes, firstLine, lastLine)
		if fileBytes <= document.LargeFileThreshold {
			t.Fatalf("multiline fixture size %d must exceed LargeFileThreshold %d", fileBytes, document.LargeFileThreshold)
		}
		openMs, peak := measureOpenMultiline64MB(t, multiPath, filepath.Join(dir, "step-multiline-64mb", "session.json"), expectedLines, firstLine, lastLine)
		res.Metrics["open_multiline_64mb_ms"] = openMs
		res.Metrics["open_multiline_64mb_rss_mb"] = peak
		res.PeakRSSMB = peak

	case "single_long_line_10mb":
		// 7. Single-line minified JSON open + viewport horizontal scroll + literal search.
		// Full: 10 MB single line / 32 scroll steps; Quick: 10 MB single line / 16 scroll steps.
		targetBytes := 10 << 20
		scrollSteps := 32
		if mode == "quick" {
			scrollSteps = 16
		}
		needle := "SINGLE_LINE_JSON_NEEDLE_EOF"
		jsonPath := filepath.Join(dir, "single-long-line.json")
		expectedByteOffset := writeSingleLongLineJSONFixture(t, jsonPath, targetBytes, needle)
		totalMs, peak := measureSingleLongLineJSON(t, jsonPath, filepath.Join(dir, "step-single-long-line", "session.json"), needle, expectedByteOffset, scrollSteps)
		res.Metrics["single_long_line_10mb_ms"] = totalMs
		res.Metrics["single_long_line_10mb_rss_mb"] = peak
		res.PeakRSSMB = peak

	case "scroll_1m":
		// 8. Large log scroll frame p95 (quick: 120k lines / 40 frames; full: 1M lines / 120 frames).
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
		if err := sessScroll.Driver().Pump(); err != nil {
			t.Fatal(err)
		}
		doc := stScroll.space.Current()
		if doc == nil || doc.LargeFile() == nil {
			t.Fatal("scroll_1m did not open in large-file mode")
		}
		scrollTimes := make([]float64, 0, scrollFrames)
		for i := 0; i < scrollFrames; i++ {
			ts := time.Now()
			if err := sessScroll.Driver().Scroll(gfx.ScrollEvent{X: 400, Y: 400, DeltaY: 120}); err != nil {
				t.Fatal(err)
			}
			if err := sessScroll.Driver().Pump(); err != nil {
				t.Fatal(err)
			}
			scrollTimes = append(scrollTimes, elapsedMs(ts))
		}
		if top := stScroll.largeView(doc, 0).top; top <= 1 {
			t.Fatalf("scroll_1m did not advance viewport: top=%d", top)
		}
		sort.Float64s(scrollTimes)
		res.Metrics["scroll_1m_p95_ms"] = benchPct(scrollTimes, 0.95)
		res.PeakRSSMB = samplePeakRSSMB(res.PeakRSSMB)
		sessScroll.Close()
		closeBenchModel(stScroll)

	case "search_literal":
		// 9. Large literal forward full-scan search (64 MB quick, 256 MB full).
		// Must scan forward from byte 0 to the needle appended at EOF (no backward tail-probe shortcut).
		searchBytes := 256 << 20
		if mode == "quick" {
			searchBytes = 64 << 20
		}
		needle := "NEEDLE_CRITICAL_FAULT"
		tailLine := "\n2026-12-06T08:59:59Z ERROR " + needle + " trace=xyz\n"
		searchFile := filepath.Join(dir, "search.log")
		writeRepeatingFixture(t, searchFile, "2026-12-06T08:01:02Z INFO worker=7 status=ok duration=3ms\n", searchBytes)
		f, err := os.OpenFile(searchFile, os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.WriteString(tailLine); err != nil {
			_ = f.Close()
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		expectedOffset := int64(searchBytes) + int64(strings.Index(tailLine, needle))
		expectedEnd := expectedOffset + int64(len(needle))

		lf, err := largefile.Open(searchFile)
		if err != nil {
			t.Fatal(err)
		}
		tSearch := time.Now()
		hit, found, err := lf.Find(context.Background(), needle, largefile.SearchOptions{MatchCase: true}, 0, false)
		res.Metrics["search_literal_ms"] = elapsedMs(tSearch)
		res.PeakRSSMB = samplePeakRSSMB(res.PeakRSSMB)
		if err != nil {
			_ = lf.Close()
			t.Fatalf("largefile.Find forward full scan failed: %v", err)
		}
		if !found {
			_ = lf.Close()
			t.Fatal("largefile.Find forward full scan did not find EOF needle")
		}
		if hit.Offset != expectedOffset || hit.End != expectedEnd || hit.End <= hit.Offset {
			_ = lf.Close()
			t.Fatalf("largefile.Find hit = [%d, %d), want exact EOF needle [%d, %d)", hit.Offset, hit.End, expectedOffset, expectedEnd)
		}
		if hit.Line <= 1 || hit.Column <= 0 {
			_ = lf.Close()
			t.Fatalf("largefile.Find invalid match position: line=%d col=%d", hit.Line, hit.Column)
		}
		_ = lf.Close()

	case "recovery_flush":
		// 10. Crash recovery flush latency.
		stRec := newStartupModelMode(nil, filepath.Join(dir, "step-recovery", "session.json"), false)
		stRec.space.Current().Editor.Insert(string(bytes.Repeat([]byte("recovery payload line\n"), 2048)))
		tRec := time.Now()
		stRec.queueRecovery(false)
		if err := stRec.recoveryWriter.Wait(); err != nil {
			t.Fatal(err)
		}
		res.Metrics["recovery_flush_ms"] = elapsedMs(tRec)
		res.PeakRSSMB = samplePeakRSSMB(res.PeakRSSMB)
		closeBenchModel(stRec)

	default:
		t.Fatalf("unknown perfbench case %q", caseName)
	}

	return res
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

func measureKeypressP99(t *testing.T, filePath, sessionPath string, iters int) (float64, float64) {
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
	initialRunes := doc.Editor.RuneCount()
	peak := samplePeakRSSMB(0)
	for i := 0; i < iters; i++ {
		t0 := time.Now()
		doc.Editor.Insert("a")
		st.invalidator.Invalidate()
		if err := drv.Pump(); err != nil {
			t.Fatal(err)
		}
		samples = append(samples, elapsedMs(t0))
	}
	if got := doc.Editor.RuneCount(); got != initialRunes+iters {
		t.Fatalf("keypress rune count = %d, want %d", got, initialRunes+iters)
	}
	peak = samplePeakRSSMB(peak)
	sort.Float64s(samples)
	return benchPct(samples, 0.99), peak
}

func measureKeyEOFCJKWrapP99(t *testing.T, filePath, sessionPath string, cycles int, tailSentinel string) (float64, float64) {
	t.Helper()
	st := newStartupModelMode([]string{filePath}, sessionPath, false)
	defer closeBenchModel(st)
	st.wrap = true
	sess, err := headless.Open(newConfig(st), nil, headless.Options{Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	drv := sess.Driver()
	if err := drv.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, drv, editorID)

	doc := st.space.Current()
	initialRunes := doc.Editor.RuneCount()
	if initialRunes <= 0 {
		t.Fatal("cjk wrap fixture opened empty")
	}
	doc.Editor.MoveTo(initialRunes, false)
	st.invalidator.Invalidate()
	if err := drv.Pump(); err != nil {
		t.Fatal(err)
	}
	// Ensure viewport has scrolled to EOF and editor focus handles real arrow navigation.
	if err := drv.Key(gfx.KeyLeft, 0); err != nil {
		t.Fatal(err)
	}
	if err := drv.Key(gfx.KeyRight, 0); err != nil {
		t.Fatal(err)
	}
	if err := drv.Pump(); err != nil {
		t.Fatal(err)
	}
	if doc.Editor.Caret() != initialRunes {
		t.Fatalf("initial EOF caret = %d, want %d", doc.Editor.Caret(), initialRunes)
	}
	if scrollY := st.codeEditorForPane(0).ScrollY(); scrollY <= 0 {
		t.Fatalf("expected wrapped EOF viewport ScrollY > 0, got %g", scrollY)
	}

	peak := samplePeakRSSMB(0)
	samples := make([]float64, 0, cycles*5)
	inserted := strings.Builder{}
	for i := 0; i < cycles; i++ {
		beforeRunes := doc.Editor.RuneCount()
		ch := "文"
		if i%2 == 1 {
			ch = "字"
		}

		// 1. Insert CJK rune at EOF under Word Wrap.
		t0 := time.Now()
		if err := drv.Type(ch); err != nil {
			t.Fatal(err)
		}
		if err := drv.Pump(); err != nil {
			t.Fatal(err)
		}
		samples = append(samples, elapsedMs(t0))
		inserted.WriteString(ch)
		expectedEOF := beforeRunes + 1
		if doc.Editor.RuneCount() != expectedEOF || doc.Editor.Caret() != expectedEOF {
			t.Fatalf("after insert cycle %d: runes=%d caret=%d, want %d", i, doc.Editor.RuneCount(), doc.Editor.Caret(), expectedEOF)
		}

		// 2. Arrow Left from EOF.
		t1 := time.Now()
		if err := drv.Key(gfx.KeyLeft, 0); err != nil {
			t.Fatal(err)
		}
		if err := drv.Pump(); err != nil {
			t.Fatal(err)
		}
		samples = append(samples, elapsedMs(t1))
		if doc.Editor.Caret() != expectedEOF-1 {
			t.Fatalf("after KeyLeft cycle %d: caret=%d, want %d", i, doc.Editor.Caret(), expectedEOF-1)
		}

		// 3. Arrow Right back to EOF.
		t2 := time.Now()
		if err := drv.Key(gfx.KeyRight, 0); err != nil {
			t.Fatal(err)
		}
		if err := drv.Pump(); err != nil {
			t.Fatal(err)
		}
		samples = append(samples, elapsedMs(t2))
		if doc.Editor.Caret() != expectedEOF {
			t.Fatalf("after KeyRight cycle %d: caret=%d, want %d", i, doc.Editor.Caret(), expectedEOF)
		}

		// 4. Arrow Up across wrapped visual rows near EOF.
		t3 := time.Now()
		if err := drv.Key(gfx.KeyUp, 0); err != nil {
			t.Fatal(err)
		}
		if err := drv.Pump(); err != nil {
			t.Fatal(err)
		}
		samples = append(samples, elapsedMs(t3))
		afterUp := doc.Editor.Caret()
		if afterUp >= expectedEOF {
			t.Fatalf("after KeyUp cycle %d: caret=%d did not move up from %d", i, afterUp, expectedEOF)
		}

		// 5. Arrow Down back toward EOF.
		t4 := time.Now()
		if err := drv.Key(gfx.KeyDown, 0); err != nil {
			t.Fatal(err)
		}
		if err := drv.Pump(); err != nil {
			t.Fatal(err)
		}
		samples = append(samples, elapsedMs(t4))
		afterDown := doc.Editor.Caret()
		if afterDown <= afterUp {
			t.Fatalf("after KeyDown cycle %d: caret=%d did not move down from %d", i, afterDown, afterUp)
		}
		if afterDown != expectedEOF {
			doc.Editor.MoveTo(expectedEOF, false)
			st.invalidator.Invalidate()
			if err := drv.Pump(); err != nil {
				t.Fatal(err)
			}
		}
	}

	wantTail := tailSentinel + inserted.String()
	gotText := doc.Editor.String()
	if !strings.HasSuffix(gotText, wantTail) {
		suffixLen := min(len(gotText), len(wantTail)+32)
		t.Fatalf("EOF text mismatch: got suffix %q, want suffix %q", gotText[len(gotText)-suffixLen:], wantTail)
	}
	if doc.Editor.RuneCount() != initialRunes+cycles || doc.Editor.Caret() != initialRunes+cycles {
		t.Fatalf("final EOF state mismatch: runes=%d caret=%d, want %d", doc.Editor.RuneCount(), doc.Editor.Caret(), initialRunes+cycles)
	}
	peak = samplePeakRSSMB(peak)
	sort.Float64s(samples)
	return benchPct(samples, 0.99), peak
}

func measureOpenMultiline64MB(t *testing.T, filePath, sessionPath string, expectedLines int, firstLine, lastLine string) (float64, float64) {
	t.Helper()
	t0 := time.Now()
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
	doc := st.space.Current()
	if doc == nil || doc.LargeFile() == nil {
		t.Fatal("open_multiline_64mb did not open in large-file mode")
	}
	lf := doc.LargeFile()
	deadline := time.Now().Add(60 * time.Second)
	lastPump := time.Now()
	for {
		prog := lf.Progress()
		if prog.Err != nil {
			t.Fatalf("open_multiline_64mb index error: %v", prog.Err)
		}
		if prog.Done {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("open_multiline_64mb index timed out: %d/%d bytes (%d lines)", prog.IndexedBytes, prog.Size, prog.Lines)
		}
		if time.Since(lastPump) >= 100*time.Millisecond {
			if err := drv.Pump(); err != nil {
				t.Fatal(err)
			}
			lastPump = time.Now()
		}
		time.Sleep(500 * time.Microsecond)
	}
	st.invalidator.Invalidate()
	if err := drv.Pump(); err != nil {
		t.Fatal(err)
	}
	totalMs := elapsedMs(t0)
	peak := samplePeakRSSMB(0)

	prog := lf.Progress()
	if !prog.Done || prog.Err != nil || prog.IndexedBytes != prog.Size {
		t.Fatalf("open_multiline_64mb incomplete progress: %+v", prog)
	}
	if prog.Lines != expectedLines {
		t.Fatalf("open_multiline_64mb line count = %d, want %d", prog.Lines, expectedLines)
	}
	firstWin, err := lf.Window(1, 1, 0, 0)
	if err != nil || len(firstWin) != 1 || firstWin[0].Text != firstLine {
		t.Fatalf("open_multiline_64mb first line = (%+v, %v), want %q", firstWin, err, firstLine)
	}
	lastWin, err := lf.Window(expectedLines, 1, 0, 0)
	if err != nil || len(lastWin) != 1 || lastWin[0].Text != lastLine {
		t.Fatalf("open_multiline_64mb last line = (%+v, %v), want %q", lastWin, err, lastLine)
	}
	peak = samplePeakRSSMB(peak)
	return totalMs, peak
}

func measureSingleLongLineJSON(t *testing.T, filePath, sessionPath, needle string, expectedByteOffset, scrollSteps int) (float64, float64) {
	t.Helper()
	t0 := time.Now()
	st := newStartupModelMode([]string{filePath}, sessionPath, false)
	defer closeBenchModel(st)
	st.wrap = false
	sess, err := headless.Open(newConfig(st), nil, headless.Options{Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	drv := sess.Driver()
	if err := drv.Pump(); err != nil {
		t.Fatal(err)
	}
	doc := st.space.Current()
	if doc == nil {
		t.Fatal("single_long_line_10mb failed to open document")
	}
	if doc.LineCount() != 1 {
		t.Fatalf("single_long_line_10mb line count = %d, want 1", doc.LineCount())
	}
	peak := samplePeakRSSMB(0)

	// Scroll viewport horizontally across the minified single-line JSON.
	for i := 0; i < scrollSteps; i++ {
		if err := drv.Scroll(gfx.ScrollEvent{X: 400, Y: 300, DeltaX: 480, Precise: true}); err != nil {
			t.Fatal(err)
		}
		if err := drv.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	scrolledX := st.codeEditorForPane(0).ScrollX()
	if scrolledX <= 0 {
		t.Fatalf("single_long_line_10mb horizontal viewport scroll did not move: scrollX=%g", scrolledX)
	}

	// Literal search from byte 0 to the needle near EOF and repaint selection.
	doc.Editor.MoveTo(0, false)
	found, err := doc.FindWith(needle, document.SearchOptions{MatchCase: true}, false)
	if err != nil {
		t.Fatalf("single_long_line_10mb FindWith failed: %v", err)
	}
	if !found {
		t.Fatalf("single_long_line_10mb FindWith did not find %q", needle)
	}
	st.invalidator.Invalidate()
	if err := drv.Pump(); err != nil {
		t.Fatal(err)
	}
	totalMs := elapsedMs(t0)
	peak = samplePeakRSSMB(peak)

	sel := doc.Editor.Selection()
	gotByteStart := doc.Editor.ByteOffset(sel.Start)
	gotByteEnd := doc.Editor.ByteOffset(sel.End)
	if gotByteStart != expectedByteOffset || gotByteEnd != expectedByteOffset+len(needle) {
		t.Fatalf("single_long_line_10mb match byte span = [%d, %d), want [%d, %d)", gotByteStart, gotByteEnd, expectedByteOffset, expectedByteOffset+len(needle))
	}
	return totalMs, peak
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

func writeCJKMultilineFixture(t *testing.T, path string, targetBytes int, tailSentinel string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	// Each line has ~280 UTF-8 bytes (~80 CJK characters + ASCII markers) so it reliably
	// soft-wraps into 2-3 visual lines inside a 1280x800 editor viewport.
	lineChunk := "【VivaPad性能基准】这是一段用于验证中文混合文本在自动换行模式下文件末尾输入、光标移动与重绘延迟的真实多行文档段落，包含标点符号、数字2026与English标识符gateway_worker_01，确保每一行长度显著超过单屏宽度并触发稳定的软换行折行计算。\n"
	block := bytes.Repeat([]byte(lineChunk), max(1, (256<<10)/len(lineChunk)))
	written := 0
	for written < targetBytes {
		if _, err := f.Write(block); err != nil {
			t.Fatal(err)
		}
		written += len(block)
	}
	if _, err := f.WriteString(tailSentinel); err != nil {
		t.Fatal(err)
	}
}

func writeRealMultilineLogFixture(t *testing.T, path string, minMiddleBytes int, firstLine, lastLine string) (int, int64) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var buf bytes.Buffer
	buf.Grow(256 << 10)
	flush := func() {
		if buf.Len() == 0 {
			return
		}
		if _, err := f.Write(buf.Bytes()); err != nil {
			t.Fatal(err)
		}
		buf.Reset()
	}

	var totalBytes int64
	lines := 1
	buf.WriteString(firstLine)
	buf.WriteByte('\n')
	totalBytes += int64(len(firstLine) + 1)

	levels := [...]string{"INFO", "INFO", "DEBUG", "WARN", "ERROR"}
	services := [...]string{"gateway", "auth", "storage", "indexer", "worker"}
	for seq := 1; totalBytes < int64(minMiddleBytes); seq++ {
		n, _ := fmt.Fprintf(&buf, "2026-12-06T%02d:%02d:%02d.%03dZ %s service=%s req=%d latency_ms=%d status=ok\n",
			(seq/3600000)%24, (seq/60000)%60, (seq/1000)%60, seq%1000,
			levels[seq%len(levels)], services[seq%len(services)], seq, (seq%47)+1)
		totalBytes += int64(n)
		lines++
		if buf.Len() >= 256<<10 {
			flush()
		}
	}
	buf.WriteString(lastLine)
	totalBytes += int64(len(lastLine))
	lines++
	flush()
	return lines, totalBytes
}

func writeSingleLongLineJSONFixture(t *testing.T, path string, targetBytes int, needle string) int {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	prefix := `{"meta":"vivapad-single-line-bench","items":[`
	item := `{"id":1024,"service":"gateway","region":"us-east-1","status":"ok","payload":"abcdefghij0123456789klmnopqrstuv"},`
	suffix := `{"id":999999,"needle":"` + needle + `","ok":true}]}`

	if _, err := f.WriteString(prefix); err != nil {
		t.Fatal(err)
	}
	written := len(prefix)
	block := bytes.Repeat([]byte(item), max(1, (256<<10)/len(item)))
	for written < targetBytes {
		if _, err := f.Write(block); err != nil {
			t.Fatal(err)
		}
		written += len(block)
	}
	expectedOffset := written + strings.Index(suffix, needle)
	if _, err := f.WriteString(suffix); err != nil {
		t.Fatal(err)
	}
	return expectedOffset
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
	// A million short rows only occupy about 54 MiB. Exercise the actual
	// large-file threshold in full mode; preserve the quick fixture verbatim.
	extra := ""
	if lines >= 1_000_000 {
		extra = " duration_ms=127"
	}
	for i := 0; i < lines; i++ {
		fmt.Fprintf(&buf, "2026-12-06T08:%02d:%02d.%03dZ %s service=api req=%d%s ok\n",
			(i/60000)%60, (i/1000)%60, i%1000, levels[i%len(levels)], i, extra)
		if buf.Len() >= 256<<10 {
			if _, err := f.Write(buf.Bytes()); err != nil {
				t.Fatal(err)
			}
			buf.Reset()
		}
	}
	if buf.Len() > 0 {
		if _, err := f.Write(buf.Bytes()); err != nil {
			t.Fatal(err)
		}
	}
}

func elapsedMs(start time.Time) float64 {
	return float64(time.Since(start).Microseconds()) / 1000.0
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

func samplePeakRSSMB(prev float64) float64 {
	peak := prev
	if runtime.GOOS == "linux" {
		if hwm, ok := readLinuxStatusVmHWMMB(); ok && hwm > peak {
			peak = hwm
		}
	}
	if cur := sampleProcessRSSMB(); cur > peak {
		peak = cur
	}
	return peak
}

func readLinuxStatusVmHWMMB() (float64, bool) {
	raw, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0, false
	}
	return parseLinuxStatusVmHWMMB(string(raw))
}

func parseLinuxStatusVmHWMMB(content string) (float64, bool) {
	for _, line := range strings.Split(content, "\n") {
		if !strings.HasPrefix(line, "VmHWM:") {
			continue
		}
		fields := strings.Fields(strings.TrimPrefix(line, "VmHWM:"))
		if len(fields) == 0 {
			return 0, false
		}
		kib, err := strconv.ParseInt(fields[0], 10, 64)
		if err != nil || kib <= 0 {
			return 0, false
		}
		return float64(kib) / 1024.0, true
	}
	return 0, false
}

func withEnvOverrides(base []string, overrides map[string]string) []string {
	out := make([]string, 0, len(base)+len(overrides))
	for _, entry := range base {
		key := entry
		if idx := strings.IndexByte(entry, '='); idx >= 0 {
			key = entry[:idx]
		}
		if _, replaced := overrides[key]; replaced {
			continue
		}
		if runtime.GOOS == "windows" {
			dup := false
			for ok := range overrides {
				if strings.EqualFold(key, ok) {
					dup = true
					break
				}
			}
			if dup {
				continue
			}
		}
		out = append(out, entry)
	}
	keys := make([]string, 0, len(overrides))
	for k := range overrides {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		out = append(out, k+"="+overrides[k])
	}
	return out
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
	peak := samplePeakRSSMB(0)
	if peak < rss || math.IsNaN(peak) || math.IsInf(peak, 0) {
		t.Fatalf("samplePeakRSSMB(0) = %v, want >= %v", peak, rss)
	}
	if got, ok := parseLinuxStatusVmHWMMB("Name:\tvivapad\nVmHWM:\t   65536 kB\nVmRSS:\t   32768 kB\n"); !ok || math.Abs(got-64.0) > 1e-6 {
		t.Fatalf("parseLinuxStatusVmHWMMB valid = (%v, %v), want (64.0, true)", got, ok)
	}
	if _, ok := parseLinuxStatusVmHWMMB("Name:\tvivapad\nVmRSS:\t   32768 kB\n"); ok {
		t.Fatal("parseLinuxStatusVmHWMMB should fail when VmHWM is missing")
	}
	if _, ok := parseLinuxStatusVmHWMMB("VmHWM:\tinvalid kB\n"); ok {
		t.Fatal("parseLinuxStatusVmHWMMB should fail on malformed VmHWM")
	}
	env := withEnvOverrides([]string{"FOO=old", "KEEP=1"}, map[string]string{"FOO": "new", "ADDED": "2"})
	var fooCount, keepCount, addedCount int
	for _, entry := range env {
		switch entry {
		case "FOO=new":
			fooCount++
		case "KEEP=1":
			keepCount++
		case "ADDED=2":
			addedCount++
		default:
			if strings.HasPrefix(entry, "FOO=") {
				t.Fatalf("stale overridden env entry remained: %q", entry)
			}
		}
	}
	if fooCount != 1 || keepCount != 1 || addedCount != 1 {
		t.Fatalf("withEnvOverrides unexpected entries: %v", env)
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

func TestStabilityFullScrollFixtureMeetsThreshold(t *testing.T) {
	path := filepath.Join(t.TempDir(), "scroll.log")
	writeLogFixture(t, path, 1_000_000)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() <= document.LargeFileThreshold {
		t.Fatalf("fixture %d <= large threshold %d", info.Size(), document.LargeFileThreshold)
	}
}
