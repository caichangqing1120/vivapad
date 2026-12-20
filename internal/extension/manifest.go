package extension

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

const (
	MaxManifestBytes = 64 << 10
	MaxCommands      = 64
)

var validPermissions = map[string]bool{
	"read_selection":  true,
	"read_document":   true,
	"write_selection": true,
	"write_document":  true,
	"read_path":       true,
	"network":         true,
	"run_process":     true,
	"read_files":      true,
}

var highRiskPermissions = map[string]bool{
	"network":     true,
	"run_process": true,
	"read_files":  true,
}

// IsHighRiskPermission reports whether perm requires elevated user warning.
func IsHighRiskPermission(perm string) bool {
	return highRiskPermissions[perm]
}

// NormalizePermissions validates every entry before deduplicating and sorting.
// OS capabilities come first, followed by writes and then document reads.
func NormalizePermissions(permissions []string) ([]string, error) {
	seen := make(map[string]bool, len(permissions))
	result := make([]string, 0, len(permissions))
	for _, permission := range permissions {
		if !validPermissions[permission] {
			return nil, fmt.Errorf("unknown permission %q", permission)
		}
		if !seen[permission] {
			seen[permission] = true
			result = append(result, permission)
		}
	}
	rank := func(p string) int {
		if IsHighRiskPermission(p) {
			return 0
		}
		if strings.HasPrefix(p, "write_") {
			return 1
		}
		return 2
	}
	sort.SliceStable(result, func(i, j int) bool {
		a, b := rank(result[i]), rank(result[j])
		if a != b {
			return a < b
		}
		return result[i] < result[j]
	})
	return result, nil
}

// LocalizedTitle decodes either a {"en": ..., "zh-CN": ...} object or a plain string.
type LocalizedTitle struct {
	EN string
	ZH string
}

func (t *LocalizedTitle) UnmarshalJSON(data []byte) error {
	var plain string
	if err := json.Unmarshal(data, &plain); err == nil {
		t.EN = strings.TrimSpace(plain)
		return nil
	}
	var m map[string]string
	if err := json.Unmarshal(data, &m); err != nil {
		return err
	}
	t.EN = strings.TrimSpace(m["en"])
	t.ZH = strings.TrimSpace(m["zh-CN"])
	if t.ZH == "" {
		t.ZH = strings.TrimSpace(m["zh"])
	}
	if t.EN == "" {
		for _, v := range m {
			if strings.TrimSpace(v) != "" {
				t.EN = strings.TrimSpace(v)
				break
			}
		}
	}
	return nil
}

// Display returns the localized title falling back cleanly.
func (t LocalizedTitle) Display(chinese bool) string {
	if chinese && t.ZH != "" {
		return t.ZH
	}
	if t.EN != "" {
		return t.EN
	}
	return t.ZH
}

// MarshalJSON encodes bilingual titles cleanly without losing EN/ZH keys.
func (t LocalizedTitle) MarshalJSON() ([]byte, error) {
	m := make(map[string]string, 2)
	if strings.TrimSpace(t.EN) != "" {
		m["en"] = strings.TrimSpace(t.EN)
	}
	if strings.TrimSpace(t.ZH) != "" {
		m["zh-CN"] = strings.TrimSpace(t.ZH)
	}
	return json.Marshal(m)
}

