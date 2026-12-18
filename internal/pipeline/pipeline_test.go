package pipeline

import (
	"strings"
	"testing"
)

func TestExecuteMultiStageLogAndJSONLPipeline(t *testing.T) {
	logs := strings.Join([]string{
		`2026-12-05 10:00:01 INFO  {"svc":"auth","msg":"login ok"}`,
		`2026-12-05 10:00:02 ERROR {"svc":"order","msg":"db timeout"}`,
		`2026-12-05 10:00:03 ERROR {"svc":"payment","msg":"gateway 502"}`,
		`2026-12-05 10:00:04 ERROR {"svc":"order","msg":"db timeout"}`,
	}, "\n")

	res, err := Execute(logs, `grep ERROR | jq .svc | uniq -c`)
	if err != nil {
		t.Fatal(err)
	}
	if res.InputLines != 4 || res.OutputLines != 2 {
		t.Fatalf("unexpected counts: %+v", res)
	}
	if !strings.Contains(res.Output, "2  order") || !strings.Contains(res.Output, "1  payment") {
		t.Fatalf("unexpected pipeline output:\n%s", res.Output)
	}

	csvSrc := "alice,95,eng\nbob,82,ops\ncarol,99,eng\n"
	csvRes, err := Execute(csvSrc, `cut -d, -f2,1 | sort -rn | head 2`)
	if err != nil {
		t.Fatal(err)
	}
	want := "99,carol\n95,alice\n"
	if csvRes.Output != want {
		t.Fatalf("csv pipeline = %q, want %q", csvRes.Output, want)
	}
}

func TestExecuteJQPreservesValidNullJSONLRecords(t *testing.T) {
	src := "null\n{\"x\":1}\nnot-json\nnull\n"
	res, err := Execute(src, `jq .`)
	if err != nil {
		t.Fatalf("Execute jq . failed: %v", err)
	}
	want := "null\n{\"x\":1}\nnull\n"
	if res.Output != want {
		t.Fatalf("jq . output = %q, want %q", res.Output, want)
	}
}

func TestExecuteReplaceIncrementalBoundsAndZeroWidth(t *testing.T) {
	// Zero-width regex behavior matches Go regexp.ReplaceAllString.
	zw, err := Execute("ab", `replace "" -`)
	if err != nil {
		t.Fatalf("zero-width replace failed: %v", err)
	}
	if zw.Output != "-a-b-" {
		t.Fatalf("zero-width replace = %q, want %q", zw.Output, "-a-b-")
	}
	star, err := Execute("a", `replace a* X`)
	if err != nil {
		t.Fatalf("a* replace failed: %v", err)
	}
	if star.Output != "X" {
		t.Fatalf("a* replace = %q, want %q", star.Output, "X")
	}
	endAnchored, err := Execute("abc\ndef", `replace $ X`)
	if err != nil {
		t.Fatalf("end-anchored $ replace failed: %v", err)
	}
	if endAnchored.Output != "abcX\ndefX" {
		t.Fatalf("end-anchored $ replace = %q, want %q", endAnchored.Output, "abcX\ndefX")
	}
	endZ, err := Execute("abc", `replace \z X`)
	if err != nil {
		t.Fatalf("end-anchored \\z replace failed: %v", err)
	}
	if endZ.Output != "abcX" {
		t.Fatalf("end-anchored \\z replace = %q, want %q", endZ.Output, "abcX")
	}

	// Single 9 MiB line expanded 2x exceeds 16 MiB MaxOutputBytes and must fail fast incrementally.
	hugeLine := strings.Repeat("a", 9<<20)
	if _, err := Execute(hugeLine, `replace . xx`); err == nil || !strings.Contains(err.Error(), "safety limit") {
		t.Fatalf("expected safety limit error on oversized single-line regex replace, got %v", err)
	}
}
