package main

import (
	"math"
	"strings"
	"testing"
)

func specByKey(t *testing.T, key string) metricSpec {
	t.Helper()
	for _, s := range metricOrder {
		if s.key == key {
			return s
		}
	}
	t.Fatalf("unknown metric spec %q", key)
	return metricSpec{}
}

func makeFullCollected(overrides map[string][]float64) map[string][]float64 {
	out := map[string][]float64{
		"cold_start_ms":                {25.0, 26.0, 27.0},
		"key_10mb_p99_ms":              {12.0, 12.5, 13.0},
		"key_30mb_p99_ms":              {7.0, 7.2, 7.4},
		"key_eof_cjk_wrap_p99_ms":      {18.0, 19.0, 20.0},
		"scroll_1m_p95_ms":             {0.2, 0.22, 0.25},
		"open_1gb_sparse_ms":           {21.0, 22.0, 23.0},
		"open_multiline_64mb_ms":       {320.0, 330.0, 340.0},
		"single_long_line_10mb_ms":     {240.0, 250.0, 260.0},
		"search_literal_ms":            {180.0, 190.0, 200.0},
		"idle_rss_mb":                  {26.0, 26.5, 27.0},
		"key_eof_cjk_wrap_rss_mb":      {110.0, 112.0, 115.0},
		"open_multiline_64mb_rss_mb":   {80.0, 82.0, 85.0},
		"single_long_line_10mb_rss_mb": {120.0, 122.0, 125.0},
		"peak_rss_mb":                  {180.0, 185.0, 190.0},
		"recovery_flush_ms":            {2.2, 2.3, 2.5},
	}
	for k, v := range overrides {
		if v == nil {
			delete(out, k)
		} else {
			out[k] = v
		}
	}
	return out
}

func TestMetricOrder_RequiredInventoryAndUniqueness(t *testing.T) {
	requiredKeys := []string{
		// Legacy Quality Bar keys (must remain compatible)
		"cold_start_ms",
		"key_10mb_p99_ms",
		"key_30mb_p99_ms",
		"scroll_1m_p95_ms",
		"open_1gb_sparse_ms",
		"search_literal_ms",
		"idle_rss_mb",
		"recovery_flush_ms",
		// New real user-feel and isolated RSS keys
		"key_eof_cjk_wrap_p99_ms",
		"open_multiline_64mb_ms",
		"single_long_line_10mb_ms",
		"key_eof_cjk_wrap_rss_mb",
		"open_multiline_64mb_rss_mb",
		"single_long_line_10mb_rss_mb",
		"peak_rss_mb",
	}
	seen := make(map[string]bool, len(metricOrder))
	for _, spec := range metricOrder {
		if spec.key == "" {
			t.Fatal("metricOrder contains empty key")
		}
		if seen[spec.key] {
			t.Fatalf("duplicate metric key %q in metricOrder", spec.key)
		}
		seen[spec.key] = true
		if spec.unit != "ms" && spec.unit != "MB" {
			t.Fatalf("metric %q has unexpected unit %q", spec.key, spec.unit)
		}
		if spec.target <= 0 {
			t.Fatalf("metric %q has non-positive target %v", spec.key, spec.target)
		}
		if spec.minAbs <= 0 {
			t.Fatalf("metric %q has non-positive minAbs %v", spec.key, spec.minAbs)
		}
	}
	for _, key := range requiredKeys {
		if !seen[key] {
			t.Fatalf("required metric %q missing from metricOrder", key)
		}
	}
}

func TestEvaluateMetric_ShortLatencyJitterAbsorbed(t *testing.T) {
	// Classic shared-runner false positive: 2.3ms -> 8.5ms on recovery_flush_ms (target 1000ms).
	spec := specByKey(t, "recovery_flush_ms")
	v := evaluateMetric(spec, Metric{Unit: "ms", Median: 2.3, Target: 1000}, Metric{Unit: "ms", Median: 8.5, Target: 1000}, 0.15)
	if v.Regressed {
		t.Fatalf("expected short-latency jitter 2.3ms -> 8.5ms to pass, got status=%q (effectiveMinAbs=%.2f)", v.Status, v.EffectiveMinAbs)
	}
	if v.Status != StatusPassNoise {
		t.Fatalf("status = %q, want %q", v.Status, StatusPassNoise)
	}

	// Sub-millisecond scroll jitter: 0.2ms -> 1.5ms on scroll_1m_p95_ms (target 8ms).
	scrollSpec := specByKey(t, "scroll_1m_p95_ms")
	sv := evaluateMetric(scrollSpec, Metric{Unit: "ms", Median: 0.2, Target: 8}, Metric{Unit: "ms", Median: 1.5, Target: 8}, 0.15)
	if sv.Regressed || sv.Status != StatusPassNoise {
		t.Fatalf("expected scroll jitter 0.2ms -> 1.5ms to pass as noise, got status=%q regressed=%v", sv.Status, sv.Regressed)
	}
}

