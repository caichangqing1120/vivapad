package fastsearch

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"

	"vivapad/internal/searchspec"
)

const (
	// DefaultChunkBytes is used for line-aligned regex and long literal searches.
	DefaultChunkBytes int64 = 4 << 20
	literalChunkBytes int64 = 1 << 20
	maxPreviewBytes         = 200
	streamProbeBytes        = 64 << 10
)

// maxInMemRegexChunk bounds the maximum single-chunk / single-line allocation in
// regex mode before falling back to streaming io.SectionReader evaluation.
var maxInMemRegexChunk int64 = 16 << 20

// Options configures parallel chunked file search.
type Options struct {
	MatchCase  bool
	WholeWord  bool
	Regex      bool
	Workers    int
	ChunkBytes int64
	MaxMatches int
}

// Match represents one search hit with exact byte offsets and 1-based line/column.
type Match struct {
	Line    int
	Column  int
	Offset  int64
	End     int64
	Preview string
}

// Result collects ordered matches and truncation status.
type Result struct {
	Matches   []Match
	Truncated bool
}

type rawMatch struct {
	match             Match
	relLine           int
	absLineStart      int64
	previewIncomplete bool
}

// SearchReaderAt performs parallel chunked literal or prefiltered regex search over r.
// If onMatch is non-nil, hits are delivered in ascending byte-offset order with exact
// 1-based global line and column numbers after accumulating preceding chunk line counts.
func SearchReaderAt(ctx context.Context, r io.ReaderAt, size int64, query string, opts Options, onMatch func(Match)) (Result, error) {
	return searchReaderAt(ctx, r, size, query, opts, onMatch, nil)
}

// LiteralPage counts dense matches in file order. Only build previews for
// the requested page, while carrying non-overlap across chunk boundaries.
func LiteralPage(ctx context.Context, r io.ReaderAt, size int64, query string, matchCase, wholeWord bool, skip, limit int) ([]Match, int, error) {
	page := literalWindow{skip: skip, limit: limit}
	opts := Options{MatchCase: matchCase, WholeWord: wholeWord, MaxMatches: limit + 1}
	res, err := searchReaderAt(ctx, r, size, query, opts, nil, &page)
	return res.Matches, page.total, err
}

type literalWindow struct {
	skip, limit, total int
	consumed           int64
}

func (p *literalWindow) keep(end int64) bool {
	if p == nil {
		return true
	}
	p.consumed = end
	i := p.total
	p.total++
	return i >= p.skip && i-p.skip < p.limit
}

