package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

const (
	shortLatencyCutoffMs = 10.0
	shortLatencyMinAbsMs = 2.5
)

// Report holds deterministic performance metrics matching plan.md Quality Bar.
type Report struct {
	SchemaVersion int               `json:"schema_version"`
	GeneratedAt   string            `json:"generated_at"`
	Mode          string            `json:"mode"`
	FixtureScale  string            `json:"fixture_scale,omitempty"`
	Platform      string            `json:"platform"`
	GoVersion     string            `json:"go_version"`
	CPUs          int               `json:"cpus"`
	Rounds        int               `json:"rounds"`
	WarmupRounds  int               `json:"warmup_rounds,omitempty"`
	Interleaved   bool              `json:"interleaved,omitempty"`
	Metrics       map[string]Metric `json:"metrics"`
}

// Metric records summary statistics for a single Quality Bar metric.
type Metric struct {
	Unit   string    `json:"unit"`
	Median float64   `json:"median"`
	P95    float64   `json:"p95,omitempty"`
	P99    float64   `json:"p99,omitempty"`
	Target float64   `json:"target,omitempty"`
	Values []float64 `json:"values,omitempty"`
}

type metricSpec struct {
	key        string
	label      string
	quickLabel string
	unit       string
	target     float64
	minAbs     float64
}

func (s metricSpec) labelForMode(mode string) string {
	if mode == "quick" && s.quickLabel != "" {
		return s.quickLabel
	}
	return s.label
}

var metricOrder = []metricSpec{
	{
		key:        "cold_start_ms",
		label:      "Cold start to first paint",
		quickLabel: "Cold start to first paint",
		unit:       "ms",
		target:     300,
		minAbs:     8.0,
	},
	{
		key:        "key_10mb_p99_ms",
		label:      "Keypress to repaint p99 (10 MB Go / 120 keys)",
		quickLabel: "Keypress to repaint p99 (quick: 2 MB Go / 30 keys)",
		unit:       "ms",
		target:     16,
		minAbs:     1.5,
	},
	{
		key:        "key_30mb_p99_ms",
		label:      "Keypress to repaint p99 (30 MB JSON / 60 keys)",
		quickLabel: "Keypress to repaint p99 (quick: 18 MB JSON / 20 keys)",
		unit:       "ms",
		target:     33,
		minAbs:     2.0,
	},
	{
		key:        "key_eof_cjk_wrap_p99_ms",
		label:      "Keypress + arrow p99 at EOF (10 MB CJK + Word Wrap / 15 cycles)",
		quickLabel: "Keypress + arrow p99 at EOF (quick: 10 MB CJK + Word Wrap / 8 cycles)",
		unit:       "ms",
		target:     33,
		minAbs:     2.0,
	},
	{
		key:        "scroll_1m_p95_ms",
		label:      "Scroll frame p95 (1M-line log / 120 frames)",
		quickLabel: "Scroll frame p95 (quick: 120k-line log / 40 frames)",
		unit:       "ms",
		target:     8,
		minAbs:     1.0,
	},
	{
		key:        "open_1gb_sparse_ms",
		label:      "1 GB sparse file first paint",
		quickLabel: "1 GB sparse file first paint (1 GB sparse)",
		unit:       "ms",
		target:     100,
		minAbs:     5.0,
	},
	{
		key:        "open_multiline_64mb_ms",
		label:      "64 MB real multiline log open + full line index",
		quickLabel: "64 MB real multiline log open + full line index (64 MB real)",
		unit:       "ms",
		target:     1000,
		minAbs:     15.0,
	},
	{
		key:        "single_long_line_10mb_ms",
		label:      "10 MB single-line JSON open + scroll + literal search (32 scrolls)",
		quickLabel: "10 MB single-line JSON open + scroll + literal search (quick: 10 MB / 16 scrolls)",
		unit:       "ms",
		target:     1500,
		minAbs:     15.0,
	},
	{
		key:        "search_literal_ms",
		label:      "Large literal forward full-scan search (256 MB to EOF)",
		quickLabel: "Large literal forward full-scan search (quick: 64 MB to EOF)",
		unit:       "ms",
		target:     1500,
		minAbs:     15.0,
	},
	{
		key:        "idle_rss_mb",
		label:      "Idle process RSS (isolated)",
		quickLabel: "Idle process RSS (isolated)",
		unit:       "MB",
		target:     120,
		minAbs:     8.0,
	},
	{
		key:        "key_eof_cjk_wrap_rss_mb",
		label:      "Isolated peak RSS (10 MB CJK + Word Wrap EOF)",
		quickLabel: "Isolated peak RSS (10 MB CJK + Word Wrap EOF)",
		unit:       "MB",
		target:     300,
		minAbs:     10.0,
	},
	{
		key:        "open_multiline_64mb_rss_mb",
		label:      "Isolated peak RSS (64 MB real multiline open + index)",
		quickLabel: "Isolated peak RSS (64 MB real multiline open + index)",
		unit:       "MB",
		target:     200,
		minAbs:     10.0,
	},
	{
		key:        "single_long_line_10mb_rss_mb",
		label:      "Isolated peak RSS (10 MB single-line JSON)",
		quickLabel: "Isolated peak RSS (10 MB single-line JSON)",
		unit:       "MB",
		target:     250,
		minAbs:     10.0,
	},
	{
		key:        "peak_rss_mb",
		label:      "Peak process RSS (max across isolated scenarios)",
		quickLabel: "Peak process RSS (quick: max across isolated scenarios)",
		unit:       "MB",
		target:     512,
		minAbs:     12.0,
	},
	{
		key:        "recovery_flush_ms",
		label:      "Crash recovery flush latency",
		quickLabel: "Crash recovery flush latency",
		unit:       "ms",
		target:     1000,
		minAbs:     5.0,
	},
}

