package sharepack

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"vivapad/internal/document"
	"vivapad/internal/preferences"
	"vivapad/internal/privatejson"
	"vivapad/internal/projects"
	"vivapad/internal/recent"
	"vivapad/internal/syntax"
)

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func helperCommand(testName string) *exec.Cmd {
	return exec.Command(os.Args[0], "-test.run=^"+testName+"$")
}

func TestPrepareLayoutSeparatesAndMigratesLegacyDirectory(t *testing.T) {
	base := filepath.Join(t.TempDir(), "VivaPad")
	t.Setenv("VIVAPAD_CONFIG_DIR", "")
	paths := ResolvePaths(base)
	if paths.SettingsDir == paths.StateDir || paths.SettingsDir == paths.RuntimeDir || paths.StateDir == paths.RuntimeDir {
		t.Fatalf("layers overlap: %+v", paths)
	}

	// Simulate an old single-directory installation.
	writeTestFile(t, filepath.Join(paths.SettingsDir, "settings.json"), `{"version":12}`)
	writeTestFile(t, filepath.Join(paths.SettingsDir, "session.json"), `{"version":13}`)
	writeTestFile(t, filepath.Join(paths.SettingsDir, "extension-grants.json"), `[]`)
	writeTestFile(t, filepath.Join(paths.SettingsDir, "history", "bucket", "index.json"), `[]`)
	writeTestFile(t, filepath.Join(paths.SettingsDir, "crashes", "report.json"), `{}`)
	writeTestFile(t, filepath.Join(paths.SettingsDir, "updates", "staged.bin"), `cache`)
	// A stale socket must not be copied into the runtime directory.
	writeTestFile(t, filepath.Join(paths.SettingsDir, "vp.sock"), `socket`)

	resolved, report, err := PrepareLayout(base)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.SettingsDir != paths.SettingsDir {
		t.Fatalf("settings dir = %q", resolved.SettingsDir)
	}
	for _, name := range []string{"session.json", "extension-grants.json", "history/bucket/index.json"} {
		dest := filepath.Join(resolved.StateDir, filepath.FromSlash(name))
		if _, err := os.Stat(dest); err != nil {
			t.Fatalf("state file %s not migrated: %v", name, err)
		}
		source := filepath.Join(resolved.SettingsDir, filepath.FromSlash(name))
		if _, err := os.Stat(source); err != nil {
			t.Fatalf("legacy source %s removed: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(resolved.RuntimeDir, "crashes", "report.json")); err != nil {
		t.Fatalf("crash log not migrated: %v", err)
	}
	if _, err := os.Stat(filepath.Join(resolved.RuntimeDir, "updates", "staged.bin")); err != nil {
		t.Fatalf("update cache not migrated: %v", err)
	}
	if _, err := os.Stat(filepath.Join(resolved.RuntimeDir, "vp.sock")); !os.IsNotExist(err) {
		t.Fatalf("stale socket was copied into runtime dir: %v", err)
	}
	if _, err := os.Stat(report.Marker); err != nil {
		t.Fatalf("completion marker missing: %v", err)
	}
	// Old directory is retained byte for byte.
	for _, name := range []string{"settings.json", "session.json", "extension-grants.json", "vp.sock"} {
		if _, err := os.Stat(filepath.Join(paths.SettingsDir, name)); err != nil {
			t.Fatalf("legacy file %s was deleted: %v", name, err)
		}
	}

	// Re-entering the migration is a no-op that preserves the marker.
	markerBefore, err := os.ReadFile(report.Marker)
	if err != nil {
		t.Fatal(err)
	}
	_, second, err := PrepareLayout(base)
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Copied) != 0 {
		t.Fatalf("re-entered migration copied files again: %+v", second.Copied)
	}
	markerAfter, err := os.ReadFile(report.Marker)
	if err != nil || string(markerAfter) != string(markerBefore) {
		t.Fatalf("marker changed on re-entry: %v", err)
	}
}

func TestMigrationPreservesExistingTargetAndRecoversFromInterruption(t *testing.T) {
	base := filepath.Join(t.TempDir(), "VivaPad")
	t.Setenv("VIVAPAD_CONFIG_DIR", "")
	paths := ResolvePaths(base)
	writeTestFile(t, filepath.Join(paths.SettingsDir, "session.json"), `legacy session`)
	writeTestFile(t, filepath.Join(paths.SettingsDir, "recent.json"), `legacy recent`)
	// Target already has newer data: migration must not overwrite it.
	writeTestFile(t, paths.SessionFile(), `new session`)
	// Simulate interruption after copying one file but before writing marker.
	writeTestFile(t, paths.RecentFile(), `legacy recent`)

	_, report, err := PrepareLayout(base)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(paths.SessionFile()); string(got) != `new session` {
		t.Fatalf("existing target overwritten: %q", got)
	}
	if got, _ := os.ReadFile(paths.RecentFile()); string(got) != `legacy recent` {
		t.Fatalf("interrupted copy not recovered: %q", got)
	}
	if _, err := os.Stat(report.Marker); err != nil {
		t.Fatalf("marker missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(paths.SettingsDir, "session.json")); err != nil {
		t.Fatalf("legacy file removed: %v", err)
	}
	// A second run after deleting the marker remains safe and idempotent.
	if err := os.Remove(report.Marker); err != nil {
		t.Fatal(err)
	}
	if _, _, err := PrepareLayout(base); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(paths.SessionFile()); string(got) != `new session` {
		t.Fatalf("target changed on re-entry: %q", got)
	}
}

func TestMigrationDoesNotResurrectClearedTargets(t *testing.T) {
	base := filepath.Join(t.TempDir(), "VivaPad")
	t.Setenv("VIVAPAD_CONFIG_DIR", "")
	paths := ResolvePaths(base)
	legacyFiles := []string{"recent.json", "closed.json", "recovery.json", "local-state.json"}
	for _, name := range legacyFiles {
		writeTestFile(t, filepath.Join(paths.SettingsDir, name), `{"version":1}`)
	}
	writeTestFile(t, filepath.Join(paths.SettingsDir, "history", "bucket", "index.json"), `[]`)
	writeTestFile(t, filepath.Join(paths.SettingsDir, "large-recovery", "tabs", "one.json"), `{}`)
	writeTestFile(t, filepath.Join(paths.SettingsDir, "crashes", "report.json"), `{}`)
	writeTestFile(t, filepath.Join(paths.SettingsDir, "updates", "staged.bin"), `cache`)

	if _, _, err := PrepareLayout(base); err != nil {
		t.Fatal(err)
	}
	// Simulate user clears after the first completed migration.
	if err := recent.Clear(paths.RecentFile()); err != nil {
		t.Fatal(err)
	}
	if err := recent.Clear(paths.ClosedFile()); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(paths.RecoveryFile()); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(paths.LocalStateFile()); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{paths.LocalHistoryDir(), paths.LargeRecoveryDir(), paths.CrashesDir(), paths.UpdatesDir()} {
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
	}

	_, second, err := PrepareLayout(base)
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Copied) != 0 {
		t.Fatalf("second migration resurrected cleared targets: %+v", second.Copied)
	}
	for _, target := range []string{
		paths.RecentFile(),
		paths.ClosedFile(),
		paths.RecoveryFile(),
		paths.LocalStateFile(),
		paths.LocalHistoryDir(),
		paths.LargeRecoveryDir(),
		paths.CrashesDir(),
		paths.UpdatesDir(),
	} {
		if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("cleared target resurrected: %s (%v)", target, err)
		}
	}
	for _, name := range append(legacyFiles, "history/bucket/index.json", "large-recovery/tabs/one.json", "crashes/report.json", "updates/staged.bin") {
		if _, err := os.Stat(filepath.Join(paths.SettingsDir, filepath.FromSlash(name))); err != nil {
			t.Fatalf("legacy source %s removed: %v", name, err)
		}
	}
}