func TestEvaluateMetric_ShortLatencyRealRegressionFails(t *testing.T) {
	// 2.3ms -> 25ms exceeds max(2.5ms, 3*5ms)=15ms and +15% threshold.
	spec := specByKey(t, "recovery_flush_ms")
	v := evaluateMetric(spec, Metric{Unit: "ms", Median: 2.3, Target: 1000}, Metric{Unit: "ms", Median: 25.0, Target: 1000}, 0.15)
	if !v.Regressed || v.Status != StatusFailRegression {
		t.Fatalf("expected 2.3ms -> 25ms to fail regression, got status=%q regressed=%v", v.Status, v.Regressed)
	}

	// 0.2ms -> 4.0ms exceeds max(2.5ms, 3*1.0ms)=3.0ms on scroll_1m_p95_ms.
	scrollSpec := specByKey(t, "scroll_1m_p95_ms")
	sv := evaluateMetric(scrollSpec, Metric{Unit: "ms", Median: 0.2, Target: 8}, Metric{Unit: "ms", Median: 4.0, Target: 8}, 0.15)
	if !sv.Regressed || sv.Status != StatusFailRegression {
		t.Fatalf("expected 0.2ms -> 4.0ms to fail regression, got status=%q regressed=%v", sv.Status, sv.Regressed)
	}
}

func TestEvaluateMetric_AbsoluteBudgetRedline(t *testing.T) {
	// Crossing absolute Target must FAIL even if absolute drift is smaller than short-latency noise floor.
	scrollSpec := specByKey(t, "scroll_1m_p95_ms")
	sv := evaluateMetric(scrollSpec, Metric{Unit: "ms", Median: 6.5, Target: 8}, Metric{Unit: "ms", Median: 8.4, Target: 8}, 0.15)
	if !sv.Regressed || sv.Status != StatusFailBudget {
		t.Fatalf("expected crossing target 6.5ms -> 8.4ms (>8ms) to FAIL (budget), got status=%q regressed=%v", sv.Status, sv.Regressed)
	}

	// Memory budget redline: 115 MB -> 124 MB (>120 MB target).
	rssSpec := specByKey(t, "idle_rss_mb")
	rv := evaluateMetric(rssSpec, Metric{Unit: "MB", Median: 115, Target: 120}, Metric{Unit: "MB", Median: 124, Target: 120}, 0.15)
	if !rv.Regressed || rv.Status != StatusFailBudget {
		t.Fatalf("expected crossing RSS target 115 -> 124 MB to FAIL (budget), got status=%q regressed=%v", rv.Status, rv.Regressed)
	}

	// Both already over target on a slow runner, no further regression: WARN, not FAIL.
	wv := evaluateMetric(scrollSpec, Metric{Unit: "ms", Median: 9.0, Target: 8}, Metric{Unit: "ms", Median: 9.5, Target: 8}, 0.15)
	if wv.Regressed || wv.Status != StatusWarnOverTarget {
		t.Fatalf("expected already-over-target small drift 9.0 -> 9.5ms to WARN, got status=%q regressed=%v", wv.Status, wv.Regressed)
	}

	// Both already over target AND head regressed significantly further: FAIL (budget).
	fv := evaluateMetric(scrollSpec, Metric{Unit: "ms", Median: 9.0, Target: 8}, Metric{Unit: "ms", Median: 12.0, Target: 8}, 0.15)
	if !fv.Regressed || fv.Status != StatusFailBudget {
		t.Fatalf("expected already-over-target further regression 9.0 -> 12.0ms to FAIL (budget), got status=%q regressed=%v", fv.Status, fv.Regressed)
	}
}

