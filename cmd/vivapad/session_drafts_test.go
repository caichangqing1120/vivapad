package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/text"
	"vivapad/internal/preferences"
	"vivapad/internal/recovery"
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

func TestCorruptOrIncompatibleRecoveryFallsBackToValidDraftsWhileEmptyRecoveryRemainsAuthoritative(t *testing.T) {
	for name, badRecovery := range map[string][]byte{
		"corrupt JSON":   []byte("{broken"),
		"future version": []byte(`{"version":99,"tabs":[],"active":-1}`),
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			sessionPath := filepath.Join(root, "settings", "session.json")
			state := newStartupModel(nil, sessionPath)
			state.restorePreviousSession = true
			state.restoreTemporaryFiles = true
			if err := state.savePreferences(); err != nil {
				t.Fatal(err)
			}
			const payload = "unique draft content to preserve"
			state.space.Current().Editor.Insert(payload)
			allowed := false
			newConfig(state).OnCloseRequest(func() { allowed = true })
			if !allowed {
				t.Fatal("initial clean close failed")
			}

			if err := os.WriteFile(state.recoveryPath, badRecovery, 0600); err != nil {
				t.Fatal(err)
			}

			reopened := newStartupModel(nil, sessionPath)
			if len(reopened.space.Documents) != 1 || reopened.space.Current().Editor.String() != payload || !reopened.space.Current().Dirty() {
				t.Fatalf("corrupt recovery masked valid draft: count=%d text=%q dirty=%v notice=%q",
					len(reopened.space.Documents), reopened.space.Current().Editor.String(), reopened.space.Current().Dirty(), reopened.notice)
			}
			if !strings.Contains(reopened.notice, "Recovery unavailable:") {
				t.Fatalf("expected recovery unavailable notice, got %q", reopened.notice)
			}

			// Exiting cleanly without editing must still keep the restored draft intact.
			allowed = false
			newConfig(reopened).OnCloseRequest(func() { allowed = true })
			if !allowed {
				t.Fatalf("clean close after fallback failed: %q", reopened.notice)
			}
			third := newStartupModel(nil, sessionPath)
			if len(third.space.Documents) != 1 || third.space.Current().Editor.String() != payload {
				t.Fatalf("third launch lost draft after corrupt recovery fallback: count=%d text=%q",
					len(third.space.Documents), third.space.Current().Editor.String())
			}
		})
	}

	// A valid empty recovery record represents discarded/closed drafts and must NOT resurrect stale drafts.
	t.Run("valid empty recovery stays authoritative", func(t *testing.T) {
		root := t.TempDir()
		sessionPath := filepath.Join(root, "settings", "session.json")
		state := newStartupModel(nil, sessionPath)
		state.restorePreviousSession = true
		state.restoreTemporaryFiles = true
		if err := state.savePreferences(); err != nil {
			t.Fatal(err)
		}
		state.space.Current().Editor.Insert("abandoned draft")
		allowed := false
		newConfig(state).OnCloseRequest(func() { allowed = true })
		if !allowed {
			t.Fatal("initial clean close failed")
		}
		if err := recovery.Save(state.recoveryPath, recovery.State{Active: -1}); err != nil {
			t.Fatal(err)
		}
		reopened := newStartupModel(nil, sessionPath)
		if len(reopened.space.Documents) != 1 || reopened.space.Current().Editor.String() != "" || reopened.space.Current().Dirty() {
			t.Fatalf("valid empty recovery resurrected stale draft: text=%q dirty=%v",
				reopened.space.Current().Editor.String(), reopened.space.Current().Dirty())
		}
	})
}

