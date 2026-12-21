// Package recovery also stores crash checkpoints for "lightweight" documents
// (16-64 MiB). Those documents stay in memory and are deliberately excluded
// from the JSON recovery/session-draft records, whose 32 MiB limit and full
// re-encoding cost do not fit them. A lightweight journal is an append-only
// sequence of CRC-framed snapshots and edits with a bounded base
// identity header. Replay returns the last complete snapshot and drops only a
// torn or damaged suffix, so a crash during a checkpoint never destroys the
// previously durable draft.
package recovery

import (
	"bufio"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"strings"

	"vivapad/internal/document"
)

const (
	lightMagic    = "VPLGHT01"
	lightVersion  = 2
	lightMaxPathB = 32 << 10

	// LightMaxBytes bounds a journal so replay cannot be turned into an
	// unbounded allocation. It fits several 64 MiB snapshots plus escapes.
	LightMaxBytes int64 = 256 << 20
	// lightMaxFrame bounds one encoded frame and the reconstructed text plus EOL data.
	lightMaxFrame = 128 << 20
)

var (
	ErrLightInvalid     = errors.New("invalid light recovery journal")
	ErrLightVersion     = errors.New("unsupported light recovery journal version")
	ErrLightTooLarge    = errors.New("light recovery journal exceeds limits")
	ErrLightBaseChanged = errors.New("light recovery base changed")
	ErrLightLocked      = errors.New("light recovery journal is locked")
)

// Tunable only for tests; production always uses the constants.
var (
	lightEntriesBeforeRotate = 32
	lightMaxBytes            = LightMaxBytes
)

var lightOrder = binary.LittleEndian
var lightCRC = crc32.MakeTable(crc32.Castagnoli)

// LightFingerprint identifies the base a journal was created against. Only the
// first and last min(size, 64 KiB) are hashed, so it is a cheap identity check,
// not a whole-file digest.
type LightFingerprint struct {
	Path    string   `json:"path,omitempty"`
	Size    int64    `json:"size,omitempty"`
	ModTime int64    `json:"mod_time,omitempty"`
	Head    [32]byte `json:"head,omitempty"`
	Tail    [32]byte `json:"tail,omitempty"`
}

// LightSnapshot is one complete, self-contained recovery checkpoint.
type LightSnapshot struct {
	Sequence         uint64              `json:"sequence"`
	Name             string              `json:"name"`
	Path             string              `json:"path,omitempty"`
	Content          string              `json:"content"`
	Encoding         document.Encoding   `json:"encoding"`
	DiskEncoding     document.Encoding   `json:"disk_encoding,omitempty"`
	LineEnding       document.LineEnding `json:"line_ending"`
	LineEndings      string              `json:"line_endings,omitempty"`
	DiskDigest       string              `json:"disk_digest,omitempty"`
	SelectionStart   int                 `json:"selection_start"`
	SelectionEnd     int                 `json:"selection_end"`
	Language         string              `json:"language,omitempty"`
	LanguageSelected bool                `json:"language_selected,omitempty"`
	FoldedHeaders    []int               `json:"folded_headers,omitempty"`
	ReadOnly         bool                `json:"read_only,omitempty"`
	Pinned           bool                `json:"pinned,omitempty"`
	TabColor         uint8               `json:"tab_color,omitempty"`
	Pane             int                 `json:"pane,omitempty"`
	RTL              bool                `json:"rtl,omitempty"`
	Dirty            bool                `json:"dirty"`
}

// LightRecovered is the result of replaying a journal.
type LightRecovered struct {
	format      int
	Fingerprint LightFingerprint
	Name        string
	Snapshot    LightSnapshot
	Found       bool
	Truncated   bool
	// Entries counts complete frames, used to size resumed rotation.
	Entries int
	// ValidBytes is the end of the last complete frame; a resumed writer
	// truncates a damaged suffix back to this offset.
	ValidBytes int64
}

type lightHeader struct {
	Version     int              `json:"version"`
	Fingerprint LightFingerprint `json:"fingerprint"`
	Name        string           `json:"name,omitempty"`
}