func TestEvaluateMetric_StandardMetricsAndSpeedup(t *testing.T) {
	// Keypress 10MB: base >= 10ms uses standard minAbs=1.5ms.
	keySpec := specByKey(t, "key_10mb_p99_ms")
	failV := evaluateMetric(keySpec, Metric{Unit: "ms", Median: 12.0, Target: 16}, Metric{Unit: "ms", Median: 14.5, Target: 16}, 0.15)
	if !failV.Regressed || failV.Status != StatusFailRegression {
		t.Fatalf("expected 12.0ms -> 14.5ms to fail regression, got status=%q regressed=%v", failV.Status, failV.Regressed)
	}

	// Cold start: 25ms -> 30ms (+20%, +5ms <= 8ms minAbs) -> PASS (noise).
	coldSpec := specByKey(t, "cold_start_ms")
	noiseV := evaluateMetric(coldSpec, Metric{Unit: "ms", Median: 25.0, Target: 300}, Metric{Unit: "ms", Median: 30.0, Target: 300}, 0.15)
	if noiseV.Regressed || noiseV.Status != StatusPassNoise {
		t.Fatalf("expected cold start 25ms -> 30ms to pass as noise, got status=%q regressed=%v", noiseV.Status, noiseV.Regressed)
	}

	// Meaningful speedup: search 200ms -> 150ms (-25%, -50ms > 15ms minAbs) -> FASTER.
	searchSpec := specByKey(t, "search_literal_ms")
	fastV := evaluateMetric(searchSpec, Metric{Unit: "ms", Median: 200.0, Target: 1500}, Metric{Unit: "ms", Median: 150.0, Target: 1500}, 0.15)
	if fastV.Regressed || fastV.Status != StatusFaster {
		t.Fatalf("expected 200ms -> 150ms to be FASTER, got status=%q regressed=%v", fastV.Status, fastV.Regressed)
	}

	// Tiny speedup below minAbs should be PASS, not FASTER.
	tinyV := evaluateMetric(coldSpec, Metric{Unit: "ms", Median: 25.0, Target: 300}, Metric{Unit: "ms", Median: 23.0, Target: 300}, 0.15)
	if tinyV.Status != StatusPass {
		t.Fatalf("expected small speedup 25ms -> 23ms (<8ms minAbs) to be PASS, got %q", tinyV.Status)
	}
}

func TestEvaluateMetric_NewUserFeelAndIsolatedRSSMetrics(t *testing.T) {
	// CJK wrap EOF p99 regression.
	cjkSpec := specByKey(t, "key_eof_cjk_wrap_p99_ms")
	cjkReg := evaluateMetric(cjkSpec, Metric{Unit: "ms", Median: 20.0, Target: cjkSpec.target}, Metric{Unit: "ms", Median: 26.0, Target: cjkSpec.target}, 0.15)
	if !cjkReg.Regressed || cjkReg.Status != StatusFailRegression {
		t.Fatalf("key_eof_cjk_wrap_p99_ms 20->26ms: status=%q regressed=%v, want FAIL (regression)", cjkReg.Status, cjkReg.Regressed)
	}

	// 64MB real multiline open speedup.
	multiSpec := specByKey(t, "open_multiline_64mb_ms")
	multiFast := evaluateMetric(multiSpec, Metric{Unit: "ms", Median: 400.0, Target: multiSpec.target}, Metric{Unit: "ms", Median: 280.0, Target: multiSpec.target}, 0.15)
	if multiFast.Regressed || multiFast.Status != StatusFaster {
		t.Fatalf("open_multiline_64mb_ms 400->280ms: status=%q regressed=%v, want FASTER", multiFast.Status, multiFast.Regressed)
	}

	// 10MB single-line JSON budget breach.
	singleSpec := specByKey(t, "single_long_line_10mb_ms")
	singleBudget := evaluateMetric(singleSpec, Metric{Unit: "ms", Median: 900.0, Target: singleSpec.target}, Metric{Unit: "ms", Median: singleSpec.target + 50, Target: singleSpec.target}, 0.15)
	if !singleBudget.Regressed || singleBudget.Status != StatusFailBudget {
		t.Fatalf("single_long_line_10mb_ms budget breach: status=%q regressed=%v, want FAIL (budget)", singleBudget.Status, singleBudget.Regressed)
	}

	// Isolated peak RSS regression.
	rssSpec := specByKey(t, "peak_rss_mb")
	rssReg := evaluateMetric(rssSpec, Metric{Unit: "MB", Median: 180.0, Target: rssSpec.target}, Metric{Unit: "MB", Median: 220.0, Target: rssSpec.target}, 0.15)
	if !rssReg.Regressed || rssReg.Status != StatusFailRegression {
		t.Fatalf("peak_rss_mb 180->220 MB: status=%q regressed=%v, want FAIL (regression)", rssReg.Status, rssReg.Regressed)
	}
}

