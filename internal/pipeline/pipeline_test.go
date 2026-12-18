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
