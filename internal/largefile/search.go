package largefile

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"regexp/syntax"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf8"

	"vivapad/internal/fastsearch"
	"vivapad/internal/regexengine"
)

const (
	MaxMatches        = 2000
	findLocalProbe    = 256 << 10
	findChunkBytes    = 1 << 20
	findMaxInMemChunk = 2 << 20
	findMaxWorkers    = 8
)

// Optional test hook recording physical bytes read during File.Find.
var findReadHook func(int64)

type SearchOptions struct {
	MatchCase    bool
	WholeWord    bool
	Regex        bool
	PreserveCase bool
}

type Match struct {
	Line, Column int
	Offset, End  int64
	Preview      string
	lineStart    int64
}

type SearchResult struct {
	Matches   []Match
	Truncated bool
}

func (file *File) Search(ctx context.Context, query string, options SearchOptions, limit int) (SearchResult, error) {
	if limit <= 0 || limit > MaxMatches {
		limit = MaxMatches
	}
	var result SearchResult
	err := file.scanMatches(ctx, query, options, func(hit Match) bool {
		if len(result.Matches) == limit {
			result.Truncated = true
			return false
		}
		result.Matches = append(result.Matches, hit)
		return true
	})
	return result, err
}

func (file *File) Find(ctx context.Context, query string, options SearchOptions, boundary int64, backward bool) (hit Match, found bool, err error) {
	if !file.begin() {
		return Match{}, false, file.ctx.Err()
	}
	defer file.work.Done()
	check := func() error {
		if err := file.ctx.Err(); err != nil {
			return err
		}
		return ctx.Err()
	}
	if err := check(); err != nil {
		return Match{}, false, err
	}
	expression, err := compileLargeExpression(query, options)
	if err != nil {
		return Match{}, false, err
	}
	parsed, err := syntax.Parse(expression.String(), syntax.Perl)
	if err != nil {
		return Match{}, false, err
	}
	size := file.Progress().Size
	if hasFileBoundaryAnchor(parsed) {
		return findInScan(query, options, boundary, backward,
			func(visit func(Match, []int, int64) bool) error {
				return scanMatchesWithGroupsSource(check, file.handle, size, query, options, false, visit)
			},
			func(start, end int64) (int, error) {
				return file.countRunesHeld(ctx, start, end)
			})
	}
	if size <= 0 {
		return Match{}, false, nil
	}
	plan := newFindPlan(query, options, expression)
	hit, found, err = file.findParallelBoundary(ctx, check, size, plan, boundary, backward)
	if err != nil || !found {
		return Match{}, false, err
	}
	line, err := file.lineNumberAtOffsetHeld(ctx, hit.lineStart)
	if err != nil {
		return Match{}, false, err
	}
	col, err := file.countRunesHeld(ctx, hit.lineStart, hit.Offset)
	if err != nil {
		return Match{}, false, err
	}
	hit.Line = line
	hit.Column = col + 1
	return hit, true, nil
}

func findInScan(query string, options SearchOptions, boundary int64, backward bool, scan func(func(Match, []int, int64) bool) error, countRunes func(int64, int64) (int, error)) (hit Match, found bool, err error) {
	var wrap Match
	err = scan(func(candidate Match, _ []int, _ int64) bool {
		if candidate.Offset == candidate.End {
			return true
		}
		if backward {
			wrap = candidate
			if candidate.End > boundary && found {
				return false
			}
			if candidate.End <= boundary {
				hit, found = candidate, true
			}
		} else {
			if wrap.Line == 0 {
				wrap = candidate
			}
			if candidate.Offset >= boundary {
				hit, found = candidate, true
				return false
			}
		}
		return true
	})
	if !found && wrap.Line != 0 {
		hit, found = wrap, true
	}
	if err == nil && found {
		var count int
		count, err = countRunes(hit.lineStart, hit.Offset)
		hit.Column = count + 1
	}
	return
}

// RegexPage uses the streaming scanner when a bounded parallel search overflows.
// The caller supplies the same revision-checked reader for files and overlays.
func RegexPage(ctx context.Context, reader io.ReaderAt, size int64, query string, options SearchOptions, skip, limit int) ([]Match, int, error) {
	var matches []Match
	total := 0
	visit := func(m Match) {
		if m.Offset == m.End {
			return
		}
		if total >= skip && len(matches) < limit {
			matches = append(matches, m)
		}
		total++
	}
	var err error
	if regexengine.RequiresPCRE(query) {
		_, err = searchLinePCRE(ctx, reader, size, query, options, MaxMatches, nil, visit)
	} else {
		err = scanMatchesWithGroupsSource(ctx.Err, fastsearch.LineReader(reader, size), size, query, options, true, func(m Match, _ []int, _ int64) bool { visit(m); return true })
	}
	return matches, total, err
}

func (file *File) scanMatches(ctx context.Context, query string, options SearchOptions, visit func(Match) bool) error {
	return file.scanMatchesWithGroups(ctx, query, options, true, func(hit Match, _ []int, _ int64) bool {
		if hit.Offset == hit.End {
			return true
		}
		return visit(hit)
	})
}

func compileLargeExpression(query string, options SearchOptions) (*regexp.Regexp, error) {
	if query == "" {
		return nil, fmt.Errorf("enter text to find")
	}
	if len(query) > pageSize {
		return nil, fmt.Errorf("search pattern is too long")
	}
	if options.Regex && regexengine.RequiresPCRE(query) {
		return nil, regexengine.ErrRE2OnlySearch
	}
	pattern := query
	if !options.Regex {
		pattern = regexp.QuoteMeta(query)
	}
	if !options.MatchCase {
		pattern = "(?i:" + pattern + ")"
	}
	return regexp.Compile(pattern)
}

func hasFileBoundaryAnchor(expression *syntax.Regexp) bool {
	if expression.Op == syntax.OpBeginText || expression.Op == syntax.OpEndText {
		return true
	}
	for _, sub := range expression.Sub {
		if hasFileBoundaryAnchor(sub) {
			return true
		}
	}
	return false
}

func (file *File) scanMatchesWithGroups(ctx context.Context, query string, options SearchOptions, preview bool, visit func(Match, []int, int64) bool) error {
	if !file.begin() {
		return file.ctx.Err()
	}
	defer file.work.Done()
	check := func() error {
		if err := file.ctx.Err(); err != nil {
			return err
		}
		return ctx.Err()
	}
	return scanMatchesWithGroupsSource(check, file.handle, file.Progress().Size, query, options, preview, visit)
}