func TestFormatComparison_MissingRequiredMetricsMustFail(t *testing.T) {
	t.Run("missing in base", func(t *testing.T) {
		base := buildReport("quick", 3, 1, true, makeFullCollected(map[string][]float64{
			"key_eof_cjk_wrap_p99_ms": nil,
		}))
		head := buildReport("quick", 3, 1, true, makeFullCollected(nil))

		table, regressed := formatComparison(base, head, 0.15)
		if !regressed {
			t.Fatalf("expected missing metric in base to FAIL comparison, got regressed=false:\n%s", table)
		}
		if !strings.Contains(table, "FAIL (missing): missing in base") {
			t.Fatalf("expected FAIL (missing): missing in base in table:\n%s", table)
		}
		if !strings.Contains(table, "key_eof_cjk_wrap_p99_ms (missing in base)") {
			t.Fatalf("expected missing metric key error summary in table:\n%s", table)
		}
	})

	t.Run("missing in head", func(t *testing.T) {
		base := buildReport("quick", 3, 1, true, makeFullCollected(nil))
		head := buildReport("quick", 3, 1, true, makeFullCollected(map[string][]float64{
			"open_multiline_64mb_ms":   nil,
			"single_long_line_10mb_ms": nil,
		}))

		table, regressed := formatComparison(base, head, 0.15)
		if !regressed {
			t.Fatalf("expected missing metric in head to FAIL comparison, got regressed=false:\n%s", table)
		}
		if !strings.Contains(table, "FAIL (missing): missing in head") {
			t.Fatalf("expected FAIL (missing): missing in head in table:\n%s", table)
		}
		if !strings.Contains(table, "open_multiline_64mb_ms (missing in head)") || !strings.Contains(table, "single_long_line_10mb_ms (missing in head)") {
			t.Fatalf("expected both missing keys listed in error summary:\n%s", table)
		}
	})

	t.Run("missing in both / empty reports never silently pass", func(t *testing.T) {
		base := Report{Mode: "quick", Metrics: map[string]Metric{}}
		head := Report{Mode: "quick", Metrics: map[string]Metric{}}

		table, regressed := formatComparison(base, head, 0.15)
		if !regressed {
			t.Fatalf("expected empty reports comparison to FAIL, got regressed=false:\n%s", table)
		}
		if !strings.Contains(table, "FAIL (missing): missing in base & head") {
			t.Fatalf("expected FAIL (missing): missing in base & head in table:\n%s", table)
		}
		missing := findMissingMetrics(base, head)
		if len(missing) != len(metricOrder) {
			t.Fatalf("findMissingMetrics count = %d, want %d", len(missing), len(metricOrder))
		}
	})

	t.Run("invalid NaN or negative median fails explicitly", func(t *testing.T) {
		base := buildReport("quick", 3, 1, true, makeFullCollected(nil))
		head := buildReport("quick", 3, 1, true, makeFullCollected(nil))
		bad := head.Metrics["peak_rss_mb"]
		bad.Median = math.NaN()
		head.Metrics["peak_rss_mb"] = bad

		table, regressed := formatComparison(base, head, 0.15)
		if !regressed {
			t.Fatalf("expected NaN metric median to FAIL comparison, got regressed=false:\n%s", table)
		}
		if !strings.Contains(table, "peak_rss_mb (missing in head)") {
			t.Fatalf("expected invalid peak_rss_mb to be reported in error summary:\n%s", table)
		}
	})
}

func TestValidateSample(t *testing.T) {
	full := make(map[string]float64, len(metricOrder))
	for _, spec := range metricOrder {
		full[spec.key] = 10.0
	}
	if err := validateSample(full); err != nil {
		t.Fatalf("validateSample failed on complete sample: %v", err)
	}

	delete(full, "single_long_line_10mb_ms")
	if err := validateSample(full); err == nil || !strings.Contains(err.Error(), "single_long_line_10mb_ms") {
		t.Fatalf("validateSample missing key error = %v, want error naming single_long_line_10mb_ms", err)
	}

	full["single_long_line_10mb_ms"] = -1.0
	if err := validateSample(full); err == nil || !strings.Contains(err.Error(), "invalid metric value") {
		t.Fatalf("validateSample negative value error = %v, want invalid metric value error", err)
	}
}