func searchReaderAt(ctx context.Context, r io.ReaderAt, size int64, query string, opts Options, onMatch func(Match), page *literalWindow) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if query == "" || size <= 0 {
		return Result{}, nil
	}
	r = LineReader(r, size)
	workers := opts.Workers
	if workers <= 0 {
		workers = max(1, runtime.NumCPU())
	}
	limit := opts.MaxMatches
	if limit <= 0 {
		limit = 5000
	}

	specOpts := searchspec.Options{
		MatchCase: opts.MatchCase,
		WholeWord: opts.WholeWord,
		Regex:     opts.Regex,
	}

	var (
		re           *regexp.Regexp
		foldRe       *regexp.Regexp
		canResume    bool
		hasBeginText bool
		hasEndText   bool
		prefilter    []byte
		literalFold  []byte
		literalRaw   []byte
		asciiOnly    bool
	)
	if opts.Regex {
		var err error
		re, err = searchspec.CompileRegexp(query, specOpts)
		if err != nil {
			return Result{}, err
		}
		canResume = searchspec.RegexCanResumeOnSuffix(re)
		hasBeginText, hasEndText = searchspec.InspectFileAnchors(re)
		if opts.MatchCase {
			if lit := ExtractRequiredLiteral(query); len(lit) >= 2 && !strings.ContainsAny(lit, "\r\n") {
				prefilter = []byte(lit)
			}
		}
	} else {
		literalRaw = []byte(query)
		asciiOnly = isASCII(literalRaw)
		if !opts.MatchCase {
			if asciiOnly {
				literalFold = asciiLowerCopy(literalRaw)
			}
			var err error
			foldRe, err = searchspec.CompileRegexp(query, specOpts)
			if err != nil {
				return Result{}, err
			}
		}
	}

	// Multiply overlap by 4 when case-insensitive so multibyte Unicode equivalents
	// (e.g. 3-byte 'K' matching 1-byte 'k') fit across chunk edges.
	overlap := int64(max(0, len(query)-1))
	if !opts.MatchCase && !opts.Regex {
		overlap = int64(max(0, len(query)*4-1))
	}
	if opts.Regex {
		overlap = 0
	}
	chunkSize := opts.ChunkBytes
	if chunkSize <= 0 {
		// Short literals benefit from smaller worker buffers. Keep larger
		// chunks when the overlap would add more than 1/8 in extra reads.
		chunkSize = DefaultChunkBytes
		if !opts.Regex && overlap <= literalChunkBytes/8 {
			chunkSize = literalChunkBytes
		}
	}
	type chunkSpec struct {
		idx   int
		start int64
		end   int64 // exclusive logical boundary
	}
	var chunks []chunkSpec
	for pos, idx := int64(0), 0; pos < size; idx++ {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		end := min(size, pos+chunkSize)
		if end < size {
			if opts.Regex {
				var aerr error
				end, aerr = alignNextNewline(ctx, r, end, size)
				if aerr != nil {
					return Result{}, aerr
				}
			} else {
				var aerr error
				end, aerr = alignUTF8RuneBoundary(r, end, size)
				if aerr != nil {
					return Result{}, aerr
				}
			}
		}
		chunks = append(chunks, chunkSpec{idx: idx, start: pos, end: end})
		pos = end
	}
	workers = min(workers, len(chunks))
	if page != nil {
		workers = 0
	}

	type chunkOut struct {
		newlines  int
		lastNLOff int64 // absolute byte offset of last '\n' in chunk, or -1 if none
		matches   []rawMatch
		truncated bool
		skipped   bool
		err       error
	}
	outs := make([]chunkOut, len(chunks))
	jobs := make(chan chunkSpec, len(chunks))
	for _, c := range chunks {
		jobs <- c
	}
	close(jobs)

	var minFullIdx atomic.Int64
	minFullIdx.Store(int64(len(chunks)))
	parentCtx := ctx
	workCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	inMemCap := maxInMemRegexChunk
	if inMemCap <= 0 {
		inMemCap = 16 << 20
	}

	readChunk := func(ch chunkSpec, scratch []byte) ([]byte, int, error) {
		needEnd := min(size, ch.end+overlap)
		rawReadEnd := needEnd
		if !opts.Regex && rawReadEnd < size {
			rawReadEnd = min(size, needEnd+utf8.UTFMax)
		}
		want := rawReadEnd - ch.start
		if int64(cap(scratch)) < want {
			scratch = make([]byte, want)
		}
		buf := scratch[:want]
		n, rerr := r.ReadAt(buf, ch.start)
		if rerr != nil && !errors.Is(rerr, io.EOF) {
			return nil, 0, rerr
		}
		buf = buf[:n]
		logicalLen := int(min(int64(len(buf)), ch.end-ch.start))
		if !opts.Regex && ch.start+int64(len(buf)) < size {
			minKeep := int(min(int64(len(buf)), needEnd-ch.start))
			buf = trimIncompleteTrailingUTF8(buf, max(logicalLen, minKeep))
		}

		return buf, logicalLen, nil
	}
	literalMatches := func(ch chunkSpec, buf []byte, logicalLen, startPos int) ([]rawMatch, bool) {
		var (
			prevRune rune
			hasPrev  bool
			nextRune rune
			hasNext  bool
		)
		if opts.WholeWord {
			prevRune, hasPrev = readEdgeRuneBefore(r, ch.start)
			nextRune, hasNext = readEdgeRuneAfter(r, ch.start+int64(len(buf)), size)
		}
		atEOF := ch.start+int64(len(buf)) >= size
		if !opts.MatchCase && (!asciiOnly || !isASCII(buf)) {
			return scanFoldLiteralChunk(buf, logicalLen, startPos, ch.start, atEOF, foldRe, opts.WholeWord, prevRune, hasPrev, nextRune, hasNext, limit, page)
		} else {
			return scanLiteralChunk(buf, logicalLen, startPos, ch.start, atEOF, literalRaw, literalFold, opts.MatchCase, opts.WholeWord, prevRune, hasPrev, nextRune, hasNext, limit, page)
		}
	}

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// Previews are copied into strings before the next read. Keep the
			// backing array local to this worker and this search.
			var scratch []byte
			for ch := range jobs {
				if workCtx.Err() != nil {
					return
				}
				if int64(ch.idx) > minFullIdx.Load() {
					outs[ch.idx].skipped = true
					continue
				}
				if opts.Regex && ch.end-ch.start > inMemCap {
					hits, nlCount, lastNL, hitLimit, serr := scanGiantRegexChunk(
						workCtx, r, ch.start, ch.end, size, inMemCap,
						re, canResume, hasBeginText, hasEndText, opts.WholeWord, prefilter, limit,
					)
					if serr != nil {
						if workCtx.Err() == nil {
							outs[ch.idx].err = serr
							cancel()
						}
						return
					}
					outs[ch.idx].newlines = nlCount
					outs[ch.idx].lastNLOff = lastNL
					outs[ch.idx].matches = hits
					outs[ch.idx].truncated = hitLimit
					if hitLimit {
						updateMinFull(&minFullIdx, int64(ch.idx))
					}
					continue
				}

				buf, logicalLen, rerr := readChunk(ch, scratch)
				scratch = buf
				if rerr != nil {
					outs[ch.idx].err = rerr
					cancel()
					return
				}

				outs[ch.idx].newlines = bytes.Count(buf[:logicalLen], []byte{'\n'})
				if nl := bytes.LastIndexByte(buf[:logicalLen], '\n'); nl >= 0 {
					outs[ch.idx].lastNLOff = ch.start + int64(nl)
				} else {
					outs[ch.idx].lastNLOff = -1
				}

				var hits []rawMatch
				var hitLimit bool
				if opts.Regex {
					if len(prefilter) > 0 && !bytes.Contains(buf[:logicalLen], prefilter) {
						continue
					}
					var serr error
					hits, hitLimit, serr = scanRegexChunkLines(
						workCtx, buf[:logicalLen], ch.start, size,
						re, hasBeginText, hasEndText, opts.WholeWord, limit,
					)
					if serr != nil {
						if workCtx.Err() == nil {
							outs[ch.idx].err = serr
							cancel()
						}
						return
					}
				} else {
					hits, hitLimit = literalMatches(ch, buf, logicalLen, 0)
				}
				outs[ch.idx].matches = hits
				outs[ch.idx].truncated = hitLimit
				if hitLimit {
					updateMinFull(&minFullIdx, int64(ch.idx))
				}
			}
		}()
	}
	wg.Wait()

	if err := parentCtx.Err(); err != nil {
		return Result{}, err
	}
	for _, o := range outs {
		if o.err != nil {
			return Result{}, o.err
		}
	}

	var res Result
	lineBase := 1
	curLineStartOffset := int64(0)
	var colTracker crossChunkColumnTracker
	var overlapScratch []byte
	for i, o := range outs {
		if o.skipped {
			res.Truncated = true
			break
		}
		ch := chunks[i]
		if page != nil {
			if err := ctx.Err(); err != nil {
				return Result{}, err
			}
			buf, n, err := readChunk(ch, overlapScratch)
			if err != nil {
				return Result{}, err
			}
			if int64(n) != ch.end-ch.start {
				return Result{}, io.ErrUnexpectedEOF
			}
			overlapScratch = buf
			o.newlines = bytes.Count(buf[:n], []byte{'\n'})
			o.lastNLOff = -1
			if nl := bytes.LastIndexByte(buf[:n], '\n'); nl >= 0 {
				o.lastNLOff = ch.start + int64(nl)
			}
			o.matches, _ = literalMatches(ch, buf, n, int(max(0, page.consumed-ch.start)))
		}
		// A hit starting in the preceding chunk may consume the start of this
		// one. Re-run only a colliding chunk from the first unconsumed byte:
		// dropping the overlap alone misses the shifted next hit in "aaaaa".
		if page == nil && !opts.Regex && len(res.Matches) > 0 && len(o.matches) > 0 {
			previousEnd := res.Matches[len(res.Matches)-1].End
			if o.matches[0].match.Offset < previousEnd {
				if err := ctx.Err(); err != nil {
					return Result{}, err
				}
				buf, n, err := readChunk(ch, overlapScratch)
				overlapScratch = buf
				if err != nil {
					return Result{}, err
				}
				o.matches, o.truncated = literalMatches(ch, buf, n, int(previousEnd-ch.start))
			}
		}
		for _, rm := range o.matches {
			if len(res.Matches) >= limit {
				res.Truncated = true
				return res, nil
			}
			m := rm.match
			m.Line += lineBase - 1
			if !opts.Regex {
				trueLineStart := rm.absLineStart
				if rm.relLine == 1 && ch.start > curLineStartOffset {
					trueLineStart = curLineStartOffset
					col, cerr := colTracker.columnAt(parentCtx, r, trueLineStart, m.Offset)
					if cerr != nil {
						return Result{}, cerr
					}
					m.Column = col
				}
				if (rm.relLine == 1 && ch.start > curLineStartOffset) || rm.previewIncomplete {
					prev, perr := readLinePreviewAt(r, size, trueLineStart)
					if perr != nil {
						return Result{}, perr
					}
					m.Preview = prev
				}
			}
			res.Matches = append(res.Matches, m)
			if onMatch != nil {
				onMatch(m)
			}
		}
		if o.truncated && len(res.Matches) >= limit {
			res.Truncated = true
			return res, nil
		}
		lineBase += o.newlines
		if o.lastNLOff >= 0 {
			curLineStartOffset = o.lastNLOff + 1
		}
	}
	sort.Slice(res.Matches, func(i, j int) bool { return res.Matches[i].Offset < res.Matches[j].Offset })
	return res, nil
}

