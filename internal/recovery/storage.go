package recovery

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"vivapad/internal/document"
	"vivapad/internal/syntax"
)

const (
	legacyMaxVersion = 9
	version          = 10
	maxBytes         = 32 << 20
	shardIDHexLen    = 32
)

type Tab struct {
	Path             string              `json:"path"`
	Name             string              `json:"name"`
	Content          string              `json:"content"`
	Encoding         document.Encoding   `json:"encoding"`
	Language         string              `json:"language,omitempty"`
	LanguageSelected bool                `json:"language_selected,omitempty"`
	FoldedHeaders    []int               `json:"folded_headers,omitempty"`
	DiskEncoding     document.Encoding   `json:"disk_encoding,omitempty"`
	LineEnding       document.LineEnding `json:"line_ending"`
	LineEndings      string              `json:"line_endings,omitempty"`
	DiskDigest       string              `json:"disk_digest"`
	SelectionStart   int                 `json:"selection_start"`
	SelectionEnd     int                 `json:"selection_end"`
	Pane             int                 `json:"pane"`
	ReadOnly         bool                `json:"read_only,omitempty"`
	Pinned           bool                `json:"pinned,omitempty"`
	TabColor         uint8               `json:"tab_color,omitempty"`
}

type State struct {
	Tabs       []Tab   `json:"tabs"`
	Active     int     `json:"active"`
	Split      bool    `json:"split"`
	ActivePane int     `json:"active_pane"`
	Divider    float32 `json:"divider"`
}

type diskState struct {
	Version int `json:"version"`
	State
}

type shardRef struct {
	ID   string `json:"id"`
	Size int64  `json:"size"`
}

type diskManifest struct {
	Version    int        `json:"version"`
	Active     int        `json:"active"`
	Split      bool       `json:"split,omitempty"`
	ActivePane int        `json:"active_pane,omitempty"`
	Divider    float32    `json:"divider,omitempty"`
	Shards     []shardRef `json:"shards"`
}

type tabShard struct {
	Version int `json:"version"`
	Tab     Tab `json:"tab"`
}

type preparedShard struct {
	origIndex int
	id        string
	data      []byte
}

func Save(path string, state State) error {
	if err := validateLayout(state); err != nil {
		return err
	}
	prepared := make([]preparedShard, 0, len(state.Tabs))
	for i, tab := range state.Tabs {
		if err := validateTabFields(tab, state.Split); err != nil {
			return err
		}
		if !tabFitsLimit(tab, maxBytes) {
			continue
		}
		shardBytes, err := json.Marshal(tabShard{Version: version, Tab: tab})
		if err != nil {
			return err
		}
		if len(shardBytes) > maxBytes {
			continue
		}
		sum := sha256.Sum256(shardBytes)
		prepared = append(prepared, preparedShard{
			origIndex: i,
			id:        hex.EncodeToString(sum[:shardIDHexLen/2]),
			data:      shardBytes,
		})
	}
	if len(state.Tabs) > 0 && len(prepared) == 0 {
		return fmt.Errorf("recovery backup exceeds 32 MiB")
	}

	active := remapActiveIndex(state.Active, prepared)
	manifest := diskManifest{
		Version:    version,
		Active:     active,
		Split:      state.Split,
		ActivePane: state.ActivePane,
		Divider:    state.Divider,
		Shards:     make([]shardRef, 0, len(prepared)),
	}
	for _, item := range prepared {
		manifest.Shards = append(manifest.Shards, shardRef{
			ID:   item.id,
			Size: int64(len(item.data)),
		})
	}
	manifestBytes, err := json.Marshal(manifest)
	if err != nil {
		return err
	}
	if len(manifestBytes) > maxBytes {
		return fmt.Errorf("recovery backup exceeds 32 MiB")
	}

	directory := filepath.Dir(path)
	if err := ensurePrivateDir(directory, "recovery"); err != nil {
		return err
	}
	tabsDir := filepath.Join(directory, "tabs")
	activeIDs := make(map[string]struct{}, len(prepared))
	if len(prepared) > 0 {
		if err := ensurePrivateDir(tabsDir, "recovery tabs"); err != nil {
			return err
		}
		for _, item := range prepared {
			if _, seen := activeIDs[item.id]; seen {
				continue
			}
			activeIDs[item.id] = struct{}{}
			shardPath := filepath.Join(tabsDir, item.id+".json")
			if shardAlreadyPersisted(shardPath, int64(len(item.data))) {
				continue
			}
			if err := writeAtomicPrivate(tabsDir, ".vivapad-tab-*", shardPath, item.data); err != nil {
				return err
			}
		}
	}

	if err := writeAtomicPrivate(directory, ".vivapad-recovery-*", path, manifestBytes); err != nil {
		return err
	}
	pruneUnusedShards(tabsDir, activeIDs)
	return nil
}