func TestMigrationRecoversTargetMissingFromPartialMarker(t *testing.T) {
	base := filepath.Join(t.TempDir(), "VivaPad")
	t.Setenv("VIVAPAD_CONFIG_DIR", "")
	paths := ResolvePaths(base)
	writeTestFile(t, filepath.Join(paths.SettingsDir, "session.json"), `legacy session`)
	writeTestFile(t, filepath.Join(paths.SettingsDir, "recovery.json"), `legacy recovery`)
	// An interrupted run copied session.json and recorded it, then stopped
	// before copying recovery.json or writing the final marker.
	writeTestFile(t, paths.SessionFile(), `legacy session`)
	digest, size, err := hashRegularFile(paths.SessionFile())
	if err != nil {
		t.Fatal(err)
	}
	marker := migrationMarker{Version: MigrationVersion, Entries: map[string]migrationRecord{
		paths.SessionFile(): {Source: filepath.Join(paths.SettingsDir, "session.json"), SHA256: digest, Size: size},
	}}
	if err := privatejson.WithLock(paths.MigrationMarkerFile(), func() error {
		return writeMigrationMarker(paths.MigrationMarkerFile(), marker)
	}); err != nil {
		t.Fatal(err)
	}

	_, report, err := PrepareLayout(base)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(paths.RecoveryFile()); string(got) != `legacy recovery` {
		t.Fatalf("unrecorded target not recovered: %q (copied=%v)", got, report.Copied)
	}
	if got, _ := os.ReadFile(paths.SessionFile()); string(got) != `legacy session` {
		t.Fatalf("recorded target overwritten: %q", got)
	}
	// Once the recovery copy is recorded, clearing it must stay cleared.
	if err := os.Remove(paths.RecoveryFile()); err != nil {
		t.Fatal(err)
	}
	_, third, err := PrepareLayout(base)
	if err != nil {
		t.Fatal(err)
	}
	if len(third.Copied) != 0 {
		t.Fatalf("completed recovery copied again: %+v", third.Copied)
	}
	if _, err := os.Stat(paths.RecoveryFile()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cleared recovery target resurrected: %v", err)
	}
}

