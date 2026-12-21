package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/recovery"
)

func lightFixtureFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "large-light.txt")
	line := []byte(strings.Repeat("x", 1023) + "\n")
	var content bytes.Buffer
	for content.Len() < int(document.LightweightThreshold) {
		content.Write(line)
	}
	if err := os.WriteFile(path, content.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func forceLightCheckpoint(t *testing.T, state *model, doc *document.Document) *lightRecoveryJournal {
	t.Helper()
	state.snapshotRecovery()
	entry := state.lightRecovery[doc]
	if entry == nil {
		t.Fatal("lightweight document did not get a recovery journal")
	}
	entry.lastEdit = time.Now().Add(-2 * time.Second)
	entry.lastCheckpoint = time.Time{}
	entry.lastCheckpointRevision = 0
	state.snapshotRecovery()
	journal := entry.journal
	journal.stop(false)
	return journal
}

func TestLightweightCrashRecoveryRestoresUnsavedEdits(t *testing.T) {
	path := lightFixtureFile(t)
	sessionPath := filepath.Join(t.TempDir(), "settings", "session.json")
	state := newStartupModel([]string{path}, sessionPath)
	t.Cleanup(func() { state.shutdownLightRecovery(false) })
	doc := state.space.Current()
	if !doc.Lightweight() {
		t.Fatalf("fixture is not lightweight: %d bytes", doc.Editor.RuneCount())
	}
	doc.Editor.MoveTo(0, false)
	doc.Editor.Insert("unsaved-edit\nline-two\n")
	journal := forceLightCheckpoint(t, state, doc)
	if _, err := os.Stat(journal.path); err != nil {
		t.Fatalf("journal was not written: %v", err)
	}

	// Simulate a crash: abandon that state without the normal close path.
	crashed := newStartupModel(nil, sessionPath)
	t.Cleanup(func() { crashed.shutdownLightRecovery(false) })
	if crashed.recoveredDocCount != 1 {
		t.Fatalf("recovered documents = %d", crashed.recoveredDocCount)
	}
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	restored := crashed.space.Current()
	if !restored.Lightweight() || restored.Path != canonical || !restored.Dirty() {
		t.Fatalf("restored doc = lightweight:%v path:%q dirty:%v", restored.Lightweight(), restored.Path, restored.Dirty())
	}
	if !strings.HasPrefix(restored.Editor.String(), "unsaved-edit\nline-two\n") {
		t.Fatalf("unsaved edits lost: %q", restored.Editor.String()[:40])
	}
	if !strings.Contains(crashed.notice, "Recovered 1 unsaved large document") {
		t.Fatalf("recovery notice = %q", crashed.notice)
	}

	// Saving removes the journal; a later crash cannot resurrect the old draft.
	index := crashed.documentIndex(restored)
	if !crashed.save(index, false) {
		t.Fatalf("save failed: %s", crashed.notice)
	}
	if _, err := os.Stat(journal.path); !os.IsNotExist(err) {
		t.Fatalf("save kept the lightweight journal: %v", err)
	}
	if _, err := os.Stat(journal.path + ".lock"); !os.IsNotExist(err) {
		t.Fatalf("save kept the lightweight journal lock: %v", err)
	}
}

func TestLightweightCrashRecoveryRejectsChangedBaseAndKeepsJournal(t *testing.T) {
	path := lightFixtureFile(t)
	sessionPath := filepath.Join(t.TempDir(), "settings", "session.json")
	state := newStartupModel([]string{path}, sessionPath)
	doc := state.space.Current()
	doc.Editor.MoveTo(0, false)
	doc.Editor.Insert("draft that must not attach\n")
	journal := forceLightCheckpoint(t, state, doc)

	// External edit: the journal's base identity no longer matches.
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString("external\n"); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	restarted := newStartupModel(nil, sessionPath)
	t.Cleanup(func() { restarted.shutdownLightRecovery(false) })
	if recovered := restarted.space.Current(); restarted.recoveredDocCount != 1 || recovered.Path != "" || !recovered.Dirty() || !strings.HasPrefix(recovered.Editor.String(), "draft that must not attach") {
		t.Fatalf("changed base did not produce an independent draft: %d", restarted.recoveredDocCount)
	}
	if _, err := os.Stat(journal.path); err != nil {
		t.Fatalf("changed-base journal was lost: %v", err)
	}
	if _, _, err := recovery.OpenLight(journal.path, journal.fingerprint, journal.name); err != recovery.ErrLightLocked {
		t.Fatalf("detached draft lost exclusive journal ownership: %v", err)
	}
	if !strings.Contains(restarted.notice, "original file changed or missing") {
		t.Fatalf("changed-base notice = %q", restarted.notice)
	}
}

func TestNewWindowDraftRecoveryIsIsolatedAndRestored(t *testing.T) {
	root := t.TempDir()
	sessionPath := filepath.Join(root, "settings", "session.json")
	main := newStartupModel(nil, sessionPath)
	main.space.Current().Editor.Insert("main draft")
	if err := main.recoveryWriter.Wait(); err != nil {
		t.Fatal(err)
	}
	main.snapshotRecovery()
	if err := main.recoveryWriter.Wait(); err != nil {
		t.Fatal(err)
	}
	mainRecovery := filepath.Join(root, "settings", "recovery.json")
	mainBefore, err := os.ReadFile(mainRecovery)
	if err != nil {
		t.Fatal(err)
	}
	storedMain, exists, err := recovery.LoadExisting(mainRecovery)
	if err != nil || !exists || len(storedMain.Tabs) != 1 || storedMain.Tabs[0].Content != "main draft" {
		t.Fatalf("main recovery fixture = %+v, %v", storedMain, err)
	}

	independent := newStartupModelMode(nil, sessionPath, true)
	independent.space.Current().Editor.Insert("window draft")
	independent.snapshotRecovery()
	if err := independent.recoveryWriter.Wait(); err != nil {
		t.Fatal(err)
	}
	windowRoot := independent.windowRecoveryRoot
	if _, err := os.Stat(filepath.Join(windowRoot, "recovery.json")); err != nil {
		t.Fatalf("independent recovery was not written: %v", err)
	}
	independent.shutdownLightRecovery(false)
	// Crash: do not run persistSession; the window directory must remain.

	mainAfter, err := os.ReadFile(mainRecovery)
	if err != nil || !bytes.Equal(mainAfter, mainBefore) {
		t.Fatalf("independent window overwrote main recovery: %v", err)
	}

	next := newStartupModel(nil, sessionPath)
	t.Cleanup(func() { next.shutdownLightRecovery(false) })
	var texts []string
	for _, doc := range next.space.Documents {
		texts = append(texts, doc.Editor.String())
	}
	if !containsText(texts, "main draft") || !containsText(texts, "window draft") {
		t.Fatalf("startup drafts = %q, notice=%q", texts, next.notice)
	}
	if _, err := os.Stat(windowRoot); !os.IsNotExist(err) {
		t.Fatalf("restored window directory was not cleaned: %v", err)
	}

	// A clean close removes the window's recovery instead of restoring it.
	clean := newStartupModelMode(nil, sessionPath, true)
	clean.space.Current().Editor.Insert("cleanly closed")
	clean.snapshotRecovery()
	if err := clean.recoveryWriter.Wait(); err != nil {
		t.Fatal(err)
	}
	cleanRoot := clean.windowRecoveryRoot
	clean.persistSession()
	if _, err := os.Stat(cleanRoot); !os.IsNotExist(err) {
		t.Fatalf("clean close kept window recovery: %v", err)
	}
}

func TestNewWindowLightweightRecoverySurvivesIsolation(t *testing.T) {
	path := lightFixtureFile(t)
	root := t.TempDir()
	sessionPath := filepath.Join(root, "settings", "session.json")
	independent := newStartupModelMode([]string{path}, sessionPath, true)
	t.Cleanup(func() { independent.shutdownLightRecovery(false) })
	doc := independent.space.Current()
	if !doc.Lightweight() {
		t.Fatal("fixture is not lightweight")
	}
	doc.Editor.MoveTo(0, false)
	doc.Editor.Insert("window light draft\n")
	forceLightCheckpoint(t, independent, doc)
	lightRoot := independent.lightRecoveryDir()
	if filepath.Dir(lightRoot) != independent.windowRecoveryRoot {
		t.Fatalf("light journal escaped the window root: %q", lightRoot)
	}
	independent.shutdownLightRecovery(false)

	main := newStartupModel(nil, sessionPath)
	t.Cleanup(func() { main.shutdownLightRecovery(false) })
	if main.recoveredDocCount != 1 {
		t.Fatalf("main window recovered %d light drafts", main.recoveredDocCount)
	}
	restored := main.space.Current()
	if !strings.HasPrefix(restored.Editor.String(), "window light draft\n") || !restored.Lightweight() {
		t.Fatalf("restored light draft = %q lightweight=%v", restored.Editor.String()[:32], restored.Lightweight())
	}
}

func TestNewWindowCrashRecoveryIsRestoredByNextIndependentWindow(t *testing.T) {
	root := t.TempDir()
	sessionPath := filepath.Join(root, "settings", "session.json")
	crashed := newStartupModelMode(nil, sessionPath, true)
	crashed.space.Current().Editor.Insert("crashed independent draft")
	if err := crashed.recoveryWriter.Wait(); err != nil {
		t.Fatal(err)
	}
	crashed.snapshotRecovery()
	if err := crashed.recoveryWriter.Wait(); err != nil {
		t.Fatal(err)
	}
	crashedRoot := crashed.windowRecoveryRoot
	crashed.shutdownLightRecovery(false)
	// Crash: do not run persistSession; the window directory must remain.
	if _, err := os.Stat(filepath.Join(crashedRoot, "recovery.json")); err != nil {
		t.Fatalf("crashed window recovery missing: %v", err)
	}

	next := newStartupModelMode(nil, sessionPath, true)
	t.Cleanup(func() { next.shutdownLightRecovery(false) })
	var texts []string
	for _, doc := range next.space.Documents {
		texts = append(texts, doc.Editor.String())
	}
	if !containsText(texts, "crashed independent draft") {
		t.Fatalf("independent restart drafts = %q, notice=%q", texts, next.notice)
	}
	if next.recoveredDocCount != 1 {
		t.Fatalf("recovered documents = %d", next.recoveredDocCount)
	}
	if next.paneDocs[0] != next.space.Current() {
		t.Fatal("restored draft is not the active pane document")
	}
	if _, err := os.Stat(crashedRoot); !os.IsNotExist(err) {
		t.Fatalf("restored crashed window root was not cleaned: %v", err)
	}
}

func TestNewWindowLightweightRecoveryIsRestoredByNextIndependentWindow(t *testing.T) {
	path := lightFixtureFile(t)
	root := t.TempDir()
	sessionPath := filepath.Join(root, "settings", "session.json")
	crashed := newStartupModelMode([]string{path}, sessionPath, true)
	doc := crashed.space.Current()
	if !doc.Lightweight() {
		t.Fatal("fixture is not lightweight")
	}
	doc.Editor.MoveTo(0, false)
	doc.Editor.Insert("independent light draft\n")
	journal := forceLightCheckpoint(t, crashed, doc)
	crashed.shutdownLightRecovery(false)
	if _, err := os.Stat(journal.path); err != nil {
		t.Fatalf("crashed window light journal missing: %v", err)
	}

	next := newStartupModelMode(nil, sessionPath, true)
	t.Cleanup(func() { next.shutdownLightRecovery(false) })
	if next.recoveredDocCount != 1 {
		t.Fatalf("independent window recovered %d light drafts", next.recoveredDocCount)
	}
	restored := next.space.Current()
	if !strings.HasPrefix(restored.Editor.String(), "independent light draft\n") || !restored.Lightweight() {
		t.Fatalf("restored light draft = %q lightweight=%v", restored.Editor.String()[:32], restored.Lightweight())
	}
	if !strings.Contains(next.notice, "Recovered 1 unsaved large document") {
		t.Fatalf("recovery notice = %q", next.notice)
	}
}

func containsText(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

// smallLightFixtureFile uses a temporary low threshold so the composition and
// undo/redo cases stay fast; the real 16 MiB threshold is covered above.
func smallLightFixtureFile(t *testing.T) string {
	t.Helper()
	previous := document.LightweightThreshold
	document.LightweightThreshold = 1024
	t.Cleanup(func() { document.LightweightThreshold = previous })
	path := filepath.Join(t.TempDir(), "light-small.txt")
	if err := os.WriteFile(path, []byte(strings.Repeat("base line\n", 200)), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func waitLightJournalContent(t *testing.T, path string, accept func(string) bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if got, err := recovery.ReplayLight(path); err == nil && got.Found && accept(got.Snapshot.Content) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	got, err := recovery.ReplayLight(path)
	t.Fatalf("light journal %s never reached expected content: found=%v err=%v", path, got.Found, err)
}

func TestLightweightRecoveryExcludesPreeditAndFollowsCommit(t *testing.T) {
	path := smallLightFixtureFile(t)
	sessionPath := filepath.Join(t.TempDir(), "settings", "session.json")
	state := newStartupModel([]string{path}, sessionPath)
	t.Cleanup(func() { state.shutdownLightRecovery(false) })
	doc := state.space.Current()
	if !doc.Lightweight() {
		t.Fatal("fixture is not lightweight")
	}
	doc.Editor.MoveTo(0, false)
	doc.Editor.Insert("saved-edit\n")
	input := liveDocumentCompositionInput(t, state, 0)
	sendComposition(t, input, text.CompositionUpdate, "p\nq\n")
	if _, composing := doc.Editor.Composition(); !composing {
		t.Fatal("fixture did not establish a live preedit")
	}
	journal := forceLightCheckpoint(t, state, doc)
	got, err := recovery.ReplayLight(journal.path)
	if err != nil || !got.Found {
		t.Fatalf("replay = %+v, %v", got, err)
	}
	if strings.Contains(got.Snapshot.Content, "p\nq\n") {
		t.Fatalf("IME preedit leaked into the light journal: %q", got.Snapshot.Content[:40])
	}
	if !strings.HasPrefix(got.Snapshot.Content, "saved-edit\n") {
		t.Fatalf("committed edit lost while composing: %q", got.Snapshot.Content[:40])
	}

	state.removeLightRecovery(doc, false)
	sendComposition(t, input, text.CompositionResult, "confirmed")
	journal = forceLightCheckpoint(t, state, doc)
	got, err = recovery.ReplayLight(journal.path)
	if err != nil || !got.Found {
		t.Fatalf("post-commit replay = %+v, %v", got, err)
	}
	if !strings.Contains(got.Snapshot.Content, "confirmed") || strings.Contains(got.Snapshot.Content, "p\nq\n") {
		t.Fatalf("committed result not checkpointed: %q", got.Snapshot.Content[:48])
	}
}

func TestLightweightRecoveryTracksUndoAndRedo(t *testing.T) {
	path := smallLightFixtureFile(t)
	sessionPath := filepath.Join(t.TempDir(), "settings", "session.json")
	state := newStartupModel([]string{path}, sessionPath)
	t.Cleanup(func() { state.shutdownLightRecovery(false) })
	doc := state.space.Current()
	if !doc.Lightweight() {
		t.Fatal("fixture is not lightweight")
	}
	doc.Editor.MoveTo(0, false)
	doc.Editor.Insert("first\n")
	doc.Editor.BreakUndoGroup()
	doc.Editor.Insert("second\n")

	state.snapshotRecovery()
	entry := state.lightRecovery[doc]
	if entry == nil {
		t.Fatal("lightweight document did not get a recovery journal")
	}
	entry.lastEdit = time.Now().Add(-2 * time.Second)
	entry.lastCheckpoint = time.Time{}
	state.snapshotRecovery()
	waitLightJournalContent(t, entry.journal.path, func(content string) bool {
		return strings.HasPrefix(content, "first\nsecond\n")
	})

	// Undo advances the edit revision; the next checkpoint must follow it.
	if !doc.Editor.Undo() {
		t.Fatal("undo did not run")
	}
	state.snapshotRecovery()
	entry.lastEdit = time.Now().Add(-2 * time.Second)
	state.snapshotRecovery()
	waitLightJournalContent(t, entry.journal.path, func(content string) bool {
		return strings.HasPrefix(content, "first\n") && !strings.HasPrefix(content, "first\nsecond\n")
	})

	if !doc.Editor.Redo() {
		t.Fatal("redo did not run")
	}
	state.snapshotRecovery()
	entry.lastEdit = time.Now().Add(-2 * time.Second)
	state.snapshotRecovery()
	waitLightJournalContent(t, entry.journal.path, func(content string) bool {
		return strings.HasPrefix(content, "first\nsecond\n")
	})
}

func TestLightweightRecoveryWriteFailureNoticesAndKeepsMemoryEdits(t *testing.T) {
	path := smallLightFixtureFile(t)
	sessionPath := filepath.Join(t.TempDir(), "settings", "session.json")
	if err := os.MkdirAll(filepath.Dir(sessionPath), 0700); err != nil {
		t.Fatal(err)
	}
	// Blocking the journal directory with a regular file makes every write
	// fail, like a full or read-only recovery volume.
	if err := os.WriteFile(filepath.Join(filepath.Dir(sessionPath), lightRecoveryDirectory), []byte("block"), 0600); err != nil {
		t.Fatal(err)
	}
	state := newStartupModel([]string{path}, sessionPath)
	t.Cleanup(func() { state.shutdownLightRecovery(false) })
	doc := state.space.Current()
	doc.Editor.MoveTo(0, false)
	doc.Editor.Insert("unsaved in memory\n")
	state.snapshotRecovery()
	entry := state.lightRecovery[doc]
	if entry == nil {
		t.Fatal("lightweight document did not get a recovery journal")
	}
	entry.lastEdit = time.Now().Add(-2 * time.Second)
	entry.lastCheckpoint = time.Time{}
	state.snapshotRecovery()
	deadline := time.Now().Add(5 * time.Second)
	for entry.journal.LastError() == "" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if entry.journal.LastError() == "" {
		t.Fatal("blocked journal reported no write error")
	}
	state.snapshotRecovery()
	if !strings.Contains(state.notice, "Recovery checkpoint failed") {
		t.Fatalf("write failure was not surfaced: %q", state.notice)
	}
	if !strings.HasPrefix(doc.Editor.String(), "unsaved in memory\n") {
		t.Fatal("in-memory edit was lost after a checkpoint failure")
	}
}

func TestLightweightRecoverySchedulesDebouncedWake(t *testing.T) {
	path := smallLightFixtureFile(t)
	sessionPath := filepath.Join(t.TempDir(), "settings", "session.json")
	state := newStartupModel([]string{path}, sessionPath)
	t.Cleanup(func() { state.shutdownLightRecovery(false) })
	doc := state.space.Current()
	doc.Editor.MoveTo(0, false)
	doc.Editor.Insert("pending edit\n")
	before := time.Now()
	state.snapshotRecovery()
	if state.lightRecoveryWakeAt.IsZero() {
		t.Fatal("lightweight checkpoint did not schedule a debounce wake")
	}
	if state.lightRecoveryWakeAt.Before(before.Add(lightRecoveryDebounce - time.Second)) {
		t.Fatalf("wake scheduled too early: %v", state.lightRecoveryWakeAt.Sub(before))
	}
}
