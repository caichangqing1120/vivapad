package largefile

import (
	"bytes"
	"context"
	"errors"
	"io"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
	"vivapad/internal/fastsearch"

	"github.com/dlclark/regexp2/v2"
	"github.com/dlclark/regexp2/v2/syntax"
)

const (
	pcreChunkBytes     int64 = 1 << 20 // 1 MiB line-aligned chunks
	pcrePerLineTimeout       = 250 * time.Millisecond
	pcreMaxLineBytes         = 256 << 10
)

// ErrPCRELineTimeout is returned without embedding input text when a PCRE match exceeds its per-line budget.
var ErrPCRELineTimeout = errors.New("PCRE line search timed out")

// ErrPCREMultilineUnsupported indicates a PCRE pattern crosses line boundaries and must use RE2 in large files.
var ErrPCREMultilineUnsupported = errors.New("multiline PCRE pattern is not supported in large files; using RE2")

// IsLineScopedPCRE reports whether a regex query can be evaluated safely line-by-line
// (i.e. does not contain explicit newline escapes or single-line (?s) dotall flags).
func IsLineScopedPCRE(query string) bool {
	if query == "" {
		return true
	}
	if strings.ContainsAny(query, "\r\n") {
		return false
	}
	for i := 0; i < len(query); i++ {
		if query[i] == '\\' && i+1 < len(query) {
			next := query[i+1]
			if next == 'n' || next == 'r' || next == 'R' || next == 'v' {
				return false
			}
			if (next == 'x' || next == 'X') && i+3 < len(query) {
				hex := strings.ToLower(query[i+2 : i+4])
				if hex == "0a" || hex == "0d" {
					return false
				}
			}
			if (next == 'u' || next == 'U') && i+5 < len(query) {
				hex := strings.ToLower(query[i+2 : i+6])
				if hex == "000a" || hex == "000d" {
					return false
				}
			}
			i++
			continue
		}
		if query[i] == '(' && i+2 < len(query) && query[i+1] == '?' {
			end := strings.IndexAny(query[i+2:], ":)")
			if end > 0 {
				flags := query[i+2 : i+2+end]
				if isInlineRegexFlagGroup(flags) {
					minus := strings.IndexByte(flags, '-')
					active := flags
					if minus >= 0 {
						active = flags[:minus]
					}
					if strings.ContainsRune(active, 's') {
						return false
					}
				}
			}
		}
	}
	if strings.Contains(query, `[\s\S]`) || strings.Contains(query, `[\d\D]`) || strings.Contains(query, `[\w\W]`) {
		return false
	}
	return true
}

func isInlineRegexFlagGroup(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case 'i', 'm', 's', 'U', 'u', 'x', 'n', 'J', '-':
		default:
			return false
		}
	}
	return true
}

// SearchLinePCRE evaluates a single-line PCRE (regexp2) query across file in parallel
// 1 MiB line-aligned chunks, enforcing a strict per-line timeout and never returning
// document text inside error messages.
func (file *File) SearchLinePCRE(ctx context.Context, query string, options SearchOptions, limit int) (SearchResult, error) {
	return SearchLinePCREReaderAt(ctx, file, file.Progress().Size, query, options, limit)
}

// Directional searches retain just one candidate per chunk, independently
// of the Find All display cap. Matches arrive in increasing offset order.
type pcreDirection struct {
	boundary int64
	backward bool
}

func (d pcreDirection) consider(best []Match, m Match) []Match {
	if m.Offset == m.End {
		return best
	}
	if len(best) == 0 {
		return append(best, m)
	}
	if d.backward {
		if m.End <= d.boundary || best[0].End > d.boundary {
			best[0] = m
		}
	} else if best[0].Offset < d.boundary && m.Offset >= d.boundary {
		best[0] = m
	}
	return best
}

func (file *File) FindLinePCRE(ctx context.Context, query string, options SearchOptions, boundary int64, backward bool) (Match, bool, error) {
	return findLinePCRE(ctx, file, file.Progress().Size, query, options, boundary, backward)
}

func findLinePCRE(ctx context.Context, reader io.ReaderAt, size int64, query string, options SearchOptions, boundary int64, backward bool) (Match, bool, error) {
	res, err := searchLinePCRE(ctx, reader, size, query, options, MaxMatches, &pcreDirection{boundary, backward}, nil)
	if err != nil || len(res.Matches) == 0 {
		return Match{}, false, err
	}
	return res.Matches[0], true, nil
}

// SearchLinePCREReaderAt evaluates a single-line PCRE (regexp2) query across any io.ReaderAt
// in parallel 1 MiB line-aligned chunks, enforcing a strict per-line timeout.
func SearchLinePCREReaderAt(ctx context.Context, reader io.ReaderAt, size int64, query string, options SearchOptions, limit int) (SearchResult, error) {
	return searchLinePCRE(ctx, reader, size, query, options, limit, nil, nil)
}

