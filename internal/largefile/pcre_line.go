package largefile

import (
	"bytes"
	"context"
	"errors"
	"io"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/dlclark/regexp2/v2"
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
	return SearchLinePCREReaderAt(ctx, file.handle, file.Progress().Size, query, options, limit)
}

// SearchLinePCREReaderAt evaluates a single-line PCRE (regexp2) query across any io.ReaderAt
// in parallel 1 MiB line-aligned chunks, enforcing a strict per-line timeout.
func SearchLinePCREReaderAt(ctx context.Context, reader io.ReaderAt, size int64, query string, options SearchOptions, limit int) (SearchResult, error) {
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
	// Validate compilation before fanning out workers.
	probe, err := regexp2.Compile(pattern, flags)
	if err != nil {
		return SearchResult{}, errors.New("invalid PCRE pattern")
	}
	_ = probe

	if size <= 0 {
		return SearchResult{}, nil
	}

	type chunkRange struct {
		index int
		start int64
		end   int64
	}
	var chunks []chunkRange
	for offset, idx := int64(0), 0; offset < size; idx++ {
		end := min(size, offset+pcreChunkBytes)
		if end < size {
			// Advance end to the next newline so no line is split across chunks.
			end = alignReaderToNextNewline(reader, end, size)
		}
		chunks = append(chunks, chunkRange{index: idx, start: offset, end: end})
		offset = end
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
	parentCtx := ctx
	workCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			re, compErr := regexp2.Compile(pattern, flags)
			if compErr != nil {
				return
			}
			re.MatchTimeout = pcrePerLineTimeout
			for ch := range jobs {
				if workCtx.Err() != nil {
					results[ch.index] = chunkOut{index: ch.index, err: workCtx.Err()}
					return
				}
				buf := make([]byte, ch.end-ch.start)
				n, rerr := reader.ReadAt(buf, ch.start)
				if rerr != nil && !errors.Is(rerr, io.EOF) {
					results[ch.index] = chunkOut{index: ch.index, err: rerr}
					cancel()
					return
				}
				buf = buf[:n]
				out := scanPCREChunk(workCtx, re, ch.start, buf, limit)
				out.index = ch.index
				if out.err != nil {
					cancel()
				}
				results[ch.index] = out
			}
		}()
	}
	wg.Wait()

	if err := parentCtx.Err(); err != nil {
		return SearchResult{}, err
	}

	sort.Slice(results, func(i, j int) bool { return results[i].index < results[j].index })
	var final SearchResult
	baseLine := 1
	for _, r := range results {
		if r.err != nil {
			return SearchResult{}, r.err
		}
		for _, m := range r.matches {
			if len(final.Matches) >= limit {
				final.Truncated = true
				return final, nil
			}
			m.Line += baseLine - 1
			final.Matches = append(final.Matches, m)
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

func scanPCREChunk(ctx context.Context, re *regexp2.Regexp, baseOffset int64, buf []byte, limit int) (out struct {
	index     int
	lineCount int
	matches   []Match
	truncated bool
	err       error
}) {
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
		if len(trimmed) <= pcreMaxLineBytes && len(out.matches) < limit {
			lineStr := string(trimmed)
			m, err := re.FindStringMatch(lineStr)
			for m != nil && err == nil {
				byteStart := runeOffsetToByte(lineStr, m.RuneIndex)
				byteEnd := runeOffsetToByte(lineStr, m.RuneIndex+m.RuneLength)
				preview := truncateUTF8String(lineStr, 200)
				out.matches = append(out.matches, Match{
					Line:      relLine,
					Column:    m.RuneIndex + 1,
					Offset:    baseOffset + int64(pos) + int64(byteStart),
					End:       baseOffset + int64(pos) + int64(byteEnd),
					Preview:   preview,
					lineStart: baseOffset + int64(pos),
				})
				if len(out.matches) >= limit {
					out.truncated = true
					break
				}
				m, err = re.FindNextMatch(m)
			}
			if err != nil {
				// Never pass regexp2 raw error (which includes Runtext) to callers.
				out.err = ErrPCRELineTimeout
				return out
			}
		}
		pos = nextPos
		relLine++
	}
	return out
}

func runeOffsetToByte(s string, runeIdx int) int {
	if runeIdx <= 0 {
		return 0
	}
	b := 0
	for r := 0; r < runeIdx && b < len(s); r++ {
		_, size := utf8.DecodeRuneInString(s[b:])
		b += size
	}
	return b
}

func truncateUTF8String(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}
