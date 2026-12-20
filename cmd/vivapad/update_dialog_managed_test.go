package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/update"
	"vivapad/internal/updater"
)

func TestUpdateDialogManagedCommandsVisibleAndCopyable(t *testing.T) {
	commands := []string{"brew upgrade --cask vivapad", "scoop update vivapad", "winget upgrade --id caichangqing1120.VivaPad --exact", "# Download the latest .deb for your architecture from\n# https://github.com/caichangqing1120/vivapad/releases/latest\nsudo apt install ./vivapad_*.deb"}
	for index, command := range commands {
		for _, dark := range []bool{false, true} {
			for _, size := range [][2]int{{800, 600}, {1024, 768}, {640, 400}} {
				t.Run(fmt.Sprintf("%d-%v-%dx%d", index, dark, size[0], size[1]), func(t *testing.T) {
					state := newModel()
					state.preferencesPath = filepath.Join(t.TempDir(), "settings.json")
					state.autoUpdate, state.autoCheckUpdates = false, false
					if dark {
						state.command("Theme: Modern Dark")
					} else {
						state.command("Theme: Classic Light")
					}
					state.openUpdatePreferences()
					state.updates.err = fmt.Errorf("wrapped: %w", &updater.ManagedError{Info: updater.ManagedInfo{Managed: true, Command: command}, Err: update.ErrManagedExternally})
					if !strings.Contains(state.updateStatus(), command) {
						t.Fatalf("status lost command %q", state.updateStatus())
					}
					session, err := headless.Open(newConfig(state), nil, headless.Options{})
					if err != nil {
						t.Fatal(err)
					}
					defer session.Close()
					driver := session.Driver()
					if err := driver.Resize(size[0], size[1]); err != nil {
						t.Fatal(err)
					}
					state.invalidator.Invalidate()
					if err := driver.Pump(); err != nil {
						t.Fatal(err)
					}
					snap := driver.Snapshot()
					if problems := headless.CheckLayout(snap); len(problems) > 0 {
						t.Fatalf("layout %v", problems)
					}
					// The managed guidance is embedded in the update settings page:
					// diagnostics, channel/source selectors, startup check and the
					// automatic update toggle must all still be present.
					for _, id := range []gfx.ID{
						copyDiagnosticsID,
						updateChannelScope.At(0), updateChannelScope.At(1),
						updateSourceScope.At(0), updateSourceScope.At(1),
						autoCheckUpdatesID, updateAutoID,
					} {
						if !snapshotHasHit(snap, id) {
							t.Fatalf("managed page is missing control %v", id)
						}
					}
					// Copy diagnostics still works alongside the upgrade command.
					clickID(t, driver, copyDiagnosticsID)
					if !strings.Contains(driver.Clipboard(), "VivaPad") {
						t.Fatalf("diagnostics clipboard = %q", driver.Clipboard())
					}
					// The startup check and automatic update toggles are real controls.
					if state.autoCheckUpdates {
						t.Fatal("unexpected initial startup check state")
					}
					clickID(t, driver, autoCheckUpdatesID)
					if !state.autoCheckUpdates {
						t.Fatal("startup check toggle did not flip")
					}
					clickID(t, driver, updateAutoID)
					if !state.autoUpdate {
						t.Fatal("automatic update toggle did not turn on")
					}
					clickID(t, driver, updateAutoID)
					if state.autoUpdate {
						t.Fatal("automatic update toggle did not turn off")
					}

					displayed := snapshotText(driver.Snapshot())
					normalized := strings.Join(strings.Fields(displayed), " ")
					lastLine := strings.Split(command, "\n")[strings.Count(command, "\n")]
					probe := strings.Fields(lastLine)
					if len(probe) > 2 {
						probe = probe[:2]
					}
					if !strings.Contains(normalized, strings.Join(probe, " ")) {
						t.Fatalf("command line missing in %q", displayed)
					}
					clickID(t, driver, copyUpdateCommandID)
					if driver.Clipboard() != command {
						t.Fatalf("clipboard %q", driver.Clipboard())
					}
					if !errors.Is(state.updates.err, update.ErrManagedExternally) {
						t.Fatal("copy cleared error")
					}
					if dir := os.Getenv("VIVAPAD_BATCH2_SCREENSHOTS"); dir != "" && index == 3 {
						if err := os.MkdirAll(dir, 0755); err != nil {
							t.Fatal(err)
						}
						if err := session.Screenshot(filepath.Join(dir, fmt.Sprintf("update-deb-%v-%dx%d.png", dark, size[0], size[1]))); err != nil {
							t.Fatal(err)
						}
					}
				})
			}
		}
	}
}
