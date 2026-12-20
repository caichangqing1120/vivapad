package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"vivapad/internal/session"
	"vivapad/internal/sharepack"
)

func TestStartupLayoutSeparatesPortableStateAndRuntime(t *testing.T) {
	t.Setenv("VIVAPAD_CONFIG_DIR", "")
	base := filepath.Join(t.TempDir(), "VivaPad")
	layout, _, err := sharepack.PrepareLayout(base)
	if err != nil {
		t.Fatal(err)
	}
	state := newStartupModelLayout(nil, layout, layout.SessionFile(), false)

	checks := map[string][2]string{
		"session":        {state.sessionPath, layout.SessionFile()},
		"session drafts": {state.sessionDraftsPath, layout.SessionDraftsFile()},
		"recovery":       {state.recoveryPath, layout.RecoveryFile()},
		"recent":         {state.recentPath, layout.RecentFile()},
		"closed":         {state.closedPath, layout.ClosedFile()},
		"draft trash":    {state.draftTrashPath, layout.DraftTrashFile()},
		"local state":    {state.localStatePath, layout.LocalStateFile()},
		"settings":       {state.preferencesPath, layout.SettingsFile()},
		"udl":            {state.udlPath, layout.UDLFile()},
		"projects":       {state.projectsPath, layout.ProjectsFile()},
		"macro":          {state.macroPath, layout.MacroFile()},
		"named macros":   {state.namedMacroPath, layout.NamedMacrosFile()},
		"run commands":   {state.runPath, layout.RunFile()},
		"snippets":       {state.snippetsStorePath(), layout.SnippetsFile()},
		"custom themes":  {state.customThemesPath(), layout.CustomThemesFile()},
		"log rule sets":  {state.logRuleSetsPath(), layout.LogRuleSetsFile()},
		"language packs": {state.langPacksDir(), layout.LangPacksDir()},
		"crash reports":  {state.crashDir(), layout.CrashesDir()},
		"large recovery": {state.largeRecoveryDir(), layout.LargeRecoveryDir()},
		"extensions dir": {state.ensureExtensions().extDir, layout.ExtensionsDir()},
	}
	for name, pair := range checks {
		if pair[0] != pair[1] {
			t.Fatalf("%s path = %q, want %q", name, pair[0], pair[1])
		}
	}

	if rel, err := filepath.Rel(layout.SettingsDir, layout.ExtensionGrantsFile()); err != nil || (!strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel)) {
		t.Fatalf("extension grants %q are inside portable settings %q", layout.ExtensionGrantsFile(), layout.SettingsDir)
	}
	if filepath.Dir(layout.ExtensionGrantsFile()) != layout.StateDir {
		t.Fatalf("extension grants dir = %q, want state dir %q", filepath.Dir(layout.ExtensionGrantsFile()), layout.StateDir)
	}
	endpoint := singleInstanceEndpoint(layout.RuntimeDir)
	if endpoint == "" {
		t.Fatal("single-instance endpoint is empty")
	}
	if runtime.GOOS == "windows" || len(filepath.Join(layout.RuntimeDir, "vp.sock")) <= 96 {
		if filepath.Dir(endpoint) != layout.RuntimeDir {
			t.Fatalf("endpoint %q is not inside runtime dir %q", endpoint, layout.RuntimeDir)
		}
	}
}

func TestStartupMigratesLegacySessionIntoStateDirectory(t *testing.T) {
	t.Setenv("VIVAPAD_CONFIG_DIR", "")
	base := filepath.Join(t.TempDir(), "VivaPad")
	legacySession := filepath.Join(base, "session.json")
	if err := session.Save(legacySession, session.State{}); err != nil {
		t.Fatal(err)
	}
	layout, report, err := sharepack.PrepareLayout(base)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(layout.SessionFile()); err != nil {
		t.Fatalf("session was not migrated to the state directory: %v", err)
	}
	if _, err := os.Stat(legacySession); err != nil {
		t.Fatalf("legacy session removed: %v", err)
	}
	if _, err := os.Stat(report.Marker); err != nil {
		t.Fatalf("migration marker missing: %v", err)
	}
	state := newStartupModelLayout(nil, layout, layout.SessionFile(), false)
	if state.sessionPath != layout.SessionFile() || state.preferencesPath != layout.SettingsFile() {
		t.Fatalf("model paths = session=%q settings=%q", state.sessionPath, state.preferencesPath)
	}
}

func TestLegacySessionDirectoryKeepsFlatLayout(t *testing.T) {
	dir := t.TempDir()
	state := newStartupModel(nil, filepath.Join(dir, "session.json"))
	if state.preferencesPath != filepath.Join(dir, "settings.json") ||
		state.recentPath != filepath.Join(dir, "recent.json") ||
		state.sessionPath != filepath.Join(dir, "session.json") {
		t.Fatalf("legacy paths changed: settings=%q recent=%q session=%q", state.preferencesPath, state.recentPath, state.sessionPath)
	}
	if state.ensureExtensions().extDir != filepath.Join(dir, "extensions") {
		t.Fatalf("legacy extensions dir = %q", state.ensureExtensions().extDir)
	}
	if got := state.syncConfigFolderDir(); got != dir {
		t.Fatalf("legacy sync folder dir = %q, want %q", got, dir)
	}
}

func TestSyncConfigFolderDirReportsSettingsDir(t *testing.T) {
	t.Setenv("VIVAPAD_CONFIG_DIR", "")
	dir := t.TempDir()

	t.Run("three-layer layout", func(t *testing.T) {
		base := filepath.Join(dir, "VivaPad")
		layout := sharepack.ResolvePaths(base)
		if layout.SettingsDir == "" || layout.SettingsDir == layout.StateDir {
			t.Fatalf("layout does not separate settings and state: %+v", layout)
		}
		state := newStartupModelLayout(nil, layout, layout.SessionFile(), false)
		if got := state.syncConfigFolderDir(); got != layout.SettingsDir {
			t.Fatalf("sync folder dir = %q, want settings dir %q", got, layout.SettingsDir)
		}
	})

	t.Run("custom sync directory", func(t *testing.T) {
		base := filepath.Join(dir, "custom-default")
		syncDir := filepath.Join(dir, "iCloud", "VivaPad")
		if err := sharepack.SetSyncConfigDir(base, syncDir); err != nil {
			t.Fatalf("SetSyncConfigDir: %v", err)
		}
		layout := sharepack.ResolvePaths(base)
		if layout.SettingsDir != syncDir {
			t.Fatalf("settings dir = %q, want custom sync dir %q", layout.SettingsDir, syncDir)
		}
		if layout.SettingsDir == layout.StateDir {
			t.Fatalf("layout does not separate settings and state: %+v", layout)
		}
		state := newStartupModelLayout(nil, layout, layout.SessionFile(), false)
		if got := state.syncConfigFolderDir(); got != syncDir {
			t.Fatalf("sync folder dir = %q, want custom sync dir %q", got, syncDir)
		}
		if got := state.syncConfigFolderDir(); got == layout.StateDir {
			t.Fatalf("sync folder dir = %q, must not be state dir", got)
		}
	})
}
