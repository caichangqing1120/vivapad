package largefile

import (
	"bytes"
	"container/list"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"weak"
)

var (
	ErrInsufficientSpace = errors.New("insufficient space to save large file")
	errDiskSpaceUnknown  = errors.New("free disk space is unavailable on this platform")
	// Test seams are changed only by serial tests, never while a Save is running.
	saveFreeBytes         = freeBytes
	createSaveTemp        = os.CreateTemp
	commitSaveReplacement = commitReplacement
	// Optional test hook recording physical bytes read during Save/Rebase.
	saveReadHook func(int64)

	savedCommits sync.Map // map[weak.Pointer[Overlay]]*savedCommitMeta
)

const (
	saveSpaceMargin               = 1 << 20
	defaultSaveAsPerm os.FileMode = 0644
)

type savedCommitMeta struct {
	info        os.FileInfo
	stamp       changeStamp
	stampErr    error
	size        int64
	digest      []byte
	baseline    baselineSample
	checkpoints []checkpoint
	lines       int
	lineStart   int64
	trailingCR  bool
}

func (m *savedCommitMeta) matches(info os.FileInfo, stamp changeStamp, stampErr error) bool {
	if m == nil || info == nil || m.info == nil || m.stampErr != nil || stampErr != nil {
		return false
	}
	return os.SameFile(m.info, info) &&
		info.Size() == m.size &&
		info.ModTime().Equal(m.info.ModTime()) &&
		stamp == m.stamp
}

func storeSavedCommitMeta(o *Overlay, meta *savedCommitMeta) {
	wp := weak.Make(o)
	if meta == nil {
		savedCommits.Delete(wp)
		return
	}
	if _, loaded := savedCommits.Swap(wp, meta); !loaded {
		runtime.AddCleanup(o, func(key weak.Pointer[Overlay]) {
			savedCommits.Delete(key)
		}, wp)
	}
}

func loadSavedCommitMeta(o *Overlay) (*savedCommitMeta, bool) {
	if o == nil {
		return nil, false
	}
	v, ok := savedCommits.Load(weak.Make(o))
	if !ok {
		return nil, false
	}
	meta, _ := v.(*savedCommitMeta)
	return meta, meta != nil
}

func deleteSavedCommitMeta(o *Overlay) {
	if o == nil {
		return
	}
	savedCommits.Delete(weak.Make(o))
}

type overlaySaveSnapshot struct {
	file        *File
	info        os.FileInfo
	revision    uint64
	baseline    baselineSample
	baselineErr error
	state       uint64
	version     uint64
	size        int64
	pieces      []piece
	added       []byte
}

func (o *Overlay) snapshotForSave() (overlaySaveSnapshot, error) {
	o.mu.RLock()
	defer o.mu.RUnlock()
	file := o.base
	if file == nil || o.info == nil {
		return overlaySaveSnapshot{}, ErrChanged
	}
	if !file.begin() {
		return overlaySaveSnapshot{}, os.ErrClosed
	}
	return overlaySaveSnapshot{
		file:        file,
		info:        o.info,
		revision:    o.revision,
		baseline:    o.baseline,
		baselineErr: o.baselineErr,
		state:       o.state,
		version:     o.version,
		size:        o.length(),
		pieces:      slices.Clone(o.pieces),
		added:       o.added[:len(o.added):len(o.added)],
	}, nil
}

func verifyBaseContentSnapshot(base *File, baseline baselineSample, baselineErr error) error {
	if base == nil {
		return nil
	}
	if baselineErr != nil {
		return fmt.Errorf("%w: base content sample unavailable: %v", ErrChanged, baselineErr)
	}
	current, err := openShared(base.path)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrChanged, err)
	}
	defer current.Close()
	info, err := current.Stat()
	if err != nil {
		return fmt.Errorf("%w: %v", ErrChanged, err)
	}
	if info.Size() != baseline.size {
		return ErrChanged
	}
	sample, err := sampleReader(current, info.Size())
	if err != nil {
		return fmt.Errorf("%w: %v", ErrChanged, err)
	}
	if saveReadHook != nil {
		sampleBytes := min(info.Size(), baselineSampleBytes)
		if info.Size() > baselineSampleBytes {
			sampleBytes *= 2
		}
		saveReadHook(sampleBytes)
	}
	if sample != baseline {
		return ErrChanged
	}
	return nil
}

