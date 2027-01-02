package largefile

import (
	"bytes"
	"container/list"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	pageSize     = 128 << 10
	cachePages   = 32
	lineStride   = 1024
	maxWindow    = 400
	MaxLineBytes = 4096
)

var ErrChanged = errors.New("large file was replaced, truncated, or rewritten")

type Progress struct {
	Size, IndexedBytes int64
	Lines              int
	Revision           uint64
	Done               bool
	Err                error
}

type Line struct {
	Number        int
	Offset        int64
	EndOffset     int64
	DisplayOffset int64
	Text          string
	Clipped       bool
}

type checkpoint struct {
	line   int
	offset int64
}

type cachedPage struct {
	offset int64
	data   []byte
}

// changeStamp identifies a file version. On file systems without a usable
// change time (some FAT/exFAT and SMB mounts) it is marked degraded and falls
// back to the last-write time plus size; callers then also compare a bounded
// head/tail content sample so external rewrites are still detected.
type changeStamp struct {
	seconds, nanoseconds int64
	size                 int64
	degraded             bool
}

type File struct {
	handle *os.File
	path   string
	ctx    context.Context
	cancel context.CancelFunc
	work   sync.WaitGroup
	close  sync.Once
	err    error
	resume chan struct{}

	mu          sync.RWMutex
	info        os.FileInfo
	openedStamp changeStamp
	stampErr    error
	// stampSample is the head/tail content baseline read at open when the
	// platform change time is unavailable. It is only used in degraded mode.
	stampSample    baselineSample
	stampSampleErr error
	progress       Progress
	checkpoints    []checkpoint
	indexScratch   []checkpoint // One page of unpublished checkpoints, owned by the index worker.
	lineStart      int64
	trailingCR     bool
	wake           func()

	cacheMu                                  sync.Mutex
	pages                                    map[int64]*list.Element
	lru                                      list.List
	longLineStart, longLineEnd, longLineNext int64
	longLineCached                           bool
}

func Open(path string) (*File, error) {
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
	ctx, cancel := context.WithCancel(context.Background())
	file := &File{
		handle: handle, path: path, ctx: ctx, cancel: cancel, info: info,
		progress: Progress{Size: info.Size(), Lines: 1}, checkpoints: []checkpoint{{line: 1}},
		resume: make(chan struct{}, 1), pages: make(map[int64]*list.Element),
	}
	file.openedStamp, file.stampErr = readChangeStamp(handle, info)
	if file.stampErr == nil && file.openedStamp.degraded {
		// Bounded to 128 KiB regardless of file size; it replaces the change
		// time as the evidence that the file did not change underneath us.
		file.stampSample, file.stampSampleErr = sampleReader(handle, info.Size())
	}
	buffer := make([]byte, pageSize+1)
	if _, err := file.indexPage(buffer); err != nil {
		_ = file.Close()
		return nil, err
	}
	file.work.Go(func() { file.index(buffer) })
	return file, nil
}

func (file *File) begin() bool {
	file.mu.Lock()
	defer file.mu.Unlock()
	if file.ctx.Err() != nil {
		return false
	}
	file.work.Add(1)
	return true
}

func (file *File) Close() error {
	file.close.Do(func() {
		file.mu.Lock()
		file.cancel()
		file.wake = nil
		file.mu.Unlock()
		file.work.Wait()
		file.err = file.handle.Close()
		file.cacheMu.Lock()
		file.pages = nil
		file.lru.Init()
		file.longLineCached = false
		file.cacheMu.Unlock()
		file.mu.Lock()
		file.checkpoints = nil
		file.indexScratch = nil
		file.mu.Unlock()
	})
	return file.err
}

func (file *File) SetWake(wake func()) {
	file.mu.Lock()
	defer file.mu.Unlock()
	if file.ctx.Err() == nil {
		file.wake = wake
	}
}

func (file *File) notify() {
	file.mu.RLock()
	wake := file.wake
	file.mu.RUnlock()
	if wake != nil {
		wake()
	}
}

func (file *File) Progress() Progress {
	file.mu.RLock()
	defer file.mu.RUnlock()
	return file.progress
}