// VerdictStatus represents the gate evaluation outcome for a single metric.
type VerdictStatus string

const (
	StatusPass           VerdictStatus = "PASS"
	StatusPassNoise      VerdictStatus = "PASS (noise)"
	StatusFaster         VerdictStatus = "FASTER"
	StatusWarnOverTarget VerdictStatus = "WARN (over target)"
	StatusFailBudget     VerdictStatus = "FAIL (budget)"
	StatusFailRegression VerdictStatus = "FAIL (regression)"
	StatusFailMissing    VerdictStatus = "FAIL (missing)"
)

// MetricVerdict captures the full evaluation breakdown for one metric.
type MetricVerdict struct {
	Spec            metricSpec
	Base            Metric
	Head            Metric
	Target          float64
	AbsDiff         float64
	Delta           float64
	EffectiveMinAbs float64
	Status          VerdictStatus
	Regressed       bool
}

func fixtureScaleForMode(mode string) string {
	if mode == "full" {
		return "full (Quality Bar: 10 MB Go / 30 MB JSON / 10 MB CJK wrap EOF / 64 MB real multiline / 10 MB single-line JSON / 1M-line log / 256 MB forward search / 1 GB sparse; per-scenario isolated RSS)"
	}
	return "quick (scaled: 2 MB Go / 18 MB JSON / 10 MB CJK wrap EOF [8 cycles] / 64 MB real multiline / 10 MB single-line JSON [16 scrolls] / 120k-line log / 64 MB forward search / 1 GB sparse; per-scenario isolated RSS)"
}