// LightJournalPath derives the journal name from a base path hash; user path
// text never becomes a filename.
func LightJournalPath(dir, basePath string) string {
	absolute, err := filepath.Abs(basePath)
	if err != nil {
		absolute = filepath.Clean(basePath)
	}
	sum := sha256.Sum256([]byte(absolute))
	return filepath.Join(dir, fmt.Sprintf("%x.vplight", sum))
}

func lightLockPath(path string) string {
	return path + ".lock"
}

func removeLightFile(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// acquireLightLock checks the identity after locking: a concurrent cleanup
// may have unlinked the sidecar between open and lock on Unix.
func acquireLightLock(path string, flags int) (*os.File, error) {
	lock, err := os.OpenFile(lightLockPath(path), os.O_RDWR|flags, 0600)
	if err != nil {
		return nil, err
	}
	if err := lockLightFile(lock); err != nil {
		lock.Close()
		return nil, err
	}
	held, err := lock.Stat()
	named, statErr := os.Lstat(lightLockPath(path))
	if err != nil || statErr != nil || !named.Mode().IsRegular() || !os.SameFile(held, named) {
		lock.Close()
		return nil, ErrLightLocked
	}
	return lock, nil
}

// RemoveLightLock deletes the sidecar lock file once no writer holds it.
func RemoveLightLock(path string) error {
	lock, err := acquireLightLock(path, 0)
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, ErrLightLocked) {
		return nil
	}
	if err != nil {
		return err
	}
	return releaseLightLock(lock)
}

// ComputeLightFingerprint samples an existing base.
func ComputeLightFingerprint(path string) (LightFingerprint, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return LightFingerprint{}, err
	}
	file, err := os.Open(absolute)
	if err != nil {
		return LightFingerprint{}, err
	}
	defer file.Close()
	return LightFingerprintFile(absolute, file)
}

// LightFingerprintFile samples an already-open base with at most 128 KiB of
// reads. Stat checks bracket the sampling to expose concurrent changes.
func LightFingerprintFile(path string, file *os.File) (LightFingerprint, error) {
	before, err := file.Stat()
	if err != nil {
		return LightFingerprint{}, err
	}
	if !before.Mode().IsRegular() {
		return LightFingerprint{}, ErrLightInvalid
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return LightFingerprint{}, err
	}
	fingerprint := LightFingerprint{Path: absolute, Size: before.Size(), ModTime: before.ModTime().UnixNano()}
	buffer := make([]byte, min(fingerprint.Size, 64<<10))
	if _, err := file.ReadAt(buffer, 0); err != nil && !(len(buffer) == 0 && err == io.EOF) {
		return LightFingerprint{}, err
	}
	fingerprint.Head = sha256.Sum256(buffer)
	if _, err := file.ReadAt(buffer, fingerprint.Size-int64(len(buffer))); err != nil && !(len(buffer) == 0 && err == io.EOF) {
		return LightFingerprint{}, err
	}
	fingerprint.Tail = sha256.Sum256(buffer)
	after, err := file.Stat()
	if err != nil {
		return LightFingerprint{}, err
	}
	if !os.SameFile(before, after) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		return LightFingerprint{}, ErrLightInvalid
	}
	return fingerprint, nil
}

// ReadLightHeader reads only the bounded header, so startup can validate a
// candidate's base before replaying any snapshot payload.
func ReadLightHeader(path string) (LightFingerprint, string, error) {
	file, err := os.Open(path)
	if err != nil {
		return LightFingerprint{}, "", err
	}
	defer file.Close()
	header, _, err := readLightHeader(file)
	if err != nil {
		return LightFingerprint{}, "", err
	}
	return header.Fingerprint, header.Name, nil
}

func encodeLightHeader(header lightHeader) ([]byte, error) {
	if header.Fingerprint.Size < 0 || len(header.Fingerprint.Path) > lightMaxPathB {
		return nil, ErrLightInvalid
	}
	payload, err := json.Marshal(header)
	if err != nil {
		return nil, err
	}
	if len(payload) > lightMaxPathB+4<<10 {
		return nil, ErrLightTooLarge
	}
	out := make([]byte, 12+len(payload)+4)
	copy(out, lightMagic)
	lightOrder.PutUint32(out[8:], uint32(len(payload)))
	copy(out[12:], payload)
	lightOrder.PutUint32(out[12+len(payload):], crc32.Checksum(out[:12+len(payload)], lightCRC))
	return out, nil
}