// Save streams a stable overlay to a sibling temporary file in a single read
// pass and uses the same source verification and atomic commit as ReplaceAll.
// The overlay lock is held only for the initial snapshot and the final commit,
// so concurrent readers are not blocked during streaming I/O. Cancellation is
// checked per 128 KiB block and just before commit.
//
// Success marks this undo state clean and records committed metadata so
// OpenSaved and Rebase can adopt the new file without rereading or reindexing
// the entire file. Failures (including commit errors) remove the draft, retain
// all edits, and leave the target untouched.
func (o *Overlay) Save(ctx context.Context) error {
	snap, err := o.snapshotForSave()
	if err != nil {
		return err
	}
	defer snap.file.work.Done()
	return o.saveFromSnapshot(ctx, snap)
}

func (o *Overlay) saveFromSnapshot(ctx context.Context, snap overlaySaveSnapshot) error {
	file := snap.file
	if err := file.replaceCanceled(ctx); err != nil {
		return err
	}
	file.mu.RLock()
	stamp, stampErr := file.openedStamp, file.stampErr
	file.mu.RUnlock()
	if stampErr != nil {
		return fmt.Errorf("%w: source change tracking unavailable: %v", ErrChanged, stampErr)
	}
	resolved, err := filepath.EvalSymlinks(file.path)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrChanged, err)
	}
	verify := func() error {
		if err := file.verifyReplaceSource(ctx, snap.info, snap.revision, resolved, stamp); err != nil {
			return err
		}
		// Timestamps can be equal after an external rewrite on coarse-timestamp
		// file systems, so also compare the sampled content with the baseline.
		return verifyBaseContentSnapshot(file, snap.baseline, snap.baselineErr)
	}
	if err := verify(); err != nil {
		return err
	}
	available, err := saveFreeBytes(filepath.Dir(file.path))
	if err != nil && !errors.Is(err, errDiskSpaceUnknown) {
		return err
	}
	needed := uint64(snap.size) + saveSpaceMargin
	if err == nil && available < needed {
		return fmt.Errorf("%w: need %d bytes, available %d bytes", ErrInsufficientSpace, needed, available)
	}
	streamed, err := streamSnapshotToTemp(ctx, snap, filepath.Dir(file.path), snap.info.Mode().Perm())
	if err != nil {
		return err
	}
	defer os.Remove(streamed.tempPath)
	if o.Version() != snap.version {
		return ErrChanged
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.base != file || o.version != snap.version || o.state != snap.state {
		return ErrChanged
	}
	if err := verify(); err != nil {
		return err
	}
	if err := commitSaveReplacement(streamed.tempPath, file.path); err != nil {
		return err
	}
	meta := captureCommittedMeta(file.path, streamed)
	o.savedState, o.savedLen, o.savedDigest = o.state, snap.size, streamed.digest
	storeSavedCommitMeta(o, meta)
	return nil
}