func main() {
	quick := flag.Bool("quick", false, "Run fast scaled benchmark suite (~1 min)")
	full := flag.Bool("full", false, "Run full Quality Bar benchmark suite")
	rounds := flag.Int("rounds", 0, "Override measurement rounds (default 1 quick, 5 full)")
	warmup := flag.Int("warmup", 0, "Number of initial warmup rounds to discard before measuring")
	outPath := flag.String("out", "", "Write JSON report to this path")
	baseOutPath := flag.String("base-out", "", "Write base JSON report to this path (used with -ab-base)")
	abBaseDir := flag.String("ab-base", "", "Run interleaved A/B benchmark against base repo directory")
	mergePaths := flag.String("merge", "", "Comma-separated JSON reports to merge into a single aggregated report")
	comparePath := flag.String("compare", "", "Compare current report against baseline JSON")
	headPath := flag.String("head", "", "Compare two existing JSON files (-compare base.json -head head.json)")
	threshold := flag.Float64("threshold", 0.15, "Maximum allowed median regression fraction (e.g. 0.15 = 15%)")
	markdown := flag.Bool("markdown", false, "Print Markdown table summary")
	flag.Parse()

	if *mergePaths != "" {
		parts := splitCommaPaths(*mergePaths)
		reports := make([]Report, 0, len(parts))
		for _, p := range parts {
			r, err := loadReport(p)
			if err != nil {
				fatal("load report %s: %v", p, err)
			}
			reports = append(reports, r)
		}
		merged, err := mergeReports(reports)
		if err != nil {
			fatal("merge reports: %v", err)
		}
		if *outPath != "" {
			if err := writeReport(*outPath, merged); err != nil {
				fatal("write merged report: %v", err)
			}
		}
		if *markdown {
			fmt.Print(formatReportTable(merged))
		} else if *outPath == "" {
			encoded, err := encodeReport(merged)
			if err != nil {
				fatal("marshal report: %v", err)
			}
			_, _ = os.Stdout.Write(encoded)
		}
		return
	}

	if *comparePath != "" && *headPath != "" {
		base, err := loadReport(*comparePath)
		if err != nil {
			fatal("load baseline: %v", err)
		}
		head, err := loadReport(*headPath)
		if err != nil {
			fatal("load head: %v", err)
		}
		runCompareAndExit(base, head, *threshold)
		return
	}

	mode := "quick"
	if *full && !*quick {
		mode = "full"
	}
	numRounds := *rounds
	if numRounds <= 0 {
		if mode == "full" {
			numRounds = 5
		} else {
			numRounds = 1
		}
	}
	numWarmup := *warmup
	if numWarmup < 0 {
		numWarmup = 0
	}

	// Isolate temp directory to avoid colliding with stale sessions on shared machines.
	tmpRoot, err := os.MkdirTemp("", "vivapad-perfbench-*")
	if err != nil {
		fatal("mkdtemp: %v", err)
	}
	defer os.RemoveAll(tmpRoot)

	if *abBaseDir != "" {
		baseDirAbs, err := filepath.Abs(*abBaseDir)
		if err != nil {
			fatal("resolve -ab-base: %v", err)
		}
		headBin := testBinaryPath(tmpRoot, "vivapad_head_perf.test")
		baseBin := testBinaryPath(tmpRoot, "vivapad_base_perf.test")
		if err := buildPerfTestBinary("", headBin, tmpRoot); err != nil {
			fatal("build head headless driver: %v", err)
		}
		if err := buildPerfTestBinary(baseDirAbs, baseBin, tmpRoot); err != nil {
			fatal("build base headless driver: %v", err)
		}

		binaries := [2]string{baseBin, headBin}
		raw, err := runPerfProcess(headBin, tmpRoot, mode, "list")
		if err != nil {
			fatal("list performance cases: %v", err)
		}
		var cases []string
		if err := json.Unmarshal(raw, &cases); err != nil {
			fatal("parse performance cases: %v", err)
		}
		collected, err := collectAB(numRounds, numWarmup, cases, func(side int, name string) (map[string]float64, error) {
			raw, err := runPerfProcess(binaries[side], tmpRoot, mode, name)
			if err != nil {
				return nil, err
			}
			return decodeCase(name, raw)
		})
		if err != nil {
			fatal("interleaved A/B: %v", err)
		}
		baseReport := buildReport(mode, numRounds, numWarmup, true, collected[0])
		headReport := buildReport(mode, numRounds, numWarmup, true, collected[1])
		if *baseOutPath != "" {
			if err := writeReport(*baseOutPath, baseReport); err != nil {
				fatal("write base out: %v", err)
			}
		}
		if *outPath != "" {
			if err := writeReport(*outPath, headReport); err != nil {
				fatal("write head out: %v", err)
			}
		}
		runCompareAndExit(baseReport, headReport, *threshold)
		return
	}

	binPath := testBinaryPath(tmpRoot, "vivapad_perf.test")
	if err := buildPerfTestBinary("", binPath, tmpRoot); err != nil {
		fatal("build headless driver: %v", err)
	}

	for w := 0; w < numWarmup; w++ {
		if _, err := runPerfRound(binPath, tmpRoot, mode); err != nil {
			fatal("warmup round %d failed: %v", w+1, err)
		}
	}

	collected := make(map[string][]float64)
	for r := 0; r < numRounds; r++ {
		sample, err := runPerfRound(binPath, tmpRoot, mode)
		if err != nil {
			fatal("round %d failed: %v", r+1, err)
		}
		appendSample(collected, sample)
	}

	report := buildReport(mode, numRounds, numWarmup, false, collected)
	if *outPath != "" {
		if err := writeReport(*outPath, report); err != nil {
			fatal("write out: %v", err)
		}
	}

	if *comparePath != "" {
		base, err := loadReport(*comparePath)
		if err != nil {
			fatal("load baseline: %v", err)
		}
		runCompareAndExit(base, report, *threshold)
		return
	}

	if *markdown {
		fmt.Print(formatReportTable(report))
	} else if *outPath == "" {
		encoded, err := encodeReport(report)
		if err != nil {
			fatal("marshal report: %v", err)
		}
		_, _ = os.Stdout.Write(encoded)
	} else {
		fmt.Print(formatReportTable(report))
		fmt.Printf("\nSaved report to %s\n", *outPath)
	}
}