func remapActiveIndex(origActive int, kept []preparedShard) int {
	if len(kept) == 0 {
		return -1
	}
	for newIdx, item := range kept {
		if item.origIndex == origActive {
			return newIdx
		}
	}
	for newIdx, item := range kept {
		if item.origIndex > origActive {
			return newIdx
		}
	}
	return len(kept) - 1
}

func shardAlreadyPersisted(shardPath string, expectedSize int64) bool {
	info, err := os.Lstat(shardPath)
	if err != nil {
		return false
	}
	return info.Mode().IsRegular() && info.Size() == expectedSize
}

func ensurePrivateDir(directory, label string) error {
	if err := os.MkdirAll(directory, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(directory)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s directory is not a regular directory", label)
	}
	return os.Chmod(directory, 0700)
}

func writeAtomicPrivate(directory, pattern, target string, data []byte) error {
	file, err := os.CreateTemp(directory, pattern)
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
	return os.Rename(file.Name(), target)
}

func pruneUnusedShards(tabsDir string, activeIDs map[string]struct{}) {
	info, err := os.Lstat(tabsDir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return
	}
	entries, err := os.ReadDir(tabsDir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".json") {
			continue
		}
		id := strings.TrimSuffix(name, ".json")
		if _, keep := activeIDs[id]; !keep {
			_ = os.Remove(filepath.Join(tabsDir, name))
		}
	}
	if len(activeIDs) == 0 {
		_ = os.Remove(tabsDir)
	}
}

func tabRawSize(tab Tab) int {
	return len(tab.Content) + len(tab.Path) + len(tab.Name) + len(tab.LineEndings)
}

func tabFitsLimit(tab Tab, limit int) bool {
	if tabRawSize(tab) > limit {
		return false
	}
	return encodedContentsFit([]Tab{tab}, limit)
}

// Check the JSON string sizes before encoding; Marshal still checks the full
// backup, including metadata. validate has already checked UTF-8 and raw sizes.
func encodedContentsFit(tabs []Tab, limit int) bool {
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

func Load(path string) (State, error) {
	state, _, err := LoadExisting(path)
	return state, err
}

// LoadExisting loads the recovery file and reports whether a file existed on
// disk. Callers can distinguish a missing file (exists=false, err=nil), a valid
// empty or populated recovery record (exists=true, err=nil), and a corrupt or
// unreadable file (exists=true, err!=nil).
func LoadExisting(path string) (State, bool, error) {
	file, err := openRecoveryFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return State{Active: -1}, false, nil
	}
	if err != nil {
		return State{}, true, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return State{}, true, err
	}
	if !info.Mode().IsRegular() {
		return State{}, true, fmt.Errorf("recovery backup is not a regular file")
	}
	if info.Size() > maxBytes {
		return State{}, true, fmt.Errorf("recovery backup exceeds 32 MiB")
	}
	state, err := decodeRecoveryWithDir(file, filepath.Dir(path), maxBytes)
	return state, true, err
}

func decodeRecovery(source io.Reader, limit int64) (State, error) {
	return decodeRecoveryWithDir(source, "", limit)
}

func decodeRecoveryWithDir(source io.Reader, directory string, limit int64) (State, error) {
	// Read one extra byte so the limit cannot masquerade as the file's EOF.
	limited := &io.LimitedReader{R: source, N: limit + 1}
	raw, err := io.ReadAll(limited)
	if int64(len(raw)) > limit {
		return State{}, fmt.Errorf("recovery backup exceeds 32 MiB")
	}
	if err != nil {
		return State{}, err
	}
	var envelope struct {
		Version int `json:"version"`
	}
	if err := json.NewDecoder(bytes.NewReader(raw)).Decode(&envelope); err != nil {
		return State{}, err
	}
	if envelope.Version < 1 || envelope.Version > version {
		return State{}, fmt.Errorf("unsupported recovery version %d", envelope.Version)
	}
	if envelope.Version <= legacyMaxVersion {
		return decodeLegacyRecovery(raw)
	}
	return decodeShardedRecovery(raw, directory)
}

func decodeStrictJSON(raw []byte, dst any, trailingErr string) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	var extra json.RawMessage
	if trailing := decoder.Decode(&extra); !errors.Is(trailing, io.EOF) {
		return errors.New(trailingErr)
	}
	return nil
}

