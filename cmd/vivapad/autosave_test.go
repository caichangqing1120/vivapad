package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vivaui/viva/headless"
	"vivapad/internal/preferences"
)

func TestDelayedAutoSaveWakesIdleWindow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(path, []byte("note"), 0600); err != nil {
		t.Fatal(err)
	}
	state, driver := startDriver(t)
	if err := state.space.Open(path); err != nil {
		t.Fatal(err)
	}
	state.autoSave.mode = "afterDelay"
	state.autoSave.delayMs = 500
	doc := state.space.Current()
	doc.Editor.Insert("updated ")
	state.tickAutoSave()
	timeout := time.After(5 * time.Second)
	for doc.Dirty() {
		select {
		case <-driver.Wakes():
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
		case <-timeout:
			t.Fatal("idle window never saved the pending edit")
		}
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "updated note" {
		t.Fatalf("delayed save wrote %q, err=%v", got, err)
	}
}

func TestAutoSaveSafetyGuardsBlurAndDelayModes(t *testing.T) {
	dir := t.TempDir()
	prefPath := filepath.Join(dir, "settings.json")
	namedPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(namedPath, []byte(`{"v":1}`), 0600); err != nil {
		t.Fatal(err)
	}

	state, driver := startDriver(t)
	state.preferencesPath = prefPath

	// 1. Untitled dirty draft must NEVER be auto-saved.
	untitled := state.space.Current()
	untitled.Editor.Insert("draft only")
	if state.autoSaveEligible(untitled) {
		t.Fatal("untitled buffer must not be eligible for auto-save")
	}

	// 2. Named dirty file becomes eligible when writable & clean of conflicts.
	if err := state.space.Open(namedPath); err != nil {
		t.Fatal(err)
	}
	doc := state.space.Current()
	doc.Editor.Insert("updated ")
	if !state.autoSaveEligible(doc) {
		t.Fatal("named writable dirty file should be auto-save eligible")
	}

	// Read-only or external change guard blocks auto-save.
	state.command("Read-Only on Current Document")
	if !state.isReadOnly(doc) || state.autoSaveEligible(doc) {
		t.Fatal("read-only document must not auto-save")
	}
	state.command("Read-Only on Current Document")
	state.externalChanges[doc] = "disk-changed"
	if state.autoSaveEligible(doc) {
		t.Fatal("external change conflict must block auto-save")
	}
	delete(state.externalChanges, doc)

	// 3. Configure On Blur mode via Preferences -> Session UI & persist.
	state.command("Preferences...")
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, preferencesSessionID)
	clickID(t, driver, autoSaveModeScope.At(2)) // On Blur
	if state.autoSave.normalizedMode() != "onFocusChange" {
		t.Fatalf("expected onFocusChange mode, got %q", state.autoSave.normalizedMode())
	}
	if issues := headless.CheckLayout(driver.Snapshot()); len(issues) > 0 {
		t.Fatalf("session preferences layout issues with auto-save: %v", issues)
	}
	clickID(t, driver, preferencesCloseID)

	loaded, err := preferences.Load(prefPath)
	if err != nil || loaded.AutoSaveMode != "onFocusChange" {
		t.Fatalf("persisted AutoSaveMode = %q (err=%v), want onFocusChange", loaded.AutoSaveMode, err)
	}

	// Trigger blur save via OnDeactivate.
	newConfig(state).OnDeactivate()
	if doc.Dirty() {
		t.Fatal("expected named dirty document to auto-save on blur")
	}
	diskData, err := os.ReadFile(namedPath)
	if err != nil || string(diskData) != `updated {"v":1}` {
		t.Fatalf("disk contents after blur auto-save = %q (err=%v)", diskData, err)
	}

	// 4. afterDelay saves once elapsed exceeds configured delay.
	state.autoSave.mode = "afterDelay"
	state.autoSave.delayMs = 500
	doc.Editor.Insert("v2 ")
	state.tickAutoSave() // records initial revision timestamp
	state.autoSave.lastEditAt[doc] = time.Now().Add(-600 * time.Millisecond)
	state.tickAutoSave()
	if doc.Dirty() {
		t.Fatal("expected afterDelay tickAutoSave to save elapsed edit")
	}
}
