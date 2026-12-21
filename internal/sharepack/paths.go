package sharepack

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"vivapad/internal/privatejson"
)

// MigrationVersion identifies the three-directory layout migration.
const MigrationVersion = 2

// Paths separates portable settings from machine-local state and runtime files.
type Paths struct {
	// SettingsDir holds portable, sync-friendly configuration (settings,
	// custom themes, snippets, log rule sets, shortcuts, macros, UDLs).
	SettingsDir string
	// StateDir holds machine-local state (session, drafts, recovery, recent
	// files, closed history, local history, draft trash, extension grants).
	StateDir string
	// RuntimeDir holds machine-local runtime and cache data (single-instance
	// endpoint, update cache, crash reports).
	RuntimeDir string
}

func join(dir, name string) string {
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, name)
}

// FlatPaths returns a single-directory layout. Embedders and tests that own a
// single session directory keep their previous behaviour; the native app uses
// ResolvePaths/PrepareLayout so state and runtime files never land in a sync
// directory.
func FlatPaths(dir string) Paths {
	if strings.TrimSpace(dir) == "" {
		return Paths{}
	}
	clean := filepath.Clean(dir)
	return Paths{SettingsDir: clean, StateDir: clean, RuntimeDir: clean}
}

func (p Paths) SettingsFile() string        { return join(p.SettingsDir, "settings.json") }
func (p Paths) CustomThemesFile() string    { return join(p.SettingsDir, "custom-themes.json") }
func (p Paths) SnippetsFile() string        { return join(p.SettingsDir, "snippets.json") }
func (p Paths) LogRuleSetsFile() string     { return join(p.SettingsDir, "log-rulesets.json") }
func (p Paths) UDLFile() string             { return join(p.SettingsDir, "udl.json") }
func (p Paths) LangPacksDir() string        { return join(p.SettingsDir, "langpacks") }
func (p Paths) ProjectsFile() string        { return join(p.SettingsDir, "projects.json") }
func (p Paths) MacroFile() string           { return join(p.SettingsDir, "macro.json") }
func (p Paths) NamedMacrosFile() string     { return join(p.SettingsDir, "named-macros.json") }
func (p Paths) RunFile() string             { return join(p.SettingsDir, "run.json") }
func (p Paths) ShortcutsFile() string       { return join(p.SettingsDir, "shortcuts.json") }
func (p Paths) ExtensionsDir() string       { return join(p.SettingsDir, "extensions") }
func (p Paths) SessionFile() string         { return join(p.StateDir, "session.json") }
func (p Paths) SessionDraftsFile() string   { return join(p.StateDir, "session-drafts.json") }
func (p Paths) RecoveryFile() string        { return join(p.StateDir, "recovery.json") }
func (p Paths) RecentFile() string          { return join(p.StateDir, "recent.json") }
func (p Paths) ClosedFile() string          { return join(p.StateDir, "closed.json") }
func (p Paths) DraftTrashFile() string      { return join(p.StateDir, "draft_trash.json") }
func (p Paths) LocalStateFile() string      { return join(p.StateDir, "local-state.json") }
func (p Paths) ExtensionGrantsFile() string { return join(p.StateDir, "extension-grants.json") }
func (p Paths) LocalHistoryDir() string     { return join(p.StateDir, "history") }
func (p Paths) LargeRecoveryDir() string    { return join(p.StateDir, "large-recovery") }
func (p Paths) CrashesDir() string          { return join(p.RuntimeDir, "crashes") }
func (p Paths) UpdatesDir() string          { return join(p.RuntimeDir, "updates") }
func (p Paths) LockDir() string             { return join(p.StateDir, "locks") }
func (p Paths) MigrationMarkerFile() string { return join(p.StateDir, ".migration-v2.json") }

// DefaultBaseDir returns the default local VivaPad configuration base.
func DefaultBaseDir() string {
	root, err := os.UserConfigDir()
	if err != nil || strings.TrimSpace(root) == "" {
		return ""
	}
	return filepath.Join(root, "VivaPad")
}

