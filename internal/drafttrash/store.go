package drafttrash

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"vivapad/internal/privatejson"
)

const (
	MaxEntries        = 25
	MaxEntryBytes     = 256 * 1024
	Retention         = 7 * 24 * time.Hour
	maxStoreFileBytes = 12 * 1024 * 1024
	maxTitleRunes     = 24
	storeVersion      = 2
	maxTombstones     = 512
)

type Entry struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	OrigName  string    `json:"origName,omitempty"`
	Language  string    `json:"language,omitempty"`
	Content   string    `json:"content"`
	Lines     int       `json:"lines"`
	Bytes     int       `json:"bytes"`
	Truncated bool      `json:"truncated,omitempty"`
	ClosedAt  time.Time `json:"closedAt"`
}

// Tombstone records that an entry was deleted or restored so a stale window
// cannot write that entry back into the store.
type Tombstone struct {
	ID   string    `json:"id"`
	Kind string    `json:"kind,omitempty"`
	At   time.Time `json:"at,omitempty"`
}

type diskState struct {
	Version    int         `json:"version"`
	Entries    []Entry     `json:"entries"`
	Tombstones []Tombstone `json:"tombstones,omitempty"`
}

type Store struct {
	path       string
	entries    []Entry
	tombstones []Tombstone
	loadedMod  time.Time
	loadedSize int64
	loadedOK   bool
}

func NewStore(path string) (*Store, error) {
	store := &Store{path: path}
	if path == "" {
		return store, nil
	}
	disk, info, err := loadDisk(path)
	if err != nil {
		return store, err
	}
	store.entries = disk.Entries
	store.tombstones = disk.Tombstones
	store.pruneInMemory(time.Now())
	store.rememberDiskState(info)
	return store, nil
}

func loadDisk(path string) (diskState, os.FileInfo, error) {
	raw, err := privatejson.ReadRegularFile(path, maxStoreFileBytes)
	if errors.Is(err, os.ErrNotExist) {
		return diskState{Version: storeVersion}, nil, nil
	}
	if err != nil {
		return diskState{}, nil, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return diskState{}, nil, err
	}
	var disk diskState
	if err := json.Unmarshal(raw, &disk); err != nil {
		return diskState{}, nil, err
	}
	if disk.Version < 0 || disk.Version > storeVersion {
		return diskState{}, nil, fmt.Errorf("unsupported draft trash version %d", disk.Version)
	}
	return disk, info, nil
}

func (s *Store) rememberDiskState(info os.FileInfo) {
	if s == nil || s.path == "" {
		return
	}
	if info == nil {
		s.loadedOK = false
		s.loadedMod = time.Time{}
		s.loadedSize = 0
		return
	}
	s.loadedOK = true
	s.loadedMod = info.ModTime()
	s.loadedSize = info.Size()
}

func (s *Store) diskUnchanged() bool {
	if s == nil || s.path == "" {
		return true
	}
	info, err := os.Lstat(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return !s.loadedOK
	}
	if err != nil {
		return false
	}
	return s.loadedOK && info.Size() == s.loadedSize && info.ModTime().Equal(s.loadedMod)
}

func (s *Store) Path() string {
	if s == nil {
		return ""
	}
	return s.path
}

func (s *Store) pruneInMemory(now time.Time) bool {
	if s == nil {
		return false
	}
	changed := false
	if len(s.entries) != 0 {
		kept := s.entries[:0]
		for _, entry := range s.entries {
			if strings.TrimSpace(entry.Content) == "" {
				changed = true
				continue
			}
			if !now.IsZero() && !entry.ClosedAt.IsZero() && now.Sub(entry.ClosedAt) > Retention {
				changed = true
				continue
			}
			kept = append(kept, entry)
		}
		if len(kept) > MaxEntries {
			kept = kept[:MaxEntries]
			changed = true
		}
		s.entries = kept
	}
	if len(s.tombstones) != 0 {
		kept := s.tombstones[:0]
		seen := make(map[string]bool, len(s.tombstones))
		for _, tomb := range s.tombstones {
			if tomb.ID == "" || seen[tomb.ID] {
				changed = true
				continue
			}
			if !now.IsZero() && !tomb.At.IsZero() && now.Sub(tomb.At) > Retention {
				changed = true
				continue
			}
			seen[tomb.ID] = true
			kept = append(kept, tomb)
		}
		if len(kept) > maxTombstones {
			kept = kept[len(kept)-maxTombstones:]
			changed = true
		}
		s.tombstones = kept
	}
	return changed
}

