package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/app"
	"vivapad/internal/macro"
	"vivapad/internal/nppimport"
	"vivapad/internal/preferences"
	"vivapad/internal/runcommand"
	"vivapad/internal/session"
	"vivapad/internal/shortcuts"
	"vivapad/internal/syntax"
)

func nppWriterModel(t *testing.T) *model {
	t.Helper()
	state := newStartupModel(nil, filepath.Join(t.TempDir(), "session.json"))
	t.Cleanup(func() {
		state.stopFolderWatching()
		for _, doc := range state.space.Documents {
			_ = doc.Close()
		}
	})
	return state
}

func TestNPPImportWriterBackupAndPatch(t *testing.T) {
	state := nppWriterModel(t)
	before := preferences.Default()
	before.FontSize = 19
	before.Styles.Dark[2] = "#123456"
	if err := preferences.Save(state.preferencesPath, before); err != nil {
		t.Fatal(err)
	}
	original, _ := os.ReadFile(state.preferencesPath)
	width := 8
	plan := &nppimport.Plan{Preferences: nppimport.PreferencesPatch{TabWidth: &width}}
	writer := newNPPImportWriter(state, plan)
	defer writer.close()
	existing, err := writer.existing()
	if err != nil {
		t.Fatal(err)
	}
	result, err := nppimport.Apply(plan, writer, nppimport.ApplyOptions{Existing: existing})
	if err != nil || len(result.Completed) != 1 {
		t.Fatalf("apply: %+v %v", result, err)
	}
	saved, err := preferences.Load(state.preferencesPath)
	if err != nil || saved.TabWidth != 8 || saved.FontSize != 19 || saved.Styles.Dark[2] != "#123456" {
		t.Fatalf("patch lost settings: %+v %v", saved, err)
	}
	backup, err := os.ReadFile(filepath.Join(writer.backupDir, filepath.Base(state.preferencesPath)))
	if err != nil || !bytes.Equal(backup, original) {
		t.Fatalf("backup differs: %v", err)
	}
	entries, err := os.ReadDir(writer.backupDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("backup should contain only settings: %v %v", entries, err)
	}
}

func TestNPPImportPreferencesMergePreservesOtherWindowChanges(t *testing.T) {
	state := nppWriterModel(t)
	if err := preferences.Save(state.preferencesPath, preferences.Default()); err != nil {
		t.Fatal(err)
	}
	width := 8
	plan := &nppimport.Plan{Preferences: nppimport.PreferencesPatch{TabWidth: &width}}
	writer := newNPPImportWriter(state, plan)
	defer writer.close()
	existing, err := writer.existing()
	if err != nil {
		t.Fatal(err)
	}
	// Another window changes known fields after this import took its snapshot.
	other, err := preferences.Load(state.preferencesPath)
	if err != nil {
		t.Fatal(err)
	}
	other.ShowEOL = true
	other.FontSize = 22
	if err := preferences.Save(state.preferencesPath, other); err != nil {
		t.Fatal(err)
	}
	if _, err := nppimport.Apply(plan, writer, nppimport.ApplyOptions{Existing: existing}); err != nil {
		t.Fatal(err)
	}
	saved, err := preferences.Load(state.preferencesPath)
	if err != nil {
		t.Fatal(err)
	}
	if saved.TabWidth != 8 || !saved.ShowEOL || saved.FontSize != 22 {
		t.Fatalf("import overwrote another window's settings: %+v", saved)
	}
}

func TestNPPImportBackupFailureWritesNothing(t *testing.T) {
	state := nppWriterModel(t)
	old := []syntax.UDL{{Name: "Old", Extensions: []string{"old"}}}
	if err := syntax.SaveUDLs(state.udlPath, old); err != nil {
		t.Fatal(err)
	}
	original, _ := os.ReadFile(state.udlPath)
	if err := os.WriteFile(filepath.Join(filepath.Dir(state.sessionPath), "backups"), []byte("blocked"), 0600); err != nil {
		t.Fatal(err)
	}
	plan := &nppimport.Plan{UDLs: []syntax.UDL{{Name: "New", Extensions: []string{"new"}}}, RunCommands: []runcommand.Named{{Name: "Inspect", Template: "tool"}}}
	writer := newNPPImportWriter(state, plan)
	defer writer.close()
	existing, err := writer.existing()
	if err != nil {
		t.Fatal(err)
	}
	result, err := nppimport.Apply(plan, writer, nppimport.ApplyOptions{Existing: existing})
	if err == nil || len(result.Completed) != 0 || len(result.Pending) != 2 || writer.backupDir != "" {
		t.Fatalf("backup failure: %+v %v", result, err)
	}
	data, _ := os.ReadFile(state.udlPath)
	if !bytes.Equal(data, original) {
		t.Fatal("UDLs changed on backup failure")
	}
	if _, err := os.Stat(state.runPath); !os.IsNotExist(err) {
		t.Fatalf("run commands written: %v", err)
	}
}

