package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/preferences"
	"vivapad/internal/shortcuts"
)

func TestSmartBarLogJSONLinesPill(t *testing.T) {
	state, _ := startDriver(t)
	doc := state.space.Current()
	doc.Name = "app.log"
	content := "{\"a\":1}\n{\"a\":2}\n{\"a\":3}\n"
	doc.Editor.Insert(content)
	spec, ok := state.detectSmartPill(doc, content)
	if !ok || spec.kind != "jsonl" {
		t.Fatalf("log JSON Lines pill = %+v ok=%v, want jsonl", spec, ok)
	}
	if spec.act1 == "" || spec.cmd1 == nil {
		t.Fatalf("jsonl pill action missing: %+v", spec)
	}
}

func TestLogLargeFileSmartOverlayAndDecode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "large.log")
	token := base64.StdEncoding.EncodeToString([]byte("secret message"))
	content := "2026-12-05T07:10:00Z INFO boot\n" +
		"2026-12-05T07:10:01Z WARN payload " + token + "\n" +
		"2026-12-05T07:10:02Z ERROR failed\n"
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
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
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !snapshotHasHit(driver.Snapshot(), smartPillAction1ID) {
		t.Fatal("large .log file did not paint smart overlay pill")
	}
	view := state.largeView(large, state.activePane)
	idx := strings.Index(view.value, token)
	if idx < 0 {
		t.Fatalf("base64 token not found in large viewport: %q", view.value)
	}
	view.anchor, view.caret = idx, idx+len(token)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	spec, ok := state.detectSelectionDecode(large, view.value)
	if !ok || spec.kind != "base64" {
		t.Fatalf("large log selection decode = %+v ok=%v, want base64", spec, ok)
	}
	if !snapshotHasHit(driver.Snapshot(), smartDecodeCopyID) {
		t.Fatal("large .log selection decode popover was not painted")
	}
}

func TestTimelineStandaloneEntryAndLogFilterButton(t *testing.T) {
	state, driver := startDriver(t)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	doc := state.space.Current()
	doc.Name = "service.log"
	doc.Editor.Insert("2026-12-05T07:10:00Z INFO start\n2026-12-05T07:10:05Z WARN slow\n2026-12-05T07:10:09Z ERROR timeout\n")
	doc.Editor.ClearHistory()
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	ctx := state.activeToolbarContextModeItem(1280)
	if ctx == nil || ctx.command != filterLinesCommand {
		t.Fatalf("log toolbar context item = %+v", ctx)
	}
	if reflect.DeepEqual(ctx.icon, searchIcon) {
		t.Fatal("log toolbar context button must use a distinct icon from Find")
	}
	if !slices.Contains(defaultMenuCommands("darwin")[menuIndexView], logTimelineCommand) ||
		!slices.Contains(defaultMenuCommands("linux")[menuIndexView], logTimelineCommand) {
		t.Fatal("Log Timeline menu item missing from View menu")
	}
	if state.documentMapVisible || state.logTimelineVisible {
		t.Fatal("timeline should default to hidden")
	}
	state.command(logTimelineCommand)
	if !state.logTimelineVisible || state.documentMapVisible {
		t.Fatalf("standalone timeline state: timeline=%v map=%v", state.logTimelineVisible, state.documentMapVisible)
	}
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	rendered := false
	for _, item := range driver.Snapshot().Texts {
		if strings.Contains(item.Value, "Log Timeline") {
			rendered = true
			break
		}
	}
	if !rendered && !snapshotHasHit(driver.Snapshot(), timelineBucketScope.At(0)) {
		t.Fatal("standalone Log Timeline did not render")
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("standalone timeline layout problems: %+v", problems)
	}
	state.command(logTimelineCommand)
	if state.logTimelineVisible {
		t.Fatal("Log Timeline command did not toggle off")
	}

	state.openLogFilter()
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, logFilterTimelineID)
	if !state.logTimelineVisible {
		t.Fatal("log filter Timeline button did not open timeline")
	}
	state.closeLogFilter()

	state.openCommandPalette(shortcuts.CommandPalette, editorID)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("log timeline"); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, m := range state.commandPalette.matches {
		if m.command == logTimelineCommand {
			found = true
		}
	}
	if !found {
		t.Fatalf("command palette missing Log Timeline: %+v", state.commandPalette.matches)
	}
	state.closeCommandPalette()
}