type RuntimeConfig struct {
	Command []string          `json:"command"`
	Windows []string          `json:"windows,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

type CommandSpec struct {
	ID          string         `json:"id"`
	Title       LocalizedTitle `json:"title"`
	Input       string         `json:"input,omitempty"`
	Output      string         `json:"output,omitempty"`
	Permissions []string       `json:"permissions,omitempty"`
	TimeoutMS   int            `json:"timeout_ms,omitempty"`
	Menu        *MenuEntry     `json:"menu,omitempty"`
}

// HasPermission reports whether cmd declares perm in its manifest.
func (c CommandSpec) HasPermission(perm string) bool {
	for _, p := range c.Permissions {
		if p == perm {
			return true
		}
	}
	return false
}

type Manifest struct {
	Schema      int           `json:"schema"`
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	Version     string        `json:"version"`
	Description string        `json:"description,omitempty"`
	Runtime     RuntimeConfig `json:"runtime"`
	Commands    []CommandSpec `json:"commands"`
}

type LoadedExtension struct {
	Dir          string
	Manifest     Manifest
	Args         []string
	Executable   string
	ManifestHash string
	BinaryHash   string
}

type LoadError struct {
	Dir string
	Err error
}

// Discover loads all extensions under rootDir, returning valid extensions and
// per-directory load errors without aborting on an individual bad extension.
func Discover(rootDir string) ([]LoadedExtension, []LoadError) {
	if rootDir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(rootDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, []LoadError{{Dir: rootDir, Err: err}}
	}
	var loaded []LoadedExtension
	var errs []LoadError
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		extDir := filepath.Join(rootDir, entry.Name())
		info, err := os.Lstat(extDir)
		if err != nil {
			errs = append(errs, LoadError{Dir: extDir, Err: err})
			continue
		}
		if !info.IsDir() {
			continue
		}
		ext, err := LoadDir(extDir)
		if err != nil {
			errs = append(errs, LoadError{Dir: extDir, Err: err})
			continue
		}
		loaded = append(loaded, ext)
	}
	return loaded, errs
}

// LoadDir parses and validates a single extension directory's manifest.json.
func LoadDir(extDir string) (LoadedExtension, error) {
	absDir, err := filepath.Abs(extDir)
	if err != nil {
		return LoadedExtension{}, err
	}
	resolvedDir, err := filepath.EvalSymlinks(absDir)
	if err != nil {
		return LoadedExtension{}, err
	}
	manifestPath := filepath.Join(resolvedDir, "manifest.json")
	info, err := os.Lstat(manifestPath)
	if err != nil {
		return LoadedExtension{}, err
	}
	if !info.Mode().IsRegular() {
		return LoadedExtension{}, errors.New("manifest.json must be a regular file")
	}
	if info.Size() > MaxManifestBytes {
		return LoadedExtension{}, fmt.Errorf("manifest.json exceeds %d bytes", MaxManifestBytes)
	}
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return LoadedExtension{}, err
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return LoadedExtension{}, fmt.Errorf("invalid manifest.json: %w", err)
	}
	if m.Schema != 1 {
		return LoadedExtension{}, fmt.Errorf("unsupported extension schema %d", m.Schema)
	}
	if !validExtID(m.ID) {
		return LoadedExtension{}, fmt.Errorf("invalid extension id %q", m.ID)
	}
	if strings.TrimSpace(m.Name) == "" {
		return LoadedExtension{}, errors.New("extension manifest missing name")
	}
	if len(m.Commands) == 0 || len(m.Commands) > MaxCommands {
		return LoadedExtension{}, fmt.Errorf("extension must define 1..%d commands", MaxCommands)
	}

	cmdSlice := m.Runtime.Command
	if runtime.GOOS == "windows" && len(m.Runtime.Windows) > 0 {
		cmdSlice = m.Runtime.Windows
	}
	if len(cmdSlice) == 0 || strings.TrimSpace(cmdSlice[0]) == "" {
		return LoadedExtension{}, errors.New("extension runtime command is empty")
	}
	resolvedExe, err := resolveRelativeBinary(resolvedDir, cmdSlice[0])
	if err != nil {
		return LoadedExtension{}, err
	}
	binHash, err := hashFileSHA256(resolvedExe)
	if err != nil {
		return LoadedExtension{}, err
	}

	seenCmds := make(map[string]bool, len(m.Commands))
	for i := range m.Commands {
		c := &m.Commands[i]
		if !validExtID(c.ID) {
			return LoadedExtension{}, fmt.Errorf("invalid command id %q", c.ID)
		}
		if seenCmds[c.ID] {
			return LoadedExtension{}, fmt.Errorf("duplicate command id %q", c.ID)
		}
		seenCmds[c.ID] = true
		if c.Title.Display(false) == "" {
			c.Title.EN = c.ID
		}
		permissions, err := NormalizePermissions(c.Permissions)
		if err != nil {
			return LoadedExtension{}, fmt.Errorf("command %q requests %w", c.ID, err)
		}
		c.Permissions = permissions
	}

	manifestSum := sha256.Sum256(raw)
	return LoadedExtension{
		Dir:          resolvedDir,
		Manifest:     m,
		Args:         append([]string(nil), cmdSlice[1:]...),
		Executable:   resolvedExe,
		ManifestHash: hex.EncodeToString(manifestSum[:]),
		BinaryHash:   binHash,
	}, nil
}

func resolveRelativeBinary(resolvedDir, rel string) (string, error) {
	if filepath.IsAbs(rel) || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, `\`) {
		return "", fmt.Errorf("extension runtime command %q must be a relative path", rel)
	}
	cleaned := filepath.Clean(rel)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("extension runtime path %q escapes extension directory", rel)
	}
	candidate := filepath.Join(resolvedDir, cleaned)
	resolvedExe, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", fmt.Errorf("extension executable unavailable: %w", err)
	}
	relToDir, err := filepath.Rel(resolvedDir, resolvedExe)
	if err != nil || relToDir == "." || relToDir == ".." || strings.HasPrefix(relToDir, ".."+string(filepath.Separator)) || filepath.IsAbs(relToDir) {
		return "", fmt.Errorf("extension executable %q escapes extension directory", rel)
	}
	info, err := os.Stat(resolvedExe)
	if err != nil || !info.Mode().IsRegular() {
		return "", errors.New("extension executable must be a regular file")
	}
	return resolvedExe, nil
}

func validExtID(id string) bool {
	if len(id) == 0 || len(id) > 128 || strings.Contains(id, "..") {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '.' || c == '-' || c == '_' {
			continue
		}
		return false
	}
	return true
}

func hashFileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
