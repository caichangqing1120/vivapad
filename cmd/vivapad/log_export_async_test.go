package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/logfilter"
)

func TestLogFilterExportRunsInBackground(t *testing.T) {
	state, driver := startDriver(t)
	source := state.space.Current()
	line := "ERROR " + strings.Repeat("payload ", 700) + "完整结尾"
	source.Editor.Insert(line + "\n")
	state.openLogFilter()
	state.logFilter.query.Insert("ERROR")
	state.runLogFilter()
	waitLogFilterDone(t, state, driver.Pump)

	before := len(state.space.Documents)
	state.exportLogFilterToNewTab()
	if len(state.space.Documents) != before || state.space.Current() != source {
		t.Fatal("export created its output synchronously")
	}
	if state.logFilter.job == nil || !state.logFilter.running {
		t.Fatal("export did not start a background job")
	}
	waitLogFilterDone(t, state, driver.Pump)
	if len(state.space.Documents) != before+1 || state.space.Current().Editor.String() != line {
		t.Fatal("background export did not preserve the complete line")
	}
}

func TestLogFilterExportCancellationAndStaleSource(t *testing.T) {
	for _, action := range []string{"cancel button", "close panel", "rerun filter", "edit source", "close source"} {
		t.Run(action, func(t *testing.T) {
			state, driver := startDriver(t)
			if err := driver.Resize(1280, 800); err != nil {
				t.Fatal(err)
			}
			doc := state.space.Current()
			doc.Editor.Insert("ERROR original\n")
			doc.Editor.ClearHistory()
			state.openLogFilter()
			state.logFilter.query.Insert("ERROR")
			state.runLogFilter()
			waitLogFilterDone(t, state, driver.Pump)
			release, entered, finished := holdLogExport(t)
			state.exportLogFilterToNewTab()
			job := state.logFilter.job
			if job == nil || !job.export {
				t.Fatal("missing export job")
			}
			select {
			case <-entered:
			case <-time.After(3 * time.Second):
				t.Fatal("export worker did not start")
			}
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			before := len(state.space.Documents)
			switch action {
			case "cancel button":
				clickID(t, driver, logFilterExportID)
			case "close panel":
				clickID(t, driver, logFilterCloseID)
			case "rerun filter":
				state.logFilter.query = text.NewEditor("missing")
				state.runLogFilter()
			case "edit source":
				doc.Editor.Insert("changed")
			case "close source":
				state.closeTab(state.documentIndex(doc))
				if state.pendingClose >= 0 {
					state.finishClose(true)
				}
			}
			release()
			select {
			case <-finished:
			case <-time.After(3 * time.Second):
				t.Fatal("export worker did not finish")
			}
			waitLogFilterDone(t, state, driver.Pump)
			if len(state.space.Documents) > before || strings.Contains(state.notice, "Exported") {
				t.Fatalf("obsolete export opened an output tab: %q", state.notice)
			}
			if action == "edit source" && state.logFilter.errText != staleSearchResultNotice {
				t.Fatalf("edited source not reported: %q", state.logFilter.errText)
			}
			if action == "rerun filter" && len(state.logFilter.result.Matches) != 0 {
				t.Fatal("export overwrote the new filter results")
			}
		})
	}
}

func holdLogExport(t *testing.T) (release func(), entered, finished <-chan struct{}) {
	t.Helper()
	prev := logFilterExportLines
	gate, started, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	logFilterExportLines = func(ctx context.Context, source io.ReaderAt, matches []logfilter.Match) (string, error) {
		defer close(done)
		close(started)
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-gate:
			return prev(ctx, source, matches)
		}
	}
	release = func() {
		select {
		case <-gate:
		default:
			close(gate)
		}
	}
	t.Cleanup(func() {
		release()
		logFilterExportLines = prev
	})
	return release, started, done
}