func scanMatchesWithGroupsSource(check func() error, source io.ReaderAt, size int64, query string, options SearchOptions, preview bool, visit func(Match, []int, int64) bool) error {
	if err := check(); err != nil {
		return err
	}
	expression, err := compileLargeExpression(query, options)
	if err != nil {
		return err
	}
	parsed, err := syntax.Parse(expression.String(), syntax.Perl)
	if err != nil {
		return err
	}
	fileAnchors := hasFileBoundaryAnchor(parsed)
	asciiLiteral := !options.Regex && asciiBytes([]byte(query))
	var asciiNeedle []byte
	if asciiLiteral {
		asciiNeedle = []byte(query)
		if !options.MatchCase {
			asciiNeedle = bytes.ToLower(asciiNeedle)
		}
	}
	reader := &searchReader{check: check, source: source, size: size, buffer: make([]byte, pageSize), base: -1}
	var scratch []byte
	var contextual []byte
	var shortFolded, longWindow, longFolded []byte
	var afterPrefix *regexp.Regexp
	for line, offset := 1, int64(0); ; line++ {
		end, next, err := lineBounds(reader.page, offset, reader.size)
		if err != nil {
			return err
		}
		length := end - offset
		prefix, suffix := 0, 0
		if fileAnchors && offset > 0 {
			prefix = 1
		}
		if fileAnchors && end < reader.size {
			suffix = 1
		}
		if length <= pageSize {
			var value []byte
			if length > 0 {
				chunk, err := reader.page(offset)
				if err != nil {
					return err
				}
				if length <= int64(len(chunk)) {
					value = chunk[:length]
				} else {
					if cap(scratch) < int(length) {
						scratch = make([]byte, pageSize)
					}
					value = scratch[:length]
					if _, err := reader.ReadAt(value, offset); err != nil {
						return err
					}
				}
			}
			if prefix != 0 || suffix != 0 {
				if cap(contextual) < len(value)+prefix+suffix {
					contextual = make([]byte, pageSize+2)
				}
				contextual = contextual[:len(value)+prefix+suffix]
				if prefix != 0 {
					contextual[0] = '\n'
				}
				copy(contextual[prefix:], value)
				if suffix != 0 {
					contextual[len(contextual)-1] = '\n'
				}
				value = contextual
			}
			var proceed bool
			if asciiLiteral && asciiBytes(value) {
				proceed, err = scanShortASCIILiteral(value, line, offset, asciiNeedle, options.MatchCase, options.WholeWord, preview, visit, check, &shortFolded)
			} else {
				proceed, err = scanShortLineWithGroups(value, line, prefix, len(value)-suffix, offset-int64(prefix), expression, &afterPrefix, options.WholeWord, preview, visit, check)
			}
			if err != nil || !proceed {
				return err
			}
		} else {
			if asciiLiteral {
				ascii, err := reader.asciiLine(offset, end)
				if err != nil {
					return err
				}
				if ascii {
					proceed, err := scanLongASCIILiteral(reader, line, offset, end, asciiNeedle, options.MatchCase, options.WholeWord, preview, visit, &longWindow, &longFolded)
					if err != nil || !proceed {
						return err
					}
					if err := check(); err != nil {
						return err
					}
					if end == reader.size {
						return nil
					}
					offset = next
					continue
				}
			}
			if err := ensureAfterPrefix(expression, &afterPrefix); err != nil {
				return err
			}
			lineReader := reader
			scanStart, scanEnd, contentStart, contentEnd, physicalBase := offset, end, offset, end, int64(0)
			if prefix != 0 || suffix != 0 {
				contextSource := &lineContextReader{source: source, offset: offset, end: end, prefix: int64(prefix), suffix: int64(suffix)}
				lineReader = &searchReader{source: contextSource, check: check, size: contextSource.size()}
				scanStart, scanEnd = 0, contextSource.size()
				contentStart, contentEnd, physicalBase = int64(prefix), int64(prefix)+length, offset-int64(prefix)
			}
			proceed, err := scanLongLineWithGroups(lineReader, line, scanStart, scanEnd, contentStart, contentEnd, physicalBase, expression, afterPrefix, options.WholeWord, preview, visit)
			if err != nil || !proceed {
				return err
			}
		}
		if err := check(); err != nil {
			return err
		}
		if end == reader.size {
			return nil
		}
		offset = next
	}
}

func ensureAfterPrefix(expression *regexp.Regexp, afterPrefix **regexp.Regexp) error {
	if *afterPrefix != nil {
		return nil
	}
	var err error
	*afterPrefix, err = regexp.Compile(`(?s:\A..*?)(` + expression.String() + `)`)
	return err
}

func scanShortLineWithGroups(value []byte, line, contentStart, contentEnd int, physicalBase int64, expression *regexp.Regexp, afterPrefix **regexp.Regexp, wholeWord, preview bool, visit func(Match, []int, int64) bool, check func() error) (bool, error) {
	last, column, previousEnd := contentStart, 1, -1
	for cursor := 0; cursor <= len(value); {
		if err := check(); err != nil {
			return false, err
		}
		base := cursor
		matcher := expression
		if cursor > 0 {
			if err := ensureAfterPrefix(expression, afterPrefix); err != nil {
				return false, err
			}
			_, width := utf8.DecodeLastRune(value[:cursor])
			base -= width
			matcher = *afterPrefix
		}
		span := matcher.FindSubmatchIndex(value[base:])
		if len(span) < 2 {
			return true, nil
		}
		if matcher == *afterPrefix {
			span = span[2:]
		}
		found, stop := base+span[0], base+span[1]
		accept := found >= contentStart && stop <= contentEnd && (found != stop || found != previousEnd)
		previousEnd = stop
		cursor = stop
		if found == stop {
			_, width := utf8.DecodeRune(value[stop:])
			cursor += max(1, width)
		}
		if accept && wholeWord {
			accept = wholeWordInLine(value[contentStart:contentEnd], found-contentStart, stop-contentStart)
		}
		if accept {
			var snippet string
			if preview {
				column += utf8.RuneCount(value[last:found])
				last = found
				snippet = previewAround(value[contentStart:contentEnd], found-contentStart)
			}
			if !visit(Match{Line: line, Column: column, Offset: physicalBase + int64(found), End: physicalBase + int64(stop), Preview: snippet, lineStart: physicalBase + int64(contentStart)}, span, physicalBase+int64(base)) {
				return false, check()
			}
		}
	}
	return true, nil
}

