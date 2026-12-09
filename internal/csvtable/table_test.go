package csvtable

import (
	"strings"
	"testing"
)

func TestParseSortFilterStatsAndExports(t *testing.T) {
	raw := "id,name,score\n2,Bob,85.5\n1,Alice,95.0\n3,Bob,90\n"
	tbl, err := Parse(raw, 0)
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}
	if tbl.Delimiter != ',' || len(tbl.Headers) != 3 || len(tbl.Rows) != 3 {
		t.Fatalf("unexpected table metadata: delim=%q headers=%v rows=%d", tbl.Delimiter, tbl.Headers, len(tbl.Rows))
	}

	filtered := tbl.FilterRows("bob")
	if len(filtered) != 2 {
		t.Fatalf("FilterRows(bob) = %v", filtered)
	}

	all := tbl.FilterRows("")
	tbl.SortRows(all, 2, false)
	if tbl.Rows[all[0]][1] != "Alice" || tbl.Rows[all[2]][1] != "Bob" {
		t.Fatalf("SortRows desc score order unexpected: %v", all)
	}

	st := tbl.ColumnStats(all, 2)
	if st.Count != 3 || st.Distinct != 3 || !st.HasNumeric || st.NumericCount != 3 || st.Sum != 270.5 {
		t.Fatalf("ColumnStats = %+v", st)
	}

	js, err := tbl.ExportJSON(all[:1])
	if err != nil || !strings.Contains(js, `"name": "Alice"`) {
		t.Fatalf("ExportJSON = %q, %v", js, err)
	}
	md, err := tbl.ExportMarkdown(all[:1])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(md, "| id | name | score |") || !strings.Contains(md, "| 1 | Alice | 95.0 |") {
		t.Fatalf("ExportMarkdown = %q", md)
	}
	sql, err := tbl.ExportSQL("users", all[:1])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sql, "INSERT INTO users (id, name, score) VALUES (1, 'Alice', 95.0);") {
		t.Fatalf("ExportSQL = %q", sql)
	}
}

func TestSetCellAndSerializePreservesDelimiterAndCRLF(t *testing.T) {
	src := "id\tname\tnote\r\n1\tAlice\tok\r\n2\tBob\tpending\r\n"
	tbl, err := Parse(src, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !tbl.SetCell(1, 2, "approved, fast\nready") {
		t.Fatal("expected SetCell to report mutation")
	}
	out, err := tbl.Serialize()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "\r\n") || !strings.Contains(out, "\t") {
		t.Fatalf("delimiter/CRLF lost: %q", out)
	}
	reparsed, err := Parse(out, '\t')
	if err != nil {
		t.Fatal(err)
	}
	if got := reparsed.Cell(1, 2); got != "approved, fast\nready" {
		t.Fatalf("roundtrip cell = %q", got)
	}
}

func TestTableExportRejectsAmplifiedJSON(t *testing.T) {
	table := &Table{
		Headers: []string{strings.Repeat("x", 1024)},
		Rows:    make([][]string, 20_000),
	}
	indices := make([]int, len(table.Rows))
	for i := range indices {
		indices[i] = i
	}
	out, err := table.ExportJSON(indices)
	if err == nil || out != "" {
		t.Fatalf("expanded JSON exceeds 16 MiB: returned %d bytes with error %v", len(out), err)
	}
}
