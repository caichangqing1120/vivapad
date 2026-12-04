package session

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"vivapad/internal/document"
	"vivapad/internal/privatejson"
	"vivapad/internal/syntax"
)

const (
	draftsVersion = 1
	MaxDraftBytes = 32 << 20
)

var ErrDraftsTooLarge = errors.New("session drafts exceed 32 MiB")

type DraftTab struct {
	Index            int                 `json:"index"`
	Path             string              `json:"path,omitempty"`
	Name             string              `json:"name"`
	Content          string              `json:"content"`
	Encoding         document.Encoding   `json:"encoding"`
	DiskEncoding     document.Encoding   `json:"disk_encoding,omitempty"`
	Language         string              `json:"language,omitempty"`
	LanguageSelected bool                `json:"language_selected,omitempty"`
	FoldedHeaders    []int               `json:"folded_headers,omitempty"`
	LineEnding       document.LineEnding `json:"line_ending"`
	LineEndings      string              `json:"line_endings,omitempty"`
	DiskDigest       string              `json:"disk_digest,omitempty"`
	SelectionStart   int                 `json:"selection_start"`
	SelectionEnd     int                 `json:"selection_end"`
	Pane             int                 `json:"pane,omitempty"`
	ReadOnly         bool                `json:"read_only,omitempty"`
	Pinned           bool                `json:"pinned,omitempty"`
	RTL              bool                `json:"rtl,omitempty"`
	TabColor         uint8               `json:"tab_color,omitempty"`
}

type DraftState struct {
	Tabs        []DraftTab `json:"tabs"`
	Active      int        `json:"active"`
	LeftActive  int        `json:"left_active"`
	RightActive int        `json:"right_active"`
	Split       bool       `json:"split,omitempty"`
	ActivePane  int        `json:"active_pane,omitempty"`
	Divider     float32    `json:"divider,omitempty"`
}

type diskDraftState struct {
	Version int `json:"version"`
	DraftState
}

func EmptyDraftState() DraftState {
	return DraftState{Active: -1, LeftActive: -1, RightActive: -1}
}

func marshalDrafts(state DraftState) ([]byte, error) {
	if err := validateDrafts(state); err != nil {
		return nil, err
	}
	if !encodedDraftsFit(state.Tabs, MaxDraftBytes) {
		return nil, ErrDraftsTooLarge
	}
	data, err := json.Marshal(diskDraftState{Version: draftsVersion, DraftState: state})
	if err != nil {
		return nil, err
	}
	if len(data) > MaxDraftBytes {
		return nil, ErrDraftsTooLarge
	}
	return data, nil
}

// CheckDraftsSize validates state and verifies its JSON-encoded size fits
// within MaxDraftBytes, returning ErrDraftsTooLarge when over capacity.
func CheckDraftsSize(state DraftState) error {
	_, err := marshalDrafts(state)
	return err
}

