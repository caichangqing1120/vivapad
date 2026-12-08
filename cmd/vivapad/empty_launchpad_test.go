package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"vivapad/internal/shortcuts"
)

func snapshotHasHit(snap app.Snapshot, id gfx.ID) bool {
	for _, hit := range snap.Hits {
		if hit.ID == id {
			return true
		}
	}
	return false
}

func TestEmptyLaunchpadOpensActionsRecentFileAndHidesOnTyping(t *testing.T) {
	state, driver := startDriver(t)
	recentFile := filepath.Join(t.TempDir(), "notes.md")
	if err := os.WriteFile(recentFile, []byte("# Recent\n"), 0600); err != nil {
		t.Fatal(err)
	}
	state.recentPath = filepath.Join(t.TempDir(), "recent.json")
	state.space.Open(recentFile)
	state.rememberRecent(state.space.Current())
	state.closeTab(0)
	state.invalidator.Invalidate()

	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	snap := driver.Snapshot()
	if !snapshotHasHit(snap, emptyLaunchPrefsID) || !snapshotHasHit(snap, emptyLaunchPaletteID) || !snapshotHasHit(snap, emptyLaunchRecentScope.At(0)) {
		t.Fatalf("expected empty launchpad actions and recent file hits (docs=%d soleBlank=%t recent=%d focused=%v)",
			len(state.space.Documents), state.space.IsSoleBlankUntitled(), len(state.recentEntries), snap.Focused)
	}
	if err := headless.CheckLayout(snap); len(err) > 0 {
		t.Fatalf("empty launchpad layout issues at 1280x800: %v", err)
	}

	if err := driver.Resize(640, 400); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := headless.CheckLayout(driver.Snapshot()); len(err) > 0 {
		t.Fatalf("empty launchpad layout issues at 640x400: %v", err)
	}

	// Clicking Preferences opens the Settings modal.
	clickID(t, driver, emptyLaunchPrefsID)
	if !state.preferencesOpen {
		t.Fatal("clicking Preferences on empty launchpad did not open Preferences")
	}
	clickID(t, driver, preferencesCloseID)

	// Clicking Command Palette opens the palette.
	clickID(t, driver, emptyLaunchPaletteID)
	if state.commandPalette == nil || state.commandPalette.mode != shortcuts.CommandPalette {
		t.Fatalf("clicking Command Palette on empty launchpad failed: %+v", state.commandPalette)
	}
	state.closeCommandPalette()
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// Clicking recent file opens it in the workspace and hides launchpad.
	wantRecent := recentFile
	if resolved, err := filepath.EvalSymlinks(recentFile); err == nil {
		wantRecent = resolved
	}
	clickID(t, driver, emptyLaunchRecentScope.At(0))
	if state.space.Current().Path != recentFile && state.space.Current().Path != wantRecent {
		t.Fatalf("expected recent file %s, got %s", wantRecent, state.space.Current().Path)
	}
	if snapshotHasHit(driver.Snapshot(), emptyLaunchPrefsID) {
		t.Fatal("launchpad remained visible after opening a file")
	}

	// Back to empty sole tab: clicking editorID directly focuses the editor without hitting launchpad tiles,
	// and typing directly inserts text and hides the launchpad.
	state.closeTab(0)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, editorID)
	if state.preferencesOpen || state.commandPalette != nil || len(state.space.Documents) != 1 {
		t.Fatalf("clicking center of editorID unexpectedly triggered a launchpad action")
	}
	if err := driver.Type("hello"); err != nil {
		t.Fatal(err)
	}
	if state.space.Current().Editor.String() != "hello" {
		t.Fatalf("expected typed text %q, got %q", "hello", state.space.Current().Editor.String())
	}
	if snapshotHasHit(driver.Snapshot(), emptyLaunchPrefsID) {
		t.Fatal("launchpad stayed visible after typing into empty document")
	}
}