func decodeLegacyRecovery(raw []byte) (State, error) {
	var stored diskState
	if err := decodeStrictJSON(raw, &stored, "recovery backup has trailing data"); err != nil {
		return State{}, err
	}
	if stored.Version < 3 {
		for index := range stored.Tabs {
			stored.Tabs[index].DiskEncoding = stored.Tabs[index].Encoding
		}
	}
	if stored.Version < 5 {
		for index := range stored.Tabs {
			stored.Tabs[index].Pinned = false
		}
	}
	if stored.Version < 7 {
		for index := range stored.Tabs {
			stored.Tabs[index].Language, stored.Tabs[index].LanguageSelected = "", false
		}
	}
	if stored.Version < 8 {
		for index := range stored.Tabs {
			stored.Tabs[index].FoldedHeaders = nil
		}
	}
	if stored.Version < 9 {
		for index := range stored.Tabs {
			stored.Tabs[index].TabColor = 0
		}
	}
	if err := validate(stored.State); err != nil {
		return State{}, err
	}
	return stored.State, nil
}

func decodeShardedRecovery(raw []byte, directory string) (State, error) {
	var manifest diskManifest
	if err := decodeStrictJSON(raw, &manifest, "recovery backup has trailing data"); err != nil {
		return State{}, err
	}
	state := State{
		Active:     manifest.Active,
		Split:      manifest.Split,
		ActivePane: manifest.ActivePane,
		Divider:    manifest.Divider,
	}
	if len(manifest.Shards) > 0 {
		if directory == "" {
			return State{}, fmt.Errorf("sharded recovery requires a backing directory")
		}
		tabsDir := filepath.Join(directory, "tabs")
		info, err := os.Lstat(tabsDir)
		if err != nil {
			return State{}, err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return State{}, fmt.Errorf("recovery tabs directory is not a regular directory")
		}
		state.Tabs = make([]Tab, 0, len(manifest.Shards))
		cache := make(map[string]Tab, len(manifest.Shards))
		for _, ref := range manifest.Shards {
			if !isValidShardID(ref.ID) {
				return State{}, fmt.Errorf("invalid recovery shard id %q", ref.ID)
			}
			if cached, ok := cache[ref.ID]; ok {
				cached.FoldedHeaders = slices.Clone(cached.FoldedHeaders)
				state.Tabs = append(state.Tabs, cached)
				continue
			}
			tab, err := loadTabShard(filepath.Join(tabsDir, ref.ID+".json"), ref)
			if err != nil {
				return State{}, err
			}
			cache[ref.ID] = tab
			cloned := tab
			cloned.FoldedHeaders = slices.Clone(tab.FoldedHeaders)
			state.Tabs = append(state.Tabs, cloned)
		}
	}
	if err := validateSharded(state); err != nil {
		return State{}, err
	}
	return state, nil
}

func isValidShardID(id string) bool {
	if len(id) != shardIDHexLen {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func loadTabShard(shardPath string, ref shardRef) (Tab, error) {
	file, err := openRecoveryFile(shardPath)
	if err != nil {
		return Tab{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return Tab{}, err
	}
	if !info.Mode().IsRegular() {
		return Tab{}, fmt.Errorf("recovery shard is not a regular file")
	}
	if info.Size() > maxBytes {
		return Tab{}, fmt.Errorf("recovery tab shard exceeds 32 MiB")
	}
	limited := &io.LimitedReader{R: file, N: maxBytes + 1}
	raw, err := io.ReadAll(limited)
	if int64(len(raw)) > maxBytes {
		return Tab{}, fmt.Errorf("recovery tab shard exceeds 32 MiB")
	}
	if err != nil {
		return Tab{}, err
	}
	if ref.Size > 0 && int64(len(raw)) != ref.Size {
		return Tab{}, fmt.Errorf("recovery tab shard size mismatch")
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:shardIDHexLen/2]) != ref.ID {
		return Tab{}, fmt.Errorf("recovery tab shard checksum mismatch")
	}
	var shard tabShard
	if err := decodeStrictJSON(raw, &shard, "recovery tab shard has trailing data"); err != nil {
		return Tab{}, err
	}
	if shard.Version != version {
		return Tab{}, fmt.Errorf("unsupported recovery shard version %d", shard.Version)
	}
	return shard.Tab, nil
}

func Clear(path string) error {
	var firstErr error
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		firstErr = err
	}
	tabsDir := filepath.Join(filepath.Dir(path), "tabs")
	info, err := os.Lstat(tabsDir)
	if err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			if rmErr := os.Remove(tabsDir); rmErr != nil && firstErr == nil {
				firstErr = rmErr
			}
		} else if rmErr := os.RemoveAll(tabsDir); rmErr != nil && firstErr == nil {
			firstErr = rmErr
		}
	} else if !errors.Is(err, os.ErrNotExist) && firstErr == nil {
		firstErr = err
	}
	return firstErr
}