func TestLogTimelineTitleFitsBesideHeaderButtons(t *testing.T) {
	for _, size := range [][2]int{{1280, 800}, {800, 600}, {720, 600}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			state, driver := startDriver(t)
			if err := driver.Resize(size[0], size[1]); err != nil {
				t.Fatal(err)
			}
			doc := state.space.Current()
			doc.Name = "service.log"
			doc.Editor.Insert("2026-12-05T07:10:00Z INFO start\n2026-12-05T07:10:05Z WARN slow\n2026-12-05T07:10:09Z ERROR timeout\n")
			doc.Editor.ClearHistory()
			state.command(logTimelineCommand)
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			snap := driver.Snapshot()
			if problems := headless.CheckLayout(snap); len(problems) != 0 {
				t.Fatalf("log timeline layout at %dx%d: %+v", size[0], size[1], problems)
			}
			mapLeft := float32(size[0]) - state.documentMapWidth(float32(size[0]))
			titleIndex := -1
			for index, txt := range snap.Texts {
				if strings.HasPrefix(txt.Value, "Log") && txt.Bounds.Y < 140 && txt.Bounds.X >= mapLeft {
					titleIndex = index
					break
				}
			}
			if titleIndex < 0 {
				for _, txt := range snap.Texts {
					if txt.Bounds.X >= mapLeft {
						t.Logf("map text %q bounds=%+v size=%v", txt.Value, txt.Bounds, txt.Style.Size)
					}
				}
				t.Fatalf("timeline title missing at %dx%d (snap %dx%d)", size[0], size[1], snap.Width, snap.Height)
			}
			title := snap.Texts[titleIndex]
			width := title.Bounds.Width
			if titleIndex < len(snap.TextWidths) && snap.TextWidths[titleIndex] > 0 {
				width = snap.TextWidths[titleIndex]
			}
			titleRight := title.Bounds.X + width
			for _, id := range []gfx.ID{documentMapCloseID, timelineModeToggleID} {
				hit, ok := hitByID(driver, id)
				if !ok {
					continue
				}
				common := min(titleRight, hit.Bounds.X+hit.Bounds.Width) - max(title.Bounds.X, hit.Bounds.X)
				if common > 1 {
					t.Fatalf("title %q overlaps %v by %.1fpx", title.Value, id, common)
				}
			}
			if size[0] >= 1280 && title.Value != "Log Timeline" {
				t.Fatalf("title truncated at desktop width: %q", title.Value)
			}
		})
	}
}

