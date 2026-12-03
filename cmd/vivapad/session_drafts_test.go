package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/text"
	"vivapad/internal/preferences"
)

func TestSessionPreferencesUIAndParentToggleCoupling(t *testing.T) {
	sessionPath := filepath.Join(t.TempDir(), "settings", "session.json")
	state := newStartupModel(nil, sessionPath)
	driver, err := app.NewDriver(newConfig(state), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()

	if !state.restorePreviousSession || state.restoreUnsavedChanges || state.restoreTemporaryFiles {
		t.Fatalf("unexpected defaults: session=%v unsaved=%v temp=%v", state.restorePreviousSession, state.restoreUnsavedChanges, state.restoreTemporaryFiles)
	}

	state.command("Preferences...")
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, preferencesSessionID)
	clickID(t, driver, restoreUnsavedChangesID)
	clickID(t, driver, restoreTemporaryFilesID)
	if !state.restorePreviousSession || !state.restoreUnsavedChanges || !state.restoreTemporaryFiles {
		t.Fatalf("enabling sub-options failed: session=%v unsaved=%v temp=%v", state.restorePreviousSession, state.restoreUnsavedChanges, state.restoreTemporaryFiles)
	}

	stored, err := preferences.Load(state.preferencesPath)
	if err != nil || !stored.RestorePreviousSession || !stored.RestoreUnsavedChanges || !stored.RestoreTemporaryFiles {
		t.Fatalf("persisted session preferences = %+v, %v", stored, err)
	}

	// Turning off Restore previous session must also disable and clear both child options.
	clickID(t, driver, restorePreviousSessionID)
	if state.restorePreviousSession || state.restoreUnsavedChanges || state.restoreTemporaryFiles {
		t.Fatalf("disabling parent did not clear sub-options: session=%v unsaved=%v temp=%v", state.restorePreviousSession, state.restoreUnsavedChanges, state.restoreTemporaryFiles)
	}
	// Clicking disabled child toggles must have no effect.
	clickID(t, driver, restoreUnsavedChangesID)
	clickID(t, driver, restoreTemporaryFilesID)
	if state.restoreUnsavedChanges || state.restoreTemporaryFiles {
		t.Fatal("disabled child toggles changed state")
	}
}

func TestSessionPreservesTemporaryFilesAcrossCleanCloseAndReopen(t *testing.T) {
	root := t.TempDir()
	sessionPath := filepath.Join(root, "settings", "session.json")
	state := newStartupModel(nil, sessionPath)
	state.restorePreviousSession = true
	state.restoreTemporaryFiles = true
	if err := state.savePreferences(); err != nil {
		t.Fatal(err)
	}

	first := state.space.Current()
	first.Editor.Insert("first note\nline 2")
	first.Editor.SetSelection(text.Range{Start: 6, End: 10})
	state.command("Go")
	state.command("Pin Tab")
	state.setTabColor("Apply Color 2")

	second := state.space.NewDocument()
	second.Editor.Insert("second scratchpad")
	second.Editor.SetSelection(text.Range{Start: 7, End: 7})

	allowed := false
	newConfig(state).OnCloseRequest(func() { allowed = true })
	if !allowed || state.pendingClose >= 0 {
		t.Fatalf("temporary files close prompted unexpectedly: allowed=%v pending=%d notice=%q", allowed, state.pendingClose, state.notice)
	}
	if _, err := os.Stat(state.recoveryPath); !os.IsNotExist(err) {
		t.Fatalf("clean close did not clear crash recovery file: %v", err)
	}

	reopened := newStartupModel(nil, sessionPath)
	if len(reopened.space.Documents) != 2 {
		t.Fatalf("restored tab count = %d, want 2", len(reopened.space.Documents))
	}
	r0, r1 := reopened.space.Documents[0], reopened.space.Documents[1]
	if r0.Name != "new 1" || r0.Editor.String() != "first note\nline 2" || !r0.Dirty() || r0.Path != "" {
		t.Fatalf("first temp tab = name:%q text:%q dirty:%v path:%q", r0.Name, r0.Editor.String(), r0.Dirty(), r0.Path)
	}
	if r0.Editor.Selection() != (text.Range{Start: 6, End: 10}) || reopened.languages[r0] != ".go" || !reopened.isPinned(r0) || reopened.tabColors[r0] != 2 {
		t.Fatalf("first temp tab metadata lost: sel=%+v lang=%q pin=%v color=%d", r0.Editor.Selection(), reopened.languages[r0], reopened.isPinned(r0), reopened.tabColors[r0])
	}
	if r0.Editor.CanUndo() {
		t.Fatal("restored temporary file should not undo back to blank")
	}
	if r1.Name != "new 2" || r1.Editor.String() != "second scratchpad" || !r1.Dirty() || reopened.space.Current() != r1 {
		t.Fatalf("second temp tab = name:%q text:%q dirty:%v active:%q", r1.Name, r1.Editor.String(), r1.Dirty(), reopened.space.Current().Name)
	}
	if reopened.notice != "" {
		t.Fatalf("unexpected startup notice for normal session restore: %q", reopened.notice)
	}

	// Closing a single restored temporary tab still asks to save.
	reopened.closeTab(1)
	if reopened.pendingClose != 1 {
		t.Fatalf("single-tab close bypassed dirty prompt: pending=%d", reopened.pendingClose)
	}
	reopened.cancelClose()

	// Closing the window again without further edits still keeps both temp files.
	allowed = false
	newConfig(reopened).OnCloseRequest(func() { allowed = true })
	if !allowed {
		t.Fatal("second clean close did not succeed")
	}
	third := newStartupModel(nil, sessionPath)
	if len(third.space.Documents) != 2 || third.space.Documents[0].Editor.String() != "first note\nline 2" || third.space.Documents[1].Editor.String() != "second scratchpad" {
		t.Fatalf("third launch lost temp tabs: count=%d", len(third.space.Documents))
	}
}

