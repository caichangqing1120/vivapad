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

func Save(path string, state State) error {
	return save(path, state, new(bytes.Buffer))
}

// encodeTabShard keeps the v10 wire bytes (and hence shard IDs) identical to
// json.Marshal. Encoding the whole tab at once would also build a second
// document-sized copy in encoding/json's temporary buffer.
func encodeTabShard(dst *bytes.Buffer, tab Tab) error {
	content := tab.Content
	tab.Content = ""
	metadata, err := json.Marshal(tabShard{Version: version, Tab: tab})
	if err != nil {
		return err
	}
	// An embedded quote in a metadata value is escaped, so only the field
	// itself can contain the following sequence.
	const field = `,"content":"`
	before, after, ok := bytes.Cut(metadata, []byte(field+`"`))
	if !ok {
		return errors.New("missing recovery content field")
	}
	dst.Reset()
	dst.Grow(min(maxBytes, len(metadata)+len(content)+strings.Count(content, "\n")))
	dst.Write(before)
	dst.WriteString(field)
	// The caller has validated UTF-8. Split only at rune boundaries, so
	// escaping each part independently gives exactly the same JSON string.
	var piece bytes.Buffer
	enc := json.NewEncoder(&piece)
	// Reuse one string header when passing each piece through Encode's
	// interface. The encoder consumes it synchronously.
	var part string
	for len(content) > 0 {
		n := min(len(content), 64<<10)
		for n > 0 && n < len(content) && !utf8.RuneStart(content[n]) {
			n--
		}
		if n == 0 {
			return errors.New("invalid recovery content")
		}
		piece.Reset()
		part = content[:n]
		if err := enc.Encode(&part); err != nil {
			return err
		}
		// Encode surrounds the string with quotes and appends a newline.
		dst.Write(piece.Bytes()[1 : piece.Len()-2])
		content = content[n:]
	}
	dst.WriteByte('"')
	dst.Write(after)
	return nil
}

func save(path string, state State, shardBuf *bytes.Buffer) error {
	if err := validateLayout(state); err != nil {
		return err
	}
	for _, tab := range state.Tabs {
		if err := validateTabFields(tab, state.Split); err != nil {
			return err
		}
		if !tabFitsLimit(tab, maxBytes) {
			return fmt.Errorf("recovery backup exceeds 32 MiB")
		}
	}

	directory := filepath.Dir(path)
	if err := ensurePrivateDir(directory, "recovery"); err != nil {
		return err
	}
	tabsDir := filepath.Join(directory, "tabs")
	if len(state.Tabs) > 0 {
		if err := ensurePrivateDir(tabsDir, "recovery tabs"); err != nil {
			return err
		}
	}

	manifest := diskManifest{
		Version:    version,
		Active:     state.Active,
		Split:      state.Split,
		ActivePane: state.ActivePane,
		Divider:    state.Divider,
		Shards:     make([]shardRef, 0, len(state.Tabs)),
	}
	activeIDs := make(map[string]struct{}, len(state.Tabs))
	var createdShardPaths []string
	committed := false
	defer func() {
		if !committed {
			for _, p := range createdShardPaths {
				_ = os.Remove(p)
			}
		}
	}()

	for _, tab := range state.Tabs {
		if err := encodeTabShard(shardBuf, tab); err != nil {
			return err
		}
		shardBytes := shardBuf.Bytes()
		if len(shardBytes) > maxBytes {
			return fmt.Errorf("recovery backup exceeds 32 MiB")
		}
		sum := sha256.Sum256(shardBytes)
		id := hex.EncodeToString(sum[:shardIDHexLen/2])
		size := int64(len(shardBytes))
		manifest.Shards = append(manifest.Shards, shardRef{
			ID:   id,
			Size: size,
		})
		if _, seen := activeIDs[id]; seen {
			continue
		}
		activeIDs[id] = struct{}{}
		shardPath := filepath.Join(tabsDir, id+".json")
		if shardAlreadyPersisted(shardPath, size) {
			continue
		}
		if err := writeAtomicPrivate(tabsDir, ".vivapad-tab-*", shardPath, shardBytes); err != nil {
			return err
		}
		createdShardPaths = append(createdShardPaths, shardPath)
	}

	manifestBytes, err := json.Marshal(manifest)
	if err != nil {
		return err
	}
	if len(manifestBytes) > maxBytes {
		return fmt.Errorf("recovery backup exceeds 32 MiB")
	}

	if err := writeAtomicPrivate(directory, ".vivapad-recovery-*", path, manifestBytes); err != nil {
		return err
	}
	committed = true
	pruneUnusedShards(tabsDir, activeIDs)
	return nil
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
		if strings.HasPrefix(name, ".vivapad-tab-") {
			_ = os.Remove(filepath.Join(tabsDir, name))
			continue
		}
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
	// A byte expands by at most five more bytes. Once all remaining
	// bytes fit even at that rate, no more scanning is necessary.
	left := size - 2*len(tabs)
	for _, tab := range tabs {
		for i := 0; i < len(tab.Content); i++ {
			c := tab.Content[i]
			switch {
			case c == '"' || c == '\\' || c == '\b' || c == '\f' || c == '\n' || c == '\r' || c == '\t':
				size++
			case c < ' ' || c == '<' || c == '>' || c == '&':
				size += 5
			case c == 0xe2 && i+2 < len(tab.Content) && tab.Content[i+1] == 0x80 && (tab.Content[i+2] == 0xa8 || tab.Content[i+2] == 0xa9):
				size += 3 // JSON escapes U+2028 and U+2029 even with HTML escaping off.
			}
			if size > limit {
				return false
			}
			if i&4095 == 4095 && left-i-1 <= (limit-size)/5 {
				return true
			}
		}
		left -= len(tab.Content)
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
	newlines := 0
	if len(tab.FoldedHeaders) != 0 || tab.LineEndings != "" {
		newlines = strings.Count(tab.Content, "\n")
	}
	previous := -1
	for _, line := range tab.FoldedHeaders {
		if line <= previous || line > newlines {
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
	// A valid UTF-8 string holds at least ceil(bytes/UTFMax) runes.
	// Only a selection past that lower bound needs an exact count.
	end := max(tab.SelectionStart, tab.SelectionEnd)
	if !tab.Encoding.Valid() || !tab.DiskEncoding.Valid() || tab.LineEnding > document.CR || tab.SelectionStart < 0 || tab.SelectionEnd < 0 ||
		end > len(tab.Content)/utf8.UTFMax && end > utf8.RuneCountInString(tab.Content) {
		return fmt.Errorf("recovery tab has invalid editor state")
	}
	if tab.LineEndings != "" {
		if len(tab.LineEndings) != newlines || strings.IndexFunc(tab.LineEndings, func(code rune) bool { return code != 'W' && code != 'L' && code != 'M' }) >= 0 {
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