func filterTombstoned(entries []Entry, tombstones []Tombstone) ([]Entry, bool) {
	if len(tombstones) == 0 {
		return entries, false
	}
	blocked := make(map[string]bool, len(tombstones))
	for _, tomb := range tombstones {
		if tomb.ID != "" {
			blocked[tomb.ID] = true
		}
	}
	kept := entries[:0]
	changed := false
	for _, entry := range entries {
		if blocked[entry.ID] {
			changed = true
			continue
		}
		kept = append(kept, entry)
	}
	return kept, changed
}

func mergeTombstones(a, b []Tombstone) []Tombstone {
	result := make([]Tombstone, 0, len(a)+len(b))
	seen := make(map[string]bool, len(a)+len(b))
	for _, tomb := range append(append([]Tombstone(nil), a...), b...) {
		if tomb.ID == "" || seen[tomb.ID] {
			continue
		}
		seen[tomb.ID] = true
		result = append(result, tomb)
	}
	if len(result) > maxTombstones {
		result = result[len(result)-maxTombstones:]
	}
	return result
}

func (s *Store) reloadLocked() ([]Entry, []Tombstone, error) {
	disk, info, err := loadDisk(s.path)
	if err != nil {
		return nil, nil, err
	}
	tombstones := mergeTombstones(disk.Tombstones, s.tombstones)
	entries, _ := filterTombstoned(disk.Entries, tombstones)
	s.entries = entries
	s.tombstones = tombstones
	s.rememberDiskState(info)
	return entries, tombstones, nil
}

func (s *Store) refresh() error {
	if s == nil || s.path == "" || s.diskUnchanged() {
		return nil
	}
	return privatejson.WithLock(s.path, func() error {
		if s.diskUnchanged() {
			return nil
		}
		_, _, err := s.reloadLocked()
		return err
	})
}