func SaveDrafts(path string, state DraftState) error {
	data, err := marshalDrafts(state)
	if err != nil {
		return err
	}
	directory := filepath.Dir(path)
	if err := os.MkdirAll(directory, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(directory)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("session directory is not a regular directory")
	}
	if err := os.Chmod(directory, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(directory, ".vivapad-session-drafts-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return privatejson.Replace(file.Name(), path)
}

// PreserveDraftsBackup copies the raw bytes of an unrestored session-drafts
// file to a unique sibling path without overwriting any existing backup.
func PreserveDraftsBackup(path string) (string, error) {
	source, _, err := openRegularSession(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer source.Close()
	directory := filepath.Dir(path)
	info, err := os.Lstat(directory)
	if err != nil {
		return "", err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("session directory is not a regular directory")
	}
	base := filepath.Base(path)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	var backup *os.File
	var backupPath string
	for attempt := 0; attempt < 10000; attempt++ {
		name := fmt.Sprintf("%s.preserved%s", stem, ext)
		if attempt > 0 {
			name = fmt.Sprintf("%s.preserved-%d%s", stem, attempt, ext)
		}
		candidate := filepath.Join(directory, name)
		file, openErr := os.OpenFile(candidate, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if errors.Is(openErr, os.ErrExist) {
			continue
		}
		if openErr != nil {
			return "", openErr
		}
		backup, backupPath = file, candidate
		break
	}
	if backup == nil {
		return "", fmt.Errorf("unable to allocate unique backup path for session drafts")
	}
	if _, err := io.Copy(backup, source); err != nil {
		backup.Close()
		_ = os.Remove(backupPath)
		return "", err
	}
	if err := backup.Sync(); err != nil {
		backup.Close()
		_ = os.Remove(backupPath)
		return "", err
	}
	if err := backup.Close(); err != nil {
		_ = os.Remove(backupPath)
		return "", err
	}
	return backupPath, nil
}

func LoadDrafts(path string) (DraftState, error) {
	file, size, err := openRegularSession(path)
	if errors.Is(err, os.ErrNotExist) {
		return EmptyDraftState(), nil
	}
	if err != nil {
		return EmptyDraftState(), err
	}
	defer file.Close()
	if size > MaxDraftBytes {
		return EmptyDraftState(), ErrDraftsTooLarge
	}
	return decodeDrafts(file, MaxDraftBytes)
}

func ClearDrafts(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func Clear(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func decodeDrafts(source io.Reader, limit int64) (DraftState, error) {
	limited := &io.LimitedReader{R: source, N: limit + 1}
	decoder := json.NewDecoder(limited)
	decoder.DisallowUnknownFields()
	var stored diskDraftState
	err := decoder.Decode(&stored)
	if err == nil {
		var extra json.RawMessage
		if trailing := decoder.Decode(&extra); !errors.Is(trailing, io.EOF) {
			err = fmt.Errorf("session drafts have trailing data")
		}
	}
	if limited.N == 0 {
		return EmptyDraftState(), ErrDraftsTooLarge
	}
	if err != nil {
		return EmptyDraftState(), err
	}
	if stored.Version < 1 || stored.Version > draftsVersion {
		return EmptyDraftState(), fmt.Errorf("unsupported session drafts version %d", stored.Version)
	}
	if err := validateDrafts(stored.DraftState); err != nil {
		return EmptyDraftState(), err
	}
	return stored.DraftState, nil
}

func encodedDraftsFit(tabs []DraftTab, limit int) bool {
	size := 0
	for _, tab := range tabs {
		size += len(tab.Content) + 2
	}
	if size <= limit/6 {
		return true
	}
	if size > limit {
		return false
	}
	for _, tab := range tabs {
		for _, r := range tab.Content {
			switch r {
			case '"', '\\', '\b', '\f', '\n', '\r', '\t':
				size++
			case '<', '>', '&':
				size += 5
			case '\u2028', '\u2029':
				size += 3
			default:
				if r < ' ' {
					size += 5
				}
			}
			if size > limit {
				return false
			}
		}
	}
	return true
}

func validateDrafts(state DraftState) error {
	if state.Split {
		if state.ActivePane < 0 || state.ActivePane > 1 || state.Divider <= 0 || state.Divider >= 1 {
			return fmt.Errorf("invalid session drafts split view")
		}
	} else if state.ActivePane != 0 || state.Divider != 0 || state.LeftActive != -1 || state.RightActive != -1 {
		return fmt.Errorf("inactive session drafts have split view state")
	}
	if state.Active < -1 || state.Active >= len(state.Tabs) {
		return fmt.Errorf("session drafts active tab is out of range")
	}
	if state.LeftActive < -1 || state.LeftActive >= len(state.Tabs) || state.RightActive < -1 || state.RightActive >= len(state.Tabs) {
		return fmt.Errorf("session drafts split active tab is out of range")
	}
	total := 0
	for _, tab := range state.Tabs {
		if tab.Index < 0 {
			return fmt.Errorf("session draft tab has negative index %d", tab.Index)
		}
		if tab.TabColor > 5 {
			return fmt.Errorf("session draft tab has invalid color %d", tab.TabColor)
		}
		if tab.Pane < 0 || tab.Pane > 1 || (!state.Split && tab.Pane != 0) {
			return fmt.Errorf("invalid session draft pane assignment")
		}
		if tab.Name == "" || strings.IndexByte(tab.Name, 0) >= 0 || !utf8.ValidString(tab.Content) {
			return fmt.Errorf("session draft tab has invalid text")
		}
		if tab.Language != "" && !tab.LanguageSelected {
			return fmt.Errorf("session draft tab has unselected language")
		}
		if tab.LanguageSelected {
			if _, ok := syntax.LanguageByMode(tab.Language); !ok && !syntax.ValidUDLMode(tab.Language) {
				return fmt.Errorf("session draft tab has unsupported language %q", tab.Language)
			}
		}
		if len(tab.FoldedHeaders) > 4096 {
			return fmt.Errorf("session draft tab has too many folds")
		}
		previous, lines := -1, strings.Count(tab.Content, "\n")+1
		for _, line := range tab.FoldedHeaders {
			if line <= previous || line >= lines {
				return fmt.Errorf("session draft tab has invalid fold header %d", line)
			}
			previous = line
		}
		if tab.Path != "" {
			if !filepath.IsAbs(tab.Path) || strings.IndexByte(tab.Path, 0) >= 0 || len(tab.DiskDigest) != 64 {
				return fmt.Errorf("session draft tab has an invalid path or digest")
			}
			if _, err := hex.DecodeString(tab.DiskDigest); err != nil {
				return fmt.Errorf("session draft digest is not hexadecimal: %w", err)
			}
		} else if tab.DiskDigest != "" {
			return fmt.Errorf("temporary session draft tab has a disk digest")
		}
		runes := utf8.RuneCountInString(tab.Content)
		if !tab.Encoding.Valid() || !tab.DiskEncoding.Valid() || tab.LineEnding > document.CR ||
			tab.SelectionStart < 0 || tab.SelectionEnd < 0 || tab.SelectionStart > runes || tab.SelectionEnd > runes {
			return fmt.Errorf("session draft tab has invalid editor state")
		}
		if tab.LineEndings != "" {
			if len(tab.LineEndings) != strings.Count(tab.Content, "\n") || strings.IndexFunc(tab.LineEndings, func(code rune) bool { return code != 'W' && code != 'L' && code != 'M' }) >= 0 {
				return fmt.Errorf("session draft tab has invalid EOL sequence")
			}
		}
		total += len(tab.Content) + len(tab.Path) + len(tab.Name) + len(tab.LineEndings)
		if total > MaxDraftBytes {
			return ErrDraftsTooLarge
		}
	}
	return nil
}