func TestPortableSettingsWritesLeaveNoLockFilesInSyncDirectory(t *testing.T) {
	syncDir := filepath.Join(t.TempDir(), "iCloud", "VivaPad")
	t.Setenv("VIVAPAD_CONFIG_DIR", syncDir)
	localBase := filepath.Join(t.TempDir(), "VivaPad")
	paths := ResolvePaths(localBase)
	if paths.LockDir() == "" {
		t.Fatalf("lock directory unavailable: %+v", paths)
	}
	// Mirror native startup: advisory locks live in the machine-local state
	// directory, not next to synced settings.
	privatejson.SetLockDir(paths.LockDir())
	t.Cleanup(func() { privatejson.SetLockDir("") })

	if err := preferences.Save(paths.SettingsFile(), preferences.Default()); err != nil {
		t.Fatal(err)
	}
	base, err := preferences.Load(paths.SettingsFile())
	if err != nil {
		t.Fatal(err)
	}
	current := base
	current.Wrap = true
	if err := preferences.SaveMerged(paths.SettingsFile(), base, current); err != nil {
		t.Fatal(err)
	}
	if err := syntax.SaveUDLs(paths.UDLFile(), []syntax.UDL{{Name: "demo", Extensions: []string{"demo"}}}); err != nil {
		t.Fatal(err)
	}
	if err := projects.Save(paths.ProjectsFile(), []projects.Group{{Name: "demo"}}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := PrepareLayout(localBase); err != nil {
		t.Fatal(err)
	}

	err = filepath.WalkDir(paths.SettingsDir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".lock") {
			t.Fatalf("lock file written into sync directory: %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(paths.LockDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Fatal("no lock files created in machine-local lock directory")
	}
}

func TestResolvePathsKeepsMachineStateOutsideSyncDirectory(t *testing.T) {
	localBase := filepath.Join(t.TempDir(), "VivaPad")
	syncDir := filepath.Join(t.TempDir(), "iCloud", "VivaPad")
	t.Setenv("VIVAPAD_CONFIG_DIR", syncDir)
	paths := ResolvePaths(localBase)
	if paths.SettingsDir != syncDir {
		t.Fatalf("settings dir = %q, want sync dir %q", paths.SettingsDir, syncDir)
	}
	for name, dir := range map[string]string{"state": paths.StateDir, "runtime": paths.RuntimeDir} {
		if dir == "" {
			t.Fatalf("%s dir is empty", name)
		}
		rel, err := filepath.Rel(syncDir, dir)
		if err != nil {
			t.Fatalf("%s dir %q is not comparable to sync dir: %v", name, dir, err)
		}
		if rel == "." || (!strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel)) {
			t.Fatalf("%s dir %q is inside the sync directory", name, dir)
		}
	}
	for name, file := range map[string]string{
		"extension grants": paths.ExtensionGrantsFile(),
		"session":          paths.SessionFile(),
		"draft trash":      paths.DraftTrashFile(),
		"local state":      paths.LocalStateFile(),
	} {
		rel, err := filepath.Rel(paths.StateDir, file)
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			t.Fatalf("%s %q is not inside the state dir: %v", name, file, err)
		}
	}
}