func (s *Store) persistLocked(entries []Entry, tombstones []Tombstone, now time.Time) error {
	if s == nil || s.path == "" {
		return nil
	}
	state := &Store{entries: entries, tombstones: tombstones}
	state.pruneInMemory(now)
	entries, _ = filterTombstoned(state.entries, state.tombstones)
	state.entries = entries
	if len(state.entries) == 0 && len(state.tombstones) == 0 {
		if err := os.Remove(s.path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		s.rememberDiskState(nil)
		return nil
	}
	disk := diskState{Version: storeVersion, Entries: state.entries, Tombstones: state.tombstones}
	data, err := json.MarshalIndent(disk, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if len(data) > maxStoreFileBytes {
		return fmt.Errorf("draft trash exceeds its size limit")
	}
	if err := privatejson.WriteAtomicLocked(s.path, data); err != nil {
		return err
	}
	if info, err := os.Lstat(s.path); err == nil {
		s.rememberDiskState(info)
	}
	return nil
}

func (s *Store) Entries(now time.Time) []Entry {
	if s == nil {
		return nil
	}
	_ = s.refresh()
	s.pruneInMemory(now)
	return slices.Clone(s.entries)
}

// AtCapacity reports the last observed count for dialog hints without
// doing disk I/O during paint. Archive checks again under the file lock.
func (s *Store) AtCapacity() bool { return s != nil && len(s.entries) >= MaxEntries }

func (s *Store) Count(now time.Time) int {
	if s == nil {
		return 0
	}
	_ = s.refresh()
	s.pruneInMemory(now)
	return len(s.entries)
}

func (s *Store) Record(origName, language, content string, now time.Time) (Entry, bool, error) {
	return s.record(origName, language, content, now, false)
}

// Archive records an unconfirmed close only if the full draft fits without
// evicting another one. Capacity is checked inside the same lock as the write.
func (s *Store) Archive(origName, language, content string, now time.Time) (Entry, bool, error) {
	if s == nil || s.path == "" || len(content) > MaxEntryBytes {
		return Entry{}, false, nil
	}
	return s.record(origName, language, content, now, true)
}

func (s *Store) record(origName, language, content string, now time.Time, archive bool) (Entry, bool, error) {
	if s == nil || strings.TrimSpace(content) == "" {
		return Entry{}, false, nil
	}
	if now.IsZero() {
		now = time.Now()
	}
	if s.path == "" {
		return s.recordUnlocked(origName, language, content, now)
	}
	var entry Entry
	var recorded bool
	err := privatejson.WithLock(s.path, func() error {
		if _, _, err := s.reloadLocked(); err != nil {
			return err
		}
		if archive {
			s.pruneInMemory(now)
			if len(s.entries) >= MaxEntries {
				return nil
			}
		}
		var err error
		entry, recorded, err = s.recordUnlocked(origName, language, content, now)
		if err != nil {
			return err
		}
		return s.persistLocked(s.entries, s.tombstones, now)
	})
	if err != nil {
		return entry, false, err
	}
	return entry, recorded, nil
}

func (s *Store) recordUnlocked(origName, language, content string, now time.Time) (Entry, bool, error) {
	s.pruneInMemory(now)

	origBytes := len(content)
	origLines := countLines(content)
	truncated := false
	stored := content
	if len(stored) > MaxEntryBytes {
		stored = truncateUTF8Bytes(stored, MaxEntryBytes)
		truncated = true
	}

	title := DeriveTitle(stored)
	if title == "" {
		title = strings.TrimSpace(origName)
	}
	if title == "" {
		title = "Untitled"
	}

	if len(s.entries) > 0 && !truncated && !s.entries[0].Truncated && s.entries[0].Content == stored {
		s.entries[0].Title = title
		s.entries[0].OrigName = origName
		s.entries[0].Language = language
		s.entries[0].Bytes = origBytes
		s.entries[0].Lines = origLines
		s.entries[0].ClosedAt = now.UTC()
		return s.entries[0], true, nil
	}

	entry := Entry{
		ID:        newEntryID(now),
		Title:     title,
		OrigName:  origName,
		Language:  language,
		Content:   stored,
		Lines:     origLines,
		Bytes:     origBytes,
		Truncated: truncated,
		ClosedAt:  now.UTC(),
	}
	s.entries = append([]Entry{entry}, s.entries...)
	if len(s.entries) > MaxEntries {
		s.entries = s.entries[:MaxEntries]
	}
	return entry, true, nil
}

func (s *Store) Pop(id string) (Entry, bool, error) {
	if s == nil || id == "" {
		return Entry{}, false, nil
	}
	if s.path == "" {
		return s.popUnlocked(id, time.Now())
	}
	var picked Entry
	var found bool
	err := privatejson.WithLock(s.path, func() error {
		if _, _, err := s.reloadLocked(); err != nil {
			return err
		}
		now := time.Now()
		var err error
		picked, found, err = s.popUnlocked(id, now)
		if err != nil || !found {
			return err
		}
		return s.persistLocked(s.entries, s.tombstones, now)
	})
	if err != nil {
		return picked, found, err
	}
	return picked, found, nil
}

func (s *Store) popUnlocked(id string, now time.Time) (Entry, bool, error) {
	index := slices.IndexFunc(s.entries, func(entry Entry) bool { return entry.ID == id })
	if index < 0 {
		return Entry{}, false, nil
	}
	picked := s.entries[index]
	s.entries = slices.Delete(s.entries, index, index+1)
	s.tombstones = append(s.tombstones, Tombstone{ID: picked.ID, Kind: "restored", At: now.UTC()})
	return picked, true, nil
}

func (s *Store) PopLatest(now time.Time) (Entry, bool, error) {
	if s == nil {
		return Entry{}, false, nil
	}
	if now.IsZero() {
		now = time.Now()
	}
	if s.path == "" {
		return s.popLatestUnlocked(now)
	}
	var picked Entry
	var found bool
	err := privatejson.WithLock(s.path, func() error {
		if _, _, err := s.reloadLocked(); err != nil {
			return err
		}
		var err error
		picked, found, err = s.popLatestUnlocked(now)
		if err != nil || !found {
			return err
		}
		return s.persistLocked(s.entries, s.tombstones, now)
	})
	if err != nil {
		return picked, found, err
	}
	return picked, found, nil
}

func (s *Store) popLatestUnlocked(now time.Time) (Entry, bool, error) {
	s.pruneInMemory(now)
	if len(s.entries) == 0 {
		return Entry{}, false, nil
	}
	picked := s.entries[0]
	s.entries = s.entries[1:]
	s.tombstones = append(s.tombstones, Tombstone{ID: picked.ID, Kind: "restored", At: now.UTC()})
	return picked, true, nil
}

func (s *Store) Clear() error {
	if s == nil {
		return nil
	}
	now := time.Now()
	if s.path == "" {
		for _, entry := range s.entries {
			s.tombstones = append(s.tombstones, Tombstone{ID: entry.ID, Kind: "deleted", At: now.UTC()})
		}
		s.entries = nil
		return nil
	}
	return privatejson.WithLock(s.path, func() error {
		if _, _, err := s.reloadLocked(); err != nil {
			return err
		}
		seen := map[string]bool{}
		for _, entry := range s.entries {
			if entry.ID == "" || seen[entry.ID] {
				continue
			}
			seen[entry.ID] = true
			s.tombstones = append(s.tombstones, Tombstone{ID: entry.ID, Kind: "deleted", At: now.UTC()})
		}
		s.entries = nil
		return s.persistLocked(s.entries, s.tombstones, now)
	})
}

// DeriveTitle extracts a concise, human-meaningful display title (up to 24 runes)
// from an unsaved scratch buffer without mutating the document's canonical name.
func DeriveTitle(content string) string {
	return DeriveExcerpt(content, maxTitleRunes)
}

// DeriveExcerpt extracts up to maxRunes from the first meaningful line of an
// unsaved scratch buffer (used for wider Quick Switcher search & detail previews).
func DeriveExcerpt(content string, maxRunes int) string {
	if content == "" || maxRunes <= 0 {
		return ""
	}
	head := truncateUTF8Bytes(content, 4096)
	var fallback string
	var chosen string
	for len(head) > 0 {
		var line string
		if idx := strings.IndexAny(head, "\r\n"); idx >= 0 {
			line = head[:idx]
			head = head[idx+1:]
		} else {
			line = head
			head = ""
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if fallback == "" {
			fallback = trimmed
		}
		if isStructuralOpener(trimmed) {
			continue
		}
		chosen = trimmed
		break
	}
	if chosen == "" {
		chosen = fallback
	}
	if chosen == "" {
		return ""
	}
	cleaned := cleanTitlePrefix(chosen)
	if cleaned == "" {
		cleaned = chosen
	}
	collapsed := collapseSpaces(cleaned)
	if collapsed == "" {
		return ""
	}
	if utf8.RuneCountInString(collapsed) <= maxRunes {
		return collapsed
	}
	var b strings.Builder
	count := 0
	for _, r := range collapsed {
		if count >= maxRunes-1 {
			break
		}
		b.WriteRune(r)
		count++
	}
	return strings.TrimRightFunc(b.String(), unicode.IsSpace) + "…"
}

func isStructuralOpener(trimmed string) bool {
	switch trimmed {
	case "{", "}", "[", "]", "(", ")", "{}", "[]", "()", "---", "~~~", "/*", "*/":
		return true
	}
	return strings.HasPrefix(trimmed, "```")
}

func cleanTitlePrefix(s string) string {
	// Strip Markdown ATX headings ("# Title", "## Title")
	if s[0] == '#' {
		i := 0
		for i < len(s) && i < 6 && s[i] == '#' {
			i++
		}
		if i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			return strings.TrimSpace(s[i:])
		}
	}
	for _, prefix := range []string{"// ", "-- ", "/* ", "- [ ] ", "- [x] ", "- ", "* "} {
		if strings.HasPrefix(s, prefix) {
			rest := strings.TrimSpace(strings.TrimSuffix(s[len(prefix):], "*/"))
			if rest != "" {
				return rest
			}
		}
	}
	return s
}

func collapseSpaces(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	inSpace := false
	for _, r := range s {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			if !inSpace && b.Len() > 0 {
				b.WriteByte(' ')
				inSpace = true
			}
			continue
		}
		b.WriteRune(r)
		inSpace = false
	}
	return strings.TrimSpace(b.String())
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

func countLines(s string) int {
	if s == "" {
		return 0
	}
	lines := 1
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\n':
			lines++
		case '\r':
			lines++
			if i+1 < len(s) && s[i+1] == '\n' {
				i++
			}
		}
	}
	return lines
}

func newEntryID(now time.Time) string {
	var raw [6]byte
	_, _ = rand.Read(raw[:])
	return now.UTC().Format("20060102T150405") + "-" + hex.EncodeToString(raw[:])
}
