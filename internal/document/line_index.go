package document

import (
	"math"
	"sort"
	"strings"
)

// lineIndexChunkLines bounds how many line starts a single chunk holds. Chunks
// keep suffix byte-offset shifts O(number of chunks) instead of O(lines) and
// keep Position's lookup O(log chunks + log chunk).
const lineIndexChunkLines = 256

type lineIndexChunk struct {
	base     int64   // absolute byte offset of the chunk's first line start
	offsets  []int32 // line-start offsets relative to base; offsets[0] == 0
	lineBase int     // 0-based ordinal of the chunk's first line
}

// lineIndex maps byte offsets to 0-based line ordinals and line-start byte
// offsets. It mirrors the naive strings.Count(prefix, "\n") definition of a
// line: only '\n' starts a new line; '\r' is an ordinary rune.
type lineIndex struct {
	chunks     []lineIndexChunk
	totalLines int
}

func buildLineIndex(value string) *lineIndex {
	idx := &lineIndex{totalLines: 1}
	idx.chunks = []lineIndexChunk{{base: 0, offsets: []int32{0}, lineBase: 0}}
	for start := 0; ; {
		i := strings.IndexByte(value[start:], '\n')
		if i < 0 {
			break
		}
		start += i + 1
		idx.appendLineStart(int64(start))
	}
	return idx
}

func (idx *lineIndex) appendLineStart(offset int64) {
	last := &idx.chunks[len(idx.chunks)-1]
	rel := offset - last.base
	if len(last.offsets) < lineIndexChunkLines && rel >= 0 && rel <= math.MaxInt32 {
		last.offsets = append(last.offsets, int32(rel))
		idx.totalLines++
		return
	}
	idx.chunks = append(idx.chunks, lineIndexChunk{
		base:     offset,
		offsets:  make([]int32, 1, lineIndexChunkLines),
		lineBase: idx.totalLines,
	})
	idx.totalLines++
}

// startOf returns the byte offset of a valid zero-based line ordinal.
func (idx *lineIndex) startOf(ordinal int) int {
	ci := sort.Search(len(idx.chunks), func(i int) bool { return idx.chunks[i].lineBase > ordinal }) - 1
	ch := &idx.chunks[ci]
	return int(ch.base) + int(ch.offsets[ordinal-ch.lineBase])
}

// lineAtByte returns the 0-based line ordinal containing byte offset and that
// line's starting byte offset. off is clamped to the document's first line.
func (idx *lineIndex) lineAtByte(off int64) (ordinal int, lineStart int64) {
	if len(idx.chunks) == 0 {
		return 0, 0
	}
	if off < 0 {
		off = 0
	}
	ci := sort.Search(len(idx.chunks), func(i int) bool { return idx.chunks[i].base > off }) - 1
	if ci < 0 {
		ci = 0
	}
	ch := &idx.chunks[ci]
	rel := off - ch.base
	j := sort.Search(len(ch.offsets), func(k int) bool { return int64(ch.offsets[k]) > rel }) - 1
	if j < 0 {
		j = 0
	}
	return ch.lineBase + j, ch.base + int64(ch.offsets[j])
}

// splitAt ensures a chunk boundary at line ordinal and returns the chunk index
// whose first line is ordinal. ordinal may equal totalLines (end boundary).
func (idx *lineIndex) splitAt(ordinal int) int {
	if ordinal <= 0 {
		return 0
	}
	if ordinal >= idx.totalLines {
		return len(idx.chunks)
	}
	ci := sort.Search(len(idx.chunks), func(i int) bool { return idx.chunks[i].lineBase > ordinal }) - 1
	if ci < 0 {
		ci = 0
	}
	ch := &idx.chunks[ci]
	local := ordinal - ch.lineBase
	if local <= 0 {
		return ci
	}
	if local >= len(ch.offsets) {
		return ci + 1
	}
	baseShift := int64(ch.offsets[local])
	rightOffsets := make([]int32, len(ch.offsets)-local)
	for i := range rightOffsets {
		rightOffsets[i] = ch.offsets[local+i] - ch.offsets[local]
	}
	right := lineIndexChunk{base: ch.base + baseShift, offsets: rightOffsets, lineBase: ordinal}
	ch.offsets = ch.offsets[:local]
	idx.chunks = append(idx.chunks, lineIndexChunk{})
	copy(idx.chunks[ci+2:], idx.chunks[ci+1:])
	idx.chunks[ci+1] = right
	return ci + 1
}

// applyNoNewline shifts every line start strictly after lineOrdinal by
// deltaBytes. It is the O(chunks + chunkLines) fast path for ordinary typing.
func (idx *lineIndex) applyNoNewline(lineOrdinal int, deltaBytes int64) bool {
	if lineOrdinal < 0 || lineOrdinal >= idx.totalLines {
		return false
	}
	if deltaBytes == 0 {
		return true
	}
	ci := sort.Search(len(idx.chunks), func(i int) bool { return idx.chunks[i].lineBase > lineOrdinal }) - 1
	if ci < 0 {
		ci = 0
	}
	ch := &idx.chunks[ci]
	local := lineOrdinal - ch.lineBase
	if local < 0 || local >= len(ch.offsets) {
		return false
	}
	if deltaBytes < math.MinInt32 || deltaBytes > math.MaxInt32 {
		return false
	}
	for i := local + 1; i < len(ch.offsets); i++ {
		next := int64(ch.offsets[i]) + deltaBytes
		if next < 0 || next > math.MaxInt32 {
			return false
		}
		ch.offsets[i] = int32(next)
	}
	for i := ci + 1; i < len(idx.chunks); i++ {
		next := idx.chunks[i].base + deltaBytes
		if next < 0 {
			return false
		}
		idx.chunks[i].base = next
	}
	return true
}