func runCompareAndExit(base, head Report, threshold float64) {
	table, regressed := formatComparison(base, head, threshold)
	fmt.Print(table)
	if regressed {
		if missing := findMissingMetrics(base, head); len(missing) > 0 {
			fmt.Fprintf(os.Stderr, "perfbench: comparison failed due to missing required metric(s): %s\n", strings.Join(missing, ", "))
		}
		os.Exit(1)
	}
}

func testBinaryPath(tmpRoot, name string) string {
	binPath := filepath.Join(tmpRoot, name)
	if runtime.GOOS == "windows" {
		binPath += ".exe"
	}
	return binPath
}

func buildPerfTestBinary(repoDir, binPath, tmpRoot string) error {
	absBin, err := filepath.Abs(binPath)
	if err != nil {
		return err
	}
	buildCmd := exec.Command("go", "test", "-tags", "vivahead", "-p", "1", "-c", "-o", absBin, "./cmd/vivapad")
	if repoDir != "" {
		buildCmd.Dir = repoDir
	}
	buildCmd.Env = append(os.Environ(),
		"GOWORK=off",
		"TMPDIR="+tmpRoot,
		"TEMP="+tmpRoot,
		"TMP="+tmpRoot,
	)
	var buildOut bytes.Buffer
	buildCmd.Stdout = &buildOut
	buildCmd.Stderr = &buildOut
	if err := buildCmd.Run(); err != nil {
		return fmt.Errorf("%v\n%s", err, buildOut.String())
	}
	return nil
}

// Keep both versions of a case adjacent, reversing their order after each
// pair and each round. A warmup visits each case once. For measured rounds
// include two extra ABBA blocks of independent cold starts.
func collectAB(rounds, warmup int, cases []string, run func(side int, name string) (map[string]float64, error)) ([2]map[string][]float64, error) {
	collected := [2]map[string][]float64{{}, {}}
	for r := -warmup; r < rounds; r++ {
		round := [2]map[string]float64{{}, {}}
		for i, name := range cases {
			pairs := 1
			if name == "cold_start" && r >= 0 {
				pairs = 5
			}
			for pair := 0; pair < pairs; pair++ {
				for turn := range 2 {
					side := (max(r, 0) + i + pair + turn) % 2
					sample, err := run(side, name)
					if err != nil {
						return collected, fmt.Errorf("%s round %d %s pair %d: %w", [2]string{"base", "head"}[side], r+1, name, pair+1, err)
					}
					for key, value := range sample {
						if key == "peak_rss_mb" {
							round[side][key] = max(round[side][key], value)
						} else if pair+1 < pairs {
							collected[side][key] = append(collected[side][key], value)
						} else if _, exists := round[side][key]; exists {
							return collected, fmt.Errorf("duplicate metric %s in case %s", key, name)
						} else {
							round[side][key] = value
						}
					}
				}
			}
		}
		for side, sample := range round {
			if err := validateSample(sample); err != nil {
				return collected, fmt.Errorf("%s round %d: %w", [2]string{"base", "head"}[side], r+1, err)
			}
			if r >= 0 {
				appendSample(collected[side], sample)
			}
		}
	}
	return collected, nil
}

