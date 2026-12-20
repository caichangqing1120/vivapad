package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"vivapad/internal/sharepack"
	"vivapad/internal/snippets"
)

func auditIntegrityShot(t *testing.T, session *headless.Session, name string) {
	t.Helper()
	for _, size := range [][2]int{{960, 640}, {1280, 800}} {
		if err := session.Resize(size[0], size[1]); err != nil {
			t.Fatal(err)
		}
		if issues := headless.CheckLayout(session.Snapshot()); len(issues) != 0 {
			t.Fatalf("%s at %v: %+v", name, size, issues)
		}
	}
	if output := os.Getenv("VIVAPAD_INTEGRITY_SHOTS"); output != "" {
		if err := os.MkdirAll(output, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := session.Screenshot(filepath.Join(output, name+".png")); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAuditIntegrityHeadlessFlows(t *testing.T) {
	for _, theme := range []string{"Classic Light", "Modern Dark"} {
		t.Run(theme, func(t *testing.T) {
			t.Run("log-export", func(t *testing.T) {
				state := newModel()
				state.command("Theme: " + theme)
				line := "ERROR " + strings.Repeat("payload ", 700) + "完整结尾"
				state.space.Current().Name = "service.log"
				state.space.Current().Editor.Insert("INFO ready\n" + line + "\n")
				session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 2})
				if err != nil {
					t.Fatal(err)
				}
				defer session.Close()
				driver := session.Driver()
				state.command(filterLinesCommand)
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
				auditIntegrityShot(t, session, "log-full-export-"+strings.ReplaceAll(theme, " ", "-"))
				clickID(t, driver, logFilterExportID)
				waitLogFilterDone(t, state, driver.Pump)
				if got := state.space.Current().Editor.String(); got != line {
					t.Fatalf("long-line export lost bytes: got %d want %d", len(got), len(line))
				}
			})
			t.Run("import-error", func(t *testing.T) {
				dir := t.TempDir()
				state := newStartupModel(nil, filepath.Join(dir, "session.json"))
				state.command("Theme: " + theme)
				path := filepath.Join(dir, "team.vivapad-pack.json")
				if err := sharepack.SaveFile(path, sharepack.Pack{Snippets: []snippets.Snippet{{Name: "Team", Prefix: "team", Body: "hello"}}}); err != nil {
					t.Fatal(err)
				}
				const original = `{"broken":"existing data`
				if err := os.WriteFile(state.snippetsStorePath(), []byte(original), 0600); err != nil {
					t.Fatal(err)
				}
				session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 2})
				if err != nil {
					t.Fatal(err)
				}
				defer session.Close()
				driver := session.Driver()
				state.command(sharePackCommand)
				if err := driver.Pump(); err != nil {
					t.Fatal(err)
				}
				if err := driver.QueueOpenFiles([]string{path}, nil); err != nil {
					t.Fatal(err)
				}
				clickID(t, driver, shareImportFileID)
				if !strings.Contains(state.sharePackUI.statusText, "Could not read") {
					t.Fatalf("import failure not shown: %q", state.sharePackUI.statusText)
				}
				after, err := os.ReadFile(state.snippetsStorePath())
				if err != nil || string(after) != original {
					t.Fatalf("import changed damaged source: %q, %v", after, err)
				}
				auditIntegrityShot(t, session, "share-import-error-"+strings.ReplaceAll(theme, " ", "-"))
			})
		})
	}
	t.Run("oversized-table-record", func(t *testing.T) {
		raw := "id,value\n" + strings.Repeat("1,ok\n", 600) + "2," + strings.Repeat("x", 1<<20+1) + "\n"
		state, session, doc := startLargeTableTest(t, ".csv", raw)
		clickID(t, session.Driver(), csvExportMenuID)
		clickID(t, session.Driver(), csvExportJSONID)
		if state.space.Current() != doc || !strings.Contains(state.notice, "Export failed") {
			t.Fatalf("oversized export was not refused: %q", state.notice)
		}
		auditIntegrityShot(t, session, "table-record-limit")
	})
}