func TestRecoveryClearFailureBlocksExitAndAllowsContinueEditingAndRetry(t *testing.T) {
	root := t.TempDir()
	sessionPath := filepath.Join(root, "settings", "session.json")
	state := newStartupModel(nil, sessionPath)
	state.restorePreviousSession = true
	state.restoreTemporaryFiles = true
	if err := state.savePreferences(); err != nil {
		t.Fatal(err)
	}

	doc := state.space.Current()
	doc.Editor.Insert("v1")
	state.snapshotRecovery()
	if err := state.recoveryWriter.Wait(); err != nil {
		t.Fatal(err)
	}

	doc.Editor.MoveTo(doc.Editor.RuneCount(), false)
	doc.Editor.Insert(" -> v2")

	// Inject recovery removal failure (simulating locked/immutable recovery.json).
	state.removeRecovery = func(string) error { return errors.New("unlink blocked") }
	allowed := false
	newConfig(state).OnCloseRequest(func() { allowed = true })
	if allowed || state.closingAccepted || !strings.Contains(state.notice, "Recovery not cleared") {
		t.Fatalf("failed recovery clear did not block close: allowed=%v accepted=%v notice=%q",
			allowed, state.closingAccepted, state.notice)
	}

	// App must remain editable and able to write further recovery snapshots.
	doc.Editor.MoveTo(doc.Editor.RuneCount(), false)
	doc.Editor.Insert(" -> v3")
	state.snapshotRecovery()
	if err := state.recoveryWriter.Wait(); err != nil {
		t.Fatal(err)
	}
	rec, err := recovery.Load(state.recoveryPath)
	if err != nil || len(rec.Tabs) != 1 || rec.Tabs[0].Content != "v1 -> v2 -> v3" {
		t.Fatalf("recovery snapshot stopped working after failed close: %+v, %v", rec, err)
	}

	// Once the recovery clear failure resolves, retrying close succeeds cleanly.
	state.removeRecovery = nil
	allowed = false
	newConfig(state).OnCloseRequest(func() { allowed = true })
	if !allowed || !state.closingAccepted {
		t.Fatalf("retry close failed after recovery clear restored: allowed=%v notice=%q", allowed, state.notice)
	}

	reopened := newStartupModel(nil, sessionPath)
	if len(reopened.space.Documents) != 1 || reopened.space.Current().Editor.String() != "v1 -> v2 -> v3" {
		t.Fatalf("reopened lost latest draft after retry close: count=%d text=%q",
			len(reopened.space.Documents), reopened.space.Current().Editor.String())
	}
}

func TestUnrestoredDraftsOriginalBytesPreservedAcrossAllSixLifecycleScenarios(t *testing.T) {
	makeOriginal := func(t *testing.T) (string, []byte) {
		t.Helper()
		root := t.TempDir()
		sessionPath := filepath.Join(root, "settings", "session.json")
		state := newStartupModel(nil, sessionPath)
		state.restorePreviousSession = true
		state.restoreTemporaryFiles = true
		if err := state.savePreferences(); err != nil {
			t.Fatal(err)
		}
		state.space.Current().Editor.Insert("irreplaceable-original-payload")
		allowed := false
		newConfig(state).OnCloseRequest(func() { allowed = true })
		if !allowed {
			t.Fatal("seed close failed")
		}
		raw, err := os.ReadFile(state.sessionDraftsPath)
		if err != nil {
			t.Fatal(err)
		}
		return sessionPath, raw
	}

	mutations := []struct {
		name   string
		mutate func([]byte) []byte
	}{
		{"future version", func(raw []byte) []byte { return bytes.Replace(raw, []byte(`"version":1`), []byte(`"version":2`), 1) }},
		{"unknown field", func(raw []byte) []byte {
			return bytes.Replace(raw, []byte(`"version":1`), []byte(`"version":1,"extra_field":123`), 1)
		}},
		{"truncated JSON", func(raw []byte) []byte { return raw[:len(raw)-3] }},
	}

	for _, mut := range mutations {
		for _, withNewDraft := range []bool{false, true} {
			mode := "direct-exit"
			if withNewDraft {
				mode = "new-draft-exit"
			}
			t.Run(mut.name+"/"+mode, func(t *testing.T) {
				sessionPath, seed := makeOriginal(t)
				dir := filepath.Dir(sessionPath)
				draftsPath := filepath.Join(dir, "session-drafts.json")
				mutated := mut.mutate(seed)
				if err := os.WriteFile(draftsPath, mutated, 0600); err != nil {
					t.Fatal(err)
				}

				reopened := newStartupModel(nil, sessionPath)
				if !strings.Contains(reopened.notice, "Session drafts not restored") || !reopened.unrestoredDrafts {
					t.Fatalf("expected unrestored drafts guard: unrestored=%v notice=%q", reopened.unrestoredDrafts, reopened.notice)
				}

				if withNewDraft {
					reopened.space.Current().Editor.Insert("brand-new-draft")
				}
				allowed := false
				newConfig(reopened).OnCloseRequest(func() { allowed = true })
				if !allowed {
					t.Fatalf("exit failed unexpectedly: %q", reopened.notice)
				}

				if !withNewDraft {
					got, err := os.ReadFile(draftsPath)
					if err != nil || !bytes.Equal(got, mutated) {
						t.Fatalf("direct exit modified or deleted original drafts file: err=%v len=%d want=%d", err, len(got), len(mutated))
					}
				} else {
					preservedPath := filepath.Join(dir, "session-drafts.preserved.json")
					gotBackup, err := os.ReadFile(preservedPath)
					if err != nil || !bytes.Equal(gotBackup, mutated) {
						t.Fatalf("new-draft exit did not preserve exact original bytes in backup: err=%v", err)
					}
					after := newStartupModel(nil, sessionPath)
					if len(after.space.Documents) != 1 || after.space.Current().Editor.String() != "brand-new-draft" {
						t.Fatalf("new draft was not restored cleanly: text=%q", after.space.Current().Editor.String())
					}
				}
			})
		}
	}

	t.Run("backup failure blocks overwrite", func(t *testing.T) {
		sessionPath, seed := makeOriginal(t)
		draftsPath := filepath.Join(filepath.Dir(sessionPath), "session-drafts.json")
		future := bytes.Replace(seed, []byte(`"version":1`), []byte(`"version":2`), 1)
		if err := os.WriteFile(draftsPath, future, 0600); err != nil {
			t.Fatal(err)
		}
		reopened := newStartupModel(nil, sessionPath)
		reopened.space.Current().Editor.Insert("new content")
		reopened.preserveDraftsBackup = func(string) (string, error) { return "", errors.New("backup disk full") }
		allowed := false
		newConfig(reopened).OnCloseRequest(func() { allowed = true })
		if allowed || !strings.Contains(reopened.notice, "Session drafts backup failed") {
			t.Fatalf("backup failure did not block exit: allowed=%v notice=%q", allowed, reopened.notice)
		}
		got, err := os.ReadFile(draftsPath)
		if err != nil || !bytes.Equal(got, future) {
			t.Fatalf("original drafts file was overwritten after backup failure: err=%v", err)
		}
	})
}