func TestLogFilterExportLargeFileAndReadFailure(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "full lines", true: "read failure"}[fail], func(t *testing.T) {
			line := "ERROR " + strings.Repeat("汉", 3000) + " tail"
			path := filepath.Join(t.TempDir(), "service.log")
			if err := os.WriteFile(path, []byte("INFO start\n"+line+"\r\n"), 0600); err != nil {
				t.Fatal(err)
			}
			doc, err := document.OpenLarge(path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = doc.Close() })
			state, driver := startDriver(t)
			state.space.Documents = append(state.space.Documents, doc)
			state.space.Select(len(state.space.Documents) - 1)
			state.showInActivePane(doc)
			state.openLogFilter()
			state.logFilter.query.Insert("ERROR")
			state.runLogFilter()
			waitLogFilterDone(t, state, driver.Pump)
			if fail {
				previous := logFilterExportLines
				logFilterExportLines = func(context.Context, io.ReaderAt, []logfilter.Match) (string, error) {
					return "partial", errors.New("test storage read failure")
				}
				t.Cleanup(func() { logFilterExportLines = previous })
			}
			before := len(state.space.Documents)
			state.exportLogFilterToNewTab()
			waitLogFilterDone(t, state, driver.Pump)
			if fail {
				if len(state.space.Documents) != before || !strings.Contains(state.logFilter.errText, "storage read failure") {
					t.Fatalf("partial export was accepted or error hidden: %q", state.logFilter.errText)
				}
			} else if len(state.space.Documents) != before+1 || state.space.Current().Editor.String() != line {
				t.Fatal("large-file export lost content")
			}
		})
	}
}

func TestLogFilterExportHeadlessProgressAndCancel(t *testing.T) {
	for _, theme := range []string{"Classic Light", "Modern Dark"} {
		t.Run(theme, func(t *testing.T) {
			state := newModel()
			state.command("Theme: " + theme)
			state.chineseUI = true
			state.space.Current().Name = "service.log"
			state.space.Current().Editor.Insert(strings.Repeat("ERROR 完整内容\n", 60))
			session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 2})
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()
			driver := session.Driver()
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
			release, entered, finished := holdLogExport(t)
			clickID(t, driver, logFilterExportID)
			select {
			case <-entered:
			case <-time.After(3 * time.Second):
				t.Fatal("export worker did not start")
			}
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			foundStatus := false
			for _, item := range driver.Snapshot().Texts {
				foundStatus = foundStatus || strings.Contains(item.Value, "正在导出")
			}
			if !foundStatus {
				t.Fatal("export progress is not visible")
			}
			for _, hit := range driver.Snapshot().Hits {
				if hit.ID == logFilterPaneID {
					if err := driver.Scroll(gfx.ScrollEvent{X: hit.Bounds.X + 20, Y: hit.Bounds.Y + 20, DeltaY: 150}); err != nil {
						t.Fatal(err)
					}
					break
				}
			}
			if state.logFilter.offset == 0 {
				t.Fatal("results did not scroll during export")
			}
			auditIntegrityShot(t, session, "async-log-export-"+strings.ReplaceAll(theme, " ", "-"))
			clickID(t, driver, logFilterExportID)
			release()
			select {
			case <-finished:
			case <-time.After(3 * time.Second):
				t.Fatal("canceled export worker did not finish")
			}
			if state.logFilter.running || len(state.space.Documents) != 1 {
				t.Fatal("cancel did not abandon the export")
			}
			auditIntegrityShot(t, session, "canceled-log-export-"+strings.ReplaceAll(theme, " ", "-"))
			// A subsequent export uses a fresh worker and succeeds.
			logFilterExportLines = logfilter.ExportLines
			clickID(t, driver, logFilterExportID)
			waitLogFilterDone(t, state, driver.Pump)
			if len(state.space.Documents) != 2 {
				t.Fatal("export after cancellation did not complete")
			}
			auditIntegrityShot(t, session, "completed-log-export-"+strings.ReplaceAll(theme, " ", "-"))
		})
	}
}
