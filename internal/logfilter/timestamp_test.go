package logfilter

import (
	"strings"
	"testing"
	"time"
)

func TestExtractTimestampAndDelta(t *testing.T) {
	sel := strings.Join([]string{
		"2026-12-05T07:10:00.120Z INFO request started id=abc",
		"2026-12-05T07:10:00.800Z DEBUG querying db",
		"2026-12-05T07:10:01.548Z INFO request completed",
	}, "\n")
	delta, ok := SelectionTimestampDelta(sel)
	if !ok {
		t.Fatal("SelectionTimestampDelta returned false")
	}
	if delta != 1428*time.Millisecond {
		t.Fatalf("delta = %v, want 1.428s", delta)
	}
	if got := FormatDelta(delta); got != "+1.428s" {
		t.Fatalf("FormatDelta = %q, want +1.428s", got)
	}

	timeOnly := "08:00:01,100 start\n08:00:01,450 end"
	d2, ok2 := SelectionTimestampDelta(timeOnly)
	if !ok2 || FormatDelta(d2) != "+350ms" {
		t.Fatalf("time-only delta = (%v, %t), formatted=%q", d2, ok2, FormatDelta(d2))
	}
}

func TestExtractJSONObject(t *testing.T) {
	got, ok := ExtractJSONObject(`2026-12-05 INFO {"b":2, "a":"x y"}`)
	if !ok || got != `{"b":2,"a":"x y"}` {
		t.Fatalf("ExtractJSONObject = (%q, %t)", got, ok)
	}
	if _, ok := ExtractJSONObject("2026-12-05 ERROR plain text"); ok {
		t.Fatal("plain line reported a JSON object")
	}
	if _, ok := ExtractJSONObject(`prefix {"a":1} trailing {"b":2}`); ok {
		t.Fatal("multiple/invalid JSON fragments reported as one object")
	}
}

func TestParseJSONLine(t *testing.T) {
	line := `2026-12-05 INFO {"level":"error","traceId":"tr-99","latencyMs":42}`
	fields, pretty, ok := ParseJSONLine(line)
	if !ok || len(fields) != 3 {
		t.Fatalf("ParseJSONLine = (%+v, %t)", fields, ok)
	}
	if !strings.Contains(pretty, `"traceId": "tr-99"`) {
		t.Fatalf("pretty JSON missing traceId: %s", pretty)
	}

	// Integers exceeding 2^53 must preserve exact precision without float64 rounding.
	bigLine := `{"id":9007199254740993,"nested":{"snowflake":9007199254740995}}`
	bigFields, bigPretty, ok := ParseJSONLine(bigLine)
	if !ok || len(bigFields) != 2 {
		t.Fatalf("ParseJSONLine(big) = (%+v, %t)", bigFields, ok)
	}
	foundExact := false
	for _, f := range bigFields {
		if f.Key == "id" && f.Value == "9007199254740993" {
			foundExact = true
		}
	}
	if !foundExact {
		t.Fatalf("large integer field lost precision: %+v", bigFields)
	}
	if !strings.Contains(bigPretty, `"id": 9007199254740993`) || !strings.Contains(bigPretty, `"snowflake": 9007199254740995`) {
		t.Fatalf("pretty JSON rounded large integers:\n%s", bigPretty)
	}
}