func readLightHeader(reader io.Reader) (lightHeader, int64, error) {
	var fixed [12]byte
	if _, err := io.ReadFull(reader, fixed[:]); err != nil {
		return lightHeader{}, 0, err
	}
	if string(fixed[:8]) != lightMagic {
		return lightHeader{}, 0, ErrLightInvalid
	}
	length := lightOrder.Uint32(fixed[8:])
	if length > lightMaxPathB+4<<10 {
		return lightHeader{}, 0, ErrLightTooLarge
	}
	payload := make([]byte, int(length))
	if _, err := io.ReadFull(reader, payload); err != nil {
		return lightHeader{}, 0, ErrLightInvalid
	}
	var checksum [4]byte
	if _, err := io.ReadFull(reader, checksum[:]); err != nil {
		return lightHeader{}, 0, ErrLightInvalid
	}
	header := lightHeader{}
	hash := crc32.New(lightCRC)
	hash.Write(fixed[:])
	hash.Write(payload)
	if hash.Sum32() != lightOrder.Uint32(checksum[:]) {
		return lightHeader{}, 0, ErrLightInvalid
	}
	if err := json.Unmarshal(payload, &header); err != nil {
		return lightHeader{}, 0, ErrLightInvalid
	}
	if header.Version != 1 && header.Version != lightVersion {
		return lightHeader{}, 0, ErrLightVersion
	}
	return header, int64(12 + len(payload) + 4), nil
}

// Version 2 keeps a prefix and suffix of the previous durable checkpoint.
// The metadata is JSON, followed by raw UTF-8 text and EOL bytes. Keeping
// the splice byte-oriented also handles changes inside multibyte runes.
type lightEdit struct {
	LightSnapshot
	Prefix, Suffix, EOLPrefix, EOLSuffix, InsertBytes int
}

func lightSplice(old, next string) (prefix, suffix int, insert string) {
	n := min(len(old), len(next))
	const block = 4096
	for prefix+block <= n && old[prefix:prefix+block] == next[prefix:prefix+block] {
		prefix += block
	}
	for prefix < n && old[prefix] == next[prefix] {
		prefix++
	}
	for suffix+block <= n-prefix && old[len(old)-suffix-block:len(old)-suffix] == next[len(next)-suffix-block:len(next)-suffix] {
		suffix += block
	}
	for suffix < n-prefix && old[len(old)-1-suffix] == next[len(next)-1-suffix] {
		suffix++
	}
	return prefix, suffix, next[prefix : len(next)-suffix]
}

func encodeLightFrame(prev, snapshot LightSnapshot) ([]byte, error) {
	if len(snapshot.Content)+len(snapshot.LineEndings) > lightMaxFrame {
		return nil, ErrLightTooLarge
	}
	edit := lightEdit{LightSnapshot: snapshot}
	var text, eols string
	edit.Prefix, edit.Suffix, text = lightSplice(prev.Content, snapshot.Content)
	edit.EOLPrefix, edit.EOLSuffix, eols = lightSplice(prev.LineEndings, snapshot.LineEndings)
	edit.Content, edit.LineEndings = "", ""
	edit.InsertBytes = len(text)
	meta, err := json.Marshal(edit)
	if err != nil {
		return nil, err
	}
	size := 4 + len(meta) + len(text) + len(eols)
	if size > lightMaxFrame {
		return nil, ErrLightTooLarge
	}
	out := make([]byte, 12+size)
	payload := out[12:]
	lightOrder.PutUint32(payload, uint32(len(meta)))
	copy(payload[4:], meta)
	copy(payload[4+len(meta):], text)
	copy(payload[4+len(meta)+len(text):], eols)
	lightOrder.PutUint64(out[:8], uint64(size))
	hash := crc32.New(lightCRC)
	hash.Write(out[:8])
	hash.Write(payload)
	lightOrder.PutUint32(out[8:], hash.Sum32())
	return out, nil
}

