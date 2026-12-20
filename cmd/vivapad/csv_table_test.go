package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
)

func TestCSVTableModeSortFilterStatsAndExport(t *testing.T) {
	state, driver := startDriver(t)
	doc := state.space.Current()
	doc.Name = "scores.csv"
	doc.Editor.Insert("name,score\nBob,80\nAlice,95\nCarol,85\n")
	state.languages[doc] = ".csv"

	state.command(csvTableCommand)
	if !state.isCSVTableActive(doc) {
		t.Fatal("expected CSV table view active")
	}
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// Click column header 1 ("score") to sort ascending, then click again for descending.
	clickID(t, driver, csvColScope.At(1))
	st := state.csvTables[doc]
	if st.sortCol != 1 || !st.sortAsc || st.selectedCol != 1 {
		t.Fatalf("sort state after 1st click = %+v", st)
	}
	if got := st.table.Rows[st.filtered[0]][0]; got != "Bob" {
		t.Fatalf("first sorted row asc = %q, want Bob", got)
	}
	clickID(t, driver, csvColScope.At(1))
	if st.sortAsc || st.table.Rows[st.filtered[0]][0] != "Alice" {
		t.Fatalf("first sorted row desc unexpected: asc=%t first=%q", st.sortAsc, st.table.Rows[st.filtered[0]][0])
	}

	// Open Export dropdown and choose Markdown, verifying a new tab with formatted Markdown table.
	clickID(t, driver, csvExportMenuID)
	clickID(t, driver, csvExportMDID)
	if len(state.space.Documents) != 2 {
		t.Fatalf("expected exported document tab, docs=%d", len(state.space.Documents))
	}
	exported := state.space.Current().Editor.String()
	if !strings.Contains(exported, "| name | score |") || !strings.Contains(exported, "| Alice | 95 |") {
		t.Fatalf("exported Markdown unexpected: %q", exported)
	}
}

func TestCSVTableCellEditFormulaBarAndUndo(t *testing.T) {
	state, driver := startDriver(t)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	doc := state.space.Current()
	doc.Name = "team.csv"
	doc.Editor.Insert("name,role\nAlice,dev\nBob,qa\n")
	doc.Editor.ClearHistory()
	state.languages[doc] = ".csv"

	state.command(csvTableCommand)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// Click cell R1 C2 ("dev") -> index = 0*2 + 1 = 1
	clickID(t, driver, csvCellScope.At(1))
	st := state.csvTables[doc]
	if st.editRow != 0 || st.editCol != 1 || st.cellEditor.String() != "dev" {
		t.Fatalf("selected cell state = %+v", st)
	}
	st.cellEditor = text.NewEditor("staff-eng")
	clickID(t, driver, csvCellApplyID)
	if !strings.Contains(doc.Editor.String(), "Alice,staff-eng") {
		t.Fatalf("CSV edit did not update document: %q", doc.Editor.String())
	}

	// Single-step Undo restores original cell value.
	doc.Editor.Undo()
	if !strings.Contains(doc.Editor.String(), "Alice,dev") || strings.Contains(doc.Editor.String(), "staff-eng") {
		t.Fatalf("Undo did not restore original CSV: %q", doc.Editor.String())
	}
}