func updateMinFull(minFullIdx *atomic.Int64, idx int64) {
	for {
		cur := minFullIdx.Load()
		if idx >= cur || minFullIdx.CompareAndSwap(cur, idx) {
			return
		}
	}
}

// ExtractRequiredLiteral extracts the longest fixed literal substring required by a regex
// pattern for SIMD bytes.Index chunk prefiltering.
func ExtractRequiredLiteral(pattern string) string {
	return searchspec.ExtractRequiredLiteral(pattern)
}

func readEdgeRuneBefore(r io.ReaderAt, offset int64) (rune, bool) {
	if offset <= 0 {
		return 0, false
	}
	n := min(offset, int64(utf8.UTFMax))
	var tmp [utf8.UTFMax]byte
	got, err := r.ReadAt(tmp[:n], offset-n)
	if got <= 0 || (err != nil && !errors.Is(err, io.EOF)) {
		return 0, false
	}
	rn, width := utf8.DecodeLastRune(tmp[:got])
	return rn, width > 0
}

func readEdgeRuneAfter(r io.ReaderAt, offset, size int64) (rune, bool) {
	if offset >= size {
		return 0, false
	}
	n := min(size-offset, int64(utf8.UTFMax))
	var tmp [utf8.UTFMax]byte
	got, err := r.ReadAt(tmp[:n], offset)
	if got <= 0 || (err != nil && !errors.Is(err, io.EOF)) {
		return 0, false
	}
	rn, width := utf8.DecodeRune(tmp[:got])
	return rn, width > 0
}

type crossChunkColumnTracker struct {
	valid     bool
	lineStart int64
	offset    int64
	runes     int
}