// Bounds are checked before allocation. A damaged edit leaves the previous
// snapshot usable, just like a torn full frame.
func decodeLightEdit(payload []byte, prev LightSnapshot) (LightSnapshot, bool) {
	var edit lightEdit
	if len(payload) < 4 {
		return LightSnapshot{}, false
	}
	n := int(lightOrder.Uint32(payload))
	if n < 0 || n > len(payload)-4 || json.Unmarshal(payload[4:4+n], &edit) != nil {
		return LightSnapshot{}, false
	}
	data := payload[4+n:]
	if edit.InsertBytes < 0 || edit.InsertBytes > len(data) ||
		edit.Prefix < 0 || edit.Prefix > len(prev.Content) || edit.Suffix < 0 || edit.Suffix > len(prev.Content)-edit.Prefix ||
		edit.EOLPrefix < 0 || edit.EOLPrefix > len(prev.LineEndings) || edit.EOLSuffix < 0 || edit.EOLSuffix > len(prev.LineEndings)-edit.EOLPrefix ||
		edit.Prefix+edit.Suffix+edit.EOLPrefix+edit.EOLSuffix+len(data) > lightMaxFrame {
		return LightSnapshot{}, false
	}
	edit.Content = prev.Content[:edit.Prefix] + string(data[:edit.InsertBytes]) + prev.Content[len(prev.Content)-edit.Suffix:]
	edit.LineEndings = prev.LineEndings[:edit.EOLPrefix] + string(data[edit.InsertBytes:]) + prev.LineEndings[len(prev.LineEndings)-edit.EOLSuffix:]
	return edit.LightSnapshot, true
}