func TestMergeReports(t *testing.T) {
	r1 := buildReport("quick", 1, 1, true, map[string][]float64{
		"cold_start_ms":     {24.0},
		"recovery_flush_ms": {2.0},
	})
	r2 := buildReport("quick", 1, 0, true, map[string][]float64{
		"cold_start_ms":     {30.0},
		"recovery_flush_ms": {8.0},
	})
	r3 := buildReport("quick", 1, 0, true, map[string][]float64{
		"cold_start_ms":     {26.0},
		"recovery_flush_ms": {3.0},
	})

	merged, err := mergeReports([]Report{r1, r2, r3})
	if err != nil {
		t.Fatalf("mergeReports error: %v", err)
	}
	if merged.Rounds != 3 {
		t.Fatalf("merged.Rounds = %d, want 3", merged.Rounds)
	}
	if merged.WarmupRounds != 1 {
		t.Fatalf("merged.WarmupRounds = %d, want 1", merged.WarmupRounds)
	}
	if !merged.Interleaved {
		t.Fatal("expected merged.Interleaved = true")
	}
	if got := merged.Metrics["cold_start_ms"].Median; got != 26.0 {
		t.Fatalf("merged cold_start_ms median = %.2f, want 26.00", got)
	}
	if got := merged.Metrics["recovery_flush_ms"].Median; got != 3.0 {
		t.Fatalf("merged recovery_flush_ms median = %.2f, want 3.00", got)
	}
	if len(merged.Metrics["cold_start_ms"].Values) != 3 {
		t.Fatalf("merged values len = %d, want 3", len(merged.Metrics["cold_start_ms"].Values))
	}
}

func TestFormatReports_QuickModeDeclaresFixtureScale(t *testing.T) {
	base := buildReport("quick", 3, 1, true, makeFullCollected(map[string][]float64{
		"key_10mb_p99_ms":   {12.0, 12.5, 13.0},
		"recovery_flush_ms": {2.2, 2.3, 2.5},
	}))
	head := buildReport("quick", 3, 1, true, makeFullCollected(map[string][]float64{
		"key_10mb_p99_ms":   {12.1, 12.6, 13.1},
		"recovery_flush_ms": {8.0, 8.5, 9.0},
	}))

	reportTable := formatReportTable(head)
	for _, needle := range []string{"2 MB Go", "120k-line log", "10 MB CJK + Word Wrap / 8 cycles", "64 MB real", "10 MB / 16 scrolls", "isolated"} {
		if !strings.Contains(reportTable, needle) {
			t.Fatalf("quick report table missing %q:\n%s", needle, reportTable)
		}
	}

	compTable, regressed := formatComparison(base, head, 0.15)
	if regressed {
		t.Fatalf("expected comparison to pass, got regressed:\n%s", compTable)
	}
	if !strings.Contains(compTable, "quick (scaled:") {
		t.Fatalf("comparison table missing quick fixture scale note:\n%s", compTable)
	}
	if !strings.Contains(compTable, "interleaved A/B") {
		t.Fatalf("comparison table missing interleaved A/B sampling note:\n%s", compTable)
	}
	if !strings.Contains(compTable, "PASS (noise)") {
		t.Fatalf("comparison table expected PASS (noise) for recovery_flush_ms:\n%s", compTable)
	}
}

func TestBundledBaselinesContainEveryRequiredMetric(t *testing.T) {
	for _, tc := range []struct{ path, mode string }{{"baseline.json", "quick"}, {"baseline-full.json", "full"}} {
		t.Run(tc.mode, func(t *testing.T) {
			report, err := loadReport(tc.path)
			if err != nil {
				t.Fatal(err)
			}
			if report.Mode != tc.mode || report.Rounds < 3 || report.WarmupRounds < 1 {
				t.Errorf("wrong measurement settings: %s rounds=%d warmup=%d", report.Mode, report.Rounds, report.WarmupRounds)
			}
			for _, spec := range metricOrder {
				m, ok := report.Metrics[spec.key]
				if !isValidMetric(m, ok) || m.Unit != spec.unit || len(m.Values) != report.Rounds {
					t.Errorf("incomplete %s measurements", spec.key)
				}
			}
		})
	}
}

