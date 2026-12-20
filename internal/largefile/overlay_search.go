package largefile

import (
	"bytes"
	"context"
	"errors"
	"io"
	"regexp/syntax"
	"strings"
	"unicode/utf8"

	"vivapad/internal/fastsearch"
	"vivapad/internal/regexengine"
)

// ErrOverlayStaleSearch indicates an edit mutated the overlay while a background search ran.
var ErrOverlayStaleSearch = errors.New("document edited during search")

// overlaySearchReader adds overlay-version staleness checks to an immutable
// snapshot. The snapshot itself reads the base file directly, bypassing the
// viewport page cache.
type overlaySearchReader struct {
	snapshot *OverlaySnapshot
	overlay  *Overlay
	version  uint64
}

// overlaySearchReadHook is a test hook; production code never sets it.
var overlaySearchReadHook func()

func (r *overlaySearchReader) ReadAt(p []byte, off int64) (int, error) {
	if overlaySearchReadHook != nil {
		overlaySearchReadHook()
	}
	if r.overlay.Version() != r.version {
		return 0, ErrOverlayStaleSearch
	}
	return r.snapshot.ReadAt(p, off)
}

func (o *Overlay) checkVersion(ctx context.Context, expected uint64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if o.base != nil {
		if err := o.base.ctx.Err(); err != nil {
			return err
		}
	}
	if o.Version() != expected {
		return ErrOverlayStaleSearch
	}
	return nil
}

// Search scans the edited piece-table overlay view from offset 0 up to limit
// matches. It runs on an immutable snapshot: the base file is read directly,
// the viewport LRU is never touched, and large literal/RE2 queries use the
// same parallel chunk wave as read-only large files. Line-scoped PCRE queries
// use the reader-based parallel PCRE scanner.
func (o *Overlay) Search(ctx context.Context, query string, options SearchOptions, limit int) (SearchResult, error) {
	if limit <= 0 || limit > MaxMatches {
		limit = MaxMatches
	}
	snapshot, err := o.SnapshotReaderAt()
	if err != nil {
		return SearchResult{}, err
	}
	defer snapshot.Close()
	version := snapshot.Version()
	reader := &overlaySearchReader{snapshot: snapshot, overlay: o, version: version}
	check := func() error { return o.checkVersion(ctx, version) }
	size := snapshot.Size()

	if options.Regex && regexengine.RequiresPCRE(query) {
		if !IsLineScopedPCRE(query) {
			return SearchResult{}, regexengine.ErrRE2OnlySearch
		}
		if query == "" {
			return SearchResult{}, errors.New("enter text to find")
		}
		if len(query) > pageSize {
			return SearchResult{}, errors.New("search pattern is too long")
		}
		res, err := SearchLinePCREReaderAt(ctx, reader, size, query, options, limit)
		if err != nil {
			return SearchResult{}, err
		}
		res.Matches, res.Truncated = filterOverlayMatches(res.Matches, limit, res.Truncated)
		return res, nil
	}
	if _, err := compileLargeExpression(query, options); err != nil {
		return SearchResult{}, err
	}

	// Small overlays keep the exact serial path: it is already fast and avoids
	// worker startup.
	if size < findMaxInMemChunk {
		var result SearchResult
		err := scanMatchesWithGroupsSource(check, reader, size, query, options, true,
			func(hit Match, _ []int, _ int64) bool {
				if hit.Offset == hit.End {
					return true
				}
				if len(result.Matches) == limit {
					result.Truncated = true
					return false
				}
				result.Matches = append(result.Matches, hit)
				return true
			})
		return result, err
	}

	fres, err := fastsearch.SearchReaderAt(ctx, reader, size, query, fastsearch.Options{
		MatchCase:  options.MatchCase,
		WholeWord:  options.WholeWord,
		Regex:      options.Regex,
		MaxMatches: limit,
	}, nil)
	if err != nil {
		return SearchResult{}, err
	}
	out := SearchResult{Truncated: fres.Truncated, Matches: make([]Match, 0, len(fres.Matches))}
	for _, m := range fres.Matches {
		if m.Offset == m.End {
			continue
		}
		if len(out.Matches) == limit {
			out.Truncated = true
			break
		}
		preview, err := overlayPreviewAround(check, reader, size, m.Offset)
		if err != nil {
			return SearchResult{}, err
		}
		out.Matches = append(out.Matches, Match{
			Line: m.Line, Column: m.Column, Offset: m.Offset, End: m.End, Preview: preview,
		})
	}
	return out, nil
}