func (t *crossChunkColumnTracker) columnAt(ctx context.Context, r io.ReaderAt, lineStart, targetOffset int64) (int, error) {
	if targetOffset <= lineStart {
		return 1, nil
	}
	from := lineStart
	runes := 0
	if t.valid && t.lineStart == lineStart && targetOffset >= t.offset {
		from = t.offset
		runes = t.runes
	}
	var buf [32 << 10]byte
	for from < targetOffset {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		want := int(min(int64(len(buf)), targetOffset-from))
		n, err := r.ReadAt(buf[:want], from)
		if n <= 0 {
			if err != nil && !errors.Is(err, io.EOF) {
				return 0, err
			}
			break
		}
		chunk := buf[:n]
		if from+int64(n) < targetOffset {
			chunk = trimIncompleteTrailingUTF8(chunk, 1)
			if len(chunk) == 0 {
				chunk = buf[:n]
			}
		}
		runes += utf8.RuneCount(chunk)
		from += int64(len(chunk))
		if err != nil && !errors.Is(err, io.EOF) {
			return 0, err
		}
	}
	t.valid = true
	t.lineStart = lineStart
	t.offset = targetOffset
	t.runes = runes
	return runes + 1, nil
}

func readLinePreviewAt(r io.ReaderAt, size, lineStart int64) (string, error) {
	if lineStart >= size {
		return "", nil
	}
	var buf [maxPreviewBytes + 8]byte
	want := int(min(int64(len(buf)), size-lineStart))
	n, err := r.ReadAt(buf[:want], lineStart)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	raw := buf[:n]
	if nl := bytes.IndexByte(raw, '\n'); nl >= 0 {
		raw = raw[:nl]
	}
	raw = bytes.TrimSuffix(raw, []byte{'\r'})
	return string(truncateUTF8Bytes(raw, maxPreviewBytes)), nil
}

func buildLiteralRawMatch(buf []byte, baseOffset int64, atEOF bool, lineStart, s, e, relLine, col int) rawMatch {
	nlRel := bytes.IndexByte(buf[s:], '\n')
	lineEnd := len(buf)
	incomplete := false
	if nlRel >= 0 {
		lineEnd = s + nlRel
	} else if !atEOF && len(buf)-lineStart < maxPreviewBytes+2 {
		incomplete = true
	}
	previewBytes := truncateUTF8Bytes(bytes.TrimSuffix(buf[lineStart:lineEnd], []byte{'\r'}), maxPreviewBytes)
	return rawMatch{
		match: Match{
			Line:    relLine,
			Column:  col,
			Offset:  baseOffset + int64(s),
			End:     baseOffset + int64(e),
			Preview: string(previewBytes),
		},
		relLine:           relLine,
		absLineStart:      baseOffset + int64(lineStart),
		previewIncomplete: incomplete,
	}
}

func scanLiteralChunk(buf []byte, logicalLen, pos int, baseOffset int64, atEOF bool, raw, fold []byte, matchCase, wholeWord bool, prevRune rune, hasPrev bool, nextRune rune, hasNext bool, limit int, page *literalWindow) ([]rawMatch, bool) {
	haystack := buf
	needle := raw
	if !matchCase {
		haystack = asciiLowerCopy(buf)
		needle = fold
	}
	if len(needle) == 0 || !bytes.Contains(haystack, needle) {
		return nil, false
	}
	var hits []rawMatch
	relLine := 1
	lastLinePos := 0
	lineStart := 0
	colPos := 0
	colVal := 1
	truncated := false
	for pos < logicalLen {
		idx := bytes.Index(haystack[pos:], needle)
		if idx < 0 {
			break
		}
		absInBuf := pos + idx
		if absInBuf >= logicalLen {
			break
		}
		endInBuf := absInBuf + len(needle)
		if wholeWord && !searchspec.IsWholeWordBytesWithContext(buf, absInBuf, endInBuf, prevRune, hasPrev, nextRune, hasNext) {
			_, w := utf8.DecodeRune(buf[absInBuf:])
			pos = absInBuf + max(1, w)
			continue
		}
		if len(hits) >= limit {
			truncated = true
			break
		}
		if !page.keep(baseOffset + int64(endInBuf)) {
			pos = endInBuf
			continue
		}
		if nls := bytes.Count(buf[lastLinePos:absInBuf], []byte{'\n'}); nls > 0 {
			relLine += nls
			lineStart = bytes.LastIndexByte(buf[:absInBuf], '\n') + 1
			colPos = lineStart
			colVal = 1
		}
		lastLinePos = absInBuf
		colVal += utf8.RuneCount(buf[colPos:absInBuf])
		colPos = absInBuf
		hits = append(hits, buildLiteralRawMatch(buf, baseOffset, atEOF, lineStart, absInBuf, endInBuf, relLine, colVal))
		pos = absInBuf + max(1, len(needle))
	}
	return hits, truncated
}

