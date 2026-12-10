package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"vivapad/internal/document"
)

func waitLogFilterDone(t *testing.T, state *model, pump func() error) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		state.consumeLogFilter()
		if lf := state.logFilter; lf != nil && !lf.running {
			_ = pump()
			return
		}
		_ = pump()
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("log filter job did not finish in time")
}

func TestLogFilterWorkbenchIncludeExcludeJumpAndExport(t *testing.T) {
	state, driver := startDriver(t)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	doc := state.space.Current()
	doc.Name = "service.log"
	doc.Editor.Insert("2026-12-04 INFO boot\n2026-12-04 WARN slow cache\n2026-12-04 ERROR db timeout\n2026-12-04 INFO ready\n")
	doc.Editor.ClearHistory()

	state.command(filterLinesCommand)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !state.logFilterVisible() || driver.Snapshot().Focused != logFilterQueryID {
		t.Fatalf("log filter did not open cleanly: visible=%v focus=%v", state.logFilterVisible(), driver.Snapshot().Focused)
	}
	if err := driver.Type("ERROR"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	waitLogFilterDone(t, state, driver.Pump)
	if len(state.logFilter.result.Matches) != 1 || state.logFilter.result.Matches[0].Line != 3 {
		t.Fatalf("matches = %+v", state.logFilter.result.Matches)
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("log filter layout problems at 1280x800: %+v", problems)
	}

	// Click matched row to jump to line 3 in source doc.
	clickID(t, driver, logFilterRowScope.At(0))
	if line := strings.Count(doc.Editor.String()[:doc.Editor.ByteOffset(doc.Editor.Caret())], "\n") + 1; line != 3 {
		t.Fatalf("expected cursor on line 3, got %d", line)
	}

	// Toggle Invert (Exclude mode) and export non-ERROR lines to a new tab.
	clickID(t, driver, logFilterInvertID)
	waitLogFilterDone(t, state, driver.Pump)
	if len(state.logFilter.result.Matches) != 3 {
		t.Fatalf("exclude mode matches = %d, want 3", len(state.logFilter.result.Matches))
	}
	tabsBefore := len(state.space.Documents)
	clickID(t, driver, logFilterExportID)
	waitLogFilterDone(t, state, driver.Pump)
	if len(state.space.Documents) != tabsBefore+1 {
		t.Fatalf("expected new exported tab, docs=%d", len(state.space.Documents))
	}
	exported := state.space.Current().Editor.String()
	if strings.Contains(exported, "ERROR") || !strings.Contains(exported, "WARN slow cache") {
		t.Fatalf("exported content = %q", exported)
	}

	// Verify compact 640x400 layout has zero overlap.
	state.space.Select(0)
	if err := driver.Resize(640, 400); err != nil {
		t.Fatal(err)
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("log filter compact layout problems: %+v", problems)
	}
}

func TestLogFilterAndGutterHighlightingOnLargeLogFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.log")
	if err := os.WriteFile(path, []byte("2026 INFO start\n2026 WARN retry\n2026 ERROR fatal\n"), 0600); err != nil {
		t.Fatal(err)
	}
	large, err := document.OpenLarge(path)
	if err != nil {
		t.Fatal(err)
	}
	state, driver := startDriver(t)
	state.space.Documents = append(state.space.Documents, large)
	state.space.Select(len(state.space.Documents) - 1)
	state.showInActivePane(large)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && !large.LargeProgress().Done {
		_ = driver.Pump()
		time.Sleep(5 * time.Millisecond)
	}
	state.command(filterLinesCommand)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	// Click ERROR preset chip.
	clickID(t, driver, logFilterPresetScope.At(0))
	waitLogFilterDone(t, state, driver.Pump)
	if len(state.logFilter.result.Matches) != 1 || state.logFilter.result.Matches[0].Line != 3 {
		t.Fatalf("large log preset matches = %+v", state.logFilter.result.Matches)
	}
	clickID(t, driver, logFilterRowScope.At(0))
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	view := state.largeView(large, 0)
	if line, _, _ := view.position(); line != 3 {
		t.Fatalf("large log jump line = %d, want 3", line)
	}
}
