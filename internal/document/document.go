package document

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/text"
	"vivapad/internal/changehistory"
	"vivapad/internal/largefile"
)

type Document struct {
	Path         string
	Name         string
	Editor       *text.Editor
	RTL          bool // View state shared by clones of this document.
	lightweight  bool
	large        *largefile.File
	overlay      *largefile.ObservedOverlay
	overlaySave  *OverlaySave
	largeNewline string // cached from the immutable base, never from text.Editor
	// A committed save whose reopened base could not be verified must retain
	// the draft and keep close/reload gates armed until Rebase succeeds.
	overlayRebasePending bool

	saved            string
	savedTextLen     int
	savedTextDigest  [sha256.Size]byte
	savedHasTextHash bool
	savedDisk        []byte
	savedDiskLen     int64
	savedDigest      string
	pendingCreate    string // canonical destination reserved by a CLI tab, still absent on disk
	savedNewline     string
	savedEncoding    Encoding
	savedEOL         string
	formatHistory    *formatHistory
	newline          string
	encoding         Encoding
	recovered        bool
	eolEditor        *text.Editor
	eolRevision      uint64
	eolCacheValid    bool
	eolCacheEOL      string
	eolUniform       bool
	eolLabels        []byte
	eolCache         []string
	uniformEOL       bool

	savedMatchValid  bool
	savedMatchEditor *text.Editor
	savedMatchRev    uint64
	savedMatches     bool

	lineCountValid  bool
	lineCountEditor *text.Editor
	lineCountRev    uint64
	lineCountCursor uint64
	lineCountVal    int
	lineCountBuf    []text.LineEdit

	posCacheValid  bool
	posCacheEditor *text.Editor
	posCacheRev    uint64
	posCacheCaret  int
	posCacheLine   int
	posCacheCol    int

	lineIndex        *lineIndex
	lineIndexValid   bool
	lineIndexEditor  *text.Editor
	lineIndexRev     uint64
	lineIndexCursor  uint64
	lineIndexBuf     []text.LineEdit
	lineIndexOffsets []int64

	// history is the change-history consumer bound to historyEditor when the
	// document was created. It is never rebound in place: a replaced editor
	// retires the source and reads as an explicit unavailable history.
	history       *changehistory.Consumer
	historyEditor *text.Editor
	historyErr    error
	historyBound  bool
}

type LineEnding uint8

const (
	LF LineEnding = iota
	CRLF
	CR
)

// SavedSnapshotByteLimit is the size threshold at or above which Document stops
// retaining full heap copies of saved text and saved disk bytes, using SHA-256
// digests and byte lengths instead to avoid 3-4x resident memory inflation.
const SavedSnapshotByteLimit int64 = 4 << 20

func New(name string) *Document {
	doc := newDocument(name, text.NewEditor(""))
	doc.bindChangeHistory()
	return doc
}

// newDocument prepares a document around editor without enabling the history
// producer yet. Callers that own a final editor enable it with
// bindChangeHistory once the editor can no longer be replaced.
func newDocument(name string, editor *text.Editor) *Document {
	doc := &Document{Name: name, Editor: editor, newline: "\n", savedNewline: "\n"}
	lfCount := strings.Count(editor.String(), "\n")
	labels := bytes.Repeat([]byte{'L'}, lfCount)
	if editor.TrackLFLabels(labels, 'L', mapLFLineEndings) {
		doc.eolEditor = editor
	}
	editor.SetSavePoint()
	cursor := editor.TrackLineEdits()
	doc.lineCountValid = true
	doc.lineCountEditor = editor
	doc.lineCountRev = cursor
	doc.lineCountCursor = cursor
	doc.lineCountVal = lfCount + 1
	return doc
}

func Open(path string) (*Document, error) {
	return open(path, nil, 0)
}

func OpenWithEncoding(path string, encoding Encoding) (*Document, error) {
	if legacyCodec(encoding) == nil {
		return nil, fmt.Errorf("unsupported explicit encoding %d", encoding)
	}
	return open(path, &encoding, 0)
}