func (file *File) index(buffer []byte) {
	lastWake := time.Now()
	for file.ctx.Err() == nil {
		done, err := file.indexPage(buffer)
		if err != nil {
			file.mu.Lock()
			file.progress.Err = err
			file.mu.Unlock()
			file.notify()
			return
		}
		if done || time.Since(lastWake) >= 100*time.Millisecond {
			file.notify()
			lastWake = time.Now()
		}
		if done {
			select {
			case <-file.ctx.Done():
				return
			case <-file.resume:
			}
		}
	}
}

func (file *File) indexPage(buffer []byte) (bool, error) {
	// Only the index worker advances the cursor. Keep the last checkpoint
	// and build the next page privately so scrolling never waits on a scan.
	file.mu.RLock()
	offset, size := file.progress.IndexedBytes, file.progress.Size
	idx := streamLineIndexer{offset: offset, lines: file.progress.Lines, lineStart: file.lineStart}
	last := file.checkpoints[len(file.checkpoints)-1]
	trailingCR := file.trailingCR
	file.mu.RUnlock()
	if offset >= size {
		file.mu.Lock()
		file.progress.Done = file.progress.IndexedBytes == file.progress.Size
		done := file.progress.Done
		file.mu.Unlock()
		return done, nil
	}
	length := int(min(int64(pageSize+1), size-offset))
	if _, err := file.handle.ReadAt(buffer[:length], offset); err != nil {
		return false, err
	}
	idx.checkpoints = append(file.indexScratch[:0], last)
	// Keep a split CRLF in one page, including a LF appended after EOF.
	limit := min(pageSize, length)
	if limit < length && buffer[limit-1] == '\r' && buffer[limit] == '\n' {
		limit++
	}
	start := 0
	if trailingCR && buffer[0] == '\n' {
		start = 1
		idx.offset++
		idx.lineStart++
		if last.line == idx.lines {
			idx.checkpoints[0].offset++
		}
	}
	_, _ = idx.Write(buffer[start:limit])
	idx.finish()
	file.indexScratch = idx.checkpoints

	// Refresh can extend the file during I/O. Publish only the page's
	// index fields and compare with the current size under the same lock.
	file.mu.Lock()
	file.checkpoints = append(file.checkpoints[:len(file.checkpoints)-1], idx.checkpoints...)
	file.lineStart, file.trailingCR = idx.lineStart, idx.trailingCR
	file.progress.Lines, file.progress.IndexedBytes = idx.lines, idx.offset
	file.progress.Done = idx.offset == file.progress.Size
	done := file.progress.Done
	file.mu.Unlock()
	return done, nil
}

func (file *File) Refresh() (bool, error) {
	if !file.begin() {
		return false, os.ErrClosed
	}
	defer file.work.Done()
	info, err := os.Stat(file.path)
	if err != nil {
		return false, err
	}
	file.cacheMu.Lock()
	defer file.cacheMu.Unlock()
	file.longLineCached = false
	file.mu.Lock()
	defer file.mu.Unlock()
	if !os.SameFile(file.info, info) || info.Size() < file.info.Size() || file.progress.Err != nil {
		return false, ErrChanged
	}
	if info.Size() == file.info.Size() {
		if !file.info.ModTime().Equal(info.ModTime()) {
			return false, ErrChanged
		}
		return false, nil
	}
	lastPage := file.info.Size() / pageSize * pageSize
	if entry := file.pages[lastPage]; entry != nil {
		delete(file.pages, lastPage)
		file.lru.Remove(entry)
	}
	file.info = info
	file.progress.Size, file.progress.Done = info.Size(), false
	file.progress.Revision++
	select {
	case file.resume <- struct{}{}:
	default:
	}
	return true, nil
}

func (file *File) CacheBytes() int {
	file.cacheMu.Lock()
	defer file.cacheMu.Unlock()
	return len(file.pages) * pageSize
}

// TrimCache releases the viewport page cache and cached long-line bounds. The
// file handle, line index and progress remain untouched; later reads rebuild
// pages on demand. It lets inactive tabs drop their per-file 4 MiB cache
// without closing the document or losing overlay state.
func (file *File) TrimCache() {
	file.cacheMu.Lock()
	defer file.cacheMu.Unlock()
	clear(file.pages)
	file.lru.Init()
	file.longLineCached = false
	file.longLineStart, file.longLineEnd, file.longLineNext = 0, 0, 0
}

