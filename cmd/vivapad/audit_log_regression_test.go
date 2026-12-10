package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
)

func TestLogFilterExportKeepsLongLines(t *testing.T) {
	state, driver := startDriver(t)
	line := "ERROR " + strings.Repeat("x", 5000) + " END"
	state.space.Current().Editor.Insert(line + "\n")
	state.openLogFilter()
	state.logFilter.query.Insert("ERROR")
	state.runLogFilter()
	waitLogFilterDone(t, state, driver.Pump)
	state.exportLogFilterToNewTab()
	waitLogFilterDone(t, state, driver.Pump)
	if got := state.space.Current().Editor.String(); got != line {
		t.Fatalf("export lost content: got %d bytes, want %d", len(got), len(line))
	}
}

func TestLogFilterRerunDoesNotRebindOldResults(t *testing.T) {
	state, driver := startDriver(t)
	first := state.space.Current()
	first.Editor.Insert("INFO old\nERROR from-a\n")
	state.openLogFilter()
	state.logFilter.query.Insert("ERROR")
	state.runLogFilter()
	waitLogFilterDone(t, state, driver.Pump)
	second := state.space.NewDocument()
	second.Editor.Insert("INFO new\nINFO innocent\n")
	state.showInActivePane(second)
	state.runLogFilter()
	defer state.cancelLogFilterJob()
	if len(state.logFilter.result.Matches) != 0 {
		t.Fatal("new task kept clickable results from a different document")
	}
}

func TestLogFilterExportRefusesChangedSource(t *testing.T) {
	state, driver := startDriver(t)
	doc := state.space.Current()
	doc.Editor.Insert("ERROR old\n")
	state.openLogFilter()
	state.logFilter.query.Insert("ERROR")
	state.runLogFilter()
	waitLogFilterDone(t, state, driver.Pump)
	doc.Editor.SetSelection(text.Range{Start: 6, End: 9})
	doc.Editor.Insert("new")
	before := len(state.space.Documents)
	state.exportLogFilterToNewTab()
	if len(state.space.Documents) != before || !strings.Contains(state.notice, "changed") {
		t.Fatalf("export accepted stale result: tabs=%d notice=%q", len(state.space.Documents), state.notice)
	}
}

func TestLogFilterExportRefusesExternallyRewrittenLargeFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.log")
	if err := os.WriteFile(path, []byte("ERROR old\n"), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := document.OpenLarge(path)
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	state, driver := startDriver(t)
	state.space.Documents = append(state.space.Documents, doc)
	state.space.Select(len(state.space.Documents) - 1)
	state.showInActivePane(doc)
	state.openLogFilter()
	state.logFilter.query.Insert("ERROR")
	state.runLogFilter()
	waitLogFilterDone(t, state, driver.Pump)
	if len(state.logFilter.result.Matches) != 1 {
		t.Fatal("missing initial match")
	}
	if err := os.WriteFile(path, []byte("ERROR new\n"), 0600); err != nil {
		t.Fatal(err)
	}
	// Make the metadata change deterministic even on coarse timestamp filesystems.
	changed := info.ModTime().Add(2 * time.Second)
	if err := os.Chtimes(path, changed, changed); err != nil {
		t.Fatal(err)
	}
	before := len(state.space.Documents)
	state.exportLogFilterToNewTab()
	waitLogFilterDone(t, state, driver.Pump)
	if len(state.space.Documents) != before || state.notice != staleSearchResultNotice {
		t.Fatalf("export accepted changed disk bytes: tabs=%d notice=%q", len(state.space.Documents), state.notice)
	}
}