func decodeCase(name string, raw []byte) (map[string]float64, error) {
	var result struct {
		Metrics map[string]float64 `json:"metrics"`
		Peak    float64            `json:"peak_rss_mb"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, fmt.Errorf("parse case: %w", err)
	}
	if len(result.Metrics) == 0 || result.Peak <= 0 {
		return nil, fmt.Errorf("missing measurements or invalid peak RSS")
	}
	for key, value := range result.Metrics {
		if key == "peak_rss_mb" || value < 0 {
			return nil, fmt.Errorf("invalid case metric %s=%v", key, value)
		}
	}
	if name == "cold_start" && (result.Metrics["cold_start_ms"] <= 0 || result.Metrics["idle_rss_mb"] <= 0) {
		return nil, fmt.Errorf("missing or invalid cold start time or RSS")
	}
	result.Metrics["peak_rss_mb"] = result.Peak
	return result.Metrics, nil
}

func runPerfProcess(binPath, tmpRoot, mode, caseName string) ([]byte, error) {
	roundDir, err := os.MkdirTemp(tmpRoot, "run-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(roundDir)

	roundFile := filepath.Join(roundDir, "metrics.json")
	timeout := "300s"
	if mode == "full" {
		timeout = "600s"
	}
	if caseName != "" {
		timeout = "180s"
		if mode == "full" {
			timeout = "300s"
		}
	}
	runCmd := exec.Command(binPath, "-test.run=^TestPerfBenchSuite$", "-test.count=1", "-test.timeout="+timeout)
	runCmd.Env = append(os.Environ(),
		"VIVAPAD_PERFBENCH_CASE="+caseName,
		"TMPDIR="+roundDir,
		"TEMP="+roundDir,
		"TMP="+roundDir,
		"VIVAPAD_PERFBENCH_OUT="+roundFile,
		"VIVAPAD_PERFBENCH_MODE="+mode,
	)
	var out bytes.Buffer
	runCmd.Stdout = &out
	runCmd.Stderr = &out
	if err := runCmd.Run(); err != nil {
		return nil, fmt.Errorf("%v\n%s", err, out.String())
	}
	raw, err := os.ReadFile(roundFile)
	if err != nil {
		return nil, fmt.Errorf("read output: %w", err)
	}
	return raw, nil
}

func runPerfRound(binPath, tmpRoot, mode string) (map[string]float64, error) {
	raw, err := runPerfProcess(binPath, tmpRoot, mode, "")
	if err != nil {
		return nil, err
	}
	var sample map[string]float64
	if err := json.Unmarshal(raw, &sample); err != nil {
		return nil, fmt.Errorf("parse output: %w", err)
	}
	if err := validateSample(sample); err != nil {
		return nil, err
	}
	return sample, nil
}

func validateSample(sample map[string]float64) error {
	var missing []string
	var invalid []string
	for _, spec := range metricOrder {
		v, ok := sample[spec.key]
		if !ok {
			missing = append(missing, spec.key)
			continue
		}
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			invalid = append(invalid, fmt.Sprintf("%s=%v", spec.key, v))
		}
	}
	if len(missing) > 0 || len(invalid) > 0 {
		var parts []string
		if len(missing) > 0 {
			parts = append(parts, "missing required metric(s): "+strings.Join(missing, ", "))
		}
		if len(invalid) > 0 {
			parts = append(parts, "invalid metric value(s): "+strings.Join(invalid, ", "))
		}
		return fmt.Errorf("%s", strings.Join(parts, "; "))
	}
	return nil
}

func appendSample(collected map[string][]float64, sample map[string]float64) {
	for k, v := range sample {
		collected[k] = append(collected[k], v)
	}
}

func buildReport(mode string, rounds, warmup int, interleaved bool, collected map[string][]float64) Report {
	report := Report{
		SchemaVersion: 1,
		GeneratedAt:   time.Now().UTC().Format(time.RFC3339),
		Mode:          mode,
		FixtureScale:  fixtureScaleForMode(mode),
		Platform:      runtime.GOOS + "/" + runtime.GOARCH,
		GoVersion:     runtime.Version(),
		CPUs:          runtime.NumCPU(),
		Rounds:        rounds,
		WarmupRounds:  warmup,
		Interleaved:   interleaved,
		Metrics:       make(map[string]Metric, len(collected)),
	}
	for _, spec := range metricOrder {
		vals := collected[spec.key]
		if len(vals) == 0 {
			continue
		}
		sorted := append([]float64(nil), vals...)
		sort.Float64s(sorted)
		report.Metrics[spec.key] = Metric{
			Unit:   spec.unit,
			Median: round2(percentile(sorted, 0.50)),
			P95:    round2(percentile(sorted, 0.95)),
			P99:    round2(percentile(sorted, 0.99)),
			Target: spec.target,
			Values: roundSlice(vals),
		}
	}
	return report
}

// mergeReports aggregates multiple single-round or multi-round reports into one combined report.
func mergeReports(reports []Report) (Report, error) {
	if len(reports) == 0 {
		return Report{}, fmt.Errorf("no reports provided")
	}
	first := reports[0]
	mode := first.Mode
	if mode == "" {
		mode = "quick"
	}
	collected := make(map[string][]float64)
	totalRounds := 0
	totalWarmup := 0
	interleaved := first.Interleaved
	for _, r := range reports {
		if r.Rounds > 0 {
			totalRounds += r.Rounds
		} else {
			totalRounds++
		}
		totalWarmup += r.WarmupRounds
		interleaved = interleaved || r.Interleaved
		for key, m := range r.Metrics {
			if len(m.Values) > 0 {
				collected[key] = append(collected[key], m.Values...)
			} else {
				collected[key] = append(collected[key], m.Median)
			}
		}
	}
	merged := buildReport(mode, totalRounds, totalWarmup, interleaved, collected)
	if first.Platform != "" {
		merged.Platform = first.Platform
	}
	if first.GoVersion != "" {
		merged.GoVersion = first.GoVersion
	}
	if first.CPUs > 0 {
		merged.CPUs = first.CPUs
	}
	if first.FixtureScale != "" {
		merged.FixtureScale = first.FixtureScale
	}
	return merged, nil
}

func splitCommaPaths(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		p := strings.TrimSpace(part)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func encodeReport(report Report) ([]byte, error) {
	encoded, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(encoded, '\n'), nil
}

func writeReport(path string, report Report) error {
	encoded, err := encodeReport(report)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, encoded, 0o644)
}

func loadReport(path string) (Report, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Report{}, err
	}
	var r Report
	return r, json.Unmarshal(raw, &r)
}

func formatReportTable(r Report) string {
	var b strings.Builder
	mode := r.Mode
	if mode == "" {
		mode = "quick"
	}
	scale := r.FixtureScale
	if scale == "" {
		scale = fixtureScaleForMode(mode)
	}
	fmt.Fprintf(&b, "### VivaPad PerfBench (%s · %s · %d round(s))\n\n", mode, r.Platform, r.Rounds)
	fmt.Fprintf(&b, "> Fixture scale: %s\n", scale)
	if r.WarmupRounds > 0 || r.Interleaved {
		sampling := "sequential"
		if r.Interleaved {
			sampling = "interleaved A/B"
		}
		fmt.Fprintf(&b, "> Sampling: %s, %d measured round(s), %d warmup round(s) discarded\n", sampling, r.Rounds, r.WarmupRounds)
	}
	if n := len(r.Metrics["cold_start_ms"].Values); n > r.Rounds {
		fmt.Fprintf(&b, "> %d cold starts per version, each in a fresh process\n", n)
	}
	b.WriteString("\n| Metric | Median | P95 | P99 | Target |\n")
	b.WriteString("| :--- | ---: | ---: | ---: | ---: |\n")
	for _, spec := range metricOrder {
		m, ok := r.Metrics[spec.key]
		if !ok {
			fmt.Fprintf(&b, "| %s | MISSING | MISSING | MISSING | < %.0f %s |\n",
				spec.labelForMode(mode), spec.target, spec.unit)
			continue
		}
		fmt.Fprintf(&b, "| %s | %.2f %s | %.2f %s | %.2f %s | < %.0f %s |\n",
			spec.labelForMode(mode), m.Median, m.Unit, m.P95, m.Unit, m.P99, m.Unit, m.Target, m.Unit)
	}
	return b.String()
}

// evaluateMetric applies a two-layer regression gate:
//  1. Absolute Quality Bar budget redline (head > Target).
//  2. Relative threshold + per-metric minimum absolute drift floor, with extra
//     short-latency (<10ms) protection of max(2.5ms, 3*minAbs) to absorb shared-runner jitter.
func evaluateMetric(spec metricSpec, base, head Metric, threshold float64) MetricVerdict {
	target := spec.target
	if head.Target > 0 {
		target = head.Target
	} else if base.Target > 0 && target <= 0 {
		target = base.Target
	}

	absDiff := head.Median - base.Median
	delta := 0.0
	if base.Median > 0 {
		delta = absDiff / base.Median
	} else if absDiff > 0 {
		delta = math.Inf(1)
	}

	effectiveMinAbs := spec.minAbs
	if spec.unit == "ms" && base.Median < shortLatencyCutoffMs {
		effectiveMinAbs = math.Max(shortLatencyMinAbsMs, 3.0*spec.minAbs)
	}

	v := MetricVerdict{
		Spec:            spec,
		Base:            base,
		Head:            head,
		Target:          target,
		AbsDiff:         absDiff,
		Delta:           delta,
		EffectiveMinAbs: effectiveMinAbs,
		Status:          StatusPass,
	}

	// 1. Absolute budget redline check.
	if target > 0 && head.Median > target {
		if base.Median <= target {
			v.Status = StatusFailBudget
			v.Regressed = true
			return v
		}
		// Both base and head exceeded target (e.g., slower shared runner):
		// fail only if head regressed further beyond threshold and per-metric minAbs.
		if delta > threshold && absDiff > spec.minAbs {
			v.Status = StatusFailBudget
			v.Regressed = true
			return v
		}
		v.Status = StatusWarnOverTarget
		return v
	}

	// 2. Relative + absolute joint noise tolerance check.
	if delta > threshold {
		if absDiff > effectiveMinAbs {
			v.Status = StatusFailRegression
			v.Regressed = true
		} else {
			v.Status = StatusPassNoise
		}
		return v
	}

	// 3. Meaningful speedup check.
	if delta < -0.05 && -absDiff > spec.minAbs {
		v.Status = StatusFaster
	}
	return v
}

func isValidMetric(m Metric, ok bool) bool {
	if !ok {
		return false
	}
	return !math.IsNaN(m.Median) && !math.IsInf(m.Median, 0) && m.Median >= 0
}

func describeMissingSides(okB, okH bool) string {
	switch {
	case !okB && !okH:
		return "missing in base & head"
	case !okB:
		return "missing in base"
	default:
		return "missing in head"
	}
}

func findMissingMetrics(base, head Report) []string {
	var missing []string
	for _, spec := range metricOrder {
		bm, okB := base.Metrics[spec.key]
		hm, okH := head.Metrics[spec.key]
		validB := isValidMetric(bm, okB)
		validH := isValidMetric(hm, okH)
		if !validB || !validH {
			missing = append(missing, fmt.Sprintf("%s (%s)", spec.key, describeMissingSides(validB, validH)))
		}
	}
	return missing
}

func formatComparison(base, head Report, threshold float64) (string, bool) {
	// Cross-platform data and differently scaled fixtures cannot establish a regression.
	for _, field := range []struct{ name, left, right string }{
		{"platform", base.Platform, head.Platform},
		{"mode", base.Mode, head.Mode},
		{"fixture scale", base.FixtureScale, head.FixtureScale},
	} {
		if field.left != "" && field.right != "" && field.left != field.right {
			return fmt.Sprintf("Performance comparison failed due to incompatible %s (%q vs %q)\n", field.name, field.left, field.right), true
		}
	}
	regressed := false
	mode := head.Mode
	if mode == "" {
		mode = base.Mode
	}
	if mode == "" {
		mode = "quick"
	}
	scale := head.FixtureScale
	if scale == "" {
		scale = fixtureScaleForMode(mode)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "### VivaPad Performance Gate (mode: %s · threshold: +%.0f%% + abs drift floor · budget redline)\n\n", mode, threshold*100)
	fmt.Fprintf(&b, "> Fixture scale: %s\n", scale)
	if head.Interleaved || head.WarmupRounds > 0 || head.Rounds > 0 {
		sampling := "sequential"
		if head.Interleaved {
			sampling = "interleaved A/B"
		}
		fmt.Fprintf(&b, "> Sampling: %s, %d measured round(s), %d warmup round(s) discarded\n", sampling, head.Rounds, head.WarmupRounds)
	}
	if n := len(head.Metrics["cold_start_ms"].Values); n > head.Rounds {
		fmt.Fprintf(&b, "> %d cold starts per version, each in a fresh process\n", n)
	}
	b.WriteString("\n| Metric | Base | Head | Delta | Abs Drift | Target | Status |\n")
	b.WriteString("| :--- | ---: | ---: | ---: | ---: | ---: | :--- |\n")

	var missingDetails []string
	for _, spec := range metricOrder {
		bm, okB := base.Metrics[spec.key]
		hm, okH := head.Metrics[spec.key]
		validB := isValidMetric(bm, okB)
		validH := isValidMetric(hm, okH)
		if !validB || !validH {
			regressed = true
			side := describeMissingSides(validB, validH)
			missingDetails = append(missingDetails, fmt.Sprintf("%s (%s)", spec.key, side))
			baseStr := "MISSING"
			if validB {
				baseStr = fmt.Sprintf("%.2f %s", bm.Median, spec.unit)
			}
			headStr := "MISSING"
			if validH {
				headStr = fmt.Sprintf("%.2f %s", hm.Median, spec.unit)
			}
			fmt.Fprintf(&b, "| %s | %s | %s | N/A | N/A | < %.0f %s | %s: %s |\n",
				spec.labelForMode(mode),
				baseStr,
				headStr,
				spec.target, spec.unit,
				StatusFailMissing, side,
			)
			continue
		}
		v := evaluateMetric(spec, bm, hm, threshold)
		if v.Regressed {
			regressed = true
		}
		deltaStr := fmt.Sprintf("%+.1f%%", v.Delta*100)
		if math.IsInf(v.Delta, 1) {
			deltaStr = "+inf%"
		}
		fmt.Fprintf(&b, "| %s | %.2f %s | %.2f %s | %s | %+.2f %s | < %.0f %s | %s |\n",
			spec.labelForMode(mode),
			bm.Median, spec.unit,
			hm.Median, spec.unit,
			deltaStr,
			v.AbsDiff, spec.unit,
			v.Target, spec.unit,
			v.Status,
		)
	}
	if len(missingDetails) > 0 {
		fmt.Fprintf(&b, "\n> Error: required metric(s) missing: %s\n", strings.Join(missingDetails, ", "))
	}
	return b.String(), regressed
}

func percentile(sorted []float64, q float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	if len(sorted) == 1 {
		return sorted[0]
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

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func roundSlice(vals []float64) []float64 {
	out := make([]float64, len(vals))
	for i, v := range vals {
		out[i] = round2(v)
	}
	return out
}

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "perfbench: "+format+"\n", args...)
	os.Exit(2)
}