func open(path string, selected *Encoding, maxBytes int64) (*Document, error) {
	absolute, err := canonicalOpenPath(path)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", absolute)
	}
	interactive := maxBytes == 0
	if interactive {
		if info.Size() > LargeFileThreshold {
			return openLarge(absolute, selected)
		}
		maxBytes = LargeFileThreshold
	}
	file, err := readDecodedAt(absolute, selected, maxBytes)
	if errors.Is(err, ErrSearchFileTooLarge) && interactive {
		return openLarge(absolute, selected)
	}
	if err != nil {
		return nil, err
	}
	value, newline, breaks := normalizeLineEndings(file.value)
	// Build the final editor first: there is no empty editor to replace and
	// therefore no chance that a throwaway editor becomes the history source.
	doc := newDocument(filepath.Base(file.path), text.NewEditor(value))
	doc.lightweight = int64(len(file.data)) >= LightweightThreshold ||
		(int64(len(file.data)) >= LongLineThreshold && !strings.Contains(value, "\n"))
	doc.Path, doc.newline, doc.encoding = file.path, newline, file.encoding
	labels := bytes.Repeat([]byte{lineEndingCode(newline)}, strings.Count(value, "\n"))
	for index, ending := range breaks {
		labels[index] = lineEndingCode(ending)
	}
	if !doc.Editor.SetLFLabels(labels, lineEndingCode(newline)) {
		return nil, fmt.Errorf("%s: cannot initialize EOL labels", file.path)
	}
	if len(breaks) != 0 {
		doc.savedEOL = string(labels)
	}
	doc.Editor.MoveTo(0, false)
	doc.Editor.SetSavePoint()
	doc.Editor.TrackLineEdits()
	// A plain UTF-8 file without CR bytes decodes and normalizes to the exact
	// same bytes as the disk snapshot, so one SHA-256 covers both digests.
	sameBytes := file.encoding == UTF8 && bytes.IndexByte(file.data, '\r') < 0
	doc.setSavedSnapshot(value, file.data, sameBytes)
	doc.savedNewline, doc.savedEncoding = newline, file.encoding
	// Bind only after the editor is final and before the first undoable edit.
	if !doc.lightweight {
		doc.bindChangeHistory()
	} else {
		doc.Editor.TrackHistory()
	}
	return doc, nil
}

type decodedFile struct {
	path, value string
	data        []byte
	encoding    Encoding
}

func readDecodedFile(path string, selected *Encoding, maxBytes int64) (decodedFile, error) {
	absolute, err := canonicalOpenPath(path)
	if err != nil {
		return decodedFile{}, err
	}
	return readDecodedAt(absolute, selected, maxBytes)
}

func canonicalOpenPath(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(absolute)
}

func readDecodedAt(absolute string, selected *Encoding, maxBytes int64) (decodedFile, error) {
	data, err := readDocumentFile(absolute, maxBytes)
	if err != nil {
		return decodedFile{}, err
	}
	var value string
	var encoding Encoding
	if selected == nil {
		value, encoding, err = detectTextEncoding(data, strings.EqualFold(filepath.Ext(absolute), ".nfo"))
	} else {
		value, encoding, err = decodeLegacy(data, *selected)
	}
	if err != nil {
		return decodedFile{}, &DecodeError{Path: absolute, Err: err}
	}
	return decodedFile{path: absolute, value: value, data: data, encoding: encoding}, nil
}

func (doc *Document) Dirty() bool {
	if doc.large != nil {
		if doc.overlaySave != nil {
			return doc.overlaySave.dirty
		}
		return doc.recovered || doc.overlayRebasePending || doc.overlay != nil && doc.overlay.Dirty()
	}
	history := doc.syncFormatHistory()
	if doc.Path == "" && doc.savedTextLen == 0 && !doc.recovered && doc.newline == doc.savedNewline && doc.encoding == doc.savedEncoding && doc.Editor.RuneCount() == 0 && !doc.Editor.CompositionActive() {
		return false
	}
	return doc.recovered || doc.uniformEOL || !doc.Editor.AtSavePoint() || !doc.matchesSaved() || doc.newline != doc.savedNewline || doc.encoding != doc.savedEncoding || history != nil && doc.EOLSequence() != doc.savedEOL
}

func (doc *Document) MarkRecovered()  { doc.recovered = true }
func (doc *Document) Recovered() bool { return doc.recovered }

