package drafttrash

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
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

type diskState struct {
	Entries []Entry `json:"entries"`
}

type Store struct {
	path    string
	entries []Entry
}

func NewStore(path string) (*Store, error) {
	store := &Store{path: path}
	if path == "" {
		return store, nil
	}
	var disk diskState
	if err := privatejson.Load(path, maxStoreFileBytes, &disk); err != nil {
		return store, err
	}
	store.entries = disk.Entries
	store.pruneInMemory(time.Now())
	return store, nil
}

func (s *Store) Path() string {
	if s == nil {
		return ""
	}
	return s.path
}

func (s *Store) pruneInMemory(now time.Time) bool {
	if s == nil || len(s.entries) == 0 {
		return false
	}
	changed := false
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
	return changed
}

func (s *Store) persist() error {
	if s == nil || s.path == "" {
		return nil
	}
	if len(s.entries) == 0 {
		err := os.Remove(s.path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	return privatejson.Save(s.path, maxStoreFileBytes, diskState{Entries: s.entries})
}

func (s *Store) Entries(now time.Time) []Entry {
	if s == nil {
		return nil
	}
	s.pruneInMemory(now)
	return slices.Clone(s.entries)
}

func (s *Store) Count(now time.Time) int {
	if s == nil {
		return 0
	}
	s.pruneInMemory(now)
	return len(s.entries)
}

func (s *Store) Record(origName, language, content string, now time.Time) (Entry, bool, error) {
	if s == nil || strings.TrimSpace(content) == "" {
		return Entry{}, false, nil
	}
	if now.IsZero() {
		now = time.Now()
	}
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
		return s.entries[0], true, s.persist()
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
	if err := s.persist(); err != nil {
		return entry, false, err
	}
	return entry, true, nil
}

func (s *Store) Pop(id string) (Entry, bool, error) {
	if s == nil || id == "" {
		return Entry{}, false, nil
	}
	index := slices.IndexFunc(s.entries, func(entry Entry) bool { return entry.ID == id })
	if index < 0 {
		return Entry{}, false, nil
	}
	picked := s.entries[index]
	s.entries = slices.Delete(s.entries, index, index+1)
	if err := s.persist(); err != nil {
		return picked, true, err
	}
	return picked, true, nil
}

func (s *Store) PopLatest(now time.Time) (Entry, bool, error) {
	if s == nil {
		return Entry{}, false, nil
	}
	s.pruneInMemory(now)
	if len(s.entries) == 0 {
		return Entry{}, false, nil
	}
	picked := s.entries[0]
	s.entries = s.entries[1:]
	if err := s.persist(); err != nil {
		return picked, true, err
	}
	return picked, true, nil
}

func (s *Store) Clear() error {
	if s == nil {
		return nil
	}
	s.entries = nil
	return s.persist()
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