func searchLinePCRE(ctx context.Context, reader io.ReaderAt, size int64, query string, options SearchOptions, limit int, direction *pcreDirection, visit func(Match)) (SearchResult, error) {
	if err := ctx.Err(); err != nil {
		return SearchResult{}, err
	}
	reader = fastsearch.LineReader(reader, size)
	if !IsLineScopedPCRE(query) {
		return SearchResult{}, ErrPCREMultilineUnsupported
	}
	if limit <= 0 || limit > MaxMatches {
		limit = MaxMatches
	}
	pattern := query
	if options.WholeWord {
		pattern = `\b(?:` + pattern + `)\b`
	}
	// Use full Perl/ECMA PCRE semantics (lookarounds, backreferences).
	flags := regexp2.RegexOptions(regexp2.None)
	if !options.MatchCase {
		flags |= regexp2.IgnoreCase
	}
	// Configure the expression once, then share it read-only across workers.
	re, err := regexp2.Compile(pattern, flags)
	if err != nil {
		return SearchResult{}, errors.New("invalid PCRE pattern")
	}
	re.MatchTimeout = pcrePerLineTimeout

	if size <= 0 {
		return SearchResult{}, nil
	}

	required := requiredPCRELiteral(pattern, flags)
	type chunkRange struct {
		index int
		start int64
		end   int64
	}
	var chunks []chunkRange
	for offset, idx := int64(0), 0; offset < size; idx++ {
		if err := ctx.Err(); err != nil {
			return SearchResult{}, err
		}
		end := min(size, offset+pcreChunkBytes)
		if end < size {
			// Advance end to the next newline so no line is split across chunks.
			end = alignReaderToNextNewline(reader, end, size)
		}
		chunks = append(chunks, chunkRange{index: idx, start: offset, end: end})
		offset = end
	}

	if visit != nil {
		baseLine := 1
		for _, ch := range chunks {
			if err := ctx.Err(); err != nil {
				return SearchResult{}, err
			}
			buf := make([]byte, ch.end-ch.start)
			if _, err := io.ReadFull(io.NewSectionReader(reader, ch.start, int64(len(buf))), buf); err != nil {
				return SearchResult{}, err
			}
			out := scanPCREChunk(ctx, re, required, ch.start, buf, limit, nil, func(m Match) { m.Line += baseLine - 1; visit(m) })
			if out.err != nil {
				return SearchResult{}, out.err
			}
			baseLine += out.lineCount
		}
		return SearchResult{}, nil
	}
	workers := min(len(chunks), max(1, runtime.NumCPU()))
	jobs := make(chan chunkRange, len(chunks))
	for _, c := range chunks {
		jobs <- c
	}
	close(jobs)

	type chunkOut struct {
		index     int
		lineCount int
		matches   []Match
		truncated bool
		err       error
	}
	results := make([]chunkOut, len(chunks))
	// The first failing worker cancels its peers. Preserve that cause even
	// when a peer scans an earlier chunk and observes cancellation first.
	workCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ch := range jobs {
				if workCtx.Err() != nil {
					return
				}
				buf := make([]byte, ch.end-ch.start)
				n, rerr := reader.ReadAt(buf, ch.start)
				if rerr != nil && !errors.Is(rerr, io.EOF) {
					cancel(rerr)
					return
				}
				if n != len(buf) {
					cancel(io.ErrUnexpectedEOF)
					return
				}
				out := scanPCREChunk(workCtx, re, required, ch.start, buf, limit, direction, nil)
				out.index = ch.index
				if out.err != nil {
					cancel(out.err)
					return
				}
				results[ch.index] = out
			}
		}()
	}
	wg.Wait()

	if err := ctx.Err(); err != nil {
		return SearchResult{}, err
	}
	if err := context.Cause(workCtx); err != nil {
		return SearchResult{}, err
	}

	var final SearchResult
	baseLine := 1
	for _, r := range results {
		for _, m := range r.matches {
			if len(final.Matches) >= limit {
				final.Truncated = true
				return final, nil
			}
			m.Line += baseLine - 1
			if direction != nil {
				final.Matches = direction.consider(final.Matches, m)
			} else {
				final.Matches = append(final.Matches, m)
			}
		}
		if r.truncated && len(final.Matches) >= limit {
			final.Truncated = true
			return final, nil
		}
		baseLine += r.lineCount
	}
	return final, nil
}

func alignReaderToNextNewline(reader io.ReaderAt, pos, size int64) int64 {
	var probe [4096]byte
	for cur := pos; cur < size && cur-pos < pcreMaxLineBytes; {
		want := int(min(int64(len(probe)), size-cur))
		n, err := reader.ReadAt(probe[:want], cur)
		if n > 0 {
			if nl := bytes.IndexByte(probe[:n], '\n'); nl >= 0 {
				return cur + int64(nl) + 1
			}
			cur += int64(n)
		}
		if err != nil {
			break
		}
	}
	return min(size, pos+pcreMaxLineBytes)
}

