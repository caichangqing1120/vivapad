package main

import (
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
	base := buildReport("quick", 3, 1, true, map[string][]float64{
		"key_10mb_p99_ms":   {12.0, 12.5, 13.0},
		"recovery_flush_ms": {2.2, 2.3, 2.5},
	})
	head := buildReport("quick", 3, 1, true, map[string][]float64{
		"key_10mb_p99_ms":   {12.1, 12.6, 13.1},
		"recovery_flush_ms": {8.0, 8.5, 9.0},
	})

	reportTable := formatReportTable(head)
	if !strings.Contains(reportTable, "2 MB Go") || !strings.Contains(reportTable, "120k-line log") {
		t.Fatalf("quick report table should declare scaled fixture sizes:\n%s", reportTable)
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