func TestLargeFileVirtualCSVTableFreezeResizeAndInspector(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.csv")
	var raw strings.Builder
	raw.WriteString("id,service,region,latency_ms,payload\n")
	for i := 1; i <= 500; i++ {
		fmt.Fprintf(&raw, "%d,svc-%d,ap-east-%d,%d,\"{\"\"trace\"\":\"\"t-%d\"\",\"\"ok\"\":true}\"\n", i, i%4, i%3, i*2, i)
	}
	if err := os.WriteFile(path, []byte(raw.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	large, err := document.OpenLarge(path)
	if err != nil {
		t.Fatal(err)
	}
	state, driver := startDriver(t)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	state.space.Documents = append(state.space.Documents, large)
	state.space.Select(len(state.space.Documents) - 1)
	state.showInActivePane(large)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && !large.LargeProgress().Done {
		_ = driver.Pump()
		time.Sleep(5 * time.Millisecond)
	}

	state.command(csvTableCommand)
	if !state.isCSVTableActive(large) {
		t.Fatal("expected CSV Table View to activate on LargeFile CSV")
	}
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	st := state.csvTables[large]
	if st == nil || !st.isVirtual() || st.totalRowCount() != 500 {
		t.Fatalf("expected virtual table with 500 rows, got st=%+v total=%d", st, st.totalRowCount())
	}

	// Toggle Freeze First Column & Record Inspector drawer.
	clickID(t, driver, csvFreezeColID)
	clickID(t, driver, csvInspectorToggleID)
	if !st.freezeFirstCol || !st.inspectorOpen {
		t.Fatalf("expected freezeFirstCol and inspectorOpen true, got freeze=%t inspector=%t", st.freezeFirstCol, st.inspectorOpen)
	}

	// Drag column 0 resize divider wider by +60px.
	var resBounds gfx.Rect
	foundResize := false
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == csvColResizeScope.At(0) {
			resBounds = hit.Bounds
			foundResize = true
			break
		}
	}
	if !foundResize {
		t.Fatal("missing column 0 resize handle")
	}
	cx := resBounds.X + resBounds.Width/2
	cy := resBounds.Y + resBounds.Height/2
	beforeW := st.renderedWidths[0]
	if err := driver.Press(cx, cy, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(cx+60, cy); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(cx+60, cy, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if st.colWidths[0] < beforeW+50 {
		t.Fatalf("expected resized col 0 width >= %v, got %v", beforeW+50, st.colWidths[0])
	}

	// Verify nested JSON field formatting helper produces pretty JSON.
	lines, pretty, isJSON := formatInspectorFieldPreview(`{"trace":"t-1","ok":true}`)
	if !isJSON || len(lines) < 3 || !strings.Contains(pretty, "\n  \"trace\": \"t-1\"") {
		t.Fatalf("expected pretty JSON inspector preview, got isJSON=%t lines=%v pretty=%q", isJSON, lines, pretty)
	}
}

func TestCSVTableTracksSameLengthSourceEdit(t *testing.T) {
	for _, mode := range []string{"ordinary", "lightweight"} {
		t.Run(mode, func(t *testing.T) {
			state, driver := startDriver(t)
			source := "id,value\n" + strings.Repeat("1000,OLD\n", 800)
			offset := strings.Index(source[4500:], "OLD") + 4500
			doc := state.space.Current()
			doc.Name = "cache.csv"
			if mode == "lightweight" {
				path := filepath.Join(t.TempDir(), "cache.csv")
				if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
					t.Fatal(err)
				}
				threshold := document.LightweightThreshold
				document.LightweightThreshold = 4096
				defer func() { document.LightweightThreshold = threshold }()
				if err := state.space.Open(path); err != nil {
					t.Fatal(err)
				}
				doc = state.space.Current()
				state.showInActivePane(doc)
				if !doc.Lightweight() {
					t.Fatal("expected lightweight document")
				}
			} else {
				doc.Editor.Insert(source)
			}
			toggle := func() {
				state.command(csvTableCommand)
				if err := driver.Pump(); err != nil {
					t.Fatal(err)
				}
			}
			toggle()
			toggle()
			doc.Editor.SetSelection(text.Range{Start: offset, End: offset + 3})
			doc.Editor.Insert("NEW")
			toggle()
			st := state.csvTables[doc]
			if mode == "lightweight" {
				row, ok := st.virtual.RowAt(499)
				if !ok || row.Cells[1] != "NEW" {
					t.Fatalf("lightweight table did not refresh edited row: %+v", row)
				}
				return
			}
			// Change a different cell through the table. The earlier source edit must survive.
			clickID(t, driver, csvCellScope.At(1))
			st.cellEditor = text.NewEditor("ALT")
			clickID(t, driver, csvCellApplyID)
			if got := doc.Editor.String(); got[offset:offset+3] != "NEW" || !strings.HasPrefix(got, "id,value\n1000,ALT\n") {
				t.Fatalf("table write-back changed the already edited source or missed the new edit: first row %q, prior change %q", got[:18], got[offset:offset+3])
			}
		})
	}
}

func TestLargeTableExportReadsCompleteRecords(t *testing.T) {
	for _, ext := range []string{".csv", ".ndjson"} {
		t.Run(ext, func(t *testing.T) {
			long := strings.Repeat("x", 5<<10) + "完整结尾"
			var raw strings.Builder
			if ext == ".csv" {
				raw.WriteString("id,value\r\n")
			}
			for i := 0; i < 1000; i++ {
				value := "row"
				if i == 0 {
					value = long
				}
				if ext == ".csv" {
					fmt.Fprintf(&raw, "%d,%s\r\n", i, value)
				} else {
					fmt.Fprintf(&raw, "{\"id\":%d,\"value\":%q}\n", i, value)
				}
			}
			state, session, doc := startLargeTableTest(t, ext, raw.String())
			driver := session.Driver()
			if got := state.csvTables[doc].cellEditor.String(); got != "" {
				t.Fatalf("unexpected initial cell value %q", got)
			}
			clickID(t, driver, csvCellScope.At(1))
			if got := state.csvTables[doc].cellEditor.String(); got != long {
				t.Errorf("long field inspection got %d bytes, want %d", len(got), len(long))
			}
			clickID(t, driver, csvTableFilterID)
			if err := driver.Type("完整结尾"); err != nil {
				t.Fatal(err)
			}
			table := state.csvTables[doc]
			if table.activeRowCount() != 1 {
				t.Fatalf("filter did not see the record's tail: %d rows", table.activeRowCount())
			}
			for range 4 {
				if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
					t.Fatal(err)
				}
			}
			if table.activeRowCount() != 1000 {
				t.Fatalf("clearing the filter left %d rows", table.activeRowCount())
			}
			for _, hit := range session.Snapshot().Hits {
				if hit.ID == csvTablePanelID {
					if err := driver.Scroll(gfx.ScrollEvent{X: hit.Bounds.X + 120, Y: hit.Bounds.Y + 100, DeltaY: 120}); err != nil {
						t.Fatal(err)
					}
					break
				}
			}
			if table.scrollRow <= 0 {
				t.Fatal("table did not scroll")
			}
			clickID(t, driver, csvInspectorToggleID)
			for _, size := range [][2]int{{640, 400}, {1280, 800}} {
				if err := session.Resize(size[0], size[1]); err != nil {
					t.Fatal(err)
				}
				if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
					t.Fatalf("table layout at %v: %+v", size, problems)
				}
			}
			if shots := os.Getenv("VIVAPAD_TABLE_AUDIT_SHOTS"); shots != "" {
				if err := session.Screenshot(filepath.Join(shots, "large-table"+ext+".png")); err != nil {
					t.Fatal(err)
				}
			}
			clickID(t, driver, csvExportMenuID)
			clickID(t, driver, csvExportJSONID)
			if state.space.Current() == doc {
				t.Fatal("export did not open a document")
			}
			var exported []map[string]string
			if err := json.Unmarshal([]byte(state.space.Current().Editor.String()), &exported); err != nil {
				t.Fatal(err)
			}
			if len(exported) != 1000 || exported[999]["id"] != "999" || exported[0]["value"] != long {
				t.Fatalf("export lost parts of the source: got %d rows, first field length %d", len(exported), len(exported[0]["value"]))
			}
		})
	}
}