// SaveAs streams the active overlay to targetPath, checking free space at the
// destination and delegating to Save semantics if targetPath refers to the base file
// (including via a symbolic link).
func (o *Overlay) SaveAs(ctx context.Context, targetPath string) error {
	if targetPath == "" || !filepath.IsAbs(targetPath) {
		return errors.New("save-as requires an absolute target path")
	}
	targetPath = filepath.Clean(targetPath)
	snap, err := o.snapshotForSave()
	if err != nil {
		return err
	}
	defer snap.file.work.Done()

	destPerm := defaultSaveAsPerm
	if destInfo, statErr := os.Stat(targetPath); statErr == nil {
		if os.SameFile(destInfo, snap.info) {
			return o.saveFromSnapshot(ctx, snap)
		}
		if destInfo.Mode().Perm()&0222 == 0 {
			return fmt.Errorf("%s: %w", targetPath, os.ErrPermission)
		}
		destPerm = destInfo.Mode().Perm()
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return statErr
	}

	file := snap.file
	if err := file.replaceCanceled(ctx); err != nil {
		return err
	}
	if err := verifyBaseContentSnapshot(file, snap.baseline, snap.baselineErr); err != nil {
		return err
	}
	destDir := filepath.Dir(targetPath)
	available, err := saveFreeBytes(destDir)
	if err != nil && !errors.Is(err, errDiskSpaceUnknown) {
		return err
	}
	needed := uint64(snap.size) + saveSpaceMargin
	if err == nil && available < needed {
		return fmt.Errorf("%w: need %d bytes, available %d bytes", ErrInsufficientSpace, needed, available)
	}
	streamed, err := streamSnapshotToTemp(ctx, snap, destDir, destPerm)
	if err != nil {
		return err
	}
	defer os.Remove(streamed.tempPath)
	if o.Version() != snap.version {
		return ErrChanged
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.base != file || o.version != snap.version || o.state != snap.state {
		return ErrChanged
	}
	if err := verifyBaseContentSnapshot(file, snap.baseline, snap.baselineErr); err != nil {
		return err
	}
	if curDest, curErr := os.Stat(targetPath); curErr == nil {
		if os.SameFile(curDest, snap.info) {
			return ErrChanged
		}
		if curDest.Mode().Perm()&0222 == 0 {
			return fmt.Errorf("%s: %w", targetPath, os.ErrPermission)
		}
	} else if !errors.Is(curErr, os.ErrNotExist) {
		return curErr
	}
	if _, statErr := os.Lstat(targetPath); statErr == nil {
		if err := commitSaveReplacement(streamed.tempPath, targetPath); err != nil {
			return err
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return statErr
	} else if err := os.Rename(streamed.tempPath, targetPath); err != nil {
		return err
	}
	meta := captureCommittedMeta(targetPath, streamed)
	o.savedState, o.savedLen, o.savedDigest = o.state, snap.size, streamed.digest
	storeSavedCommitMeta(o, meta)
	return nil
}

type streamedSaveResult struct {
	tempPath    string
	tempInfo    os.FileInfo
	size        int64
	digest      []byte
	baseline    baselineSample
	checkpoints []checkpoint
	lines       int
	lineStart   int64
	trailingCR  bool
}

type streamBaselineTracker struct {
	size    int64
	limit   int64
	written int64
	head    hash.Hash
	tail    hash.Hash
}

func newStreamBaselineTracker(size int64) *streamBaselineTracker {
	return &streamBaselineTracker{
		size:  size,
		limit: min(size, baselineSampleBytes),
		head:  sha256.New(),
		tail:  sha256.New(),
	}
}

func (t *streamBaselineTracker) Write(p []byte) (int, error) {
	n := int64(len(p))
	if n == 0 {
		return 0, nil
	}
	if t.written < t.limit {
		need := min(n, t.limit-t.written)
		_, _ = t.head.Write(p[:need])
	}
	tailStart := t.size - t.limit
	if t.written+n > tailStart {
		lo := max(int64(0), tailStart-t.written)
		hi := min(n, t.size-t.written)
		if lo < hi {
			_, _ = t.tail.Write(p[lo:hi])
		}
	}
	t.written += n
	return len(p), nil
}

func (t *streamBaselineTracker) sample() baselineSample {
	s := baselineSample{size: t.size}
	t.head.Sum(s.head[:0])
	t.tail.Sum(s.tail[:0])
	return s
}

type streamLineIndexer struct {
	offset      int64
	lines       int
	lineStart   int64
	pendingCR   bool
	trailingCR  bool
	checkpoints []checkpoint
}

func newStreamLineIndexer() *streamLineIndexer {
	return &streamLineIndexer{
		lines:       1,
		checkpoints: []checkpoint{{line: 1, offset: 0}},
	}
}

func (idx *streamLineIndexer) emitBreak(next int64) {
	last := idx.checkpoints[len(idx.checkpoints)-1]
	if next-idx.lineStart >= pageSize && last.line != idx.lines {
		idx.checkpoints = append(idx.checkpoints, checkpoint{idx.lines, idx.lineStart})
	}
	idx.lines++
	idx.lineStart = next
	if idx.lines-last.line >= lineStride || next-last.offset >= pageSize {
		idx.checkpoints = append(idx.checkpoints, checkpoint{idx.lines, next})
	}
}

func (idx *streamLineIndexer) Write(p []byte) (int, error) {
	start := 0
	if idx.pendingCR && len(p) > 0 {
		idx.pendingCR = false
		if p[0] == '\n' {
			idx.emitBreak(idx.offset + 1)
			start = 1
		} else {
			idx.emitBreak(idx.offset)
		}
	}
	for start < len(p) {
		rel := bytes.IndexAny(p[start:], "\r\n")
		if rel < 0 {
			break
		}
		end := start + rel
		start = end + 1
		if p[end] == '\r' {
			if start < len(p) {
				if p[start] == '\n' {
					start++
				}
				idx.emitBreak(idx.offset + int64(start))
			} else {
				idx.pendingCR = true
			}
			continue
		}
		idx.emitBreak(idx.offset + int64(start))
	}
	idx.offset += int64(len(p))
	return len(p), nil
}

func (idx *streamLineIndexer) finish() {
	if idx.pendingCR {
		idx.pendingCR = false
		idx.trailingCR = true
		idx.emitBreak(idx.offset)
	}
}

func copySaveSourceRange(ctx context.Context, file *File, output io.Writer, start, end int64, buf []byte) error {
	if start < 0 || end < start {
		return ErrChanged
	}
	for start < end {
		if err := file.replaceCanceled(ctx); err != nil {
			return err
		}
		chunk := buf[:min(int64(len(buf)), end-start)]
		count, err := file.handle.ReadAt(chunk, start)
		if saveReadHook != nil && count > 0 {
			saveReadHook(int64(count))
		}
		if count != len(chunk) || err != nil && !errors.Is(err, io.EOF) {
			return ErrChanged
		}
		written, err := output.Write(chunk)
		if err != nil {
			return err
		}
		if written != len(chunk) {
			return io.ErrShortWrite
		}
		start += int64(count)
	}
	return file.replaceCanceled(ctx)
}

func streamSnapshotToTemp(ctx context.Context, snap overlaySaveSnapshot, dir string, perm os.FileMode) (streamedSaveResult, error) {
	file := snap.file
	temp, err := createSaveTemp(dir, ".vivapad-*")
	if err != nil {
		return streamedSaveResult{}, err
	}
	tempPath := temp.Name()
	cleanup := true
	defer func() {
		_ = temp.Close()
		if cleanup {
			_ = os.Remove(tempPath)
		}
	}()
	digest := sha256.New()
	baseline := newStreamBaselineTracker(snap.size)
	indexer := newStreamLineIndexer()
	output := io.MultiWriter(temp, digest, baseline, indexer)
	var copyBuf [128 << 10]byte
	for _, p := range snap.pieces {
		if !p.added {
			if err := copySaveSourceRange(ctx, file, output, p.off, p.off+p.length, copyBuf[:]); err != nil {
				return streamedSaveResult{}, err
			}
			continue
		}
		for off, end := p.off, p.off+p.length; off < end; {
			if err := file.replaceCanceled(ctx); err != nil {
				return streamedSaveResult{}, err
			}
			next := off + min(int64(128<<10), end-off)
			chunk := snap.added[off:next]
			if n, err := output.Write(chunk); err != nil {
				return streamedSaveResult{}, err
			} else if n != len(chunk) {
				return streamedSaveResult{}, io.ErrShortWrite
			}
			off = next
		}
	}
	indexer.finish()
	if err := temp.Chmod(perm); err != nil {
		return streamedSaveResult{}, err
	}
	if err := temp.Sync(); err != nil {
		return streamedSaveResult{}, err
	}
	info, err := temp.Stat()
	if err != nil {
		return streamedSaveResult{}, err
	}
	if info.Size() != snap.size {
		return streamedSaveResult{}, io.ErrShortWrite
	}
	if err := temp.Close(); err != nil {
		return streamedSaveResult{}, err
	}
	cleanup = false
	return streamedSaveResult{
		tempPath:    tempPath,
		tempInfo:    info,
		size:        snap.size,
		digest:      digest.Sum(nil),
		baseline:    baseline.sample(),
		checkpoints: indexer.checkpoints,
		lines:       indexer.lines,
		lineStart:   indexer.lineStart,
		trailingCR:  indexer.trailingCR,
	}, nil
}

func captureCommittedMeta(targetPath string, streamed streamedSaveResult) *savedCommitMeta {
	if streamed.tempInfo == nil {
		return nil
	}
	handle, err := openShared(targetPath)
	if err != nil {
		return nil
	}
	defer handle.Close()
	info, err := handle.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	if !os.SameFile(streamed.tempInfo, info) || info.Size() != streamed.size || !info.ModTime().Equal(streamed.tempInfo.ModTime()) {
		return nil
	}
	stamp, stampErr := readChangeStamp(handle, info)
	if stampErr != nil {
		return nil
	}
	return &savedCommitMeta{
		info:        info,
		stamp:       stamp,
		stampErr:    nil,
		size:        streamed.size,
		digest:      streamed.digest,
		baseline:    streamed.baseline,
		checkpoints: streamed.checkpoints,
		lines:       streamed.lines,
		lineStart:   streamed.lineStart,
		trailingCR:  streamed.trailingCR,
	}
}

// OpenSaved opens a path committed by Save or SaveAs and reuses the line index
// computed during streaming when the opened handle matches the committed inode,
// size, modification time, and change stamp. If anything differs, it falls back
// to Open(path) so external changes are always re-indexed safely.
func (o *Overlay) OpenSaved(path string) (*File, error) {
	meta, ok := loadSavedCommitMeta(o)
	if !ok {
		return Open(path)
	}
	handle, err := openShared(path)
	if err != nil {
		return nil, err
	}
	info, err := handle.Stat()
	if err != nil || !info.Mode().IsRegular() {
		_ = handle.Close()
		if err == nil {
			err = fmt.Errorf("%s is not a regular file", path)
		}
		return nil, err
	}
	stamp, stampErr := readChangeStamp(handle, info)
	if !meta.matches(info, stamp, stampErr) {
		_ = handle.Close()
		return Open(path)
	}
	if stampErr == nil && stamp.degraded {
		// Without a change time, the committed content sample is the only
		// evidence that this is still the file Save wrote.
		if err := verifyContentSample(path, meta.baseline, nil); err != nil {
			_ = handle.Close()
			return Open(path)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	file := &File{
		handle:      handle,
		path:        path,
		ctx:         ctx,
		cancel:      cancel,
		info:        info,
		openedStamp: stamp,
		stampErr:    stampErr,
		progress: Progress{
			Size:         info.Size(),
			IndexedBytes: info.Size(),
			Lines:        meta.lines,
			Done:         true,
		},
		checkpoints: slices.Clone(meta.checkpoints),
		lineStart:   meta.lineStart,
		trailingCR:  meta.trailingCR,
		resume:      make(chan struct{}, 1),
		pages:       make(map[int64]*list.Element),
	}
	if stampErr == nil && stamp.degraded {
		file.stampSample, file.stampSampleErr = sampleReader(handle, info.Size())
	}
	buffer := make([]byte, pageSize+1)
	file.work.Go(func() { file.index(buffer) })
	return file, nil
}

// Rebase adopts a newly opened saved file, clearing the append buffer and undo
// history. It does not close either handle: ownership remains with the caller.
// Besides the saved length, the saved hash must match; reopening an unrelated
// equal-length file must not silently discard edits. When newBase matches the
// committed inode, timestamps, change stamp, and head/tail baseline recorded by
// Save/SaveAs, Rebase reuses the streaming digest without rereading the entire
// file. Edits made after Save must be undone to its save point before Rebase
// can succeed.
func (o *Overlay) Rebase(newBase *File) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if newBase == nil || o.savedDigest == nil || o.state != o.savedState {
		return ErrChanged
	}
	if !newBase.begin() {
		return os.ErrClosed
	}
	defer newBase.work.Done()
	next := NewOverlay(newBase)
	if next.info.Size() != o.savedLen {
		return ErrChanged
	}
	resolved, err := filepath.EvalSymlinks(newBase.path)
	if err != nil {
		return ErrChanged
	}
	newBase.mu.RLock()
	stamp, stampErr := newBase.openedStamp, newBase.stampErr
	newBase.mu.RUnlock()
	if stampErr != nil {
		return ErrChanged
	}
	ctx := context.Background()
	if err := newBase.verifyReplaceSource(ctx, next.info, next.revision, resolved, stamp); err != nil {
		return err
	}
	meta, hasMeta := loadSavedCommitMeta(o)
	fastVerified := hasMeta &&
		meta.matches(next.info, stamp, stampErr) &&
		next.baselineErr == nil && next.baseline == meta.baseline &&
		bytes.Equal(meta.digest, o.savedDigest)
	if !fastVerified {
		digest, err := newBase.hashReplaceSource(ctx, o.savedLen)
		if saveReadHook != nil && err == nil {
			saveReadHook(o.savedLen)
		}
		if err != nil {
			return err
		}
		if !bytes.Equal(digest, o.savedDigest) {
			return ErrChanged
		}
	}
	if err := newBase.verifyReplaceSource(ctx, next.info, next.revision, resolved, stamp); err != nil {
		return err
	}
	// The committed bytes equal the logical content, so retain the complete
	// overlay index while the newly opened base builds its own index.
	if o.lines != nil {
		o.lines.version++
		clear(o.lines.anchors)
	}
	o.base, o.info, o.revision = next.base, next.info, next.revision
	o.baseline, o.baselineErr = next.baseline, next.baselineErr
	o.pieces, o.ends = next.pieces, next.ends
	o.added, o.history, o.cursor = nil, nil, 0
	o.state, o.serial, o.savedState = 0, 0, 0
	o.version++
	o.savedLen, o.savedDigest = 0, nil
	deleteSavedCommitMeta(o)
	return nil
}
