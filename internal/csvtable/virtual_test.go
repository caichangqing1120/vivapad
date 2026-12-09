package csvtable

import (
	"fmt"
	"strings"
	"testing"
)

func TestVirtualTableCSVViewportPagingZeroFullScan(t *testing.T) {
	const totalDataRows = 200_000
	windowCalls := 0
	linesRead := 0
	mockWindow := func(firstLine, count, _ int) ([]string, int, error) {
		windowCalls++
		totalLines := totalDataRows + 2 // header + 200k rows + trailing empty line
		if firstLine > totalLines || count <= 0 {
			return nil, totalLines, nil
		}
		end := min(totalLines, firstLine+count-1)
		out := make([]string, 0, end-firstLine+1)
		for l := firstLine; l <= end; l++ {
			linesRead++
			switch {
			case l == 1:
				out = append(out, "id,service,latency_ms,payload")
			case l == totalLines:
				out = append(out, "")
			default:
				idx := l - 2
				out = append(out, fmt.Sprintf("%d,svc-%d,%d,\"{\"\"ok\"\":true,\"\"seq\"\":%d}\"", idx, idx%5, (idx*7)%100, idx))
			}
		}
		return out, totalLines, nil
	}

	vt, err := NewVirtualTable(mockWindow, 0, false)
	if err != nil {
		t.Fatalf("NewVirtualTable failed: %v", err)
	}
	if got := vt.TotalRows(); got != totalDataRows {
		t.Fatalf("TotalRows = %d, want %d", got, totalDataRows)
	}
	if len(vt.Headers) != 4 || vt.Headers[0] != "id" || vt.Headers[3] != "payload" {
		t.Fatalf("unexpected headers: %v", vt.Headers)
	}
	if linesRead > 300 {
		t.Fatalf("expected O(sample) initial read, read %d lines", linesRead)
	}

	// Jump straight to row 150,000 without scanning earlier rows.
	beforeCalls := windowCalls
	rows, err := vt.Window(150_000, 25)
	if err != nil {
		t.Fatalf("Window failed: %v", err)
	}
	if len(rows) != 25 || rows[0].RowIndex != 150_000 || rows[0].Cells[0] != "150000" {
		t.Fatalf("unexpected jumped window row[0]: %+v", rows[0])
	}
	if !strings.Contains(rows[0].Cells[3], `"seq":150000`) {
		t.Fatalf("quoted JSON cell parse mismatch: %q", rows[0].Cells[3])
	}
	afterFirstWindow := windowCalls
	if afterFirstWindow-beforeCalls != 1 {
		t.Fatalf("expected 1 window read for viewport, got %d", afterFirstWindow-beforeCalls)
	}

	// Second call with identical viewport must hit cache with 0 window reads.
	rowsCached, err := vt.Window(150_000, 25)
	if err != nil || len(rowsCached) != 25 {
		t.Fatalf("cached Window failed: %v", err)
	}
	if windowCalls != afterFirstWindow {
		t.Fatalf("expected cached viewport to perform 0 reads, got %d", windowCalls-afterFirstWindow)
	}

	// Sorting > MaxVirtualSortRows must refuse OOM full-scan cleanly.
	if vt.SetSort(2, true) {
		t.Fatal("expected SetSort on 200k-row unfiltered stream to report bounded refusal")
	}
}

func TestVirtualTableNDJSONFilterAndSort(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 1200; i++ {
		fmt.Fprintf(&b, "{\"id\":%d,\"region\":\"ap-%d\",\"cost\":%d,\"meta\":{\"tier\":\"p%d\"}}\n", i, i%4, 1000-i, i%3)
	}
	vt, err := NewVirtualTable(NewStringLineSource(b.String()), 0, false)
	if err != nil {
		t.Fatalf("NewVirtualTable NDJSON failed: %v", err)
	}
	if !vt.IsNDJSON {
		t.Fatal("expected NDJSON detection")
	}
	if got := vt.TotalRows(); got != 1200 {
		t.Fatalf("TotalRows = %d, want 1200", got)
	}

	vt.SetFilter("ap-2")
	if got := vt.ActiveRows(); got != 300 {
		t.Fatalf("filtered ActiveRows = %d, want 300", got)
	}
	if !vt.SetSort(0, true) {
		t.Fatal("expected bounded sort on 300 filtered rows to succeed")
	}
	// Find "cost" column index and sort ascending (lowest cost = i=1198 -> cost=2).
	costCol := -1
	for i, h := range vt.Headers {
		if h == "cost" {
			costCol = i
		}
	}
	if costCol < 0 {
		t.Fatalf("missing cost header in %v", vt.Headers)
	}
	if !vt.SetSort(costCol, true) {
		t.Fatal("SetSort cost asc failed")
	}
	top, err := vt.Window(0, 3)
	if err != nil || len(top) != 3 {
		t.Fatalf("Window after sort failed: %v", err)
	}
	if top[0].Cells[costCol] != "-198" {
		t.Fatalf("expected lowest numeric cost=-198 for ap-2 (id=1198), got %q (row=%v)", top[0].Cells[costCol], top[0].Cells)
	}
}