func TestLargeTableExportRejectsOversizedRecord(t *testing.T) {
	for _, oversized := range []bool{true, false} {
		name := "incomplete-quoted-record"
		value := "\"missing closing quote"
		if oversized {
			name, value = "oversized-record", strings.Repeat("x", 1<<20+1)
		}
		t.Run(name, func(t *testing.T) {
			raw := "id,value\n" + strings.Repeat("1,ok\n", 600) + "2," + value + "\n"
			state, session, doc := startLargeTableTest(t, ".csv", raw)
			clickID(t, session.Driver(), csvExportMenuID)
			clickID(t, session.Driver(), csvExportJSONID)
			if state.space.Current() != doc || !strings.Contains(state.notice, "Export failed") {
				t.Fatalf("unexportable record must be reported without an output tab, notice=%q", state.notice)
			}
		})
	}
}

func TestLargeTablePreviewHandlesInvalidUTF8(t *testing.T) {
	raw := "value\n" + strings.Repeat("\x80", 5000) + "\n"
	_, session, _ := startLargeTableTest(t, ".csv", raw)
	if err := session.Driver().Pump(); err != nil {
		t.Fatal(err)
	}
}

func TestLargeTableExportReportsActualBoundedRowCount(t *testing.T) {
	field := strings.Repeat("x", 768<<10)
	var raw strings.Builder
	raw.WriteString("id,value\n")
	for range 30 {
		raw.WriteString("1,")
		raw.WriteString(field)
		raw.WriteByte('\n')
	}
	state, session, doc := startLargeTableTest(t, ".csv", raw.String())
	clickID(t, session.Driver(), csvExportMenuID)
	clickID(t, session.Driver(), csvExportJSONID)
	if state.space.Current() == doc {
		t.Fatalf("bounded export did not open a document: %s", state.notice)
	}
	// 21 complete 768 KiB records fit inside both the raw and JSON byte budgets.
	out := state.space.Current().Editor.String()
	if got := strings.Count(out, "\"id\":"); got != 21 || len(out) > 16<<20 || !strings.Contains(state.notice, "first 21") {
		t.Fatalf("export got %d rows and %d bytes, notice=%q", got, len(out), state.notice)
	}
}

func startLargeTableTest(t *testing.T, ext, source string) (*model, *headless.Session, *document.Document) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "data"+ext)
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	doc, err := document.OpenLarge(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = doc.Close() })
	state := newModel()
	if ext == ".ndjson" {
		state.command("Theme: Modern Dark")
	} else {
		state.command("Theme: Classic Light")
	}
	session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	if err := session.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}

	state.space.Documents = append(state.space.Documents, doc)
	state.space.Select(len(state.space.Documents) - 1)
	state.showInActivePane(doc)
	deadline := time.Now().Add(3 * time.Second)
	for !doc.LargeProgress().Done {
		if time.Now().After(deadline) {
			t.Fatal("large file indexing did not complete")
		}
		time.Sleep(time.Millisecond)
	}
	state.command(csvTableCommand)
	if err := session.Driver().Pump(); err != nil {
		t.Fatal(err)
	}
	return state, session, doc
}