func scanFoldLiteralChunk(buf []byte, logicalLen, pos int, baseOffset int64, atEOF bool, foldRe *regexp.Regexp, wholeWord bool, prevRune rune, hasPrev bool, nextRune rune, hasNext bool, limit int, page *literalWindow) ([]rawMatch, bool) {
	var hits []rawMatch
	relLine := 1
	lastPos := 0
	lineStart := 0
	colPos := 0
	colVal := 1
	truncated := false
	for pos < logicalLen {
		loc := foldRe.FindIndex(buf[pos:])
		if loc == nil {
			break
		}
		s, e := pos+loc[0], pos+loc[1]
		if s >= logicalLen {
			break
		}
		if s == e {
			_, w := utf8.DecodeRune(buf[s:])
			pos = s + max(1, w)
			continue
		}
		if wholeWord && !searchspec.IsWholeWordBytesWithContext(buf, s, e, prevRune, hasPrev, nextRune, hasNext) {
			_, w := utf8.DecodeRune(buf[s:])
			pos = s + max(1, w)
			continue
		}
		if len(hits) >= limit {
			truncated = true
			break
		}
		if !page.keep(baseOffset + int64(e)) {
			pos = e
			continue
		}
		if nls := bytes.Count(buf[lastPos:s], []byte{'\n'}); nls > 0 {
			relLine += nls
			lineStart = bytes.LastIndexByte(buf[:s], '\n') + 1
			colPos = lineStart
			colVal = 1
		}
		lastPos = s
		colVal += utf8.RuneCount(buf[colPos:s])
		colPos = s
		hits = append(hits, buildLiteralRawMatch(buf, baseOffset, atEOF, lineStart, s, e, relLine, colVal))
		pos = max(e, s+1)
	}
	return hits, truncated
}

func ensureAfterPrefixRegexp(re *regexp.Regexp, dst **regexp.Regexp) error {
	if *dst != nil {
		return nil
	}
	compiled, err := regexp.Compile(`(?s:\A..*?)(` + re.String() + `)`)
	if err != nil {
		return err
	}
	*dst = compiled
	return nil
}

func scanRegexChunkLines(ctx context.Context, buf []byte, baseOffset, fileSize int64, re *regexp.Regexp, hasBeginText, hasEndText, wholeWord bool, limit int) ([]rawMatch, bool, error) {
	var hits []rawMatch
	var contextual []byte
	var afterPrefix *regexp.Regexp
	alwaysConsumes := searchspec.RegexAlwaysConsumes(re)

	relLine := 1
	for pos := 0; pos < len(buf); relLine++ {
		if relLine&255 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, false, err
			}
		}
		nl := bytes.IndexByte(buf[pos:], '\n')
		var rawEnd, nextPos int
		if nl < 0 {
			rawEnd = len(buf)
			nextPos = len(buf)
		} else {
			rawEnd = pos + nl
			nextPos = rawEnd + 1
		}
		lineBytes := buf[pos:rawEnd]
		if len(lineBytes) > 0 && lineBytes[len(lineBytes)-1] == '\r' {
			lineBytes = lineBytes[:len(lineBytes)-1]
		}
		absLineStart := baseOffset + int64(pos)
		absContentEnd := absLineStart + int64(len(lineBytes))
		pos = nextPos

		hitLimit, err := scanRegexOneLine(
			lineBytes, absLineStart, absContentEnd, fileSize, relLine,
			re, alwaysConsumes, &afterPrefix, hasBeginText, hasEndText, wholeWord,
			limit, &contextual, &hits,
		)
		if err != nil {
			return nil, false, err
		}
		if hitLimit {
			return hits, true, nil
		}
	}
	return hits, false, nil
}