func TestLogFilterRelayToPipelineAndNDJSON(t *testing.T) {
	state, driver := startDriver(t)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	doc := state.space.Current()
	doc.Name = "service.log"
	doc.Editor.Insert(
		"2026-12-05T07:10:00Z INFO {\"service\":\"auth\",\"traceId\":\"tr-1\"}\n" +
			"2026-12-05T07:10:01Z ERROR {\"service\":\"billing\",\"traceId\":\"tr-2\"}\n" +
			"2026-12-05T07:10:02Z ERROR {\"service\":\"billing\",\"traceId\":\"tr-3\"}\n")
	doc.Editor.ClearHistory()
	state.openLogFilter()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("ERROR"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	waitLogFilterDone(t, state, driver.Pump)
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("log filter relay layout problems: %+v", problems)
	}
	clickID(t, driver, logFilterToPipelineID)
	waitLogFilterDone(t, state, driver.Pump)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if len(state.space.Documents) != 2 {
		t.Fatalf("pipeline relay docs = %d, want 2", len(state.space.Documents))
	}
	piped := state.space.Current()
	if piped.Name != "filtered.log" || !strings.Contains(piped.Editor.String(), "tr-2") || !strings.Contains(piped.Editor.String(), "tr-3") || strings.Contains(piped.Editor.String(), "tr-1") {
		t.Fatalf("pipeline relay content = %q name=%q", piped.Editor.String(), piped.Name)
	}
	if state.pipelineUI == nil || !state.pipelineUI.open || state.activeBottomDock != "pipeline" {
		t.Fatalf("pipeline did not open after relay: %+v dock=%q", state.pipelineUI, state.activeBottomDock)
	}

	state.space.Select(state.documentIndex(doc))
	state.showInActivePane(doc)
	state.openLogFilter()
	state.runLogFilter()
	waitLogFilterDone(t, state, driver.Pump)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, logFilterToNDJSONID)
	waitLogFilterDone(t, state, driver.Pump)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	nd := state.space.Current()
	if nd.Name != "filtered.ndjson" || state.languages[nd] != ".jsonl" {
		t.Fatalf("NDJSON relay doc = %q lang=%q", nd.Name, state.languages[nd])
	}
	relayLines := strings.Split(strings.TrimSpace(nd.Editor.String()), "\n")
	if len(relayLines) != 2 {
		t.Fatalf("NDJSON relay lines = %d, want 2:\n%s", len(relayLines), nd.Editor.String())
	}
	for i, line := range relayLines {
		if strings.Contains(line, "2026-12-05") || !json.Valid([]byte(line)) {
			t.Fatalf("NDJSON relay line %d is not a pure JSON object: %q", i, line)
		}
	}
	st := state.csvTables[nd]
	if st == nil || !st.open {
		t.Fatalf("NDJSON table did not open after relay: %+v", st)
	}
	if st.table == nil || st.parseErr != nil {
		t.Fatalf("NDJSON table parse failed: table=%v err=%v", st.table, st.parseErr)
	}
	if !st.parsedAsNDJSON || len(st.table.Rows) != 2 {
		t.Fatalf("NDJSON table parsedAsNDJSON=%v rows=%d, want true/2", st.parsedAsNDJSON, len(st.table.Rows))
	}
	traceCol, serviceCol := -1, -1
	for i, header := range st.table.Headers {
		switch header {
		case "traceId":
			traceCol = i
		case "service":
			serviceCol = i
		}
	}
	if traceCol < 0 || serviceCol < 0 {
		t.Fatalf("NDJSON table headers = %v, want traceId and service", st.table.Headers)
	}
	if st.table.Cell(0, traceCol) != "tr-2" || st.table.Cell(1, traceCol) != "tr-3" {
		t.Fatalf("NDJSON traceId cells = %q, %q; want tr-2, tr-3", st.table.Cell(0, traceCol), st.table.Cell(1, traceCol))
	}
	if st.table.Cell(0, serviceCol) != "billing" || st.table.Cell(1, serviceCol) != "billing" {
		t.Fatalf("NDJSON service cells = %q, %q; want billing", st.table.Cell(0, serviceCol), st.table.Cell(1, serviceCol))
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !snapshotHasHit(driver.Snapshot(), csvTablePanelID) {
		t.Fatal("NDJSON table panel not rendered after relay")
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("NDJSON relay layout problems: %+v", problems)
	}
	state.space.Select(state.documentIndex(doc))
	state.showInActivePane(doc)
	state.openLogFilter()
	state.runLogFilter()
	waitLogFilterDone(t, state, driver.Pump)
	state.closeLogFilter()
	if err := driver.Resize(640, 400); err != nil {
		t.Fatal(err)
	}
	state.openLogFilter()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("compact log filter relay layout problems: %+v", problems)
	}
}