// ResolvePaths resolves the three-directory layout from defaultBase. Portable
// settings follow VIVAPAD_CONFIG_DIR / sync-pointer.json; state and runtime
// stay machine-local and are never placed in the sync directory.
func ResolvePaths(defaultBase string) Paths {
	paths := Paths{SettingsDir: ResolveConfigDir(defaultBase)}
	base := strings.TrimSpace(defaultBase)
	if base == "" {
		// os.UserConfigDir failed, but VIVAPAD_CONFIG_DIR may still name a
		// possibly synced settings directory. Machine-local data needs an
		// independent root; never fall back to SettingsDir.
		if paths.SettingsDir == "" {
			return paths
		}
		if base = fallbackLocalBase(paths.SettingsDir); base == "" {
			// No machine-local location can be proven separate from the sync
			// directory. Fail safe instead of writing state into it.
			return paths
		}
	}
	clean := filepath.Clean(base)
	parent, name := filepath.Dir(clean), filepath.Base(clean)
	stateDir := filepath.Join(parent, name+"-state")
	runtimeDir := filepath.Join(parent, name+"-runtime")
	if pathWithin(stateDir, paths.SettingsDir) || pathWithin(runtimeDir, paths.SettingsDir) {
		return paths
	}
	paths.StateDir = stateDir
	paths.RuntimeDir = runtimeDir
	return paths
}

// fallbackLocalBase returns an OS-provided machine-local base whose derived
// state and runtime directories are outside settingsDir, or "" when none is
// available. It is used only when the default configuration directory is
// unavailable but a settings directory was supplied.
func fallbackLocalBase(settingsDir string) string {
	var candidates []string
	if root, err := os.UserConfigDir(); err == nil && strings.TrimSpace(root) != "" {
		candidates = append(candidates, filepath.Join(root, "VivaPad"))
	}
	if root, err := os.UserCacheDir(); err == nil && strings.TrimSpace(root) != "" {
		candidates = append(candidates, filepath.Join(root, "VivaPad"))
	}
	if root, err := os.UserHomeDir(); err == nil && strings.TrimSpace(root) != "" {
		candidates = append(candidates, filepath.Join(root, ".vivapad"))
	}
	for _, candidate := range candidates {
		parent, name := filepath.Dir(candidate), filepath.Base(candidate)
		if pathWithin(filepath.Join(parent, name+"-state"), settingsDir) ||
			pathWithin(filepath.Join(parent, name+"-runtime"), settingsDir) {
			continue
		}
		return candidate
	}
	return ""
}