func TestRelativeTabOrderPreservedWhenPrecedingOrMiddleDiskFilesDisappear(t *testing.T) {
	root := t.TempDir()
	aPath := filepath.Join(root, "A.txt")
	bPath := filepath.Join(root, "B.txt")
	cPath := filepath.Join(root, "C.txt")
	dPath := filepath.Join(root, "D.txt")
	for _, p := range []string{aPath, bPath, cPath, dPath} {
		if err := os.WriteFile(p, []byte(filepath.Base(p)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	sessionPath := filepath.Join(root, "settings", "session.json")
	state := newStartupModel([]string{aPath}, sessionPath)
	state.restorePreviousSession = true
	state.restoreTemporaryFiles = true
	if err := state.savePreferences(); err != nil {
		t.Fatal(err)
	}

	// Build order: [A.txt, Temp1, B.txt, C.txt, Temp2, D.txt]
	temp1 := state.space.NewDocument()
	temp1.Editor.Insert("temp one")
	if err := state.space.Open(bPath); err != nil {
		t.Fatal(err)
	}
	if err := state.space.Open(cPath); err != nil {
		t.Fatal(err)
	}
	temp2 := state.space.NewDocument()
	temp2.Editor.Insert("temp two")
	if err := state.space.Open(dPath); err != nil {
		t.Fatal(err)
	}
	temp1Name, temp2Name := temp1.Name, temp2.Name

	// Split view: left shows B.txt, right owns Temp2 (active).
	state.toggleSplit()
	state.paneDocs[0] = state.space.Documents[2] // B.txt
	state.paneOwner[temp2] = 1
	state.paneDocs[1] = temp2
	state.activePane = 1
	state.splitRatio = 0.48
	state.space.Select(state.documentIndex(temp2))

	allowed := false
	newConfig(state).OnCloseRequest(func() { allowed = true })
	if !allowed {
		t.Fatal("close failed")
	}

	// Delete front file (A.txt) and middle file (C.txt) before restart.
	if err := os.Remove(aPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(cPath); err != nil {
		t.Fatal(err)
	}

	reopened := newStartupModel(nil, sessionPath)
	var gotNames []string
	for _, doc := range reopened.space.Documents {
		gotNames = append(gotNames, doc.Name)
	}
	wantNames := []string{temp1Name, "B.txt", temp2Name, "D.txt"}
	if !slices.Equal(gotNames, wantNames) {
		t.Fatalf("restored order with missing front & middle files = %v, want %v", gotNames, wantNames)
	}
	if !reopened.splitEnabled || reopened.activePane != 1 || reopened.paneDocs[0].Name != "B.txt" ||
		reopened.paneDocs[1].Name != temp2Name || reopened.paneOwner[reopened.space.Documents[2]] != 1 ||
		reopened.space.Current().Name != temp2Name {
		t.Fatalf("split ownership or active tab lost: split=%v activePane=%d left=%q right=%q current=%q",
			reopened.splitEnabled, reopened.activePane, reopened.paneDocs[0].Name, reopened.paneDocs[1].Name, reopened.space.Current().Name)
	}
}

func TestDraftCapacityOverflowFallsBackToDirtyClosePrompt(t *testing.T) {
	t.Run("json escaping overflow across three tabs", func(t *testing.T) {
		root := t.TempDir()
		sessionPath := filepath.Join(root, "settings", "session.json")
		state := newStartupModel(nil, sessionPath)
		state.restorePreviousSession = true
		state.restoreTemporaryFiles = true
		if err := state.savePreferences(); err != nil {
			t.Fatal(err)
		}

		// 3 tabs x 2 MiB of '<' = 6 MiB raw, >36 MiB after JSON escaping.
		chunk := strings.Repeat("<", 2<<20)
		state.space.Current().Editor.Insert(chunk)
		state.space.NewDocument().Editor.Insert(chunk)
		state.space.NewDocument().Editor.Insert(chunk)

		allowed := false
		newConfig(state).OnCloseRequest(func() { allowed = true })
		if allowed || state.pendingClose < 0 {
			t.Fatalf("JSON-escaped overflow did not fall back to dirty close prompt: allowed=%v pending=%d notice=%q",
				allowed, state.pendingClose, state.notice)
		}

		// Canceling keeps all 3 tabs untouched.
		state.cancelClose()
		if len(state.space.Documents) != 3 || state.pendingClose >= 0 {
			t.Fatalf("cancel altered tabs: count=%d pending=%d", len(state.space.Documents), state.pendingClose)
		}

		// Request close again and discard 1 tab -> remaining 2 tabs (24 MiB JSON) fit and save cleanly.
		newConfig(state).OnCloseRequest(func() { allowed = true })
		if allowed || state.pendingClose < 0 {
			t.Fatalf("second close did not prompt on overflow: allowed=%v pending=%d", allowed, state.pendingClose)
		}
		state.finishClose(true)
		if !allowed || state.pendingClose >= 0 {
			t.Fatalf("discarding one overflowing tab did not complete close: allowed=%v pending=%d notice=%q",
				allowed, state.pendingClose, state.notice)
		}
		reopened := newStartupModel(nil, sessionPath)
		if len(reopened.space.Documents) != 2 || len(reopened.space.Documents[0].Editor.String()) != 2<<20 || len(reopened.space.Documents[1].Editor.String()) != 2<<20 {
			t.Fatalf("remaining two tabs were not preserved: count=%d", len(reopened.space.Documents))
		}
	})

	t.Run("single oversized document and combined multi-doc overflow", func(t *testing.T) {
		root := t.TempDir()
		sessionPath := filepath.Join(root, "settings", "session.json")
		state := newStartupModel(nil, sessionPath)
		state.restorePreviousSession = true
		state.restoreTemporaryFiles = true
		if err := state.savePreferences(); err != nil {
			t.Fatal(err)
		}

		small := state.space.Current()
		small.Editor.Insert("keep small draft")
		// Single tab of 6 MiB '<' (~36 MiB JSON) exceeds 32 MiB by itself.
		huge := state.space.NewDocument()
		huge.Editor.Insert(strings.Repeat("<", 6<<20))

		allowed := false
		newConfig(state).OnCloseRequest(func() { allowed = true })
		if allowed || state.pendingClose != state.documentIndex(huge) {
			t.Fatalf("overflow did not target largest tab first: allowed=%v pending=%d huge=%d",
				allowed, state.pendingClose, state.documentIndex(huge))
		}
		// Discarding the oversized tab allows the small draft to persist without prompting.
		state.finishClose(true)
		if !allowed {
			t.Fatalf("close did not finish after discarding oversized tab: %q", state.notice)
		}
		reopened := newStartupModel(nil, sessionPath)
		if len(reopened.space.Documents) != 1 || reopened.space.Current().Editor.String() != "keep small draft" {
			t.Fatalf("small draft was not preserved: count=%d text=%q", len(reopened.space.Documents), reopened.space.Current().Editor.String())
		}
	})
}

func TestCrashRecoveryStillRestoresWhenRestorePreviousSessionDisabled(t *testing.T) {
	root := t.TempDir()
	sessionPath := filepath.Join(root, "settings", "session.json")
	state := newStartupModel(nil, sessionPath)
	state.restorePreviousSession = false
	state.restoreUnsavedChanges = false
	state.restoreTemporaryFiles = false
	if err := state.savePreferences(); err != nil {
		t.Fatal(err)
	}
	state.space.Current().Editor.Insert("unsaved before crash")
	state.snapshotRecovery()
	if err := state.recoveryWriter.Wait(); err != nil {
		t.Fatal(err)
	}

	// Simulate unexpected termination (no OnCloseRequest) and restart with RestorePreviousSession=false.
	reopened := newStartupModel(nil, sessionPath)
	if reopened.restorePreviousSession {
		t.Fatal("expected RestorePreviousSession to remain disabled")
	}
	if len(reopened.space.Documents) != 1 || reopened.space.Current().Editor.String() != "unsaved before crash" || !reopened.space.Current().Dirty() {
		t.Fatalf("crash recovery did not restore when RestorePreviousSession=false: count=%d text=%q dirty=%v",
			len(reopened.space.Documents), reopened.space.Current().Editor.String(), reopened.space.Current().Dirty())
	}
}