func TestComparisonRejectsIncompatibleMeasurements(t *testing.T) {
	base := buildReport("quick", 3, 1, true, makeFullCollected(nil))
	for _, tc := range []struct {
		name   string
		change func(*Report)
	}{
		{"platform", func(r *Report) { r.Platform = "different/arch" }},
		{"mode", func(r *Report) { r.Mode = "full" }},
		{"fixture", func(r *Report) { r.FixtureScale = "other fixture" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			head := base
			tc.change(&head)
			table, failed := formatComparison(base, head, 0.15)
			if !failed || !strings.Contains(table, "incompatible") {
				t.Fatalf("expected incompatible measurements to fail: %s", table)
			}
		})
	}
}

// A pair of complete suites can be minutes apart on a shared runner.
// Compare each scenario in adjacent processes, flipping the order each round.
// A slow next scenario must not separate a measurement from its counterpart.
func TestPairedCases(t *testing.T) {
	var order string
	cases := []string{"cold_start", "scroll", "rest"}
	got, err := collectAB(2, 1, cases, func(side int, name string) (map[string]float64, error) {
		switch name {
		case "cold_start":
			order += string("bh"[side])
			cold := 30 + float64(side)
			if len(order) <= 2 {
				cold = 9999 // warmup
			}
			return map[string]float64{"cold_start_ms": cold, "idle_rss_mb": 50, "peak_rss_mb": 123}, nil
		case "scroll":
			order += string("sS"[side])
			return map[string]float64{"scroll_1m_p95_ms": 1, "peak_rss_mb": 100}, nil
		default:
			order += string("rR"[side])
			sample := make(map[string]float64)
			for key, values := range makeFullCollected(nil) {
				sample[key] = values[0]
			}
			delete(sample, "scroll_1m_p95_ms")
			delete(sample, "cold_start_ms")
			delete(sample, "idle_rss_mb")
			sample["peak_rss_mb"] = 80
			return sample, nil
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if order != "bhSsrR"+"bhhbbhhbbhSsrR"+"hbbhhbbhhbsSRr" {
		t.Fatalf("unbalanced case order %q", order)
	}
	for side, samples := range got {
		report := buildReport("quick", 2, 1, true, samples)
		cold := report.Metrics["cold_start_ms"]
		if len(cold.Values) != 10 || cold.Median != 30+float64(side) || cold.P99 != cold.Median || len(samples["idle_rss_mb"]) != 10 {
			t.Fatalf("side %d lost samples, mixed binaries or counted warmup: %+v", side, cold)
		}
		if len(samples["scroll_1m_p95_ms"]) != 2 || len(samples["peak_rss_mb"]) != 2 || report.Metrics["peak_rss_mb"].Median != 123 {
			t.Fatalf("unexpected metric counts or lost peak: %v", samples)
		}
	}
}

func TestPairedCasesRejectIncompleteRound(t *testing.T) {
	_, err := collectAB(1, 0, []string{"cold_start"}, func(side int, name string) (map[string]float64, error) {
		return map[string]float64{"cold_start_ms": 18, "idle_rss_mb": 50, "peak_rss_mb": 123}, nil
	})
	if err == nil || !strings.Contains(err.Error(), "missing required metric") {
		t.Fatalf("incomplete round returned %v", err)
	}
}

func TestColdStartComparisonStillRejectsRegressions(t *testing.T) {
	for _, ms := range []float64{45.18, 301} {
		base, head := makeFullCollected(nil), makeFullCollected(nil)
		base["cold_start_ms"], head["cold_start_ms"] = nil, nil
		for i := range 35 {
			base["cold_start_ms"] = append(base["cold_start_ms"], 34.36)
			head["cold_start_ms"] = append(head["cold_start_ms"], ms)
			if i == 0 {
				head["cold_start_ms"][0] = 1
			}
		}
		table, failed := formatComparison(buildReport("quick", 7, 1, true, base), buildReport("quick", 7, 1, true, head), 0.15)
		if !failed || !strings.Contains(table, "35 cold starts") {
			t.Fatal(table)
		}
	}
}

func TestColdStartRejectsMissingMeasurements(t *testing.T) {
	for _, raw := range []string{
		"{}", `{"metrics":{"cold_start_ms":24},"peak_rss_mb":64}`,
		`{"metrics":{"cold_start_ms":-1,"idle_rss_mb":47},"peak_rss_mb":64}`,
		`{"metrics":{"cold_start_ms":22,"idle_rss_mb":47},"peak_rss_mb":0}`,
	} {
		if _, err := decodeCase("cold_start", []byte(raw)); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}