// ReplayLight returns the last complete snapshot and the end offset of the
// valid prefix. It never resynchronizes after a damaged frame.
func ReplayLight(path string) (LightRecovered, error) {
	file, err := os.Open(path)
	if err != nil {
		return LightRecovered{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return LightRecovered{}, err
	}
	if !info.Mode().IsRegular() {
		return LightRecovered{}, ErrLightInvalid
	}
	if info.Size() > lightMaxBytes {
		return LightRecovered{}, ErrLightTooLarge
	}
	reader := bufio.NewReaderSize(io.LimitReader(file, info.Size()), 64<<10)
	header, offset, err := readLightHeader(reader)
	if err != nil {
		return LightRecovered{}, err
	}
	result := LightRecovered{format: header.Version, Fingerprint: header.Fingerprint, Name: header.Name, ValidBytes: offset}
	remaining := info.Size() - offset
	var lastSequence uint64
	for remaining > 0 {
		var prefix [12]byte
		if _, err := io.ReadFull(reader, prefix[:]); err != nil {
			result.Truncated = true
			return result, nil
		}
		remaining -= 12
		length := lightOrder.Uint64(prefix[:8])
		if length == 0 || length > lightMaxFrame || int64(length) > remaining {
			result.Truncated = true
			return result, nil
		}
		payload := make([]byte, int(length))
		if _, err := io.ReadFull(reader, payload); err != nil {
			result.Truncated = true
			return result, nil
		}
		hash := crc32.New(lightCRC)
		hash.Write(prefix[:8])
		hash.Write(payload)
		if hash.Sum32() != lightOrder.Uint32(prefix[8:]) {
			result.Truncated = true
			return result, nil
		}
		var snapshot LightSnapshot
		var valid bool
		if header.Version == 1 {
			valid = json.Unmarshal(payload, &snapshot) == nil
		} else {
			snapshot, valid = decodeLightEdit(payload, result.Snapshot)
		}
		if !valid || snapshot.Sequence <= lastSequence {
			result.Truncated = true
			return result, nil
		}
		lastSequence = snapshot.Sequence
		result.Snapshot = snapshot
		result.Found = true
		result.Entries++
		offset += 12 + int64(length)
		result.ValidBytes = offset
		remaining -= int64(length)
	}
	return result, nil
}

// LightWriter appends checkpoints from one worker; callers serialize appends.
type LightWriter struct {
	path     string
	header   lightHeader
	headerB  []byte
	file     *os.File
	lock     *os.File
	buffer   *bufio.Writer
	size     int64
	entries  int
	sequence uint64
	failed   bool
	previous LightSnapshot
	legacy   bool
}

// OpenLight opens or resumes a journal. A header mismatch is reported instead
// of silently attaching old edits to a different base; callers discard
// explicitly. A torn suffix is trimmed to the last complete frame.
func OpenLight(path string, fingerprint LightFingerprint, name string) (*LightWriter, LightRecovered, error) {
	if strings.HasSuffix(path, string(filepath.Separator)) || path == "" {
		return nil, LightRecovered{}, ErrLightInvalid
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, LightRecovered{}, err
	}
	if err := os.Chmod(filepath.Dir(path), 0700); err != nil {
		return nil, LightRecovered{}, err
	}
	lock, err := acquireLightLock(path, os.O_CREATE)
	if err != nil {
		return nil, LightRecovered{}, err
	}
	releaseLock := func() { _ = releaseLightLock(lock) }
	header := lightHeader{Version: lightVersion, Fingerprint: fingerprint, Name: name}
	headerB, err := encodeLightHeader(header)
	if err != nil {
		releaseLock()
		return nil, LightRecovered{}, err
	}
	existing, replayErr := ReplayLight(path)
	switch {
	case replayErr == nil:
		if existing.Fingerprint != fingerprint {
			releaseLock()
			return nil, LightRecovered{}, ErrLightBaseChanged
		}
		file, err := os.OpenFile(path, os.O_RDWR, 0600)
		if err != nil {
			releaseLock()
			return nil, LightRecovered{}, err
		}
		if err := file.Truncate(existing.ValidBytes); err != nil {
			file.Close()
			releaseLock()
			return nil, LightRecovered{}, err
		}
		if _, err := file.Seek(existing.ValidBytes, io.SeekStart); err != nil {
			file.Close()
			releaseLock()
			return nil, LightRecovered{}, err
		}
		if err := file.Sync(); err != nil {
			file.Close()
			releaseLock()
			return nil, LightRecovered{}, err
		}
		writer := &LightWriter{path: path, header: header, headerB: headerB, file: file, lock: lock,
			buffer: bufio.NewWriterSize(file, 64<<10), size: existing.ValidBytes,
			entries: existing.Entries, sequence: existing.Snapshot.Sequence, previous: existing.Snapshot, legacy: existing.format == 1}
		return writer, existing, nil
	case !errors.Is(replayErr, os.ErrNotExist):
		info, statErr := os.Stat(path)
		emptyHeader := errors.Is(replayErr, ErrLightInvalid) || errors.Is(replayErr, io.EOF) || errors.Is(replayErr, io.ErrUnexpectedEOF)
		if !emptyHeader || statErr != nil || info.Size() != 0 {
			releaseLock()
			return nil, LightRecovered{}, replayErr
		}
		// An empty file has no valid header and nothing to lose; recreate it.
	}
	if err := writeLightNew(path, headerB, nil); err != nil {
		releaseLock()
		return nil, LightRecovered{}, err
	}
	file, err := os.OpenFile(path, os.O_RDWR|os.O_APPEND, 0600)
	if err != nil {
		releaseLock()
		return nil, LightRecovered{}, err
	}
	return &LightWriter{path: path, header: header, headerB: headerB, file: file, lock: lock,
		buffer: bufio.NewWriterSize(file, 64<<10), size: int64(len(headerB))}, LightRecovered{}, nil
}

func writeLightNew(path string, headerB, frame []byte) error {
	directory := filepath.Dir(path)
	file, err := os.CreateTemp(directory, ".vivapad-light-*")
	if err != nil {
		return err
	}
	tempPath := file.Name()
	defer os.Remove(tempPath)
	if _, err := file.Write(headerB); err != nil {
		file.Close()
		return err
	}
	if len(frame) != 0 {
		if _, err := file.Write(frame); err != nil {
			file.Close()
			return err
		}
	}
	if err := file.Chmod(0600); err != nil {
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
	return os.Rename(tempPath, path)
}

// retire releases all handles after a failed checkpoint so sidecar locks do
// not survive a platform-specific write error.
func (writer *LightWriter) retire(err error) error {
	writer.failed = true
	if writer.file != nil {
		_ = writer.file.Close()
		writer.file = nil
	}
	if writer.lock != nil {
		_ = releaseLightLock(writer.lock)
		writer.lock = nil
	}
	return err
}

// Checkpoint appends an edit relative to the last fsynced state. On failure the
// writer is retired; the caller keeps the in-memory edits and can retry with a
// freshly opened journal, whose torn suffix is trimmed by OpenLight.
func (writer *LightWriter) Checkpoint(snapshot LightSnapshot) error {
	if writer.failed {
		return errors.New("light recovery writer retired after an earlier failure")
	}
	if writer.file == nil {
		return writer.retire(os.ErrClosed)
	}
	snapshot.Sequence = writer.sequence + 1
	rotate := writer.legacy || writer.entries >= lightEntriesBeforeRotate
	if !rotate {
		frame, err := encodeLightFrame(writer.previous, snapshot)
		if err != nil {
			return err
		}
		if int64(len(frame)) <= lightMaxBytes-writer.size {
			if err := writer.appendFrame(frame); err != nil {
				return writer.retire(err)
			}
			writer.previous = snapshot
			writer.sequence = snapshot.Sequence
			return nil
		}
	}
	// Rotation and migration from v1 always start with a full, independent frame.
	frame, err := encodeLightFrame(LightSnapshot{}, snapshot)
	if err != nil {
		return err
	}
	if int64(len(writer.headerB)+len(frame)) > lightMaxBytes {
		return ErrLightTooLarge
	}
	if err := writer.rotate(frame, snapshot.Sequence); err != nil {
		return writer.retire(err)
	}
	writer.previous = snapshot
	writer.legacy = false
	return nil
}

func (writer *LightWriter) appendFrame(frame []byte) error {
	if _, err := writer.buffer.Write(frame); err != nil {
		return err
	}
	if err := writer.buffer.Flush(); err != nil {
		return err
	}
	if err := writer.file.Sync(); err != nil {
		return err
	}
	writer.size += int64(len(frame))
	writer.entries++
	return nil
}

func (writer *LightWriter) rotate(frame []byte, sequence uint64) error {
	if err := writer.buffer.Flush(); err != nil {
		return err
	}
	if err := writer.file.Close(); err != nil {
		return err
	}
	writer.file = nil
	if err := writeLightNew(writer.path, writer.headerB, frame); err != nil {
		return err
	}
	file, err := os.OpenFile(writer.path, os.O_RDWR|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	writer.file = file
	writer.buffer = bufio.NewWriterSize(file, 64<<10)
	writer.size = int64(len(writer.headerB)) + int64(len(frame))
	writer.entries = 1
	writer.sequence = sequence
	return nil
}

// Sequence is the last durable snapshot's sequence number.
func (writer *LightWriter) Sequence() uint64 { return writer.sequence }

func (writer *LightWriter) Close() error { return writer.close(false) }

func (writer *LightWriter) close(remove bool) error {
	var err error
	if writer.file != nil {
		err = errors.Join(writer.buffer.Flush(), writer.file.Sync(), writer.file.Close())
		writer.file = nil
	}
	if writer.lock != nil {
		if remove {
			err = errors.Join(err, removeLightFile(writer.path), releaseLightLock(writer.lock))
		} else {
			err = errors.Join(err, writer.lock.Close())
		}
		writer.lock = nil
	}
	return err
}

// Remove deletes the journal while this writer still holds ownership.
func (writer *LightWriter) Remove() error { return writer.close(true) }

// DiscardLight refuses to remove a record still in use by another window.
func DiscardLight(path string) error {
	lock, err := acquireLightLock(path, os.O_CREATE)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return errors.Join(removeLightFile(path), releaseLightLock(lock))
}