// DiskPath excludes planned CLI destinations from recovery, history and
// operations that require an existing source with a known baseline.
func (doc *Document) DiskPath() string {
	if doc.pendingCreate != "" {
		return ""
	}
	return doc.Path
}

// BindNewPath remembers the parent resolved at open time. Publishing the
// first save still requires an atomic no-replace operation.
func (doc *Document) BindNewPath(path string) error {
	if doc.Path != "" || doc.Dirty() || doc.large != nil {
		return errors.New("new path requires a blank document")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	dest, err := CanonicalSavePath(abs)
	if err != nil {
		return err
	}
	if _, err = os.Lstat(dest); !errors.Is(err, os.ErrNotExist) {
		if err == nil {
			return os.ErrExist
		}
		return err
	}
	doc.Name, doc.Path, doc.pendingCreate = filepath.Base(abs), abs, dest
	return nil
}

func (doc *Document) DiskDigest() string {
	return doc.savedDigest
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func digestString(value string) [sha256.Size]byte {
	hasher := sha256.New()
	var buf [32 << 10]byte
	for len(value) > 0 {
		n := copy(buf[:], value)
		_, _ = hasher.Write(buf[:n])
		value = value[n:]
	}
	var sum [sha256.Size]byte
	hasher.Sum(sum[:0])
	return sum
}

func (doc *Document) setSavedSnapshot(value string, data []byte, sameBytes bool) {
	doc.savedMatchValid = false
	doc.savedTextLen = len(value)
	doc.savedDiskLen = int64(len(data))
	diskSum := sha256.Sum256(data)
	doc.savedDigest = hex.EncodeToString(diskSum[:])
	if int64(len(data)) >= SavedSnapshotByteLimit || int64(len(value)) >= SavedSnapshotByteLimit {
		doc.saved = ""
		doc.savedDisk = nil
		if sameBytes {
			doc.savedTextDigest = diskSum
		} else {
			doc.savedTextDigest = digestString(value)
		}
		doc.savedHasTextHash = true
	} else {
		doc.saved = value
		doc.savedDisk = data
		doc.savedTextDigest = [sha256.Size]byte{}
		doc.savedHasTextHash = false
	}
	// The snapshot was just taken from the current editor text, so the
	// document matches its saved state until the next edit changes the revision.
	if doc.Editor != nil {
		doc.savedMatchValid = true
		doc.savedMatchEditor = doc.Editor
		doc.savedMatchRev = doc.Editor.TrackEdits()
		doc.savedMatches = true
	}
}

func (doc *Document) savedDiskSize() int64 {
	if doc.savedDisk != nil {
		return int64(len(doc.savedDisk))
	}
	return doc.savedDiskLen
}

func (doc *Document) SetLineEnding(ending LineEnding) {
	if doc.large != nil || ending != LF && ending != CRLF && ending != CR {
		return
	}
	newline := newlineFor(ending)
	labels, err := doc.currentLFLabels()
	if err != nil || newline == doc.newline && uniformLFLabels(labels, lineEndingCode(newline)) {
		return
	}
	if !doc.Editor.UnifyLFLabels(lineEndingCode(newline)) {
		return
	}
	doc.uniformEOL = doc.uniformEOL || !uniformLFLabels(labels, lineEndingCode(doc.newline))
	doc.newline = newline
	doc.clearFormatUndo()
}

func newlineFor(ending LineEnding) string {
	switch ending {
	case CRLF:
		return "\r\n"
	case CR:
		return "\r"
	default:
		return "\n"
	}
}

func (doc *Document) LineEnding() LineEnding {
	if doc.newline == "\r\n" {
		return CRLF
	}
	if doc.newline == "\r" {
		return CR
	}
	return LF
}

func (doc *Document) SetUTF8BOM(enabled bool) {
	if enabled {
		doc.SetEncoding(UTF8BOM)
	} else {
		doc.SetEncoding(UTF8)
	}
}

func (doc *Document) UTF8BOM() bool { return doc.encoding == UTF8BOM }

func (doc *Document) NewlineLabel() string {
	if doc.newline == "\r\n" {
		return "Windows (CR LF)"
	}
	if doc.newline == "\r" {
		return "Macintosh (CR)"
	}
	return "Unix (LF)"
}

func (doc *Document) Save(path string) error {
	return doc.saveWithPermission(path, nil, nil)
}

// SaveWithPermission retries an existing document through the OS authorization
// flow only when its ordinary atomic write was denied.
func (doc *Document) SaveWithPermission(path string, authorize func(string, []byte, []byte) error) error {
	return doc.saveWithPermission(path, nil, authorize)
}

func (doc *Document) saveWithPermission(path string, write func(string, []byte) error, authorize func(string, []byte, []byte) error) error {
	if doc.large != nil {
		return doc.saveOverlay(path)
	}
	if path == "" {
		path = doc.Path
	}
	absolute, err := CanonicalSavePath(path)
	if err != nil {
		return err
	}
	creating := doc.pendingCreate != "" && absolute == doc.pendingCreate
	if doc.pendingCreate != "" && !creating {
		requested, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		if requested == doc.Path {
			return ErrDiskPathRedirected
		}
	}
	sameSource := doc.DiskPath() != "" && absolute == doc.Path
	if doc.DiskPath() != "" && absolute != doc.Path {
		requested, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		if requested == doc.Path {
			return fmt.Errorf("%s no longer resolves to its original path; use Save As", doc.Name)
		}
		source, sourceErr := os.Stat(doc.Path)
		target, targetErr := os.Stat(absolute)
		sameSource = sourceErr == nil && targetErr == nil && os.SameFile(source, target)
	}
	if sameSource {
		matches, err := doc.diskMatchesSaved(absolute)
		if err != nil {
			return err
		}
		if !matches {
			return fmt.Errorf("%s changed on disk; use Save As", doc.Name)
		}
	}
	value := doc.Editor.String()
	data, err := doc.encodeForSave(value)
	if err != nil {
		return err
	}
	commitWrite := func(target string, payload []byte) error {
		if creating {
			return writeAtomicWithCommit(target, payload, nil, publishNewFile)
		}
		if sameSource && write == nil {
			return writeAtomicChecked(target, payload, func() error {
				matches, checkErr := doc.diskMatchesSaved(target)
				if checkErr != nil {
					return checkErr
				}
				if !matches {
					return fmt.Errorf("%s changed on disk; use Save As", doc.Name)
				}
				return nil
			})
		}
		if write != nil {
			return write(target, payload)
		}
		return writeAtomic(target, payload)
	}
	if err := commitWrite(absolute, data); err != nil {
		if authorize == nil || !sameSource || !errors.Is(err, os.ErrPermission) {
			return err
		}
		info, statErr := os.Stat(absolute)
		if statErr != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0222 == 0 {
			return err
		}
		original := doc.savedDisk
		if original == nil && doc.savedDigest != "" {
			var readErr error
			original, readErr = os.ReadFile(absolute)
			if readErr != nil {
				return readErr
			}
			if int64(len(original)) != doc.savedDiskLen || digest(original) != doc.savedDigest {
				return fmt.Errorf("%s changed on disk; use Save As", doc.Name)
			}
		}
		if err := authorize(absolute, original, data); err != nil {
			return err
		}
	}
	doc.Path, doc.Name = absolute, filepath.Base(absolute)
	doc.pendingCreate = ""
	doc.setSavedSnapshot(value, data, false)
	doc.savedNewline, doc.savedEncoding = doc.newline, doc.encoding
	doc.savedEOL = doc.EOLSequence()
	doc.uniformEOL = false
	doc.recovered = false
	doc.Editor.SetSavePoint()
	return nil
}

var ErrDiskPathRedirected = errors.New("file path no longer resolves to its original location")

// CheckDiskPath verifies that the document still names a regular file at its bound path.
func (doc *Document) CheckDiskPath() error {
	if doc.pendingCreate != "" {
		return os.ErrNotExist
	}
	return CheckRecordedPath(doc.Path)
}

// CheckRecordedPath verifies that a previously canonicalized path still names a regular file there.
func CheckRecordedPath(path string) error {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	if resolved != path {
		return fmt.Errorf("%w: %s", ErrDiskPathRedirected, path)
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", path)
	}
	return nil
}

// DiskMatchesSaved compares the current file with the saved bytes without
// decoding it or allocating another copy of the file.
func (doc *Document) DiskMatchesSaved() (bool, error) {
	if doc.large != nil {
		return false, ErrLargeFileReadOnly
	}
	return doc.diskMatchesSaved(doc.Path)
}

func (doc *Document) diskMatchesSaved(path string) (bool, error) {
	if doc.savedDisk != nil {
		return diskBytesMatch(path, doc.savedDisk)
	}
	if doc.savedDigest != "" {
		return diskDigestMatch(path, doc.savedDiskLen, doc.savedDigest)
	}
	return diskBytesMatch(path, nil)
}

func (doc *Document) fileMatchesSaved(file io.Reader, size int64) (bool, error) {
	if doc.savedDisk != nil {
		return fileBytesMatch(file, size, doc.savedDisk)
	}
	if doc.savedDigest != "" {
		return fileDigestMatch(file, size, doc.savedDiskLen, doc.savedDigest)
	}
	return fileBytesMatch(file, size, nil)
}

func diskDigestMatch(path string, expectedLen int64, expectedDigest string) (bool, error) {
	file, err := openDocumentFile(path)
	if err != nil {
		return false, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, nil
	}
	return fileDigestMatch(file, info.Size(), expectedLen, expectedDigest)
}

func fileDigestMatch(file io.Reader, size, expectedLen int64, expectedDigest string) (bool, error) {
	if size != expectedLen {
		return false, nil
	}
	hasher := sha256.New()
	var buffer [32 << 10]byte
	remaining := expectedLen
	for remaining > 0 {
		chunk := buffer[:min(remaining, int64(len(buffer)))]
		if _, err := io.ReadFull(file, chunk); err != nil {
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				return false, nil
			}
			return false, err
		}
		_, _ = hasher.Write(chunk)
		remaining -= int64(len(chunk))
	}
	// Check for growth after Stat as well as changes within the saved length.
	_, err := io.ReadFull(file, buffer[:1])
	if err == io.EOF {
		return hex.EncodeToString(hasher.Sum(nil)) == expectedDigest, nil
	}
	return false, err
}

func diskBytesMatch(path string, expected []byte) (bool, error) {
	file, err := openDocumentFile(path)
	if err != nil {
		return false, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, nil
	}
	return fileBytesMatch(file, info.Size(), expected)
}

func fileBytesMatch(file io.Reader, size int64, expected []byte) (bool, error) {
	if size != int64(len(expected)) {
		return false, nil
	}
	var buffer [32 << 10]byte
	for len(expected) != 0 {
		chunk := buffer[:min(len(expected), len(buffer))]
		if _, err := io.ReadFull(file, chunk); err != nil {
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				return false, nil
			}
			return false, err
		}
		if !bytes.Equal(chunk, expected[:len(chunk)]) {
			return false, nil
		}
		expected = expected[len(chunk):]
	}
	// Check for growth after Stat as well as changes within the saved length.
	_, err := io.ReadFull(file, buffer[:1])
	if err == io.EOF {
		return true, nil
	}
	return false, err
}