func scanRegexOneLine(
	lineBytes []byte,
	absLineStart, absContentEnd, fileSize int64,
	relLine int,
	re *regexp.Regexp,
	alwaysConsumes bool,
	afterPrefix **regexp.Regexp,
	hasBeginText, hasEndText, wholeWord bool,
	limit int,
	contextual *[]byte,
	hits *[]rawMatch,
) (bool, error) {
	prefix, suffix := 0, 0
	if hasBeginText && absLineStart > 0 {
		prefix = 1
	}
	if hasEndText && absContentEnd < fileSize {
		suffix = 1
	}

	target := lineBytes
	if prefix != 0 || suffix != 0 {
		need := len(lineBytes) + prefix + suffix
		if cap(*contextual) < need {
			*contextual = make([]byte, max(need, 256))
		}
		buf := (*contextual)[:need]
		if prefix != 0 {
			buf[0] = '\n'
		}
		copy(buf[prefix:], lineBytes)
		if suffix != 0 {
			buf[need-1] = '\n'
		}
		target = buf
	}
	contentStart := prefix
	contentEnd := prefix + len(lineBytes)

	if !wholeWord && prefix == 0 && suffix == 0 {
		rawLimit := -1
		if alwaysConsumes {
			rawLimit = limit - len(*hits) + 1
		}
		locs := re.FindAllIndex(lineBytes, rawLimit)
		if len(locs) == 0 {
			return false, nil
		}
		preview := string(truncateUTF8Bytes(lineBytes, maxPreviewBytes))
		colOff, colVal := 0, 1
		for _, loc := range locs {
			s, e := loc[0], loc[1]
			if s == e {
				continue
			}
			if len(*hits) >= limit {
				return true, nil
			}
			colVal += utf8.RuneCount(lineBytes[colOff:s])
			colOff = s
			*hits = append(*hits, rawMatch{
				match: Match{
					Line:    relLine,
					Column:  colVal,
					Offset:  absLineStart + int64(s),
					End:     absLineStart + int64(e),
					Preview: preview,
				},
				relLine:      relLine,
				absLineStart: absLineStart,
			})
		}
		return false, nil
	}

	locs := re.FindAllIndex(target, -1)
	if len(locs) == 0 {
		return false, nil
	}
	needStepFallback := false
	for _, loc := range locs {
		s, e := loc[0], loc[1]
		if s == e {
			continue
		}
		valid := s >= contentStart && e <= contentEnd &&
			(!wholeWord || searchspec.IsWholeWordBytes(lineBytes, s-contentStart, e-contentStart))
		if !valid && e-s > 1 {
			needStepFallback = true
			break
		}
	}
	if !needStepFallback {
		var preview string
		havePreview := false
		colOff, colVal := 0, 1
		for _, loc := range locs {
			s, e := loc[0], loc[1]
			if s == e || s < contentStart || e > contentEnd {
				continue
			}
			ls, le := s-contentStart, e-contentStart
			if wholeWord && !searchspec.IsWholeWordBytes(lineBytes, ls, le) {
				continue
			}
			if len(*hits) >= limit {
				return true, nil
			}
			if !havePreview {
				preview = string(truncateUTF8Bytes(lineBytes, maxPreviewBytes))
				havePreview = true
			}
			colVal += utf8.RuneCount(lineBytes[colOff:ls])
			colOff = ls
			*hits = append(*hits, rawMatch{
				match: Match{
					Line:    relLine,
					Column:  colVal,
					Offset:  absLineStart + int64(ls),
					End:     absLineStart + int64(le),
					Preview: preview,
				},
				relLine:      relLine,
				absLineStart: absLineStart,
			})
		}
		return false, nil
	}

	// Stepwise fallback when a multi-byte match was rejected by file-anchor bounds or whole-word rules,
	// ensuring an overlapping valid match starting inside the rejected span is never skipped.
	var preview string
	havePreview := false
	colOff, colVal := 0, 1
	previousEnd := -1
	for cursor := 0; cursor <= len(target); {
		base := cursor
		matcher := re
		if cursor > 0 {
			if err := ensureAfterPrefixRegexp(re, afterPrefix); err != nil {
				return false, err
			}
			_, w := utf8.DecodeLastRune(target[:cursor])
			base -= max(1, w)
			matcher = *afterPrefix
		}
		span := matcher.FindSubmatchIndex(target[base:])
		if len(span) < 2 {
			break
		}
		if matcher == *afterPrefix {
			span = span[2:]
		}
		found, stop := base+span[0], base+span[1]
		accept := found > 0 || found < stop
		accept = found < stop && found >= contentStart && stop <= contentEnd && (found != stop || found != previousEnd)
		if accept && wholeWord {
			accept = searchspec.IsWholeWordBytes(lineBytes, found-contentStart, stop-contentStart)
		}
		previousEnd = stop
		if !accept && found < stop {
			_, w := utf8.DecodeRune(target[found:])
			cursor = found + max(1, w)
			continue
		}
		cursor = stop
		if found == stop {
			_, w := utf8.DecodeRune(target[stop:])
			cursor += max(1, w)
			continue
		}
		if len(*hits) >= limit {
			return true, nil
		}
		ls, le := found-contentStart, stop-contentStart
		if !havePreview {
			preview = string(truncateUTF8Bytes(lineBytes, maxPreviewBytes))
			havePreview = true
		}
		colVal += utf8.RuneCount(lineBytes[colOff:ls])
		colOff = ls
		*hits = append(*hits, rawMatch{
			match: Match{
				Line:    relLine,
				Column:  colVal,
				Offset:  absLineStart + int64(ls),
				End:     absLineStart + int64(le),
				Preview: preview,
			},
			relLine:      relLine,
			absLineStart: absLineStart,
		})
	}
	return false, nil
}

type lineContextReaderAt struct {
	source         io.ReaderAt
	offset, end    int64
	prefix, suffix int64
}

func (c *lineContextReaderAt) size() int64 {
	return c.prefix + (c.end - c.offset) + c.suffix
}

func (c *lineContextReaderAt) ReadAt(p []byte, off int64) (int, error) {
	total := c.size()
	if off < 0 || off >= total {
		return 0, io.EOF
	}
	bodyEnd := c.prefix + (c.end - c.offset)
	written := 0
	for len(p) > 0 && off < total {
		if off < c.prefix || off >= bodyEnd {
			p[0] = '\n'
			p = p[1:]
			off++
			written++
			continue
		}
		want := int(min(int64(len(p)), bodyEnd-off))
		n, err := c.source.ReadAt(p[:want], c.offset+(off-c.prefix))
		p = p[n:]
		off += int64(n)
		written += n
		if err != nil && !errors.Is(err, io.EOF) {
			return written, err
		}
		if n < want {
			return written, io.EOF
		}
	}
	if len(p) > 0 {
		return written, io.EOF
	}
	return written, nil
}