func TestLogFilterRelayToNDJSONSkipsNonJSONLines(t *testing.T) {
	state, driver := startDriver(t)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	doc := state.space.Current()
	doc.Name = "mixed.log"
	doc.Editor.Insert("2026-12-05T07:10:00Z ERROR plain failure\n" +
		"2026-12-05T07:10:01Z ERROR {\"service\":\"billing\",\"traceId\":\"tr-9\"}\n")
	doc.Editor.ClearHistory()
	state.openLogFilter()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("ERROR"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	waitLogFilterDone(t, state, driver.Pump)
	if len(state.logFilter.result.Matches) != 2 {
		t.Fatalf("filter matches = %d, want 2", len(state.logFilter.result.Matches))
	}
	state.relayLogFilterToNDJSON()
	waitLogFilterDone(t, state, driver.Pump)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	nd := state.space.Current()
	if nd.Name != "filtered.ndjson" {
		t.Fatalf("NDJSON relay doc = %q", nd.Name)
	}
	if got := strings.TrimSpace(nd.Editor.String()); got != `{"service":"billing","traceId":"tr-9"}` {
		t.Fatalf("NDJSON relay content = %q", got)
	}
	if !strings.Contains(state.notice, "skipped 1") {
		t.Fatalf("relay notice did not report skipped line: %q", state.notice)
	}
	st := state.csvTables[nd]
	if st == nil || st.table == nil || len(st.table.Rows) != 1 {
		t.Fatalf("NDJSON table = %+v", st)
	}

	plain := state.space.NewDocument()
	plain.Name = "plain.log"
	plain.Editor.Insert("2026-12-05T07:10:02Z ERROR no json here\n")
	plain.Editor.ClearHistory()
	state.showInActivePane(plain)
	beforeDocs := len(state.space.Documents)
	state.openLogFilter()
	state.runLogFilter()
	waitLogFilterDone(t, state, driver.Pump)
	state.relayLogFilterToNDJSON()
	waitLogFilterDone(t, state, driver.Pump)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if len(state.space.Documents) != beforeDocs {
		t.Fatalf("non-JSON relay opened a document: docs=%d want %d", len(state.space.Documents), beforeDocs)
	}
	if state.toast.kind != toastWarning || !strings.Contains(state.notice, "No JSON objects") {
		t.Fatalf("non-JSON relay did not warn clearly: toast=%+v notice=%q", state.toast, state.notice)
	}
}

func TestLogJSONDiffInspectorWheelScrollsToTail(t *testing.T) {
	state, driver := startDriver(t)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	doc := state.space.Current()
	doc.Name = "big-json.log"
	var prev, curr strings.Builder
	prev.WriteString("2026-12-05T07:10:00Z ERROR {")
	curr.WriteString("2026-12-05T07:10:01Z ERROR {")
	for i := 0; i < 40; i++ {
		if i > 0 {
			prev.WriteString(",")
			curr.WriteString(",")
		}
		fmt.Fprintf(&prev, `"k%02d":"old-%02d"`, i, i)
		fmt.Fprintf(&curr, `"k%02d":"new-%02d"`, i, i)
	}
	prev.WriteString("}\n")
	curr.WriteString("}\n")
	doc.Editor.Insert(prev.String() + curr.String())
	doc.Editor.ClearHistory()
	state.openLogFilter()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("ERROR"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	waitLogFilterDone(t, state, driver.Pump)
	if len(state.logFilter.result.Matches) != 2 {
		t.Fatalf("filter matches = %d, want 2", len(state.logFilter.result.Matches))
	}
	clickID(t, driver, logFilterRowScope.At(1))
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, logJSONDiffID)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	lf := state.logFilter
	if !lf.jsonDiffOpen || len(lf.jsonDiffRows) <= lf.jsonDiffVisible {
		t.Fatalf("diff rows %d must exceed visible %d (open=%v)", len(lf.jsonDiffRows), lf.jsonDiffVisible, lf.jsonDiffOpen)
	}
	if lf.jsonDiffOffset != 0 {
		t.Fatalf("diff initial offset = %d, want 0", lf.jsonDiffOffset)
	}
	var panel gfx.Rect
	found := false
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == logJSONPanelID {
			panel = hit.Bounds
			found = true
			break
		}
	}
	if !found {
		t.Fatal("JSON inspector panel not rendered")
	}
	maxOffset := len(lf.jsonDiffRows) - max(1, lf.jsonDiffVisible)
	for i := 0; i < 200 && lf.jsonDiffOffset < maxOffset; i++ {
		if err := driver.Scroll(gfx.ScrollEvent{X: panel.X + panel.Width/2, Y: panel.Y + panel.Height/2, DeltaY: 120}); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	if lf.jsonDiffOffset != maxOffset {
		t.Fatalf("diff scroll offset = %d, want max %d", lf.jsonDiffOffset, maxOffset)
	}
	rendered := false
	for _, item := range driver.Snapshot().Texts {
		if strings.Contains(item.Value, `"k39": "new-39"`) {
			rendered = true
			break
		}
	}
	if !rendered {
		t.Fatalf("tail diff row not visible after scrolling: offset=%d max=%d rows=%d visible=%d", lf.jsonDiffOffset, maxOffset, len(lf.jsonDiffRows), lf.jsonDiffVisible)
	}
}

func TestPipelineHistoryPersistence(t *testing.T) {
	sessionPath := filepath.Join(t.TempDir(), "settings", "session.json")
	state := newStartupModel(nil, sessionPath)
	state.ensurePipelineUI()
	state.recordPipelineHistory("grep ERROR | uniq -c")
	state.recordPipelineHistory("jq .msg")
	stored, err := preferences.Load(state.preferencesPath)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(stored.PipelineHistory, []string{"jq .msg", "grep ERROR | uniq -c"}) {
		t.Fatalf("persisted pipeline history = %v", stored.PipelineHistory)
	}
	reloaded := newStartupModel(nil, sessionPath)
	ui := reloaded.ensurePipelineUI()
	if !slices.Equal(ui.history, []string{"jq .msg", "grep ERROR | uniq -c"}) || ui.historyIdx != -1 {
		t.Fatalf("reloaded pipeline history = %v idx=%d", ui.history, ui.historyIdx)
	}
}

func TestLogJSONInspectorTrackAndDiffPrevious(t *testing.T) {
	state, driver := startDriver(t)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	source := state.space.Current()
	source.Name = "service.log"
	source.Editor.Insert(
		"2026-12-05T07:10:00Z INFO {\"service\":\"auth\",\"traceId\":\"tr-1\"}\n" +
			"2026-12-05T07:10:01Z ERROR {\"service\":\"billing\",\"traceId\":\"tr-2\",\"code\":502}\n")
	source.Editor.ClearHistory()
	other := state.space.NewDocument()
	other.Name = "other.log"
	other.Editor.Insert("2026-12-05T07:10:01Z ERROR {\"service\":\"worker\",\"traceId\":\"tr-2\",\"host\":\"node-2\"}\n")
	other.Editor.ClearHistory()
	state.showInActivePane(other)
	state.space.Select(state.documentIndex(source))
	state.showInActivePane(source)
	state.invalidator.Invalidate()

	state.openLogFilter()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("ERROR"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	waitLogFilterDone(t, state, driver.Pump)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	lf := state.ensureLogFilter()
	traceIdx := -1
	for idx, f := range lf.inspectFields {
		if f.Key == "traceId" {
			traceIdx = idx
			break
		}
	}
	if traceIdx < 0 {
		t.Fatalf("JSON inspector fields missing traceId: %+v", lf.inspectFields)
	}
	clickID(t, driver, logJSONFieldScope.At(traceIdx))
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, logJSONTrackID)
	pumpUntil(t, driver, 3*time.Second, func() bool {
		state.consumeLogJSONTrack()
		return !lf.trackRunning && lf.trackJob == nil
	})
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	tracked := state.space.Current()
	if !strings.HasPrefix(tracked.Name, "track-tr-2") {
		t.Fatalf("track result tab name = %q", tracked.Name)
	}
	got := tracked.Editor.String()
	for _, want := range []string{"service.log", "other.log", "tr-2", "occurrence"} {
		if !strings.Contains(got, want) {
			t.Fatalf("track result missing %q:\n%s", want, got)
		}
	}

	// Diff current inspected line against the previous line.
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, logJSONDiffID)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !lf.jsonDiffOpen || len(lf.jsonDiffRows) == 0 {
		t.Fatalf("diff previous did not populate diff rows: open=%v rows=%d", lf.jsonDiffOpen, len(lf.jsonDiffRows))
	}
	hasRemoved, hasAdded := false, false
	for _, row := range lf.jsonDiffRows {
		if row.kind < 0 {
			hasRemoved = true
		}
		if row.kind > 0 {
			hasAdded = true
		}
	}
	if !hasRemoved || !hasAdded {
		t.Fatalf("diff rows lack changes: removed=%v added=%v rows=%+v", hasRemoved, hasAdded, lf.jsonDiffRows)
	}
	clickID(t, driver, logJSONDiffBackID)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if lf.jsonDiffOpen {
		t.Fatal("diff back button did not return to JSON fields")
	}
}