// pathWithin reports whether child is parent or lies inside parent's tree.
// Uncomparable paths (different volumes) are outside by definition.
func pathWithin(child, parent string) bool {
	if child == "" || parent == "" {
		return false
	}
	rel, err := filepath.Rel(filepath.Clean(parent), filepath.Clean(child))
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// LegacyRuntimeDir returns a deterministic runtime directory outside a legacy
// state/settings directory so vp.sock, update caches, and crashes never land in
// a user sync folder.
func LegacyRuntimeDir(stateDir string) string {
	if strings.TrimSpace(stateDir) == "" {
		return ""
	}
	absolute, err := filepath.Abs(stateDir)
	if err != nil {
		absolute = filepath.Clean(stateDir)
	}
	sum := sha256.Sum256([]byte(filepath.Clean(absolute)))
	return filepath.Join(filepath.Dir(filepath.Clean(absolute)), ".vivapad-runtime-"+hex.EncodeToString(sum[:6]))
}

// MigrationReport summarizes an idempotent legacy layout migration.
type MigrationReport struct {
	Copied   []string
	Existing []string
	Skipped  []string
	Marker   string
}

type migrationRecord struct {
	Source string `json:"source"`
	SHA256 string `json:"sha256,omitempty"`
	Size   int64  `json:"size,omitempty"`
}

type migrationMarker struct {
	Version int                        `json:"version"`
	Entries map[string]migrationRecord `json:"entries"`
}

var legacyStateFiles = []string{
	"session.json",
	"session-drafts.json",
	"recovery.json",
	"recent.json",
	"closed.json",
	"draft_trash.json",
	"extension-grants.json",
	"local-state.json",
}

var legacyStateDirs = []string{"history", "large-recovery", "tabs"}
var legacyRuntimeDirs = []string{"crashes", "updates"}

// PrepareLayout resolves paths for defaultBase and performs the idempotent
// legacy migration from the old single-directory layout.
func PrepareLayout(defaultBase string) (Paths, MigrationReport, error) {
	paths := ResolvePaths(defaultBase)
	var roots []string
	if paths.SettingsDir != "" {
		roots = append(roots, paths.SettingsDir)
	}
	if defaultBase != "" && filepath.Clean(defaultBase) != filepath.Clean(paths.SettingsDir) {
		roots = append(roots, defaultBase)
	}
	report, err := MigrateLegacy(paths, roots)
	return paths, report, err
}

// MigrateLegacy copies legacy state and runtime files into paths without
// deleting or modifying any old file. Copies are verified by SHA-256 and a
// completion marker is written last, so interrupted runs can be re-entered.
func MigrateLegacy(paths Paths, legacyRoots []string) (MigrationReport, error) {
	var report MigrationReport
	if paths.StateDir == "" {
		return report, errors.New("state directory unavailable")
	}
	report.Marker = paths.MigrationMarkerFile()
	err := privatejson.WithLock(report.Marker, func() error {
		marker := loadMigrationMarker(report.Marker)
		changed := false
		record := func(dest, source, digest string, size int64) {
			marker.Entries[dest] = migrationRecord{Source: source, SHA256: digest, Size: size}
			changed = true
		}
		for _, root := range legacyRoots {
			if root == "" {
				continue
			}
			for _, name := range legacyStateFiles {
				source := filepath.Join(root, name)
				dest := filepath.Join(paths.StateDir, name)
				if done, err := migrateFile(source, dest, marker, record, &report); err != nil {
					return err
				} else if done {
					changed = true
				}
			}
			for _, name := range legacyStateDirs {
				source := filepath.Join(root, name)
				dest := filepath.Join(paths.StateDir, name)
				if changedDir, err := migrateDir(source, dest, marker, record, &report); err != nil {
					return err
				} else if changedDir {
					changed = true
				}
			}
			if paths.RuntimeDir != "" {
				for _, name := range legacyRuntimeDirs {
					source := filepath.Join(root, name)
					dest := filepath.Join(paths.RuntimeDir, name)
					if changedDir, err := migrateDir(source, dest, marker, record, &report); err != nil {
						return err
					} else if changedDir {
						changed = true
					}
				}
			}
		}
		if changed || len(marker.Entries) == 0 {
			marker.Version = MigrationVersion
			return writeMigrationMarker(report.Marker, marker)
		}
		return nil
	})
	return report, err
}

func loadMigrationMarker(path string) migrationMarker {
	marker := migrationMarker{Version: MigrationVersion, Entries: make(map[string]migrationRecord)}
	raw, err := privatejson.ReadRegularFile(path, 4<<20)
	if err != nil {
		return marker
	}
	var stored migrationMarker
	if json.Unmarshal(raw, &stored) != nil || stored.Version > MigrationVersion {
		return marker
	}
	if stored.Entries != nil {
		marker.Entries = stored.Entries
	}
	return marker
}

func writeMigrationMarker(path string, marker migrationMarker) error {
	if marker.Entries == nil {
		marker.Entries = make(map[string]migrationRecord)
	}
	data, err := json.MarshalIndent(marker, "", "  ")
	if err != nil {
		return err
	}
	return privatejson.WriteAtomicLocked(path, append(data, '\n'))
}

func migrateFile(source, dest string, marker migrationMarker, record func(string, string, string, int64), report *MigrationReport) (bool, error) {
	info, err := os.Lstat(source)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		report.Skipped = append(report.Skipped, source)
		return false, nil
	}
	if destInfo, err := os.Lstat(dest); err == nil {
		if !destInfo.Mode().IsRegular() {
			return false, fmt.Errorf("migration destination is not a regular file: %s", dest)
		}
		// A completed destination is owned by the local installation. It
		// may have changed since import; migration never replaces or re-hashes it.
		if _, ok := marker.Entries[dest]; ok {
			report.Existing = append(report.Existing, dest)
			return false, nil
		}
		digest, size, err := hashRegularFile(dest)
		if err != nil {
			return false, err
		}
		record(dest, source, digest, size)
		report.Existing = append(report.Existing, dest)
		return true, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if _, migrated := marker.Entries[dest]; migrated {
		// A completed migration already imported this destination and the
		// file was removed afterwards by the application or the user. Keep
		// the deletion instead of restoring the retained legacy copy.
		report.Skipped = append(report.Skipped, source)
		return false, nil
	}
	digest, size, err := copyRegularFile(source, dest)
	if err != nil {
		return false, err
	}
	verified, verifiedSize, err := hashRegularFile(dest)
	if err != nil {
		return false, err
	}
	if verified != digest || verifiedSize != size {
		return false, fmt.Errorf("migration verification failed for %s", dest)
	}
	record(dest, source, verified, verifiedSize)
	report.Copied = append(report.Copied, dest)
	return true, nil
}

func migrateDir(source, dest string, marker migrationMarker, record func(string, string, string, int64), report *MigrationReport) (bool, error) {
	info, err := os.Lstat(source)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.IsDir() {
		report.Skipped = append(report.Skipped, source)
		return false, nil
	}
	// Create the destination directory lazily when a file is actually copied
	// so clearing a migrated directory does not leave an empty directory
	// behind on the next start.
	if destInfo, err := os.Lstat(dest); err == nil {
		if !destInfo.IsDir() {
			return false, fmt.Errorf("migration destination is not a directory: %s", dest)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	entries, err := os.ReadDir(source)
	if err != nil {
		return false, err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	changed := false
	for _, entry := range entries {
		sourceChild := filepath.Join(source, entry.Name())
		destChild := filepath.Join(dest, entry.Name())
		childInfo, err := os.Lstat(sourceChild)
		if err != nil {
			return false, err
		}
		if childInfo.IsDir() {
			childChanged, err := migrateDir(sourceChild, destChild, marker, record, report)
			if err != nil {
				return false, err
			}
			changed = changed || childChanged
			continue
		}
		if !childInfo.Mode().IsRegular() {
			report.Skipped = append(report.Skipped, sourceChild)
			continue
		}
		fileChanged, err := migrateFile(sourceChild, destChild, marker, record, report)
		if err != nil {
			return false, err
		}
		changed = changed || fileChanged
	}
	return changed, nil
}

func copyRegularFile(source, dest string) (string, int64, error) {
	bound, err := os.Lstat(source)
	if err != nil {
		return "", 0, err
	}
	if !bound.Mode().IsRegular() {
		return "", 0, fmt.Errorf("migration source is not a regular file: %s", source)
	}
	input, err := os.Open(source)
	if err != nil {
		return "", 0, err
	}
	defer input.Close()
	opened, err := input.Stat()
	if err != nil {
		return "", 0, err
	}
	if !opened.Mode().IsRegular() || !os.SameFile(bound, opened) {
		return "", 0, fmt.Errorf("migration source changed while opening: %s", source)
	}
	directory := filepath.Dir(dest)
	if err := os.MkdirAll(directory, 0700); err != nil {
		return "", 0, err
	}
	if info, err := os.Lstat(directory); err != nil || !info.IsDir() {
		if err != nil {
			return "", 0, err
		}
		return "", 0, fmt.Errorf("migration destination directory is not a directory: %s", directory)
	}
	var digest string
	var size int64
	// Serialize with running VivaPad writers so a migrated file can never
	// overwrite a newer record written after the destination check.
	err = privatejson.WithLock(dest, func() error {
		if info, err := os.Lstat(dest); err == nil {
			if !info.Mode().IsRegular() {
				return fmt.Errorf("migration destination is not a regular file: %s", dest)
			}
			existingDigest, existingSize, err := hashRegularFile(dest)
			if err != nil {
				return err
			}
			digest, size = existingDigest, existingSize
			return nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		temp, err := os.CreateTemp(directory, ".vivapad-migrate-*")
		if err != nil {
			return err
		}
		defer os.Remove(temp.Name())
		defer temp.Close()
		hash := sha256.New()
		written, err := io.Copy(io.MultiWriter(temp, hash), input)
		if err != nil {
			return err
		}
		if err := temp.Sync(); err != nil {
			return err
		}
		if err := temp.Close(); err != nil {
			return err
		}
		if err := privatejson.Replace(temp.Name(), dest); err != nil {
			return err
		}
		digest, size = hex.EncodeToString(hash.Sum(nil)), written
		return nil
	})
	if err != nil {
		return "", 0, err
	}
	return digest, size, nil
}

func hashRegularFile(path string) (string, int64, error) {
	bound, err := os.Lstat(path)
	if err != nil {
		return "", 0, err
	}
	if !bound.Mode().IsRegular() {
		return "", 0, fmt.Errorf("not a regular file: %s", path)
	}
	file, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return "", 0, err
	}
	if !opened.Mode().IsRegular() || !os.SameFile(bound, opened) {
		return "", 0, fmt.Errorf("file changed while hashing: %s", path)
	}
	hash := sha256.New()
	size, err := io.Copy(hash, file)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(hash.Sum(nil)), size, nil
}