// replaceLines removes removedLines line starts after lineOrdinal, inserts
// insertedOffsets (absolute byte offsets in the new text) at that position, and
// shifts the surviving suffix by deltaBytes. The line start at lineOrdinal
// itself is unchanged.
func (idx *lineIndex) replaceLines(lineOrdinal, removedLines int, insertedOffsets []int64, deltaBytes int64) bool {
	if lineOrdinal < 0 || lineOrdinal >= idx.totalLines || removedLines < 0 || removedLines > idx.totalLines-1-lineOrdinal {
		return false
	}
	if deltaBytes < math.MinInt32 || deltaBytes > math.MaxInt32 {
		return false
	}
	// Common case: inserting lines without removing any and the previous chunk
	// has room. Append in place and only shift suffix chunk bases.
	if removedLines == 0 && len(insertedOffsets) > 0 {
		ci := sort.Search(len(idx.chunks), func(i int) bool { return idx.chunks[i].lineBase > lineOrdinal }) - 1
		if ci < 0 {
			ci = 0
		}
		ch := &idx.chunks[ci]
		if local := lineOrdinal - ch.lineBase; local == len(ch.offsets)-1 && len(ch.offsets)+len(insertedOffsets) <= lineIndexChunkLines {
			valid := true
			relOffsets := make([]int32, len(insertedOffsets))
			for i, off := range insertedOffsets {
				rel := off - ch.base
				if rel < 0 || rel > math.MaxInt32 {
					valid = false
					break
				}
				relOffsets[i] = int32(rel)
			}
			if valid {
				ch.offsets = append(ch.offsets, relOffsets...)
				idx.totalLines += len(insertedOffsets)
				for i := ci + 1; i < len(idx.chunks); i++ {
					idx.chunks[i].base += deltaBytes
					idx.chunks[i].lineBase += len(insertedOffsets)
				}
				return true
			}
		}
	}

	a := idx.splitAt(lineOrdinal + 1)
	b := idx.splitAt(lineOrdinal + 1 + removedLines)
	// shift surviving suffix chunks
	for i := b; i < len(idx.chunks); i++ {
		idx.chunks[i].base += deltaBytes
	}
	newChunks := make([]lineIndexChunk, 0, (len(insertedOffsets)+lineIndexChunkLines-1)/lineIndexChunkLines)
	for i := 0; i < len(insertedOffsets); i += lineIndexChunkLines {
		end := min(i+lineIndexChunkLines, len(insertedOffsets))
		base := insertedOffsets[i]
		offsets := make([]int32, end-i)
		for j := i; j < end; j++ {
			rel := insertedOffsets[j] - base
			if rel < 0 || rel > math.MaxInt32 {
				return false
			}
			offsets[j-i] = int32(rel)
		}
		newChunks = append(newChunks, lineIndexChunk{base: base, offsets: offsets})
	}
	oldLen := len(idx.chunks)
	removedChunks := b - a
	newTotal := oldLen - removedChunks + len(newChunks)
	chunks := make([]lineIndexChunk, newTotal)
	copy(chunks, idx.chunks[:a])
	copy(chunks[a:], newChunks)
	copy(chunks[a+len(newChunks):], idx.chunks[b:])
	idx.chunks = chunks
	idx.totalLines = idx.totalLines - removedLines + len(insertedOffsets)
	idx.normalize()
	return idx.totalLines > 0
}

func (idx *lineIndex) normalize() {
	if len(idx.chunks) == 0 {
		idx.chunks = []lineIndexChunk{{base: 0, offsets: []int32{0}, lineBase: 0}}
		idx.totalLines = max(1, idx.totalLines)
		return
	}
	out := idx.chunks[:0]
	lineBase := 0
	for _, ch := range idx.chunks {
		if len(ch.offsets) == 0 {
			continue
		}
		if len(out) > 0 {
			prev := &out[len(out)-1]
			combined := len(prev.offsets) + len(ch.offsets)
			if combined <= lineIndexChunkLines {
				// Only merge when the relative offsets remain representable.
				ok := true
				relOffsets := make([]int32, len(ch.offsets))
				for i, off := range ch.offsets {
					rel := ch.base - prev.base + int64(off)
					if rel < 0 || rel > math.MaxInt32 {
						ok = false
						break
					}
					relOffsets[i] = int32(rel)
				}
				if ok {
					prev.offsets = append(prev.offsets, relOffsets...)
					continue
				}
			}
		}
		ch.lineBase = lineBase
		lineBase += len(ch.offsets)
		out = append(out, ch)
	}
	idx.chunks = out
	// Split any oversized chunks (possible after merging or direct construction).
	for i := 0; i < len(idx.chunks); i++ {
		ch := idx.chunks[i]
		if len(ch.offsets) <= lineIndexChunkLines*2 {
			continue
		}
		mid := len(ch.offsets) / 2
		rightOffsets := make([]int32, len(ch.offsets)-mid)
		for j := range rightOffsets {
			rightOffsets[j] = ch.offsets[mid+j] - ch.offsets[mid]
		}
		right := lineIndexChunk{base: ch.base + int64(ch.offsets[mid]), offsets: rightOffsets}
		idx.chunks[i].offsets = ch.offsets[:mid]
		idx.chunks = append(idx.chunks, lineIndexChunk{})
		copy(idx.chunks[i+2:], idx.chunks[i+1:])
		idx.chunks[i+1] = right
		i++
	}
	lineBase = 0
	for i := range idx.chunks {
		idx.chunks[i].lineBase = lineBase
		lineBase += len(idx.chunks[i].offsets)
	}
	idx.totalLines = lineBase
}
