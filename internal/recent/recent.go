package recent

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"vivapad/internal/document"
	"vivapad/internal/privatejson"
)

const (
	maxEntries = 10
	maxBytes   = 64 << 10
)

type Entry struct {
	Path     string            `json:"path"`
	Encoding document.Encoding `json:"encoding,omitempty"`
	UsedAt   time.Time         `json:"used_at,omitempty"`
}

type diskState struct {
	Version int     `json:"version"`
	Entries []Entry `json:"entries"`
}

func normalizeKey(path string) string {
	clean := filepath.Clean(path)
	if runtime.GOOS == "windows" {
		return strings.ToLower(clean)
	}
	return clean
}

func Add(entries []Entry, entry Entry) []Entry {
	return mergeEntries(entries, []Entry{entry})
}

func mergeEntries(existing, incoming []Entry) []Entry {
	combined := make([]Entry, 0, len(incoming)+len(existing))
	combined = append(combined, incoming...)
	combined = append(combined, existing...)
	// Keep the newest record per normalized path so a stale window cannot
	// replace a more recent use with older metadata.
	best := make(map[string]Entry, len(combined))
	order := make([]string, 0, len(combined))
	for _, entry := range combined {
		key := normalizeKey(entry.Path)
		current, ok := best[key]
		if !ok {
			order = append(order, key)
			best[key] = entry
			continue
		}
		if entry.UsedAt.After(current.UsedAt) {
			best[key] = entry
		}
	}
	result := make([]Entry, 0, min(maxEntries, len(best)))
	for _, key := range order {
		result = append(result, best[key])
	}
	sort.SliceStable(result, func(i, j int) bool {
		return result[i].UsedAt.After(result[j].UsedAt)
	})
	if len(result) > maxEntries {
		result = result[:maxEntries]
	}
	return result
}

func validate(entries []Entry) error {
	if len(entries) > maxEntries {
		return fmt.Errorf("recent history exceeds %d entries", maxEntries)
	}
	seen := make(map[string]bool, len(entries))
	for _, entry := range entries {
		if !filepath.IsAbs(entry.Path) || strings.IndexByte(entry.Path, 0) >= 0 || seen[normalizeKey(entry.Path)] {
			return fmt.Errorf("recent path is invalid or repeated: %q", entry.Path)
		}
		if entry.Encoding != document.UTF8 && !entry.Encoding.IsLegacy() {
			return fmt.Errorf("recent encoding is unsupported for %s", entry.Path)
		}
		seen[normalizeKey(entry.Path)] = true
	}
	return nil
}

func loadUnlocked(path string) ([]Entry, error) {
	raw, err := privatejson.ReadRegularFile(path, maxBytes)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var stored diskState
	if err := json.Unmarshal(raw, &stored); err != nil {
		return nil, err
	}
	if stored.Version != 1 {
		return nil, fmt.Errorf("unsupported recent history version %d", stored.Version)
	}
	if err := validate(stored.Entries); err != nil {
		return nil, err
	}
	return stored.Entries, nil
}

// Record adds one entry to recent.json with a merge under the cross-process
// lock and returns the merged list. Callers must record entries one at a time
// rather than writing back a full in-memory snapshot, so a window holding stale
// history cannot resurrect entries removed or cleared by another window.
func Record(path string, entry Entry) ([]Entry, error) {
	if err := validate([]Entry{entry}); err != nil {
		return nil, err
	}
	if entry.UsedAt.IsZero() {
		entry.UsedAt = time.Now().UTC()
	}
	var merged []Entry
	err := privatejson.WithLock(path, func() error {
		existing, err := loadUnlocked(path)
		if err != nil {
			return err
		}
		merged = mergeEntries(existing, []Entry{entry})
		if err := validate(merged); err != nil {
			return err
		}
		return writeUnlocked(path, merged)
	})
	if err != nil {
		return nil, err
	}
	return merged, nil
}

// Remove deletes the entry matching target from recent.json under the
// cross-process lock. It re-reads the file while holding the lock so entries
// added by other windows are preserved.
func Remove(path, target string) error {
	key := normalizeKey(target)
	return privatejson.WithLock(path, func() error {
		existing, err := loadUnlocked(path)
		if err != nil {
			return err
		}
		remaining := make([]Entry, 0, len(existing))
		for _, entry := range existing {
			if normalizeKey(entry.Path) != key {
				remaining = append(remaining, entry)
			}
		}
		if len(remaining) == len(existing) {
			return nil
		}
		if len(remaining) == 0 {
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			return nil
		}
		return writeUnlocked(path, remaining)
	})
}

func writeUnlocked(path string, entries []Entry) error {
	data, err := json.MarshalIndent(diskState{Version: 1, Entries: entries}, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if len(data) > maxBytes {
		return fmt.Errorf("recent history exceeds 64 KiB")
	}
	return privatejson.WriteAtomicLocked(path, data)
}

func Load(path string) ([]Entry, error) {
	return loadUnlocked(path)
}

func Clear(path string) error {
	return privatejson.WithLock(path, func() error {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	})
}