func validateLayout(state State) error {
	if state.Split {
		if state.ActivePane < 0 || state.ActivePane > 1 || state.Divider <= 0 || state.Divider >= 1 {
			return fmt.Errorf("invalid recovery split view")
		}
	} else if state.ActivePane != 0 || state.Divider != 0 {
		return fmt.Errorf("inactive recovery has split view state")
	}
	if len(state.Tabs) == 0 {
		if state.Active != -1 {
			return fmt.Errorf("empty recovery has an active tab")
		}
	} else if state.Active < 0 || state.Active >= len(state.Tabs) {
		return fmt.Errorf("recovery active tab is out of range")
	}
	return nil
}

func validateTabFields(tab Tab, split bool) error {
	if tab.TabColor > 5 {
		return fmt.Errorf("recovery tab has invalid color %d", tab.TabColor)
	}
	if tab.Pane < 0 || tab.Pane > 1 || !split && tab.Pane != 0 {
		return fmt.Errorf("invalid recovery pane assignment")
	}
	if tab.Name == "" || strings.IndexByte(tab.Name, 0) >= 0 || !utf8.ValidString(tab.Content) {
		return fmt.Errorf("recovery tab has invalid text")
	}
	if tab.Language != "" && !tab.LanguageSelected {
		return fmt.Errorf("recovery tab has unselected language")
	}
	if tab.LanguageSelected {
		if _, ok := syntax.LanguageByMode(tab.Language); !ok {
			return fmt.Errorf("recovery tab has unsupported language %q", tab.Language)
		}
	}
	if len(tab.FoldedHeaders) > 4096 {
		return fmt.Errorf("recovery tab has too many folds")
	}
	previous, lines := -1, strings.Count(tab.Content, "\n")+1
	for _, line := range tab.FoldedHeaders {
		if line <= previous || line >= lines {
			return fmt.Errorf("recovery tab has invalid fold header %d", line)
		}
		previous = line
	}
	if tab.Path != "" {
		if !filepath.IsAbs(tab.Path) || strings.IndexByte(tab.Path, 0) >= 0 || len(tab.DiskDigest) != 64 {
			return fmt.Errorf("recovery tab has an invalid path or digest")
		}
		if _, err := hex.DecodeString(tab.DiskDigest); err != nil {
			return fmt.Errorf("recovery digest is not hexadecimal: %w", err)
		}
	} else if tab.DiskDigest != "" {
		return fmt.Errorf("untitled recovery tab has a disk digest")
	}
	if !tab.Encoding.Valid() || !tab.DiskEncoding.Valid() || tab.LineEnding > document.CR || tab.SelectionStart < 0 || tab.SelectionEnd < 0 ||
		tab.SelectionStart > utf8.RuneCountInString(tab.Content) || tab.SelectionEnd > utf8.RuneCountInString(tab.Content) {
		return fmt.Errorf("recovery tab has invalid editor state")
	}
	if tab.LineEndings != "" {
		if len(tab.LineEndings) != strings.Count(tab.Content, "\n") || strings.IndexFunc(tab.LineEndings, func(code rune) bool { return code != 'W' && code != 'L' && code != 'M' }) >= 0 {
			return fmt.Errorf("recovery tab has invalid EOL sequence")
		}
	}
	return nil
}

func validate(state State) error {
	if err := validateLayout(state); err != nil {
		return err
	}
	total := 0
	for _, tab := range state.Tabs {
		if err := validateTabFields(tab, state.Split); err != nil {
			return err
		}
		total += tabRawSize(tab)
		if total > maxBytes {
			return fmt.Errorf("recovery backup exceeds 32 MiB")
		}
	}
	return nil
}

func validateSharded(state State) error {
	if err := validateLayout(state); err != nil {
		return err
	}
	for _, tab := range state.Tabs {
		if err := validateTabFields(tab, state.Split); err != nil {
			return err
		}
		if tabRawSize(tab) > maxBytes {
			return fmt.Errorf("recovery tab shard exceeds 32 MiB")
		}
	}
	return nil
}
