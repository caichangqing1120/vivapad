package largefile

import (
	"errors"
	"io"
	"os"
	"sort"
	"sync/atomic"
)

// OverlaySnapshot is an immutable, viewport-cache-free view of an Overlay.
//
// Capturing copies the ordered piece table, end offsets and the visible prefix
// of the append buffer under the overlay read lock. Reads then go straight to
// the base file handle with concurrent-safe ReadAt calls: they never take
// base.cacheMu and never evict or populate the 32-page viewport LRU that the
// renderer depends on. Background searches therefore cannot disturb what the
// user is looking at.
//
// The snapshot keeps a work reference on the base File so Close can wait for
// in-flight reads. Callers must call Close when done.
type OverlaySnapshot struct {
	version uint64
	base    *File
	pieces  []piece
	ends    []int64
	added   []byte
	size    int64
	closed  atomic.Bool
}

// SnapshotReaderAt captures an immutable reader over the current overlay.
func (o *Overlay) SnapshotReaderAt() (*OverlaySnapshot, error) {
	o.mu.RLock()
	version := o.version
	size := o.length()
	pieces := make([]piece, len(o.pieces))
	copy(pieces, o.pieces)
	ends := make([]int64, len(o.ends))
	copy(ends, o.ends)
	// Freeze the visible length. Later edits append past it (or reallocate);
	// they never rewrite bytes the snapshot can see.
	added := o.added[:len(o.added):len(o.added)]
	base := o.base
	o.mu.RUnlock()

	if base != nil && !base.begin() {
		return nil, os.ErrClosed
	}
	return &OverlaySnapshot{
		version: version,
		base:    base,
		pieces:  pieces,
		ends:    ends,
		added:   added,
		size:    size,
	}, nil
}

// Close releases the base read lease. It is safe to call once; further calls
// are no-ops.
func (s *OverlaySnapshot) Close() {
	if s == nil || !s.closed.CompareAndSwap(false, true) {
		return
	}
	if s.base != nil {
		s.base.work.Done()
	}
}

// Size returns the immutable snapshot length.
func (s *OverlaySnapshot) Size() int64 { return s.size }

// Version returns the overlay version the snapshot captured.
func (s *OverlaySnapshot) Version() uint64 { return s.version }

// ReadAt reads logical overlay bytes through the immutable piece table.
func (s *OverlaySnapshot) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, errors.New("negative overlay offset")
	}
	if len(p) == 0 {
		return 0, nil
	}
	if off >= s.size {
		return 0, io.EOF
	}
	index := sort.Search(len(s.ends), func(i int) bool { return s.ends[i] > off })
	read := 0
	for index < len(s.pieces) && read < len(p) {
		part := s.pieces[index]
		start := s.ends[index] - part.length
		skip := off - start
		if skip < 0 || skip > part.length {
			return read, io.ErrUnexpectedEOF
		}
		length := min(int64(len(p)-read), part.length-skip)
		chunk := p[read : read+int(length)]
		if part.added {
			copy(chunk, s.added[part.off+skip:part.off+skip+int64(len(chunk))])
			read += len(chunk)
		} else {
			if s.base == nil {
				return read, os.ErrClosed
			}
			n, err := s.base.handle.ReadAt(chunk, part.off+skip)
			if n != len(chunk) {
				if err == nil {
					err = io.ErrUnexpectedEOF
				}
				return read + n, err
			}
			read += n
		}
		off += int64(len(chunk))
		index++
	}
	if read < len(p) {
		return read, io.EOF
	}
	return read, nil
}