func scanGiantRegexChunk(
	ctx context.Context,
	r io.ReaderAt,
	chunkStart, chunkEnd, fileSize, inMemCap int64,
	re *regexp.Regexp,
	canResume, hasBeginText, hasEndText, wholeWord bool,
	prefilter []byte,
	limit int,
) ([]rawMatch, int, int64, bool, error) {
	var (
		hits        []rawMatch
		newlines    int
		lastNLOff   int64 = -1
		contextual  []byte
		afterPrefix *regexp.Regexp
		probe       [streamProbeBytes]byte
	)
	alwaysConsumes := searchspec.RegexAlwaysConsumes(re)
	relLine := 1

	for lineStart := chunkStart; lineStart < chunkEnd; relLine++ {
		if err := ctx.Err(); err != nil {
			return nil, 0, -1, false, err
		}
		// Locate end of this line within [lineStart, chunkEnd).
		rawEnd := chunkEnd
		nextLineStart := chunkEnd
		for cur := lineStart; cur < chunkEnd; {
			if err := ctx.Err(); err != nil {
				return nil, 0, -1, false, err
			}
			want := int(min(int64(len(probe)), chunkEnd-cur))
			n, err := r.ReadAt(probe[:want], cur)
			if err != nil && !errors.Is(err, io.EOF) {
				return nil, 0, -1, false, err
			}
			if n <= 0 {
				break
			}
			if nl := bytes.IndexByte(probe[:n], '\n'); nl >= 0 {
				nlOff := cur + int64(nl)
				rawEnd = nlOff
				nextLineStart = nlOff + 1
				newlines++
				lastNLOff = nlOff
				break
			}
			cur += int64(n)
		}

		contentEnd := rawEnd
		if contentEnd > lineStart {
			var tail [1]byte
			if n, err := r.ReadAt(tail[:], contentEnd-1); err != nil && !errors.Is(err, io.EOF) {
				return nil, 0, -1, false, err
			} else if n == 1 && tail[0] == '\r' {
				contentEnd--
			}
		}

		if len(hits) < limit {
			lineLen := contentEnd - lineStart
			if lineLen <= inMemCap {
				lineBuf := make([]byte, lineLen)
				if lineLen > 0 {
					n, err := r.ReadAt(lineBuf, lineStart)
					if err != nil && !errors.Is(err, io.EOF) {
						return nil, 0, -1, false, err
					}
					lineBuf = lineBuf[:n]
				}
				if len(prefilter) == 0 || bytes.Contains(lineBuf, prefilter) {
					hitLimit, err := scanRegexOneLine(
						lineBuf, lineStart, contentEnd, fileSize, relLine,
						re, alwaysConsumes, &afterPrefix, hasBeginText, hasEndText, wholeWord,
						limit, &contextual, &hits,
					)
					if err != nil {
						return nil, 0, -1, false, err
					}
					if hitLimit {
						return hits, newlines, lastNLOff, true, nil
					}
				}
			} else {
				hitLimit, err := scanGiantRegexLine(
					ctx, r, lineStart, contentEnd, fileSize, relLine,
					re, canResume, &afterPrefix, hasBeginText, hasEndText, wholeWord,
					limit, &hits,
				)
				if err != nil {
					return nil, 0, -1, false, err
				}
				if hitLimit {
					return hits, newlines, lastNLOff, true, nil
				}
			}
		}
		lineStart = nextLineStart
	}
	return hits, newlines, lastNLOff, false, nil
}

func scanGiantRegexLine(
	ctx context.Context,
	r io.ReaderAt,
	absLineStart, absContentEnd, fileSize int64,
	relLine int,
	re *regexp.Regexp,
	canResume bool,
	afterPrefix **regexp.Regexp,
	hasBeginText, hasEndText, wholeWord bool,
	limit int,
	hits *[]rawMatch,
) (bool, error) {
	var prefix, suffix int64
	if hasBeginText && absLineStart > 0 {
		prefix = 1
	}
	if hasEndText && absContentEnd < fileSize {
		suffix = 1
	}

	source := r
	scanStart := absLineStart
	scanEnd := absContentEnd
	contentStart := absLineStart
	contentEnd := absContentEnd
	physicalBase := int64(0)
	if prefix != 0 || suffix != 0 {
		ctxReader := &lineContextReaderAt{
			source: r,
			offset: absLineStart,
			end:    absContentEnd,
			prefix: prefix,
			suffix: suffix,
		}
		source = ctxReader
		scanStart = 0
		scanEnd = ctxReader.size()
		contentStart = prefix
		contentEnd = prefix + (absContentEnd - absLineStart)
		physicalBase = absLineStart - prefix
	}

	var section io.SectionReader
	input := bufio.NewReaderSize(&section, streamProbeBytes)
	var colTracker crossChunkColumnTracker
	var preview string
	havePreview := false

	for cursor := scanStart; cursor <= scanEnd; {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		base := cursor
		matcher := re
		if cursor > scanStart && (!canResume || prefix != 0 || suffix != 0) {
			if err := ensureAfterPrefixRegexp(re, afterPrefix); err != nil {
				return false, err
			}
			_, w := readEdgeRuneBeforeWidth(source, scanStart, cursor)
			base -= int64(max(1, w))
			matcher = *afterPrefix
		}
		section = *io.NewSectionReader(source, base, scanEnd-base)
		input.Reset(&section)
		span := matcher.FindReaderSubmatchIndex(input)
		if err := ctx.Err(); err != nil {
			return false, err
		}
		if len(span) < 2 {
			break
		}
		if matcher == *afterPrefix {
			span = span[2:]
		}
		found, stop := base+int64(span[0]), base+int64(span[1])
		accept := found < stop && found >= contentStart && stop <= contentEnd
		if accept && wholeWord {
			physFound := physicalBase + found
			physStop := physicalBase + stop
			ok, err := isWholeWordReaderAt(r, absLineStart, absContentEnd, physFound, physStop)
			if err != nil {
				return false, err
			}
			accept = ok
		}
		if !accept && found < stop {
			_, w := readEdgeRuneAfterWidth(source, found, scanEnd)
			cursor = found + int64(max(1, w))
			continue
		}
		cursor = stop
		if found == stop {
			_, w := readEdgeRuneAfterWidth(source, stop, scanEnd)
			cursor += int64(max(1, w))
			continue
		}
		if len(*hits) >= limit {
			return true, nil
		}
		physFound := physicalBase + found
		physStop := physicalBase + stop
		col, err := colTracker.columnAt(ctx, r, absLineStart, physFound)
		if err != nil {
			return false, err
		}
		if !havePreview {
			preview, err = readLinePreviewAt(r, absContentEnd, absLineStart)
			if err != nil {
				return false, err
			}
			havePreview = true
		}
		*hits = append(*hits, rawMatch{
			match: Match{
				Line:    relLine,
				Column:  col,
				Offset:  physFound,
				End:     physStop,
				Preview: preview,
			},
			relLine:      relLine,
			absLineStart: absLineStart,
		})
	}
	return false, nil
}