// ReadAt reads physical bytes from the caller-owned base handle. It retains a
// work reference for Close, and leaves viewport cache pages undisturbed. Callers
// doing bulk work should use bounded chunks and check cancellation between them.
func (file *File) ReadAt(p []byte, off int64) (int, error) {
	if !file.begin() {
		return 0, os.ErrClosed
	}
	defer file.work.Done()
	return file.handle.ReadAt(p, off)
}

func (file *File) page(offset int64) ([]byte, error) {
	base := offset / pageSize * pageSize
	if hit := file.pages[base]; hit != nil {
		file.lru.MoveToFront(hit)
		return hit.Value.(cachedPage).data[int(offset-base):], nil
	}
	var data []byte
	if len(file.pages) == cachePages {
		entry := file.lru.Back()
		page := entry.Value.(cachedPage)
		delete(file.pages, page.offset)
		file.lru.Remove(entry)
		data = page.data[:cap(page.data)]
	} else {
		data = make([]byte, pageSize)
	}
	count, err := file.handle.ReadAt(data, base)
	if err != nil && err != io.EOF {
		return nil, err
	}
	data = data[:count]
	file.pages[base] = file.lru.PushFront(cachedPage{base, data})
	if offset-base > int64(count) {
		return nil, io.ErrUnexpectedEOF
	}
	return data[int(offset-base):], nil
}

func (file *File) Window(first, count, focusLine int, focusOffset int64, focusEnd ...int64) ([]Line, error) {
	if !file.begin() {
		return nil, os.ErrClosed
	}
	defer file.work.Done()
	file.cacheMu.Lock()
	defer file.cacheMu.Unlock()
	file.mu.RLock()
	progress, points := file.progress, file.checkpoints
	if count <= 0 || first > progress.Lines {
		file.mu.RUnlock()
		return nil, progress.Err
	}
	first = max(1, first)
	count = min(count, maxWindow, progress.Lines-first+1)
	from := sort.Search(len(points), func(index int) bool { return points[index].line > first }) - 1
	to := sort.Search(len(points), func(index int) bool { return points[index].line > first+count })
	var snapshot [maxWindow + 2]checkpoint
	points = snapshot[:copy(snapshot[:], points[from:to])]
	file.mu.RUnlock()
	start, index := points[0], 1
	lines := make([]Line, 0, count)
	for line, offset := start.line, start.offset; line < first+count; line++ {
		if err := file.ctx.Err(); err != nil {
			return nil, err
		}
		var end, next int64
		var err error
		switch {
		case line == progress.Lines:
			end, next = progress.IndexedBytes, progress.IndexedBytes
		case index < len(points) && points[index].line == line+1:
			next = points[index].offset
			end = next - 1
			if tail, err := file.page(end); err != nil {
				return nil, err
			} else if len(tail) == 0 {
				return nil, io.ErrUnexpectedEOF
			} else if tail[0] == '\n' && end > offset {
				if prev, err := file.page(end - 1); err != nil {
					return nil, err
				} else if len(prev) != 0 && prev[0] == '\r' {
					end--
				}
			}
			index++
		default:
			if file.longLineCached && file.longLineStart == offset && file.longLineNext <= progress.IndexedBytes {
				end, next = file.longLineEnd, file.longLineNext
			} else {
				end, next, err = lineBounds(file.page, offset, progress.IndexedBytes)
				if err != nil {
					return nil, err
				}
				if end-offset > pageSize {
					file.longLineStart, file.longLineEnd, file.longLineNext = offset, end, next
					file.longLineCached = true
				}
			}
		}
		if line >= first {
			shown := offset
			endOfHit := focusOffset
			if len(focusEnd) != 0 {
				endOfHit = min(end, max(focusOffset, focusEnd[0]))
			}
			if line == focusLine && (focusOffset-offset >= MaxLineBytes/2 || endOfHit-offset > MaxLineBytes) {
				context := min(int64(MaxLineBytes/4), max(0, int64(MaxLineBytes)-(endOfHit-focusOffset)))
				shown = min(max(offset, focusOffset-context), end)
			}
			length := min(int64(MaxLineBytes), end-shown)
			var value []byte
			if length > 0 {
				value = make([]byte, length)
				if err := file.readCached(value, shown); err != nil {
					return nil, err
				}
			}
			for shown > offset && len(value) > 0 && !utf8.RuneStart(value[0]) {
				shown++
				value = value[1:]
			}
			if shown+int64(len(value)) < end {
				for tail := max(0, len(value)-utf8.UTFMax+1); tail < len(value); {
					if !utf8.FullRune(value[tail:]) {
						value = value[:tail]
						break
					}
					_, width := utf8.DecodeRune(value[tail:])
					tail += width
				}
			}
			lines = append(lines, Line{Number: line, Offset: offset, EndOffset: end, DisplayOffset: shown,
				Text: string(value), Clipped: shown != offset || shown+int64(len(value)) < end})
		}
		offset = next
	}
	return lines, nil
}