func TestEmptyLaunchpadAndToolbarOpenFileDoNotLoopOnDeactivate(t *testing.T) {
	for _, tc := range []struct {
		name   string
		id     gfx.ID
		cancel bool
	}{
		{name: "empty-launchpad-open", id: emptyLaunchOpenID, cancel: false},
		{name: "empty-launchpad-cancel", id: emptyLaunchOpenID, cancel: true},
		{name: "toolbar-open", id: openID, cancel: false},
		{name: "toolbar-cancel", id: openID, cancel: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := newModel()
			cfg := newConfig(state)
			inPaint := false
			origPaint := cfg.Paint
			cfg.Paint = func(canvas *gfx.Canvas, size gfx.Size) {
				inPaint = true
				defer func() { inPaint = false }()
				origPaint(canvas, size)
			}
			driver, err := app.NewDriver(cfg, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer driver.Close()

			sample := filepath.Join(t.TempDir(), "sample.txt")
			if err := os.WriteFile(sample, []byte("hello world\n"), 0o600); err != nil {
				t.Fatal(err)
			}

			calls := 0
			ranInPaint := false
			state.openFilesPicker = func(app.OpenFileOptions) ([]string, error) {
				calls++
				if inPaint {
					ranInPaint = true
				}
				// Simulate Windows IFileOpenDialog::Show sending WM_ACTIVATE(WA_INACTIVE)
				// to the owner window while the modal picker is open.
				if calls < 5 {
					if err := driver.DeactivateWindow(); err != nil {
						t.Errorf("DeactivateWindow failed: %v", err)
					}
				}
				if tc.cancel {
					return nil, app.ErrCanceled
				}
				return []string{sample}, nil
			}

			clickID(t, driver, tc.id)
			if calls != 1 {
				t.Errorf("%s invoked native file picker %d times (re-entrant loop), want 1", tc.name, calls)
			}
			if ranInPaint {
				t.Errorf("%s invoked native file picker synchronously inside Paint instead of AfterPaint", tc.name)
			}
			if tc.cancel {
				if state.space.Current().Path != "" {
					t.Fatalf("canceled picker unexpectedly opened %q", state.space.Current().Path)
				}
				if !snapshotHasHit(driver.Snapshot(), emptyLaunchOpenID) {
					t.Fatal("launchpad should stay visible after canceling Open File")
				}
			} else {
				want := sample
				if resolved, err := filepath.EvalSymlinks(sample); err == nil {
					want = resolved
				}
				if got := state.space.Current().Path; got != sample && got != want {
					t.Fatalf("opened path = %q, want %q", got, want)
				}
				if snapshotHasHit(driver.Snapshot(), emptyLaunchOpenID) {
					t.Fatal("launchpad remained visible after opening file")
				}
			}
			if issues := headless.CheckLayout(driver.Snapshot()); len(issues) > 0 {
				t.Fatalf("layout issues after %s: %v", tc.name, issues)
			}
		})
	}
}

func TestNativePickerHelpersRejectReentrantCalls(t *testing.T) {
	state := newModel()
	state.saveSessionPicker = func(app.SaveFileOptions, app.SaveFileCheckbox) (app.SaveFileSelection, error) {
		t.Fatal("saveSessionPicker must not be invoked while another native picker is active")
		return app.SaveFileSelection{}, nil
	}
	done, ok := state.beginNativePicker()
	if !ok {
		t.Fatal("initial beginNativePicker unexpectedly failed")
	}
	defer done()

	if _, err := state.openFilesNative(app.OpenFileOptions{Title: "Open"}); !errors.Is(err, app.ErrCanceled) {
		t.Fatalf("openFilesNative during active picker = %v, want ErrCanceled", err)
	}
	if _, err := state.saveFileNative(app.SaveFileOptions{Title: "Save"}); !errors.Is(err, app.ErrCanceled) {
		t.Fatalf("saveFileNative during active picker = %v, want ErrCanceled", err)
	}
	if _, err := state.saveFileWithCheckboxNative(app.SaveFileOptions{Title: "Save Session"}, app.SaveFileCheckbox{}); !errors.Is(err, app.ErrCanceled) {
		t.Fatalf("saveFileWithCheckboxNative during active picker = %v, want ErrCanceled", err)
	}
	if _, err := state.openDirectoryNative(app.OpenDirectoryOptions{Title: "Folder"}); !errors.Is(err, app.ErrCanceled) {
		t.Fatalf("openDirectoryNative during active picker = %v, want ErrCanceled", err)
	}
	if _, err := state.chooseImportExtensionNative("Import"); !errors.Is(err, app.ErrCanceled) {
		t.Fatalf("chooseImportExtensionNative during active picker = %v, want ErrCanceled", err)
	}
}