func TestNPPImportSessionUsesNativeStorage(t *testing.T) {
	state := nppWriterModel(t)
	path := filepath.Join(t.TempDir(), "example.txt")
	if err := os.WriteFile(path, []byte("hello\nworld\n"), 0600); err != nil {
		t.Fatal(err)
	}
	plan := &nppimport.Plan{Session: &session.NPPState{Main: []session.NPPFile{{Path: path, Encoding: 65001, ReadOnly: true, Pinned: true, Color: 2, Marks: []int{1}, StartPos: 1, EndPos: 4}}}}
	writer := newNPPImportWriter(state, plan)
	defer writer.close()
	if _, err := nppimport.Apply(plan, writer, nppimport.ApplyOptions{}); err != nil {
		t.Fatal(err)
	}
	canonical, _ := filepath.EvalSymlinks(path)
	saved, err := session.Load(state.sessionPath)
	if err != nil || len(saved.Paths) != 1 || saved.Paths[0] != canonical || !saved.ReadOnly[canonical] || !saved.Pinned[canonical] || saved.TabColors[canonical] != 2 {
		t.Fatalf("native session: %+v %v", saved, err)
	}
	if err := state.reloadNPPImport(writer); err != nil {
		t.Fatal(err)
	}
	if state.space.Current().Path != canonical || !state.readOnly[state.space.Current()] || len(state.bookmarkLines(state.space.Current())) != 1 {
		t.Fatal("session not applied live")
	}
}

func TestNPPImportWriterShortcutSwap(t *testing.T) {
	state := nppWriterModel(t)
	plan := &nppimport.Plan{Shortcuts: []nppimport.ShortcutOverride{{CommandID: "Save", Chord: shortcuts.Chord{Key: "O", Modifiers: shortcuts.Primary}}, {CommandID: "Open...", Chord: shortcuts.Chord{Key: "S", Modifiers: shortcuts.Primary}}}}
	writer := newNPPImportWriter(state, plan)
	defer writer.close()
	existing, err := writer.existing()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := nppimport.Apply(plan, writer, nppimport.ApplyOptions{Existing: existing, Conflict: nppimport.ConflictOverwrite}); err != nil {
		t.Fatal(err)
	}
	if err := state.reloadNPPImport(writer); err != nil {
		t.Fatal(err)
	}
	if got := state.shortcuts.Binding("Save"); got.Key != "O" {
		t.Fatalf("swap not applied: %+v", got)
	}
}