func scanShortASCIILiteral(value []byte, line int, offset int64, needle []byte, matchCase, wholeWord, preview bool, visit func(Match, []int, int64) bool, check func() error, folded *[]byte) (bool, error) {
	searchValue := value
	if !matchCase {
		if cap(*folded) < len(value) {
			*folded = make([]byte, len(value))
		}
		searchValue = (*folded)[:len(value)]
		for index, character := range value {
			if character >= 'A' && character <= 'Z' {
				character += 'a' - 'A'
			}
			searchValue[index] = character
		}
	}
	for cursor := 0; cursor < len(value); {
		if err := check(); err != nil {
			return false, err
		}
		at := bytes.Index(searchValue[cursor:], needle)
		if at < 0 {
			return true, nil
		}
		at += cursor
		cursor = at + len(needle)
		if wholeWord && !wholeWordInLine(value, at, cursor) {
			continue
		}
		var snippet string
		if preview {
			snippet = previewAround(value, at)
		}
		if !visit(Match{Line: line, Column: at + 1, Offset: offset + int64(at), End: offset + int64(cursor), Preview: snippet, lineStart: offset}, nil, 0) {
			return false, check()
		}
	}
	return true, nil
}

type matchCharacterClass uint8

const (
	matchOther matchCharacterClass = iota
	matchWord
	matchPunctuation
)

func matchClass(value rune) matchCharacterClass {
	switch {
	case value == '_' || unicode.IsLetter(value) || unicode.IsNumber(value) || unicode.IsMark(value):
		return matchWord
	case unicode.IsPunct(value) || unicode.IsSymbol(value):
		return matchPunctuation
	default:
		return matchOther
	}
}

func wholeWordInLine(value []byte, start, stop int) bool {
	first, _ := utf8.DecodeRune(value[start:stop])
	last, _ := utf8.DecodeLastRune(value[start:stop])
	firstClass, lastClass := matchClass(first), matchClass(last)
	if firstClass == matchOther || lastClass == matchOther {
		return false
	}
	before, beforeWidth := utf8.DecodeLastRune(value[:start])
	after, afterWidth := utf8.DecodeRune(value[stop:])
	return (beforeWidth == 0 || matchClass(before) != firstClass) &&
		(afterWidth == 0 || matchClass(after) != lastClass)
}

func previewAround(value []byte, at int) string {
	start := max(0, at-60)
	end := min(len(value), start+200)
	for start < at && !utf8.RuneStart(value[start]) {
		start++
	}
	for end > start && end < len(value) && !utf8.RuneStart(value[end]) {
		end--
	}
	return strings.ToValidUTF8(string(value[start:end]), "\uFFFD")
}

type searchReader struct {
	source io.ReaderAt
	check  func() error
	buffer []byte
	base   int64
	size   int64
	length int
}

type lineContextReader struct {
	source         io.ReaderAt
	offset, end    int64
	prefix, suffix int64
}

func (reader *lineContextReader) size() int64 {
	return reader.prefix + reader.end - reader.offset + reader.suffix
}

func (reader *lineContextReader) ReadAt(data []byte, offset int64) (int, error) {
	if offset < 0 || offset >= reader.size() {
		return 0, io.EOF
	}
	requested := len(data)
	for len(data) > 0 && offset < reader.size() {
		if offset < reader.prefix || offset >= reader.prefix+reader.end-reader.offset {
			data[0] = '\n'
			data, offset = data[1:], offset+1
			continue
		}
		length := int(min(int64(len(data)), reader.prefix+reader.end-reader.offset-offset))
		count, err := reader.source.ReadAt(data[:length], reader.offset+offset-reader.prefix)
		data, offset = data[count:], offset+int64(count)
		if err != nil || count != length {
			if err == nil {
				err = io.ErrUnexpectedEOF
			}
			return requested - len(data), err
		}
	}
	if len(data) > 0 {
		return requested - len(data), io.EOF
	}
	return requested, nil
}

func (reader *searchReader) ReadAt(data []byte, offset int64) (int, error) {
	if err := reader.check(); err != nil {
		return 0, err
	}
	return reader.source.ReadAt(data, offset)
}

func (reader *searchReader) page(offset int64) ([]byte, error) {
	if err := reader.check(); err != nil {
		return nil, err
	}
	base := offset / pageSize * pageSize
	if base != reader.base {
		length := int(min(int64(pageSize), reader.size-base))
		count, err := reader.ReadAt(reader.buffer[:length], base)
		if err != nil {
			return nil, err
		}
		reader.length, reader.base = count, base
	}
	return reader.buffer[int(offset-base):reader.length], nil
}