func (file *File) CountRunes(start, end int64) (int, error) {
	return file.CountRunesContext(context.Background(), start, end)
}

func (file *File) CountRunesContext(ctx context.Context, start, end int64) (int, error) {
	if !file.begin() {
		return 0, os.ErrClosed
	}
	defer file.work.Done()
	if start < 0 || end < start || end > file.Progress().Size {
		return 0, io.ErrUnexpectedEOF
	}
	var buffer [pageSize + utf8.UTFMax]byte
	count, carry := 0, 0
	for offset := start; offset < end; {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		if err := file.ctx.Err(); err != nil {
			return 0, err
		}
		length := int(min(int64(pageSize), end-offset))
		read, err := file.handle.ReadAt(buffer[carry:carry+length], offset)
		if err != nil || read != length {
			if err == nil {
				err = io.ErrUnexpectedEOF
			}
			return 0, err
		}
		offset += int64(read)
		usable := carry + read
		if offset < end {
			for tail := max(0, usable-utf8.UTFMax+1); tail < usable; tail++ {
				if utf8.RuneStart(buffer[tail]) && !utf8.FullRune(buffer[tail:usable]) {
					usable = tail
					break
				}
			}
		}
		count += utf8.RuneCount(buffer[:usable])
		carry = copy(buffer[:], buffer[usable:carry+read])
	}
	return count + utf8.RuneCount(buffer[:carry]), nil
}

func (file *File) StepRune(offset, start, end int64, backward bool) (int64, error) {
	if !file.begin() {
		return 0, os.ErrClosed
	}
	defer file.work.Done()
	if start < 0 || end < start || end > file.Progress().Size || offset < start || offset > end {
		return 0, io.ErrUnexpectedEOF
	}
	var buffer [utf8.UTFMax]byte
	if backward {
		if offset == start {
			return offset, nil
		}
		length := int(min(int64(utf8.UTFMax), offset-start))
		if _, err := file.handle.ReadAt(buffer[:length], offset-int64(length)); err != nil {
			return 0, err
		}
		_, width := utf8.DecodeLastRune(buffer[:length])
		return offset - int64(width), nil
	}
	if offset == end {
		return offset, nil
	}
	length := int(min(int64(utf8.UTFMax), end-offset))
	if _, err := file.handle.ReadAt(buffer[:length], offset); err != nil {
		return 0, err
	}
	_, width := utf8.DecodeRune(buffer[:length])
	return offset + int64(width), nil
}

func (file *File) readCached(value []byte, offset int64) error {
	for len(value) > 0 {
		page, err := file.page(offset)
		if err != nil {
			return err
		}
		count := copy(value, page)
		if count == 0 {
			return io.ErrUnexpectedEOF
		}
		value = value[count:]
		offset += int64(count)
	}
	return nil
}

func lineBounds(page func(int64) ([]byte, error), offset, size int64) (end, next int64, err error) {
	for offset < size {
		chunk, err := page(offset)
		if err != nil {
			return 0, 0, err
		}
		if len(chunk) == 0 {
			return 0, 0, io.ErrUnexpectedEOF
		}
		chunk = chunk[:min(int64(len(chunk)), size-offset)]
		index := bytes.IndexAny(chunk, "\r\n")
		if index < 0 {
			offset += int64(len(chunk))
			continue
		}
		end = offset + int64(index)
		next = end + 1
		if chunk[index] == '\r' && next < size {
			tail := chunk[index+1:]
			if len(tail) == 0 {
				tail, err = page(next)
				if err != nil {
					return 0, 0, err
				}
			}
			if len(tail) != 0 && tail[0] == '\n' {
				next++
			}
		}
		return end, next, nil
	}
	return size, size, nil
}