// overlayPreviewAround reproduces the serial scanner's previewAround snippet
// for a match at offset: up to 60 bytes of context before the match and 200
// bytes total from the line's content, clipped to rune boundaries. It reads
// bounded windows directly from the snapshot so the parallel fastsearch result
// matches the serial reference field for field without touching the viewport
// cache.
func overlayPreviewAround(check func() error, source io.ReaderAt, size, offset int64) (string, error) {
	if size <= 0 || offset >= size {
		return "", nil
	}
	if offset < 0 {
		offset = 0
	}
	backStart := max(int64(0), offset-60)
	lineStart := backStart
	if backStart < offset {
		backLen := int(offset - backStart)
		var back [60]byte
		if err := check(); err != nil {
			return "", err
		}
		n, err := source.ReadAt(back[:backLen], backStart)
		if err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
		if n < backLen {
			return "", io.ErrUnexpectedEOF
		}
		for i := n - 1; i >= 0; i-- {
			if back[i] == '\r' || back[i] == '\n' {
				lineStart = backStart + int64(i) + 1
				break
			}
		}
	}
	rawStart := max(lineStart, offset-60)
	readLen := int(min(int64(201), size-rawStart))
	var forward [201]byte
	if err := check(); err != nil {
		return "", err
	}
	n, err := source.ReadAt(forward[:readLen], rawStart)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	if n == 0 {
		return "", io.ErrUnexpectedEOF
	}
	buf := forward[:n]
	lineEnd := rawStart + int64(n)
	for i, b := range buf {
		if b == '\r' || b == '\n' {
			lineEnd = rawStart + int64(i)
			buf = buf[:i]
			break
		}
	}
	end := min(lineEnd, rawStart+200)
	start := rawStart
	for start < offset && start-rawStart < int64(len(buf)) && !utf8.RuneStart(buf[start-rawStart]) {
		start++
	}
	for end > start && end < lineEnd && end-rawStart < int64(len(buf)) && !utf8.RuneStart(buf[end-rawStart]) {
		end--
	}
	if start > end || start-rawStart >= int64(len(buf)) {
		return "", nil
	}
	return strings.ToValidUTF8(string(buf[start-rawStart:end-rawStart]), "\uFFFD"), nil
}

// Find finds the next or previous match relative to boundary across the live
// edited overlay. It searches an immutable snapshot with the parallel boundary
// wave, reading the base file directly instead of the viewport cache.
func (o *Overlay) Find(ctx context.Context, query string, options SearchOptions, boundary int64, backward bool) (hit Match, found bool, err error) {
	snapshot, err := o.SnapshotReaderAt()
	if err != nil {
		return Match{}, false, err
	}
	defer snapshot.Close()
	version := snapshot.Version()
	reader := &overlaySearchReader{snapshot: snapshot, overlay: o, version: version}
	check := func() error { return o.checkVersion(ctx, version) }
	size := snapshot.Size()

	if options.Regex && regexengine.RequiresPCRE(query) {
		if !IsLineScopedPCRE(query) {
			return Match{}, false, regexengine.ErrRE2OnlySearch
		}
		if query == "" {
			return Match{}, false, errors.New("enter text to find")
		}
		if len(query) > pageSize {
			return Match{}, false, errors.New("search pattern is too long")
		}
		res, err := SearchLinePCREReaderAt(ctx, reader, size, query, options, MaxMatches)
		if err != nil {
			return Match{}, false, err
		}
		hit, found = pickDirectionalLargeMatch(res.Matches, boundary, backward)
		return hit, found, nil
	}

	expression, err := compileLargeExpression(query, options)
	if err != nil {
		return Match{}, false, err
	}
	parsed, err := syntax.Parse(expression.String(), syntax.Perl)
	if err != nil {
		return Match{}, false, err
	}
	if hasFileBoundaryAnchor(parsed) {
		return findInScan(query, options, boundary, backward,
			func(visit func(Match, []int, int64) bool) error {
				return scanMatchesWithGroupsSource(check, reader, size, query, options, false, visit)
			},
			func(start, end int64) (int, error) {
				return countRunesFromReader(check, reader, start, end)
			})
	}
	if size <= 0 {
		return Match{}, false, nil
	}
	plan := newFindPlan(query, options, expression)
	geometry := searchGeometry{check: check, source: reader, size: size}
	hit, found, err = findParallelBoundarySource(geometry, plan, boundary, backward)
	if err != nil || !found {
		return Match{}, false, err
	}
	line, err := lineNumberAtOffsetSource(check, reader, size, hit.lineStart)
	if err != nil {
		return Match{}, false, err
	}
	column, err := countRunesFromReader(check, reader, hit.lineStart, hit.Offset)
	if err != nil {
		return Match{}, false, err
	}
	hit.Line, hit.Column = line, column+1
	return hit, true, nil
}