func asciiBytes(value []byte) bool {
	for _, character := range value {
		if character >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

func (reader *searchReader) asciiLine(start, end int64) (bool, error) {
	for start < end {
		chunk, err := reader.page(start)
		if err != nil {
			return false, err
		}
		chunk = chunk[:min(int64(len(chunk)), end-start)]
		if !asciiBytes(chunk) {
			return false, nil
		}
		start += int64(len(chunk))
	}
	return true, nil
}

func scanLongASCIILiteral(reader *searchReader, line int, start, end int64, needle []byte, matchCase, wholeWord, preview bool, visit func(Match, []int, int64) bool, windowScratch, foldedScratch *[]byte) (bool, error) {
	windowSize := pageSize + len(needle) - 1
	if cap(*windowScratch) < windowSize {
		*windowScratch = make([]byte, windowSize)
	}
	window := (*windowScratch)[:windowSize]
	if !matchCase && cap(*foldedScratch) < windowSize {
		*foldedScratch = make([]byte, windowSize)
	}
	nextAllowed := start
	for base := start; base < end; base += pageSize {
		if err := reader.check(); err != nil {
			return false, err
		}
		length := int(min(int64(len(window)), end-base))
		if _, err := reader.ReadAt(window[:length], base); err != nil {
			return false, err
		}
		value := window[:length]
		if !matchCase {
			for index, character := range value {
				if character >= 'A' && character <= 'Z' {
					character += 'a' - 'A'
				}
				(*foldedScratch)[index] = character
			}
			value = (*foldedScratch)[:length]
		}
		limit := int(min(int64(pageSize), end-base))
		for cursor := int(max(0, nextAllowed-base)); cursor < limit; {
			if cursor&1023 == 0 {
				if err := reader.check(); err != nil {
					return false, err
				}
			}
			at := bytes.Index(value[cursor:], needle)
			if at < 0 || cursor+at >= limit {
				break
			}
			at += cursor
			found, stop := base+int64(at), base+int64(at+len(needle))
			cursor = at + len(needle)
			nextAllowed = stop
			if wholeWord {
				accept, err := wholeWordASCIILiteral(reader, window[:length], at, found, stop, start, end)
				if err != nil {
					return false, err
				}
				if !accept {
					continue
				}
			}
			var snippet string
			if preview {
				first := max(start, found-60)
				var buffer [200]byte
				part := buffer[:min(int64(len(buffer)), end-first)]
				if _, err := reader.ReadAt(part, first); err != nil {
					return false, err
				}
				snippet = string(part)
			}
			if !visit(Match{Line: line, Column: int(found-start) + 1, Offset: found, End: stop, Preview: snippet, lineStart: start}, nil, 0) {
				return false, reader.check()
			}
		}
	}
	return true, nil
}

func wholeWordASCIILiteral(reader *searchReader, window []byte, at int, found, stop, start, end int64) (bool, error) {
	firstClass, lastClass := matchClass(rune(window[at])), matchClass(rune(window[at+int(stop-found)-1]))
	if firstClass == matchOther || lastClass == matchOther {
		return false, nil
	}
	var neighbor [1]byte
	if found > start {
		before := byte(0)
		if at > 0 {
			before = window[at-1]
		} else if _, err := reader.ReadAt(neighbor[:], found-1); err != nil {
			return false, err
		} else {
			before = neighbor[0]
		}
		if matchClass(rune(before)) == firstClass {
			return false, nil
		}
	}
	if stop < end {
		after := byte(0)
		if at+int(stop-found) < len(window) {
			after = window[at+int(stop-found)]
		} else if _, err := reader.ReadAt(neighbor[:], stop); err != nil {
			return false, err
		} else {
			after = neighbor[0]
		}
		if matchClass(rune(after)) == lastClass {
			return false, nil
		}
	}
	return true, nil
}

func scanLongLineWithGroups(reader *searchReader, line int, start, end, contentStart, contentEnd, physicalBase int64, expression, afterPrefix *regexp.Regexp, wholeWord, preview bool, visit func(Match, []int, int64) bool) (bool, error) {
	var section io.SectionReader
	input := bufio.NewReaderSize(&section, 32<<10)
	last, column, previousEnd := contentStart, 1, int64(-1)
	for cursor := start; cursor <= end; {
		base := cursor
		matcher := expression
		if cursor > start {
			_, width, err := runeBefore(reader, start, cursor)
			if err != nil {
				return false, err
			}
			base -= int64(width)
			matcher = afterPrefix
		}
		section = *io.NewSectionReader(reader, base, end-base)
		input.Reset(&section)
		span := matcher.FindReaderSubmatchIndex(input)
		if err := reader.check(); err != nil {
			return false, err
		}
		if len(span) < 2 {
			return true, nil
		}
		if matcher == afterPrefix {
			span = span[2:]
		}
		found, stop := base+int64(span[0]), base+int64(span[1])
		accept := found >= contentStart && stop <= contentEnd && (found != stop || found != previousEnd)
		previousEnd = stop
		cursor = stop
		if found == stop {
			_, width, err := runeAfter(reader, stop, end)
			if err != nil {
				return false, err
			}
			cursor += int64(max(1, width))
		}
		if accept && wholeWord {
			first, _, err := runeAfter(reader, found, stop)
			if err != nil {
				return false, err
			}
			last, _, err := runeBefore(reader, found, stop)
			if err != nil {
				return false, err
			}
			firstClass, lastClass := matchClass(first), matchClass(last)
			if firstClass == matchOther || lastClass == matchOther {
				accept = false
			} else {
				before, beforeWidth, err := runeBefore(reader, contentStart, found)
				if err != nil {
					return false, err
				}
				after, afterWidth, err := runeAfter(reader, stop, contentEnd)
				if err != nil {
					return false, err
				}
				accept = accept && (beforeWidth == 0 || matchClass(before) != firstClass) &&
					(afterWidth == 0 || matchClass(after) != lastClass)
			}
		}
		if accept {
			var snippet string
			if preview {
				section = *io.NewSectionReader(reader, last, found-last)
				input.Reset(&section)
				for last < found {
					_, width, err := input.ReadRune()
					if err != nil {
						return false, err
					}
					column++
					last += int64(width)
				}
				window := max(contentStart, found-60)
				var snippetBuffer [200]byte
				value := snippetBuffer[:min(int64(len(snippetBuffer)), contentEnd-window)]
				if len(value) != 0 {
					if _, err := reader.ReadAt(value, window); err != nil {
						return false, err
					}
				}
				snippet = previewAround(value, int(found-window))
			}
			if !visit(Match{Line: line, Column: column, Offset: physicalBase + found, End: physicalBase + stop, Preview: snippet, lineStart: physicalBase + contentStart}, span, physicalBase+base) {
				return false, reader.check()
			}
		}
	}
	return true, nil
}

func runeBefore(reader *searchReader, start, offset int64) (rune, int, error) {
	var buffer [utf8.UTFMax]byte
	length := min(int64(len(buffer)), offset-start)
	if length == 0 {
		return utf8.RuneError, 0, nil
	}
	if _, err := reader.ReadAt(buffer[:length], offset-length); err != nil {
		return 0, 0, err
	}
	value, width := utf8.DecodeLastRune(buffer[:length])
	return value, width, nil
}

func runeAfter(reader *searchReader, offset, end int64) (rune, int, error) {
	var buffer [utf8.UTFMax]byte
	length := min(int64(len(buffer)), end-offset)
	if length == 0 {
		return utf8.RuneError, 0, nil
	}
	if _, err := reader.ReadAt(buffer[:length], offset); err != nil {
		return 0, 0, err
	}
	value, width := utf8.DecodeRune(buffer[:length])
	return value, width, nil
}

type findPlan struct {
	query                string
	options              SearchOptions
	expression           *regexp.Regexp
	asciiLiteral         bool
	asciiNeedle          []byte
	caseSensitiveLiteral []byte
	regexPrefilter       []byte
}

func newFindPlan(query string, options SearchOptions, expression *regexp.Regexp) findPlan {
	plan := findPlan{
		query:      query,
		options:    options,
		expression: expression,
	}
	if !options.Regex {
		raw := []byte(query)
		if options.MatchCase {
			plan.caseSensitiveLiteral = raw
		}
		if asciiBytes(raw) {
			plan.asciiLiteral = true
			if options.MatchCase {
				plan.asciiNeedle = raw
			} else {
				plan.asciiNeedle = bytes.ToLower(raw)
			}
		}
	} else if options.MatchCase {
		if lit := fastsearch.ExtractRequiredLiteral(query); len(lit) >= 1 {
			plan.regexPrefilter = []byte(lit)
		}
	}
	return plan
}

func (p *findPlan) chunkMayMatch(buf []byte) bool {
	if len(p.caseSensitiveLiteral) > 0 {
		return bytes.Contains(buf, p.caseSensitiveLiteral)
	}
	if len(p.regexPrefilter) > 0 {
		return bytes.Contains(buf, p.regexPrefilter)
	}
	if p.asciiLiteral && !p.options.MatchCase && len(p.asciiNeedle) > 0 && asciiBytes(buf) {
		if !containsASCIICaseInsensitiveByte(buf, p.asciiNeedle[0]) {
			return false
		}
		if len(p.asciiNeedle) > 1 && !containsASCIICaseInsensitiveByte(buf, p.asciiNeedle[len(p.asciiNeedle)-1]) {
			return false
		}
	}
	return true
}

func containsASCIICaseInsensitiveByte(buf []byte, lower byte) bool {
	if bytes.IndexByte(buf, lower) >= 0 {
		return true
	}
	if lower >= 'a' && lower <= 'z' {
		return bytes.IndexByte(buf, lower-('a'-'A')) >= 0
	}
	return false
}

type hookedReaderAt struct {
	source io.ReaderAt
	hook   func(int64)
}

func (h hookedReaderAt) ReadAt(p []byte, off int64) (int, error) {
	n, err := h.source.ReadAt(p, off)
	if h.hook != nil && n > 0 {
		h.hook(int64(n))
	}
	return n, err
}

func (file *File) findSource() io.ReaderAt {
	if findReadHook != nil {
		return hookedReaderAt{source: file.handle, hook: findReadHook}
	}
	return file.handle
}

func (file *File) countRunesHeld(ctx context.Context, start, end int64) (int, error) {
	return file.CountRunesContext(ctx, start, end)
}

func (file *File) nearestCheckpointAtOrBefore(off int64) checkpoint {
	file.mu.RLock()
	defer file.mu.RUnlock()
	points := file.checkpoints
	if len(points) == 0 {
		return checkpoint{line: 1, offset: 0}
	}
	idx := sort.Search(len(points), func(i int) bool { return points[i].offset > off }) - 1
	if idx < 0 {
		return checkpoint{line: 1, offset: 0}
	}
	return points[idx]
}

// LineNumberAtOffset resolves a selection boundary using the same sparse
// index and CR/LF rules as search.
func (file *File) LineNumberAtOffset(ctx context.Context, off int64) (int, error) {
	if !file.begin() {
		return 0, file.ctx.Err()
	}
	defer file.work.Done()
	if off < 0 || off > file.Progress().Size {
		return 0, io.ErrUnexpectedEOF
	}
	return file.lineNumberAtOffsetHeld(ctx, off)
}

func (file *File) lineNumberAtOffsetHeld(ctx context.Context, lineStart int64) (int, error) {
	if lineStart <= 0 {
		return 1, nil
	}
	cp := file.nearestCheckpointAtOrBefore(lineStart)
	if cp.offset == lineStart {
		return cp.line, nil
	}
	source := file.findSource()
	var buf [pageSize]byte
	breaks := 0
	prevCR := false
	for off := cp.offset; off < lineStart; {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		if err := file.ctx.Err(); err != nil {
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
	return cp.line + breaks, nil
}

func readExactAt(source io.ReaderAt, dst []byte, off int64) error {
	n, err := source.ReadAt(dst, off)
	if n != len(dst) || (err != nil && !errors.Is(err, io.EOF)) {
		if err == nil {
			err = io.ErrUnexpectedEOF
		}
		return err
	}
	return nil
}

// findLineStartBackward returns the exact byte offset where the line containing
// off begins, respecting CRLF/CR/LF boundaries. If off lands between '\r' and
// '\n', the line containing '\r' is returned.
func (file *File) findLineStartBackward(check func() error, source io.ReaderAt, size, off int64) (int64, error) {
	stopAt := file.nearestCheckpointAtOrBefore(off).offset
	return findLineStartBackwardFrom(check, source, size, off, stopAt)
}

// findLineStartBackwardFrom is the checkpoint-agnostic line-start scan. stopAt
// is the lowest offset the caller already knows is a line boundary (zero for a
// source without an index).
func findLineStartBackwardFrom(check func() error, source io.ReaderAt, size, off, stopAt int64) (int64, error) {
	if off <= 0 {
		return 0, nil
	}
	if off > size {
		off = size
	}
	if stopAt < 0 || stopAt > off {
		stopAt = 0
	}
	if stopAt == off {
		return off, nil
	}
	var buf [32 << 10]byte
	var nextByte [1]byte
	for pos := off; pos > stopAt; {
		if err := check(); err != nil {
			return 0, err
		}
		start := max(stopAt, pos-int64(len(buf)))
		chunk := buf[:pos-start]
		if err := readExactAt(source, chunk, start); err != nil {
			return 0, err
		}
		for i := len(chunk) - 1; i >= 0; i-- {
			b := chunk[i]
			if b == '\n' {
				return start + int64(i) + 1, nil
			}
			if b == '\r' {
				crPos := start + int64(i)
				if crPos+1 < size {
					var after byte
					if i+1 < len(chunk) {
						after = chunk[i+1]
					} else {
						if err := readExactAt(source, nextByte[:], crPos+1); err != nil {
							return 0, err
						}
						after = nextByte[0]
					}
					if after == '\n' {
						// crPos+1 == off means off sits inside CRLF; continue
						// scanning backward to the start of the line before CRLF.
						if crPos+1 == off {
							continue
						}
						return crPos + 2, nil
					}
				}
				return crPos + 1, nil
			}
		}
		pos = start
	}
	return stopAt, nil
}

// findLineEndForward returns the byte offset immediately after the first line
// terminator at or after off (or size if no terminator remains).
func (file *File) findLineEndForward(check func() error, source io.ReaderAt, size, off int64) (int64, error) {
	return findLineEndForwardSource(check, source, size, off)
}

func findLineEndForwardSource(check func() error, source io.ReaderAt, size, off int64) (int64, error) {
	if off >= size {
		return size, nil
	}
	if off < 0 {
		off = 0
	}
	var buf [32 << 10]byte
	var nextByte [1]byte
	for pos := off; pos < size; {
		if err := check(); err != nil {
			return 0, err
		}
		length := int(min(int64(len(buf)), size-pos))
		chunk := buf[:length]
		if err := readExactAt(source, chunk, pos); err != nil {
			return 0, err
		}
		idx := bytes.IndexAny(chunk, "\r\n")
		if idx < 0 {
			pos += int64(length)
			continue
		}
		breakPos := pos + int64(idx)
		if chunk[idx] == '\r' && breakPos+1 < size {
			var after byte
			if idx+1 < len(chunk) {
				after = chunk[idx+1]
			} else {
				if err := readExactAt(source, nextByte[:], breakPos+1); err != nil {
					return 0, err
				}
				after = nextByte[0]
			}
			if after == '\n' {
				return breakPos + 2, nil
			}
		}
		return breakPos + 1, nil
	}
	return size, nil
}

type findChunk struct {
	start int64
	end   int64
}

// searchGeometry is an immutable byte range plus the line-boundary helpers a
// parallel boundary search needs. File backs it with its line checkpoint index;
// overlay snapshots have no index and use offset zero as the backward floor.
type searchGeometry struct {
	check         func() error
	source        io.ReaderAt
	size          int64
	backwardFloor func(off int64) int64
}

func (g searchGeometry) lineStartBackward(off int64) (int64, error) {
	floor := int64(0)
	if g.backwardFloor != nil {
		floor = g.backwardFloor(off)
	}
	return findLineStartBackwardFrom(g.check, g.source, g.size, off, floor)
}

func (g searchGeometry) lineEndForward(off int64) (int64, error) {
	return findLineEndForwardSource(g.check, g.source, g.size, off)
}

func (file *File) findParallelBoundary(ctx context.Context, check func() error, size int64, plan findPlan, boundary int64, backward bool) (Match, bool, error) {
	return findParallelBoundarySource(searchGeometry{
		check:         check,
		source:        file.findSource(),
		size:          size,
		backwardFloor: func(off int64) int64 { return file.nearestCheckpointAtOrBefore(off).offset },
	}, plan, boundary, backward)
}

func findParallelBoundarySource(g searchGeometry, plan findPlan, boundary int64, backward bool) (Match, bool, error) {
	if !backward {
		if boundary <= 0 {
			return findRangeForward(g, plan, 0, g.size, 0)
		}
		if boundary >= g.size {
			return findRangeForward(g, plan, 0, g.size, 0)
		}
		lineStart, err := g.lineStartBackward(boundary)
		if err != nil {
			return Match{}, false, err
		}
		hit, found, err := findRangeForward(g, plan, lineStart, g.size, boundary)
		if err != nil || found {
			return hit, found, err
		}
		lineEnd, err := g.lineEndForward(boundary)
		if err != nil {
			return Match{}, false, err
		}
		return findRangeForward(g, plan, 0, lineEnd, 0)
	}

	// Backward search: start at boundary and scan toward 0, then wrap to EOF.
	if boundary <= 0 {
		return findRangeBackward(g, plan, 0, g.size, g.size)
	}
	if boundary >= g.size {
		return findRangeBackward(g, plan, 0, g.size, g.size)
	}
	lineEnd, err := g.lineEndForward(boundary)
	if err != nil {
		return Match{}, false, err
	}
	hit, found, err := findRangeBackward(g, plan, 0, lineEnd, boundary)
	if err != nil || found {
		return hit, found, err
	}
	lineStart, err := g.lineStartBackward(boundary)
	if err != nil {
		return Match{}, false, err
	}
	return findRangeBackward(g, plan, lineStart, g.size, g.size)
}

func nextForwardChunk(g searchGeometry, pos, limit, targetSize int64) (findChunk, error) {
	target := min(limit, pos+targetSize)
	if target >= limit {
		return findChunk{start: pos, end: limit}, nil
	}
	end, err := g.lineEndForward(target)
	if err != nil {
		return findChunk{}, err
	}
	if end > limit {
		end = limit
	}
	return findChunk{start: pos, end: end}, nil
}

func nextBackwardChunk(g searchGeometry, floor, pos, targetSize int64) (findChunk, error) {
	target := max(floor, pos-targetSize)
	if target <= floor {
		return findChunk{start: floor, end: pos}, nil
	}
	start, err := g.lineStartBackward(target)
	if err != nil {
		return findChunk{}, err
	}
	if start < floor {
		start = floor
	}
	return findChunk{start: start, end: pos}, nil
}

func findRangeForward(g searchGeometry, plan findPlan, rangeStart, rangeEnd, minOffset int64) (Match, bool, error) {
	if rangeStart >= rangeEnd {
		return Match{}, false, nil
	}
	// Fast local probe around the starting point to avoid spawning workers on nearby hits.
	firstChunk, err := nextForwardChunk(g, rangeStart, rangeEnd, findLocalProbe)
	if err != nil {
		return Match{}, false, err
	}
	var localBuf []byte
	hit, found, err := scanChunkForward(g.check, g.source, firstChunk, plan, minOffset, &localBuf)
	if err != nil || found {
		return hit, found, err
	}
	cursor := firstChunk.end
	if cursor >= rangeEnd {
		return Match{}, false, nil
	}
	workers := min(max(1, runtime.NumCPU()), findMaxWorkers)
	workerBufs := make([][]byte, workers)
	if cap(localBuf) > 0 {
		workerBufs[0] = localBuf
	}
	for cursor < rangeEnd {
		if err := g.check(); err != nil {
			return Match{}, false, err
		}
		var chunks []findChunk
		for len(chunks) < workers && cursor < rangeEnd {
			ch, err := nextForwardChunk(g, cursor, rangeEnd, findChunkBytes)
			if err != nil {
				return Match{}, false, err
			}
			chunks = append(chunks, ch)
			cursor = ch.end
		}
		hit, found, err := runChunkWave(g.check, g.source, chunks, plan, minOffset, false, workerBufs)
		if err != nil || found {
			return hit, found, err
		}
	}
	return Match{}, false, nil
}

func findRangeBackward(g searchGeometry, plan findPlan, rangeStart, rangeEnd, maxEnd int64) (Match, bool, error) {
	if rangeStart >= rangeEnd {
		return Match{}, false, nil
	}
	// Fast local probe immediately before rangeEnd.
	firstChunk, err := nextBackwardChunk(g, rangeStart, rangeEnd, findLocalProbe)
	if err != nil {
		return Match{}, false, err
	}
	var localBuf []byte
	hit, found, err := scanChunkBackward(g.check, g.source, firstChunk, plan, maxEnd, &localBuf)
	if err != nil || found {
		return hit, found, err
	}
	cursor := firstChunk.start
	if cursor <= rangeStart {
		return Match{}, false, nil
	}
	workers := min(max(1, runtime.NumCPU()), findMaxWorkers)
	workerBufs := make([][]byte, workers)
	if cap(localBuf) > 0 {
		workerBufs[0] = localBuf
	}
	for cursor > rangeStart {
		if err := g.check(); err != nil {
			return Match{}, false, err
		}
		var chunks []findChunk
		for len(chunks) < workers && cursor > rangeStart {
			ch, err := nextBackwardChunk(g, rangeStart, cursor, findChunkBytes)
			if err != nil {
				return Match{}, false, err
			}
			chunks = append(chunks, ch)
			cursor = ch.start
		}
		hit, found, err := runChunkWave(g.check, g.source, chunks, plan, maxEnd, true, workerBufs)
		if err != nil || found {
			return hit, found, err
		}
	}
	return Match{}, false, nil
}

func runChunkWave(check func() error, source io.ReaderAt, chunks []findChunk, plan findPlan, bound int64, backward bool, workerBufs [][]byte) (Match, bool, error) {
	if len(chunks) == 1 {
		if backward {
			return scanChunkBackward(check, source, chunks[0], plan, bound, &workerBufs[0])
		}
		return scanChunkForward(check, source, chunks[0], plan, bound, &workerBufs[0])
	}
	type waveOut struct {
		hit   Match
		found bool
		err   error
	}
	outs := make([]waveOut, len(chunks))
	var bestIdx atomic.Int64
	bestIdx.Store(int64(len(chunks)))
	var firstErr atomic.Pointer[error]

	var wg sync.WaitGroup
	for i := range chunks {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			chunkCheck := func() error {
				if err := check(); err != nil {
					return err
				}
				if int64(idx) >= bestIdx.Load() || firstErr.Load() != nil {
					return errWaveStop
				}
				return nil
			}
			if int64(idx) >= bestIdx.Load() {
				return
			}
			var hit Match
			var found bool
			var err error
			if backward {
				hit, found, err = scanChunkBackward(chunkCheck, source, chunks[idx], plan, bound, &workerBufs[idx])
			} else {
				hit, found, err = scanChunkForward(chunkCheck, source, chunks[idx], plan, bound, &workerBufs[idx])
			}
			if errors.Is(err, errWaveStop) {
				return
			}
			if err != nil {
				outs[idx].err = err
				e := err
				firstErr.CompareAndSwap(nil, &e)
				return
			}
			if found {
				outs[idx].hit = hit
				outs[idx].found = true
				for {
					cur := bestIdx.Load()
					if int64(idx) >= cur || bestIdx.CompareAndSwap(cur, int64(idx)) {
						break
					}
				}
			}
		}(i)
	}
	wg.Wait()

	if err := check(); err != nil {
		return Match{}, false, err
	}
	if ep := firstErr.Load(); ep != nil {
		return Match{}, false, *ep
	}
	if best := bestIdx.Load(); best < int64(len(chunks)) {
		return outs[best].hit, true, nil
	}
	return Match{}, false, nil
}

var errWaveStop = errors.New("wave stopped early")

func stripTrailingLineBreak(source io.ReaderAt, start, end int64) (int64, error) {
	if end <= start {
		return start, nil
	}
	var tail [2]byte
	n := min(int64(2), end-start)
	if err := readExactAt(source, tail[:n], end-n); err != nil {
		return 0, err
	}
	if tail[n-1] == '\n' {
		end--
		if n == 2 && tail[0] == '\r' {
			end--
		}
	} else if tail[n-1] == '\r' {
		end--
	}
	return end, nil
}

func scanChunkForward(check func() error, source io.ReaderAt, ch findChunk, plan findPlan, minOffset int64, bufScratch *[]byte) (Match, bool, error) {
	if err := check(); err != nil {
		return Match{}, false, err
	}
	chunkLen := ch.end - ch.start
	if chunkLen <= 0 {
		return Match{}, false, nil
	}
	if chunkLen > findMaxInMemChunk {
		return scanGiantLineForward(check, source, ch, plan, minOffset)
	}
	if cap(*bufScratch) < int(chunkLen) {
		*bufScratch = make([]byte, chunkLen)
	}
	buf := (*bufScratch)[:chunkLen]
	if err := readExactAt(source, buf, ch.start); err != nil {
		return Match{}, false, err
	}
	if !plan.chunkMayMatch(buf) {
		return Match{}, false, nil
	}
	var folded []byte
	var afterPrefix *regexp.Regexp
	var foundHit Match
	found := false
	for pos := 0; pos < len(buf); {
		if err := check(); err != nil {
			return Match{}, false, err
		}
		lineStart := pos
		rel := bytes.IndexAny(buf[pos:], "\r\n")
		var lineEnd, nextPos int
		if rel < 0 {
			lineEnd = len(buf)
			nextPos = len(buf)
		} else {
			lineEnd = pos + rel
			nextPos = lineEnd + 1
			if buf[lineEnd] == '\r' && nextPos < len(buf) && buf[nextPos] == '\n' {
				nextPos++
			}
		}
		pos = nextPos
		if lineEnd == lineStart {
			continue
		}
		absLineStart := ch.start + int64(lineStart)
		if ch.start+int64(lineEnd) <= minOffset {
			continue
		}
		lineBytes := buf[lineStart:lineEnd]
		visit := func(hit Match, _ []int, _ int64) bool {
			if hit.Offset == hit.End || hit.Offset < minOffset {
				return true
			}
			foundHit = hit
			found = true
			return false
		}
		var proceed bool
		var err error
		if plan.asciiLiteral && asciiBytes(lineBytes) {
			proceed, err = scanShortASCIILiteral(lineBytes, 1, absLineStart, plan.asciiNeedle, plan.options.MatchCase, plan.options.WholeWord, false, visit, check, &folded)
		} else {
			proceed, err = scanShortLineWithGroups(lineBytes, 1, 0, len(lineBytes), absLineStart, plan.expression, &afterPrefix, plan.options.WholeWord, false, visit, check)
		}
		if err != nil {
			return Match{}, false, err
		}
		if found || !proceed {
			return foundHit, found, nil
		}
	}
	return Match{}, false, nil
}

func scanChunkBackward(check func() error, source io.ReaderAt, ch findChunk, plan findPlan, maxEnd int64, bufScratch *[]byte) (Match, bool, error) {
	if err := check(); err != nil {
		return Match{}, false, err
	}
	chunkLen := ch.end - ch.start
	if chunkLen <= 0 {
		return Match{}, false, nil
	}
	if chunkLen > findMaxInMemChunk {
		return scanGiantLineBackward(check, source, ch, plan, maxEnd)
	}
	if cap(*bufScratch) < int(chunkLen) {
		*bufScratch = make([]byte, chunkLen)
	}
	buf := (*bufScratch)[:chunkLen]
	if err := readExactAt(source, buf, ch.start); err != nil {
		return Match{}, false, err
	}
	if !plan.chunkMayMatch(buf) {
		return Match{}, false, nil
	}
	var folded []byte
	var afterPrefix *regexp.Regexp
	for pos := len(buf); pos > 0; {
		if err := check(); err != nil {
			return Match{}, false, err
		}
		lineEnd := pos
		if buf[pos-1] == '\n' {
			lineEnd = pos - 1
			if lineEnd > 0 && buf[lineEnd-1] == '\r' {
				lineEnd--
			}
		} else if buf[pos-1] == '\r' {
			lineEnd = pos - 1
		}
		lineStart := lastLineBreakIndex(buf[:lineEnd]) + 1
		pos = lineStart
		if lineEnd == lineStart {
			continue
		}
		absLineStart := ch.start + int64(lineStart)
		if absLineStart >= maxEnd {
			continue
		}
		lineBytes := buf[lineStart:lineEnd]
		var best Match
		found := false
		visit := func(hit Match, _ []int, _ int64) bool {
			if hit.Offset == hit.End {
				return true
			}
			if hit.End > maxEnd {
				return false
			}
			best = hit
			found = true
			return true
		}
		var err error
		if plan.asciiLiteral && asciiBytes(lineBytes) {
			_, err = scanShortASCIILiteral(lineBytes, 1, absLineStart, plan.asciiNeedle, plan.options.MatchCase, plan.options.WholeWord, false, visit, check, &folded)
		} else {
			_, err = scanShortLineWithGroups(lineBytes, 1, 0, len(lineBytes), absLineStart, plan.expression, &afterPrefix, plan.options.WholeWord, false, visit, check)
		}
		if err != nil {
			return Match{}, false, err
		}
		if found {
			return best, true, nil
		}
	}
	return Match{}, false, nil
}

func lastLineBreakIndex(b []byte) int {
	for i := len(b) - 1; i >= 0; i-- {
		if b[i] == '\n' || b[i] == '\r' {
			return i
		}
	}
	return -1
}

func scanGiantLineForward(check func() error, source io.ReaderAt, ch findChunk, plan findPlan, minOffset int64) (Match, bool, error) {
	contentEnd, err := stripTrailingLineBreak(source, ch.start, ch.end)
	if err != nil {
		return Match{}, false, err
	}
	reader := &searchReader{check: check, source: source, size: ch.end, buffer: make([]byte, pageSize), base: -1}
	var foundHit Match
	found := false
	visit := func(hit Match, _ []int, _ int64) bool {
		if hit.Offset == hit.End || hit.Offset < minOffset {
			return true
		}
		foundHit = hit
		found = true
		return false
	}
	if plan.asciiLiteral {
		ascii, err := reader.asciiLine(ch.start, contentEnd)
		if err != nil {
			return Match{}, false, err
		}
		if ascii {
			var window, folded []byte
			if _, err := scanLongASCIILiteral(reader, 1, ch.start, contentEnd, plan.asciiNeedle, plan.options.MatchCase, plan.options.WholeWord, false, visit, &window, &folded); err != nil {
				return Match{}, false, err
			}
			return foundHit, found, nil
		}
	}
	var afterPrefix *regexp.Regexp
	if err := ensureAfterPrefix(plan.expression, &afterPrefix); err != nil {
		return Match{}, false, err
	}
	if _, err := scanLongLineWithGroups(reader, 1, ch.start, contentEnd, ch.start, contentEnd, 0, plan.expression, afterPrefix, plan.options.WholeWord, false, visit); err != nil {
		return Match{}, false, err
	}
	return foundHit, found, nil
}

func scanGiantLineBackward(check func() error, source io.ReaderAt, ch findChunk, plan findPlan, maxEnd int64) (Match, bool, error) {
	contentEnd, err := stripTrailingLineBreak(source, ch.start, ch.end)
	if err != nil {
		return Match{}, false, err
	}
	reader := &searchReader{check: check, source: source, size: ch.end, buffer: make([]byte, pageSize), base: -1}
	var best Match
	found := false
	visit := func(hit Match, _ []int, _ int64) bool {
		if hit.Offset == hit.End {
			return true
		}
		if hit.End > maxEnd {
			return false
		}
		best = hit
		found = true
		return true
	}
	if plan.asciiLiteral {
		ascii, err := reader.asciiLine(ch.start, contentEnd)
		if err != nil {
			return Match{}, false, err
		}
		if ascii {
			var window, folded []byte
			if _, err := scanLongASCIILiteral(reader, 1, ch.start, contentEnd, plan.asciiNeedle, plan.options.MatchCase, plan.options.WholeWord, false, visit, &window, &folded); err != nil {
				return Match{}, false, err
			}
			return best, found, nil
		}
	}
	var afterPrefix *regexp.Regexp
	if err := ensureAfterPrefix(plan.expression, &afterPrefix); err != nil {
		return Match{}, false, err
	}
	if _, err := scanLongLineWithGroups(reader, 1, ch.start, contentEnd, ch.start, contentEnd, 0, plan.expression, afterPrefix, plan.options.WholeWord, false, visit); err != nil {
		return Match{}, false, err
	}
	return best, found, nil
}