func TestResolvePathsWithoutLocalBaseKeepsStateOutsideSyncDirectory(t *testing.T) {
	syncDir := filepath.Join(t.TempDir(), "iCloud", "VivaPad")
	t.Setenv("VIVAPAD_CONFIG_DIR", syncDir)
	// defaultBase is empty when os.UserConfigDir fails. State and runtime must
	// still not fall back to the synced settings directory.
	paths := ResolvePaths("")
	if paths.SettingsDir != syncDir {
		t.Fatalf("settings dir = %q, want sync dir %q", paths.SettingsDir, syncDir)
	}
	if paths.StateDir == "" || paths.RuntimeDir == "" {
		t.Fatalf("machine-local dirs unavailable: %+v", paths)
	}
	for name, dir := range map[string]string{"state": paths.StateDir, "runtime": paths.RuntimeDir} {
		if dir == paths.SettingsDir {
			t.Fatalf("%s dir reuses the sync directory %q", name, dir)
		}
		rel, err := filepath.Rel(syncDir, dir)
		if err != nil {
			t.Fatalf("%s dir %q is not comparable to sync dir: %v", name, dir, err)
		}
		if rel == "." || (!strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel)) {
			t.Fatalf("%s dir %q is inside the sync directory", name, dir)
		}
	}
	for name, file := range map[string]string{
		"session":          paths.SessionFile(),
		"recent":           paths.RecentFile(),
		"draft trash":      paths.DraftTrashFile(),
		"extension grants": paths.ExtensionGrantsFile(),
	} {
		rel, err := filepath.Rel(syncDir, file)
		if err != nil || rel == "." || (!strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel)) {
			t.Fatalf("%s file %q is inside the sync directory: %v", name, file, err)
		}
	}
}

func migrationHelperCommand(testName string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], "-test.run=^"+testName+"$")
	cmd.Env = append(os.Environ(), "VIVAPAD_MIGRATION_BASE="+os.Getenv("VIVAPAD_MIGRATION_BASE"))
	return cmd
}