func TestMarkdownSnippetContextMenuAndPalette(t *testing.T) {
	state, driver := startDriver(t)
	dir := t.TempDir()
	sub := filepath.Join(dir, "pkg")
	if err := os.MkdirAll(sub, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(sub, "main.go")
	if err := os.WriteFile(file, []byte("package main\n\nfunc run() {\n\treturn\n}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := state.addFolderRoot(dir); err != nil {
		t.Fatal(err)
	}
	state.openDocumentPaths([]string{file})
	doc := state.space.Current()
	raw := doc.Editor.String()
	lines := strings.Split(raw, "\n")
	b0 := len(lines[0]) + 1 + len(lines[1]) + 1
	b1 := b0 + len(lines[2]) + 1 + len(lines[3])
	doc.Editor.SetSelection(text.Range{Start: utf8.RuneCountInString(raw[:b0]), End: utf8.RuneCountInString(raw[:b1])})
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	state.openEditorContextMenu(gfx.PointerEvent{X: 200, Y: 200, Target: editorID})
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	idx := slices.Index(editorContextCommands[:], copyMarkdownSnippetCommand)
	if idx < 0 {
		t.Fatal("editor context menu missing Copy as Markdown Snippet")
	}
	clickID(t, driver, editorContextItems.At(idx))
	clip := driver.Clipboard()
	for _, want := range []string{"pkg/main.go", "L3-L4", "```go", "func run() {"} {
		if !strings.Contains(clip, want) {
			t.Fatalf("markdown snippet missing %q:\n%s", want, clip)
		}
	}

	driver.SetClipboard("old-clipboard")
	state.openCommandPalette(shortcuts.CommandPalette, editorID)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("markdown snippet"); err != nil {
		t.Fatal(err)
	}
	matchIdx := -1
	for i, m := range state.commandPalette.matches {
		if m.command == copyMarkdownSnippetCommand {
			matchIdx = i
			break
		}
	}
	if matchIdx < 0 {
		t.Fatalf("command palette missing Copy as Markdown Snippet: %+v", state.commandPalette.matches)
	}
	state.commandPalette.selected = matchIdx
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if got := driver.Clipboard(); got == "old-clipboard" || !strings.Contains(got, "L3-L4") || !strings.Contains(got, "```go") {
		t.Fatalf("palette markdown snippet clipboard = %q", got)
	}

	// Current-line fallback when there is no selection.
	doc.Editor.MoveTo(0, false)
	state.copyMarkdownSnippet()
	if got := driver.Clipboard(); !strings.Contains(got, "L1-L1") || !strings.Contains(got, "package main") {
		t.Fatalf("current-line markdown snippet = %q", got)
	}
}