func TestSessionPreservesUnsavedChangesAndProtectsExternalEdits(t *testing.T) {
	root := t.TempDir()
	filePath := filepath.Join(root, "notes.txt")
	if err := os.WriteFile(filePath, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	sessionPath := filepath.Join(root, "settings", "session.json")
	state := newStartupModel([]string{filePath}, sessionPath)
	state.restorePreviousSession = true
	state.restoreUnsavedChanges = true
	if err := state.savePreferences(); err != nil {
		t.Fatal(err)
	}

	doc := state.space.Current()
	doc.Editor.MoveTo(doc.Editor.RuneCount(), false)
	doc.Editor.Insert(" + draft")

	allowed := false
	newConfig(state).OnCloseRequest(func() { allowed = true })
	if !allowed || state.pendingClose >= 0 {
		t.Fatalf("unsaved file close prompted unexpectedly: allowed=%v pending=%d", allowed, state.pendingClose)
	}
	if data, err := os.ReadFile(filePath); err != nil || string(data) != "original" {
		t.Fatalf("close modified disk file prematurely: %q, %v", data, err)
	}

	// Normal reopen: disk unchanged -> bound directly to notes.txt and marked dirty.
	reopened := newStartupModel(nil, sessionPath)
	if len(reopened.space.Documents) != 1 {
		t.Fatalf("reopened tabs = %d, want 1", len(reopened.space.Documents))
	}
	restored := reopened.space.Current()
	if restored.Path != doc.Path || !restored.Dirty() || restored.Editor.String() != "original + draft" {
		t.Fatalf("restored unsaved file = path:%q dirty:%v text:%q", restored.Path, restored.Dirty(), restored.Editor.String())
	}

	// External disk change while closed: reopen must preserve unsaved draft in a recovered tab.
	if err := os.WriteFile(filePath, []byte("external update"), 0600); err != nil {
		t.Fatal(err)
	}
	diverged := newStartupModel(nil, sessionPath)
	foundDisk, foundRecovered := false, false
	for _, tab := range diverged.space.Documents {
		if tab.Path == doc.Path && tab.Editor.String() == "external update" && !tab.Dirty() {
			foundDisk = true
		}
		if tab.Path == "" && tab.Name == "Recovered notes.txt" && tab.Editor.String() == "original + draft" && tab.Dirty() {
			foundRecovered = true
		}
	}
	if !foundDisk || !foundRecovered {
		t.Fatalf("external modification did not preserve both disk and draft tabs: disk=%v recovered=%v count=%d", foundDisk, foundRecovered, len(diverged.space.Documents))
	}
}

func TestSessionPreservesMixedOrderAndSplitView(t *testing.T) {
	root := t.TempDir()
	aPath := filepath.Join(root, "a.txt")
	bPath := filepath.Join(root, "b.txt")
	cPath := filepath.Join(root, "c.txt")
	for _, p := range []string{aPath, bPath, cPath} {
		if err := os.WriteFile(p, []byte(filepath.Base(p)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	sessionPath := filepath.Join(root, "settings", "session.json")
	state := newStartupModel([]string{aPath}, sessionPath)
	state.restorePreviousSession = true
	state.restoreUnsavedChanges = true
	state.restoreTemporaryFiles = true
	if err := state.savePreferences(); err != nil {
		t.Fatal(err)
	}

	tempDoc := state.space.NewDocument()
	tempDoc.Editor.Insert("temp middle")
	if err := state.space.Open(bPath); err != nil {
		t.Fatal(err)
	}
	bDoc := state.space.Current()
	bDoc.Editor.Insert("unsaved ")
	if err := state.space.Open(cPath); err != nil {
		t.Fatal(err)
	}
	// Layout: [a.txt, tempDoc, b.txt (unsaved), c.txt]
	// Split view: left shows a.txt, right shows tempDoc (active).
	tempName := tempDoc.Name
	state.toggleSplit()
	state.paneDocs[0] = state.space.Documents[0]
	state.paneOwner[tempDoc] = 1
	state.paneDocs[1] = tempDoc
	state.activePane = 1
	state.splitRatio = 0.42
	state.space.Select(state.documentIndex(tempDoc))

	allowed := false
	newConfig(state).OnCloseRequest(func() { allowed = true })
	if !allowed {
		t.Fatal("mixed session close did not succeed")
	}

	reopened := newStartupModel(nil, sessionPath)
	var names []string
	for _, doc := range reopened.space.Documents {
		names = append(names, doc.Name)
	}
	wantNames := []string{"a.txt", tempName, "b.txt", "c.txt"}
	if !slices.Equal(names, wantNames) {
		t.Fatalf("restored tab order = %v, want %v", names, wantNames)
	}
	if !reopened.splitEnabled || reopened.activePane != 1 || reopened.splitRatio != 0.42 ||
		reopened.paneDocs[0].Name != "a.txt" || reopened.paneDocs[1].Name != tempName ||
		reopened.paneOwner[reopened.space.Documents[1]] != 1 || reopened.space.Current().Name != tempName {
		t.Fatalf("restored split view mismatch: split=%v activePane=%d ratio=%g left=%q right=%q current=%q",
			reopened.splitEnabled, reopened.activePane, reopened.splitRatio, reopened.paneDocs[0].Name, reopened.paneDocs[1].Name, reopened.space.Current().Name)
	}
	if reopened.space.Documents[2].Editor.String() != "unsaved b.txt" || !reopened.space.Documents[2].Dirty() {
		t.Fatalf("restored unsaved b.txt = %q dirty=%v", reopened.space.Documents[2].Editor.String(), reopened.space.Documents[2].Dirty())
	}
}

func TestSelectiveSessionFlagsAndDisabledSessionClearsDiskState(t *testing.T) {
	root := t.TempDir()
	filePath := filepath.Join(root, "doc.txt")
	if err := os.WriteFile(filePath, []byte("disk"), 0600); err != nil {
		t.Fatal(err)
	}
	sessionPath := filepath.Join(root, "settings", "session.json")

	// Temp enabled, unsaved disabled: modified disk file prompts, temp file does not.
	state := newStartupModel([]string{filePath}, sessionPath)
	state.restorePreviousSession = true
	state.restoreUnsavedChanges = false
	state.restoreTemporaryFiles = true
	if err := state.savePreferences(); err != nil {
		t.Fatal(err)
	}
	diskDoc := state.space.Current()
	diskDoc.Editor.Insert("edit ")
	tempDoc := state.space.NewDocument()
	tempDoc.Editor.Insert("keep me")

	allowed := false
	newConfig(state).OnCloseRequest(func() { allowed = true })
	if allowed || state.pendingClose != state.documentIndex(diskDoc) {
		t.Fatalf("expected prompt for unsaved disk file only: allowed=%v pending=%d", allowed, state.pendingClose)
	}
	// Discard diskDoc changes -> window closes without prompting for tempDoc.
	state.finishClose(true)
	if !allowed {
		t.Fatal("window did not close after discarding unsaved disk file")
	}
	reopened := newStartupModel(nil, sessionPath)
	if len(reopened.space.Documents) != 2 || reopened.space.Documents[0].Editor.String() != "disk" || reopened.space.Documents[1].Editor.String() != "keep me" {
		t.Fatalf("selective restore failed: count=%d", len(reopened.space.Documents))
	}

	// Turn off Restore previous session -> closing prompts for dirty temp tab and clears saved session.
	reopened.restorePreviousSession = false
	reopened.restoreUnsavedChanges = false
	reopened.restoreTemporaryFiles = false
	if err := reopened.savePreferences(); err != nil {
		t.Fatal(err)
	}
	allowed = false
	newConfig(reopened).OnCloseRequest(func() { allowed = true })
	if allowed || reopened.pendingClose != 1 {
		t.Fatalf("disabling session did not prompt for dirty temp tab: allowed=%v pending=%d", allowed, reopened.pendingClose)
	}
	reopened.finishClose(true)
	if !allowed {
		t.Fatal("close failed after discarding temp tab")
	}
	if _, err := os.Stat(sessionPath); !os.IsNotExist(err) {
		t.Fatalf("session.json was not cleared when disabled: %v", err)
	}
	if _, err := os.Stat(reopened.sessionDraftsPath); !os.IsNotExist(err) {
		t.Fatalf("session-drafts.json was not cleared when disabled: %v", err)
	}
	fresh := newStartupModel(nil, sessionPath)
	if len(fresh.space.Documents) != 1 || fresh.space.Current().Path != "" || fresh.space.Current().Editor.String() != "" {
		t.Fatalf("disabled session restored tabs: count=%d current=%q", len(fresh.space.Documents), fresh.space.Current().Name)
	}
}

func TestCrashRecoveryTakesPrecedenceOverSavedSessionDrafts(t *testing.T) {
	root := t.TempDir()
	sessionPath := filepath.Join(root, "settings", "session.json")
	state := newStartupModel(nil, sessionPath)
	state.restorePreviousSession = true
	state.restoreTemporaryFiles = true
	if err := state.savePreferences(); err != nil {
		t.Fatal(err)
	}
	state.space.Current().Editor.Insert("v1")
	allowed := false
	newConfig(state).OnCloseRequest(func() { allowed = true })
	if !allowed {
		t.Fatal("initial close failed")
	}

	// Reopen, edit to v2, wait for crash recovery write, then simulate crash (no OnCloseRequest).
	running := newStartupModel(nil, sessionPath)
	running.space.Current().Editor.MoveTo(running.space.Current().Editor.RuneCount(), false)
	running.space.Current().Editor.Insert(" -> v2")
	running.snapshotRecovery()
	if err := running.recoveryWriter.Wait(); err != nil {
		t.Fatal(err)
	}

	crashed := newStartupModel(nil, sessionPath)
	if len(crashed.space.Documents) != 1 || crashed.space.Current().Editor.String() != "v1 -> v2" {
		t.Fatalf("crash recovery duplicated or lost draft: count=%d text=%q", len(crashed.space.Documents), crashed.space.Current().Editor.String())
	}

	// Now discard/close the draft, flush empty recovery, simulate crash -> must not resurrect v1.
	if err := crashed.space.Close(0, true); err != nil {
		t.Fatal(err)
	}
	crashed.snapshotRecovery()
	if err := crashed.recoveryWriter.Wait(); err != nil {
		t.Fatal(err)
	}
	afterCloseCrash := newStartupModel(nil, sessionPath)
	if len(afterCloseCrash.space.Documents) != 1 || afterCloseCrash.space.Current().Editor.String() != "" || afterCloseCrash.space.Current().Dirty() {
		t.Fatalf("stale session draft resurrected after close + crash: text=%q dirty=%v", afterCloseCrash.space.Current().Editor.String(), afterCloseCrash.space.Current().Dirty())
	}
}

func TestExplicitFileLaunchPreservesSessionDraftsAndFailedDraftSaveAbortsClose(t *testing.T) {
	root := t.TempDir()
	otherPath := filepath.Join(root, "other.txt")
	if err := os.WriteFile(otherPath, []byte("from cli"), 0600); err != nil {
		t.Fatal(err)
	}
	sessionPath := filepath.Join(root, "settings", "session.json")
	state := newStartupModel(nil, sessionPath)
	state.restorePreviousSession = true
	state.restoreTemporaryFiles = true
	if err := state.savePreferences(); err != nil {
		t.Fatal(err)
	}
	state.space.Current().Editor.Insert("remember me")

	// Failure to save session drafts must abort window close instead of losing content.
	if err := os.MkdirAll(state.sessionDraftsPath, 0700); err != nil {
		t.Fatal(err)
	}
	allowed := false
	newConfig(state).OnCloseRequest(func() { allowed = true })
	if allowed || !strings.Contains(state.notice, "Session drafts not saved") {
		t.Fatalf("failed draft save did not abort close: allowed=%v notice=%q", allowed, state.notice)
	}
	if err := os.Remove(state.sessionDraftsPath); err != nil {
		t.Fatal(err)
	}

	allowed = false
	newConfig(state).OnCloseRequest(func() { allowed = true })
	if !allowed {
		t.Fatal("close failed after clearing blocking directory")
	}

	// Launching with explicit file argument keeps explicit file active AND preserves saved draft.
	withArgs := newStartupModel([]string{otherPath}, sessionPath)
	if len(withArgs.space.Documents) != 2 || withArgs.space.Current().Name != "other.txt" {
		t.Fatalf("explicit launch tabs = %d active=%q", len(withArgs.space.Documents), withArgs.space.Current().Name)
	}
	if withArgs.space.Documents[1].Editor.String() != "remember me" || !withArgs.space.Documents[1].Dirty() {
		t.Fatalf("explicit launch lost saved draft: %q dirty=%v", withArgs.space.Documents[1].Editor.String(), withArgs.space.Documents[1].Dirty())
	}
}