func (doc *Document) SaveCopy(path string) error {
	if doc.large != nil {
		return ErrLargeFileReadOnly
	}
	absolute, err := CanonicalSavePath(path)
	if err != nil {
		return err
	}
	if doc.Path != "" && absolute == doc.Path {
		return fmt.Errorf("copy destination is the active document; use Save")
	}
	data, err := doc.encodeForSave(doc.Editor.String())
	if err != nil {
		return err
	}
	return writeAtomic(absolute, data)
}

func CanonicalSavePath(path string) (string, error) {
	if path == "" {
		return "", errors.New("choose a path before saving")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if info, err := os.Lstat(absolute); err == nil {
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("%s is not a regular file", absolute)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(absolute); err == nil {
		absolute = resolved
	} else if errors.Is(err, os.ErrNotExist) {
		parent, parentErr := filepath.EvalSymlinks(filepath.Dir(absolute))
		if parentErr != nil {
			return "", parentErr
		}
		absolute = filepath.Join(parent, filepath.Base(absolute))
	} else {
		return "", err
	}
	return absolute, nil
}

func (doc *Document) ValidateEncoding() error {
	_, err := doc.encodeForSave(doc.Editor.String())
	return err
}

// SaveDiffersFromSnapshot compares save output with the captured disk snapshot
// without reading or writing the current file.
func (doc *Document) SaveDiffersFromSnapshot() (bool, error) {
	data, err := doc.encodeForSave(doc.Editor.String())
	if err != nil {
		return false, err
	}
	if doc.savedDisk != nil {
		return !bytes.Equal(data, doc.savedDisk), nil
	}
	if doc.savedDigest != "" {
		return int64(len(data)) != doc.savedDiskLen || digest(data) != doc.savedDigest, nil
	}
	return len(data) != 0, nil
}

func (doc *Document) encodeForSave(value string) ([]byte, error) {
	physical, err := doc.physicalValue(value)
	if err != nil {
		return nil, err
	}
	return encodeText(physical, doc.encoding)
}

func writeAtomic(path string, data []byte) error {
	return writeAtomicChecked(path, data, nil)
}

func writeAtomicChecked(path string, data []byte, preCommit func() error) error {
	return writeAtomicWithCommit(path, data, preCommit, os.Rename)
}

func writeAtomicWithCommit(path string, data []byte, preCommit func() error, commit func(string, string) error) (err error) {
	mode := os.FileMode(0644)
	if info, statErr := os.Stat(path); statErr == nil {
		mode = info.Mode().Perm()
		if mode&0222 == 0 {
			return fmt.Errorf("%s: %w", path, os.ErrPermission)
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return statErr
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".vivapad-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err = file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err = file.Chmod(mode); err != nil {
		file.Close()
		return err
	}
	if err = file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	if preCommit != nil {
		if err = preCommit(); err != nil {
			return err
		}
	}
	return commit(file.Name(), path)
}

func (doc *Document) Find(query string, backward bool) bool {
	found, _ := doc.FindWith(query, SearchOptions{}, backward)
	return found
}

func (doc *Document) ReplaceCurrent(query, replacement string) bool {
	replaced, _ := doc.ReplaceCurrentWith(query, replacement, SearchOptions{})
	return replaced
}

func (doc *Document) ReplaceAll(query, replacement string) int {
	count, _ := doc.ReplaceAllWith(query, replacement, SearchOptions{})
	return count
}

func (doc *Document) matchesSaved() bool {
	if doc.Editor == nil {
		return doc.savedTextLen == 0
	}
	rev := doc.Editor.TrackEdits()
	if doc.savedMatchValid && doc.savedMatchEditor == doc.Editor && doc.savedMatchRev == rev {
		return doc.savedMatches
	}
	var matches bool
	if doc.savedHasTextHash {
		value := doc.Editor.String()
		matches = len(value) == doc.savedTextLen && digestString(value) == doc.savedTextDigest
	} else {
		matches = doc.Editor.String() == doc.saved
	}
	doc.savedMatchValid = true
	doc.savedMatchEditor = doc.Editor
	doc.savedMatchRev = rev
	doc.savedMatches = matches
	return matches
}

func (doc *Document) Position() (line, column int) {
	editor := doc.Editor
	if editor == nil {
		return 1, 1
	}
	rev := editor.TrackEdits()
	caret := editor.Caret()
	if doc.posCacheValid && doc.posCacheEditor == editor && doc.posCacheRev == rev && doc.posCacheCaret == caret {
		return doc.posCacheLine, doc.posCacheCol
	}
	if doc.lineIndex == nil || doc.lineIndexEditor != editor || !doc.lineIndexValid {
		doc.rebuildLineIndex(editor, rev)
	} else if doc.lineIndexRev != rev {
		if !doc.syncLineIndex(editor, rev) {
			doc.rebuildLineIndex(editor, rev)
		}
	}
	byteOffset := int64(editor.ByteOffset(caret))
	ordinal, lineStart := doc.lineIndex.lineAtByte(byteOffset)
	lineStartRune := editor.RuneIndex(int(lineStart))
	line = ordinal + 1
	column = caret - lineStartRune + 1
	if column < 1 {
		column = 1
	}
	doc.posCacheValid = true
	doc.posCacheEditor = editor
	doc.posCacheRev = rev
	doc.posCacheCaret = caret
	doc.posCacheLine = line
	doc.posCacheCol = column
	return line, column
}

func (doc *Document) rebuildLineIndex(editor *text.Editor, rev uint64) {
	doc.lineIndex = buildLineIndex(editor.String())
	doc.lineIndexValid = true
	doc.lineIndexEditor = editor
	doc.lineIndexRev = rev
	doc.lineIndexCursor = editor.TrackLineEdits()
}

func (doc *Document) syncLineIndex(editor *text.Editor, rev uint64) bool {
	if doc.lineIndex == nil || !doc.lineIndexValid || doc.lineIndexEditor != editor {
		return false
	}
	if doc.lineIndexRev == rev {
		return true
	}
	edits, next, complete := editor.LineEditsSince(doc.lineIndexCursor, doc.lineIndexBuf[:0])
	doc.lineIndexBuf = edits[:0]
	if !complete {
		return false
	}
	if len(edits) == 0 {
		doc.lineIndexCursor = next
		doc.lineIndexRev = rev
		return true
	}
	hasInsertedNewline := false
	for _, edit := range edits {
		if edit.InsertedLines > 0 {
			hasInsertedNewline = true
			break
		}
	}
	var value string
	if hasInsertedNewline {
		// Inserted newline byte positions are not part of LineEdit. A single
		// primitive edit can read them from the final snapshot; batches with
		// inserted newlines fall back to a full rebuild.
		if len(edits) != 1 {
			return false
		}
		value = editor.String()
	}
	for _, edit := range edits {
		if edit.Line < 0 || edit.Line >= doc.lineIndex.totalLines {
			return false
		}
		if edit.RemovedLines < 0 || edit.InsertedLines < 0 || edit.Inserted < 0 || edit.Removed < 0 {
			return false
		}
		if edit.InsertedLines > 0 {
			if edit.Start < 0 || edit.Start+edit.Inserted > len(value) {
				return false
			}
			inserted := value[edit.Start : edit.Start+edit.Inserted]
			offsets := doc.lineIndexOffsets[:0]
			for i := 0; i < len(inserted); i++ {
				if inserted[i] == '\n' {
					offsets = append(offsets, int64(edit.Start+i+1))
				}
			}
			doc.lineIndexOffsets = offsets[:0]
			if len(offsets) != edit.InsertedLines {
				return false
			}
			if !doc.lineIndex.replaceLines(edit.Line, edit.RemovedLines, offsets, int64(edit.Inserted-edit.Removed)) {
				return false
			}
		} else if edit.RemovedLines > 0 {
			if !doc.lineIndex.replaceLines(edit.Line, edit.RemovedLines, nil, int64(edit.Inserted-edit.Removed)) {
				return false
			}
		} else if !doc.lineIndex.applyNoNewline(edit.Line, int64(edit.Inserted-edit.Removed)) {
			return false
		}
	}
	doc.lineIndexCursor = next
	doc.lineIndexRev = rev
	return true
}

func (doc *Document) LineCount() int {
	if doc.large != nil {
		return doc.LargeLineCount()
	}
	rev := doc.Editor.TrackEdits()
	if doc.lineCountValid && doc.lineCountEditor == doc.Editor {
		if doc.lineCountRev == rev {
			return doc.lineCountVal
		}
		edits, next, complete := doc.Editor.LineEditsSince(doc.lineCountCursor, doc.lineCountBuf[:0])
		doc.lineCountBuf = edits[:0]
		if complete {
			for _, edit := range edits {
				doc.lineCountVal += edit.InsertedLines - edit.RemovedLines
			}
			if doc.lineCountVal < 1 {
				doc.lineCountVal = 1
			}
			doc.lineCountCursor = next
			doc.lineCountRev = rev
			return doc.lineCountVal
		}
	}
	cursor := doc.Editor.TrackLineEdits()
	count := strings.Count(doc.Editor.String(), "\n") + 1
	doc.lineCountValid = true
	doc.lineCountEditor = doc.Editor
	doc.lineCountRev = rev
	doc.lineCountCursor = cursor
	doc.lineCountVal = count
	return count
}