func readEdgeRuneBeforeWidth(r io.ReaderAt, floor, offset int64) (rune, int) {
	if offset <= floor {
		return 0, 0
	}
	n := min(offset-floor, int64(utf8.UTFMax))
	var tmp [utf8.UTFMax]byte
	got, err := r.ReadAt(tmp[:n], offset-n)
	if got <= 0 || (err != nil && !errors.Is(err, io.EOF)) {
		return 0, 1
	}
	rn, width := utf8.DecodeLastRune(tmp[:got])
	return rn, width
}

func readEdgeRuneAfterWidth(r io.ReaderAt, offset, limit int64) (rune, int) {
	if offset >= limit {
		return 0, 0
	}
	n := min(limit-offset, int64(utf8.UTFMax))
	var tmp [utf8.UTFMax]byte
	got, err := r.ReadAt(tmp[:n], offset)
	if got <= 0 || (err != nil && !errors.Is(err, io.EOF)) {
		return 0, 1
	}
	rn, width := utf8.DecodeRune(tmp[:got])
	return rn, width
}

func isWholeWordReaderAt(r io.ReaderAt, lineStart, lineEnd, matchStart, matchEnd int64) (bool, error) {
	if matchStart >= matchEnd {
		return false, nil
	}
	first, firstW := readEdgeRuneAfterWidth(r, matchStart, matchEnd)
	last, lastW := readEdgeRuneBeforeWidth(r, matchStart, matchEnd)
	if firstW <= 0 || lastW <= 0 {
		return false, nil
	}
	firstClass := searchspec.ClassifyRune(first)
	lastClass := searchspec.ClassifyRune(last)
	if firstClass == searchspec.ClassOther || lastClass == searchspec.ClassOther {
		return false, nil
	}
	if matchStart > lineStart {
		before, bw := readEdgeRuneBeforeWidth(r, lineStart, matchStart)
		if bw > 0 && searchspec.ClassifyRune(before) == firstClass {
			return false, nil
		}
	}
	if matchEnd < lineEnd {
		after, aw := readEdgeRuneAfterWidth(r, matchEnd, lineEnd)
		if aw > 0 && searchspec.ClassifyRune(after) == lastClass {
			return false, nil
		}
	}
	return true, nil
}

func truncateUTF8Bytes(b []byte, maxBytes int) []byte {
	if len(b) <= maxBytes {
		return b
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(b[cut]) {
		cut--
	}
	return b[:cut]
}

func trimIncompleteTrailingUTF8(b []byte, minLen int) []byte {
	if len(b) <= minLen {
		return b
	}
	start := len(b) - 1
	for i := 0; i < utf8.UTFMax-1 && start > 0 && !utf8.RuneStart(b[start]); i++ {
		start--
	}
	if start >= minLen && !utf8.FullRune(b[start:]) {
		return b[:start]
	}
	return b
}

func alignUTF8RuneBoundary(r io.ReaderAt, pos, size int64) (int64, error) {
	if pos <= 0 || pos >= size {
		return pos, nil
	}
	var probe [utf8.UTFMax]byte
	want := int(min(int64(len(probe)), size-pos))
	n, err := r.ReadAt(probe[:want], pos)
	if err != nil && !errors.Is(err, io.EOF) {
		return 0, err
	}
	for i := 0; i < n; i++ {
		if utf8.RuneStart(probe[i]) {
			return pos + int64(i), nil
		}
	}
	return pos, nil
}

func alignNextNewline(ctx context.Context, r io.ReaderAt, pos, size int64) (int64, error) {
	var probe [streamProbeBytes]byte
	for cur := pos; cur < size; {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		want := int(min(int64(len(probe)), size-cur))
		n, err := r.ReadAt(probe[:want], cur)
		if n > 0 {
			if nl := bytes.IndexByte(probe[:n], '\n'); nl >= 0 {
				return cur + int64(nl) + 1, nil
			}
			cur += int64(n)
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return 0, err
		}
		if n == 0 {
			break
		}
	}
	return size, nil
}

func isASCII(b []byte) bool {
	for _, c := range b {
		if c >= 0x80 {
			return false
		}
	}
	return true
}

func asciiLowerCopy(b []byte) []byte {
	out := make([]byte, len(b))
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		out[i] = c
	}
	return out
}