// A positive assertion may require text outside the match (e.g. a lookbehind).
// Only follow unconditional nodes in regexp2's own syntax tree. Alternatives,
// negative assertions and optional groups cannot establish a required literal.
func requiredPCRELiteral(pattern string, flags regexp2.RegexOptions) []byte {
	tree, err := syntax.Parse(pattern, syntax.ParseOptions{RegexOptions: syntax.RegexOptions(flags)})
	if err != nil {
		return nil
	}
	var longest []rune
	var walk func(*syntax.RegexNode)
	walk = func(n *syntax.RegexNode) {
		switch n.T {
		case syntax.NtMulti:
			// Invalid UTF-8 also decodes to RuneError and has no unique byte form.
			if n.Options&syntax.IgnoreCase == 0 && len(n.Str) > len(longest) && !slices.Contains(n.Str, utf8.RuneError) {
				longest = n.Str
			}
		case syntax.NtCapture, syntax.NtGroup, syntax.NtConcatenate, syntax.NtPosLook, syntax.NtAtomic:
			for _, child := range n.Children {
				walk(child)
			}
		}
	}
	walk(tree.Root)
	return []byte(string(longest))
}

func scanPCREChunk(ctx context.Context, re *regexp2.Regexp, required []byte, baseOffset int64, buf []byte, limit int, direction *pcreDirection, visit func(Match)) (out struct {
	index     int
	lineCount int
	matches   []Match
	truncated bool
	err       error
}) {
	if len(required) != 0 && !bytes.Contains(buf, required) {
		out.lineCount = bytes.Count(buf, []byte{'\n'})
		out.err = ctx.Err()
		return out
	}
	var runes []rune
	pos := 0
	relLine := 1
	for pos < len(buf) {
		if ctx.Err() != nil {
			out.err = ctx.Err()
			return out
		}
		nl := bytes.IndexByte(buf[pos:], '\n')
		var lineBytes []byte
		nextPos := len(buf)
		if nl >= 0 {
			lineBytes = buf[pos : pos+nl]
			nextPos = pos + nl + 1
			out.lineCount++
		} else {
			lineBytes = buf[pos:]
		}
		trimmed := bytes.TrimSuffix(lineBytes, []byte{'\r'})
		if len(trimmed) <= pcreMaxLineBytes && len(out.matches) < limit && (len(required) == 0 || bytes.Contains(trimmed, required)) {
			// Reuse one input buffer per chunk. MatchView borrows engine
			// storage, so keep only coordinates and one bounded preview per line.
			runes = slices.Grow(runes[:0], len(trimmed))
			for rest := trimmed; len(rest) > 0; {
				r, width := rune(rest[0]), 1
				if r >= utf8.RuneSelf {
					r, width = utf8.DecodeRune(rest)
				}
				runes = append(runes, r)
				rest = rest[width:]
			}
			var preview string
			previousRune, previousByte := 0, 0
			stopChunk := false
			err := re.FindRunesMatches(runes, 0, func(m regexp2.MatchView) bool {
				if ctx.Err() != nil {
					return false
				}
				index, length, _ := m.GroupRange(0)
				if length == 0 {
					return true
				}
				byteStart := previousByte + runeOffsetToByte(trimmed[previousByte:], index-previousRune)
				byteEnd := byteStart + runeOffsetToByte(trimmed[byteStart:], length)
				previousRune, previousByte = index+length, byteEnd
				if preview == "" {
					preview = pcreLinePreview(trimmed, 200)
				}
				hit := Match{
					Line:      relLine,
					Column:    index + 1,
					Offset:    baseOffset + int64(pos) + int64(byteStart),
					End:       baseOffset + int64(pos) + int64(byteEnd),
					Preview:   preview,
					lineStart: baseOffset + int64(pos),
				}
				if visit != nil {
					visit(hit)
				} else if direction != nil {
					out.matches = direction.consider(out.matches, hit)
					if (!direction.backward && hit.Offset >= direction.boundary) || (direction.backward && hit.End > direction.boundary && out.matches[0].End <= direction.boundary) {
						stopChunk = true
						return false
					}
				} else {
					out.matches = append(out.matches, hit)
				}
				if len(out.matches) >= limit {
					out.truncated = true
					stopChunk = true
					return false
				}
				return true
			})
			if out.err = ctx.Err(); out.err != nil {
				return out
			}
			if err != nil {
				// Do not pass input or pattern data through engine errors.
				out.err = ErrPCRELineTimeout
				if !errors.Is(err, regexp2.ErrMatchTimeout) {
					out.err = errors.New("PCRE line search failed")
				}
				return out
			}
			if stopChunk {
				out.lineCount += bytes.Count(buf[nextPos:], []byte{'\n'})
				return out
			}
		}
		pos = nextPos
		relLine++
	}
	return out
}

func runeOffsetToByte(s []byte, runeIdx int) int {
	if runeIdx <= 0 {
		return 0
	}
	b := 0
	for r := 0; r < runeIdx && b < len(s); r++ {
		_, size := utf8.DecodeRune(s[b:])
		b += size
	}
	return b
}

func pcreLinePreview(s []byte, maxBytes int) string {
	if len(s) <= maxBytes {
		return string(s)
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return string(s[:cut])
}