func TestMultiProcessMigrationIsIdempotent(t *testing.T) {
	base := os.Getenv("VIVAPAD_MIGRATION_BASE")
	if base != "" {
		if _, _, err := PrepareLayout(base); err != nil {
			t.Fatal(err)
		}
		return
	}
	root := t.TempDir()
	base = filepath.Join(root, "VivaPad")
	t.Setenv("VIVAPAD_CONFIG_DIR", "")
	paths := ResolvePaths(base)
	writeTestFile(t, filepath.Join(paths.SettingsDir, "session.json"), `{"version":13}`)
	writeTestFile(t, filepath.Join(paths.SettingsDir, "recent.json"), `{"version":1,"entries":[]}`)
	writeTestFile(t, filepath.Join(paths.SettingsDir, "extension-grants.json"), `[]`)
	writeTestFile(t, filepath.Join(paths.SettingsDir, "history", "bucket", "index.json"), `[]`)

	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for index := 0; index < 4; index++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cmd := migrationHelperCommand("TestMultiProcessMigrationIsIdempotent")
			cmd.Env = append(cmd.Env, "VIVAPAD_MIGRATION_BASE="+base)
			if output, err := cmd.CombinedOutput(); err != nil {
				errs <- fmt.Errorf("%v: %s", err, output)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}

	for _, name := range []string{"session.json", "recent.json", "extension-grants.json", "history/bucket/index.json"} {
		dest := filepath.Join(paths.StateDir, filepath.FromSlash(name))
		if _, err := os.Stat(dest); err != nil {
			t.Fatalf("migrated file %s missing: %v", name, err)
		}
		if _, err := os.Stat(filepath.Join(paths.SettingsDir, filepath.FromSlash(name))); err != nil {
			t.Fatalf("legacy file %s removed: %v", name, err)
		}
	}
	if _, err := os.Stat(paths.MigrationMarkerFile()); err != nil {
		t.Fatalf("migration marker missing: %v", err)
	}
	entries, err := os.ReadDir(paths.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".vivapad-migrate-") {
			t.Fatalf("interrupted migration temp file left behind: %s", entry.Name())
		}
	}
}

func TestMultiProcessRecentMergeAndPaths(t *testing.T) {
	dir := os.Getenv("VIVAPAD_RECENT_DIR")
	if os.Getenv("VIVAPAD_RECENT_HELPER") != "" {
		recentPath := filepath.Join(dir, "recent.json")
		entry := recent.Entry{Path: filepath.Join(dir, os.Getenv("VIVAPAD_RECENT_HELPER")+".txt"), Encoding: document.UTF8}
		if _, err := recent.Record(recentPath, entry); err != nil {
			t.Fatal(err)
		}
		return
	}
	dir = t.TempDir()
	recentPath := filepath.Join(dir, "recent.json")
	const workers = 6
	done := make(chan error, workers)
	for index := 0; index < workers; index++ {
		name := string(rune('a' + index))
		go func(name string) {
			cmd := helperCommand("TestMultiProcessRecentMergeAndPaths")
			cmd.Env = append(os.Environ(), "VIVAPAD_RECENT_DIR="+dir, "VIVAPAD_RECENT_HELPER="+name)
			done <- cmd.Run()
		}(name)
	}
	for index := 0; index < workers; index++ {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	entries, err := recent.Load(recentPath)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, entry := range entries {
		seen[filepath.Base(entry.Path)] = true
	}
	if len(entries) != workers || len(seen) != workers {
		t.Fatalf("recent entries lost under concurrency: %+v", entries)
	}
}

func TestStabilityMigrationMarkerNotRewrittenOnLocalChange(t *testing.T) {
	t.Setenv("VIVAPAD_CONFIG_DIR", "")
	base := filepath.Join(t.TempDir(), "VivaPad")
	writeTestFile(t, filepath.Join(base, "history", "old"), "original")
	layout, report, err := PrepareLayout(base)
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(report.Marker)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(layout.LocalHistoryDir(), "old"), "changed locally")
	if _, _, err := PrepareLayout(base); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(report.Marker)
	if err != nil || string(before) != string(after) {
		t.Fatal("already migrated file was hashed again")
	}
}