func TestNPPImportBacksUpEveryDestinationByteForByte(t *testing.T) {
	state := nppWriterModel(t)
	path := filepath.Join(t.TempDir(), "session-file.txt")
	if err := os.WriteFile(path, []byte("saved\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := syntax.SaveUDLs(state.udlPath, []syntax.UDL{{Name: "Existing", Extensions: []string{"keep"}}}); err != nil {
		t.Fatal(err)
	}
	if err := state.shortcuts.Set("Save", shortcuts.Chord{Modifiers: shortcuts.Primary | shortcuts.Alt, Key: "S"}); err != nil {
		t.Fatal(err)
	}
	if err := macro.SaveNamed(state.namedMacroPath, []macro.Named{{Name: "Existing", Steps: []macro.Step{{Kind: macro.TextStep, TextKind: app.TextInsert, Text: "old"}}}}); err != nil {
		t.Fatal(err)
	}
	if err := runcommand.Save(state.runPath, []runcommand.Named{{Name: "Existing", Template: "tool old"}}); err != nil {
		t.Fatal(err)
	}
	if err := preferences.Save(state.preferencesPath, preferences.Default()); err != nil {
		t.Fatal(err)
	}
	if err := session.Save(state.sessionPath, session.State{}); err != nil {
		t.Fatal(err)
	}
	wrap := true
	plan := &nppimport.Plan{UDLs: []syntax.UDL{{Name: "Imported"}}, Shortcuts: []nppimport.ShortcutOverride{{CommandID: "Save", Chord: shortcuts.Chord{Modifiers: shortcuts.Primary, Key: "S"}}}, Macros: []macro.Named{{Name: "Imported", Steps: []macro.Step{{Kind: macro.TextStep, TextKind: app.TextInsert, Text: "new"}}}}, RunCommands: []runcommand.Named{{Name: "Imported", Template: "tool new"}}, Preferences: nppimport.PreferencesPatch{Wrap: &wrap}, Session: &session.NPPState{Main: []session.NPPFile{{Path: path, Encoding: 65001}}}}
	writer := newNPPImportWriter(state, plan)
	defer writer.close()
	originals := map[string][]byte{}
	for _, p := range writer.paths {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		originals[p] = data
	}
	existing, err := writer.existing()
	if err != nil {
		t.Fatal(err)
	}
	result, err := nppimport.Apply(plan, writer, nppimport.ApplyOptions{Existing: existing, Conflict: nppimport.ConflictOverwrite})
	if err != nil || len(result.Completed) != 6 {
		t.Fatalf("apply: %+v %v", result, err)
	}
	for path, original := range originals {
		backup, err := os.ReadFile(filepath.Join(writer.backupDir, filepath.Base(path)))
		if err != nil || !bytes.Equal(backup, original) {
			t.Fatalf("backup %s differs: %v", filepath.Base(path), err)
		}
	}
	if err := state.reloadNPPImport(writer); err != nil {
		t.Fatal(err)
	}
	canonical, _ := filepath.EvalSymlinks(path)
	if len(state.udls) != 2 || len(state.namedMacros) != 2 || len(state.namedRuns) != 2 || !state.wrap || state.space.Current().Path != canonical {
		t.Fatal("all destinations not active")
	}
}

func TestNPPImportBackupCopyFailureRemovesPartialDirectory(t *testing.T) {
	state := nppWriterModel(t)
	if err := syntax.SaveUDLs(state.udlPath, []syntax.UDL{{Name: "Existing"}}); err != nil {
		t.Fatal(err)
	}
	// A directory at the second destination is deterministic on Windows and Unix,
	// including when the tests run with elevated filesystem privileges.
	if err := os.Mkdir(state.runPath, 0700); err != nil {
		t.Fatal(err)
	}
	writer := newNPPImportWriter(state, &nppimport.Plan{UDLs: []syntax.UDL{{Name: "New"}}, RunCommands: []runcommand.Named{{Name: "New", Template: "tool"}}})
	defer writer.close()
	if err := writer.Backup(); err == nil {
		t.Fatal("directory copied as a config")
	}
	entries, err := os.ReadDir(filepath.Join(filepath.Dir(state.sessionPath), "backups"))
	if err != nil || len(entries) != 0 {
		t.Fatalf("partial backup survived: %v %v", entries, err)
	}
	if writer.backupDir != "" {
		t.Fatal("incomplete backup was published")
	}
}

func TestNPPImportSessionRejectsInvalidMetadata(t *testing.T) {
	state := nppWriterModel(t)
	path := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(path, []byte("text"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := session.Save(state.sessionPath, session.State{}); err != nil {
		t.Fatal(err)
	}
	original, _ := os.ReadFile(state.sessionPath)
	plan := &nppimport.Plan{Session: &session.NPPState{Main: []session.NPPFile{{Path: path, Encoding: 65001, Marks: []int{200}}}}}
	writer := newNPPImportWriter(state, plan)
	defer writer.close()
	result, err := nppimport.Apply(plan, writer, nppimport.ApplyOptions{})
	if err == nil || result.Failed != nppimport.Session {
		t.Fatalf("invalid metadata accepted: %+v %v", result, err)
	}
	saved, _ := os.ReadFile(state.sessionPath)
	if !bytes.Equal(saved, original) {
		t.Fatal("invalid session replaced original")
	}
}

func TestNPPImportWriterPreservesCustomShortcutBindings(t *testing.T) {
	state := nppWriterModel(t)
	if err := state.shortcuts.Register([]shortcuts.Command{{ID: "run:Existing"}}); err != nil {
		t.Fatal(err)
	}
	chord := shortcuts.Chord{Modifiers: shortcuts.Primary | shortcuts.Alt, Key: "J"}
	if err := state.shortcuts.Set("run:Existing", chord); err != nil {
		t.Fatal(err)
	}
	state.namedRuns = []runcommand.Named{{Name: "Existing", Template: "tool"}}
	plan := &nppimport.Plan{Shortcuts: []nppimport.ShortcutOverride{{CommandID: "Save", Chord: chord}}}
	writer := newNPPImportWriter(state, plan)
	defer writer.close()
	existing, err := writer.existing()
	if err != nil {
		t.Fatal(err)
	}
	result, err := nppimport.Apply(plan, writer, nppimport.ApplyOptions{Existing: existing, Conflict: nppimport.ConflictSkip})
	if err != nil || len(result.Resolutions) != 1 {
		t.Fatalf("custom shortcut not considered: %+v %v", result, err)
	}
	if err := state.reloadNPPImport(writer); err != nil {
		t.Fatal(err)
	}
	if state.shortcuts.Binding("run:Existing") != chord || state.shortcuts.Binding("Save") == chord {
		t.Fatal("custom binding not preserved")
	}
}

func TestNPPImportSessionRestoresSplitAndPreservesDirtyOpenDocument(t *testing.T) {
	state := nppWriterModel(t)
	first := filepath.Join(t.TempDir(), "first.txt")
	second := filepath.Join(t.TempDir(), "second.txt")
	for _, path := range []string{first, second} {
		if err := os.WriteFile(path, []byte("saved content"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	state.openDocumentPaths([]string{first})
	original := state.space.Current()
	original.Editor.Insert("dirty ")
	plan := &nppimport.Plan{Session: &session.NPPState{ActiveView: 1, Main: []session.NPPFile{{Path: first, Encoding: 65001}}, Sub: []session.NPPFile{{Path: second, Encoding: 65001, RTL: true, Pinned: true}}}}
	writer := newNPPImportWriter(state, plan)
	defer writer.close()
	if _, err := nppimport.Apply(plan, writer, nppimport.ApplyOptions{}); err != nil {
		t.Fatal(err)
	}
	saved, err := session.Load(state.sessionPath)
	if err != nil || !saved.View.Split || saved.View.ActivePane != 1 || len(saved.Paths) != 2 {
		t.Fatalf("split native storage: %+v %v", saved, err)
	}
	if err := state.reloadNPPImport(writer); err != nil {
		t.Fatal(err)
	}
	if !state.splitEnabled || state.activePane != 1 || !state.space.Current().RTL || state.paneDocs[0] != original || original.Editor.String() != "dirty saved content" || !original.Dirty() {
		t.Fatal("split import lost live document state")
	}
}

func TestNPPImportSessionEncodingConflictKeepsNativeFile(t *testing.T) {
	state := nppWriterModel(t)
	path := filepath.Join(t.TempDir(), "ascii.txt")
	if err := os.WriteFile(path, []byte("ASCII text"), 0600); err != nil {
		t.Fatal(err)
	}
	state.openDocumentPaths([]string{path})
	if err := session.Save(state.sessionPath, session.State{}); err != nil {
		t.Fatal(err)
	}
	original, _ := os.ReadFile(state.sessionPath)
	plan := &nppimport.Plan{Session: &session.NPPState{Main: []session.NPPFile{{Path: path, Encoding: 1252}}}}
	writer := newNPPImportWriter(state, plan)
	defer writer.close()
	result, err := nppimport.Apply(plan, writer, nppimport.ApplyOptions{})
	if err == nil || result.Failed != nppimport.Session {
		t.Fatalf("live encoding conflict accepted: %+v %v", result, err)
	}
	after, _ := os.ReadFile(state.sessionPath)
	if !bytes.Equal(after, original) {
		t.Fatal("encoding conflict changed native session")
	}
}

func TestNPPImportLockSerializesTargetSnapshots(t *testing.T) {
	state := nppWriterModel(t)
	firstPlan := &nppimport.Plan{UDLs: []syntax.UDL{{Name: "First"}}}
	secondPlan := &nppimport.Plan{UDLs: []syntax.UDL{{Name: "Second"}}}
	first := newNPPImportWriter(state, firstPlan)
	defer first.close()
	second := newNPPImportWriter(state, secondPlan)
	defer second.close()
	before, err := first.existing()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := second.existing(); !errors.Is(err, errNPPImportBusy) {
		t.Fatalf("parallel adapter acquired stale snapshot: %v", err)
	}
	if _, err := nppimport.Apply(firstPlan, first, nppimport.ApplyOptions{Existing: before}); err != nil {
		t.Fatal(err)
	}
	first.close()
	latest, err := second.existing()
	if err != nil || len(latest.UDLs) != 1 {
		t.Fatalf("lock release did not refresh target: %+v %v", latest, err)
	}
	if _, err := nppimport.Apply(secondPlan, second, nppimport.ApplyOptions{Existing: latest}); err != nil {
		t.Fatal(err)
	}
	loaded, err := syntax.LoadUDLs(state.udlPath)
	if err != nil || len(loaded) != 2 {
		t.Fatal("serialized imports lost data")
	}
}

func TestNPPImportSessionFolderConflictKeepsNativeFile(t *testing.T) {
	state := nppWriterModel(t)
	parent := t.TempDir()
	child := filepath.Join(parent, "child")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	canonical, _ := filepath.EvalSymlinks(child)
	state.folderRoots = []string{canonical}
	if err := session.Save(state.sessionPath, session.State{}); err != nil {
		t.Fatal(err)
	}
	original, _ := os.ReadFile(state.sessionPath)
	plan := &nppimport.Plan{Session: &session.NPPState{FileBrowserIncluded: true, FolderRoots: []session.NPPFolderRoot{{Path: parent}}}}
	writer := newNPPImportWriter(state, plan)
	defer writer.close()
	result, err := nppimport.Apply(plan, writer, nppimport.ApplyOptions{})
	if err == nil || result.Failed != nppimport.Session {
		t.Fatalf("live folder conflict accepted: %+v %v", result, err)
	}
	data, _ := os.ReadFile(state.sessionPath)
	if !bytes.Equal(data, original) {
		t.Fatal("folder conflict replaced native session")
	}
}

func TestNPPImportCaseOnlyOverwriteKeepsRunShortcut(t *testing.T) {
	state := nppWriterModel(t)
	state.namedRuns = []runcommand.Named{{Name: "Build", Template: "tool old"}}
	if err := runcommand.Save(state.runPath, state.namedRuns); err != nil {
		t.Fatal(err)
	}
	if err := state.shortcuts.Register(state.shortcutCatalog()); err != nil {
		t.Fatal(err)
	}
	chord := shortcuts.Chord{Modifiers: shortcuts.Primary | shortcuts.Alt, Key: "J"}
	if err := state.shortcuts.Set("run:Build", chord); err != nil {
		t.Fatal(err)
	}
	plan := &nppimport.Plan{RunCommands: []runcommand.Named{{Name: "build", Template: "tool new"}}}
	writer := newNPPImportWriter(state, plan)
	defer writer.close()
	existing, err := writer.existing()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := nppimport.Apply(plan, writer, nppimport.ApplyOptions{Existing: existing, Conflict: nppimport.ConflictOverwrite}); err != nil {
		t.Fatal(err)
	}
	if err := state.reloadNPPImport(writer); err != nil {
		t.Fatal(err)
	}
	registry, err := shortcuts.Load(state.shortcuts.Path(), state.shortcutCatalog())
	if err != nil || state.namedRuns[0].Name != "Build" || state.namedRuns[0].Template != "tool new" || registry.Lookup(chord) != "run:Build" {
		t.Fatalf("existing shortcut broken: %+v %v", state.namedRuns, err)
	}
}

func TestNPPImportPreservesDormantShortcutOverrides(t *testing.T) {
	state := nppWriterModel(t)
	path := state.shortcuts.Path()
	original := []byte(`{"version":1,"bindings":{"macro:Removed":{"modifiers":3,"key":"J"}}}`)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	plan := &nppimport.Plan{Shortcuts: []nppimport.ShortcutOverride{{CommandID: "Save", Chord: shortcuts.Chord{Modifiers: shortcuts.Primary, Key: "S"}}}}
	writer := newNPPImportWriter(state, plan)
	defer writer.close()
	existing, err := writer.existing()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := nppimport.Apply(plan, writer, nppimport.ApplyOptions{Existing: existing}); err != nil {
		t.Fatal(err)
	}
	if err := state.reloadNPPImport(writer); err != nil {
		t.Fatal(err)
	}
	overrides := state.shortcuts.Overrides()
	if overrides["macro:Removed"].Key != "J" || state.shortcuts.Lookup(overrides["macro:Removed"]) != "" {
		t.Fatal("dormant shortcut was lost or activated")
	}
}