// filterOverlayMatches drops zero-length hits and enforces limit.
func filterOverlayMatches(matches []Match, limit int, truncated bool) ([]Match, bool) {
	out := matches[:0]
	for _, match := range matches {
		if match.Offset == match.End {
			continue
		}
		if len(out) >= limit {
			return out, true
		}
		out = append(out, match)
	}
	return out, truncated
}

// pickDirectionalLargeMatch mirrors findInScan's boundary/wrap rules for an
// already sorted match list (used by the PCRE scanner).
func pickDirectionalLargeMatch(matches []Match, boundary int64, backward bool) (Match, bool) {
	var wrap Match
	haveWrap := false
	var hit Match
	found := false
	for _, candidate := range matches {
		if candidate.Offset == candidate.End {
			continue
		}
		if backward {
			wrap, haveWrap = candidate, true
			if candidate.End > boundary && found {
				break
			}
			if candidate.End <= boundary {
				hit, found = candidate, true
			}
			continue
		}
		if !haveWrap {
			wrap, haveWrap = candidate, true
		}
		if candidate.Offset >= boundary {
			return candidate, true
		}
	}
	if !found && haveWrap {
		return wrap, true
	}
	return hit, found
}

func countRunesFromReader(check func() error, source io.ReaderAt, start, end int64) (int, error) {
	if start < 0 || end < start {
		return 0, io.ErrUnexpectedEOF
	}
	var buffer [pageSize + utf8.UTFMax]byte
	count, carry := 0, 0
	for offset := start; offset < end; {
		if err := check(); err != nil {
			return 0, err
		}
		length := int(min(int64(pageSize), end-offset))
		read, err := source.ReadAt(buffer[carry:carry+length], offset)
		if err != nil && !errors.Is(err, io.EOF) {
			return 0, err
		}
		if read == 0 {
			return 0, io.ErrUnexpectedEOF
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
	return count, nil
}

// lineNumberAtOffsetSource counts CR, LF and CRLF line breaks from byte zero.
// It is the checkpoint-free counterpart used by overlay snapshots and matches
// File.lineNumberAtOffsetHeld's line model exactly.
func lineNumberAtOffsetSource(check func() error, source io.ReaderAt, size, lineStart int64) (int, error) {
	if lineStart <= 0 {
		return 1, nil
	}
	var buf [pageSize]byte
	breaks := 0
	prevCR := false
	for off := int64(0); off < lineStart; {
		if err := check(); err != nil {
			return 0, err
		}
		length := int(min(int64(len(buf)), lineStart-off))
		n, err := source.ReadAt(buf[:length], off)
		if n != length || (err != nil && !errors.Is(err, io.EOF)) {
			if err == nil {
				err = io.ErrUnexpectedEOF
			}
			return 0, err
		}
		chunk := buf[:n]
		breaks += bytes.Count(chunk, []byte{'\r'}) + bytes.Count(chunk, []byte{'\n'}) - bytes.Count(chunk, []byte{'\r', '\n'})
		if prevCR && chunk[0] == '\n' {
			breaks--
		}
		prevCR = chunk[len(chunk)-1] == '\r'
		off += int64(n)
	}
	return breaks + 1, nil
}
