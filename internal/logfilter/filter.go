package logfilter

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	DefaultMaxLines = 5000
	HardMaxLines    = 20000
	maxPreviewBytes = 2048
	MaxLineBytes    = 1 << 20
	MaxExportBytes  = 16 << 20
)

var ErrLineTooLarge = errors.New("log line exceeds the 1 MiB safety limit")

// Severity level bitmask flags for multi-select log filtering.
const (
	LevelBitError uint8 = 1 << iota
	LevelBitWarn
	LevelBitInfo
	LevelBitDebug
)

func levelMatchesMask(lvl Level, mask uint8) bool {
	if mask == 0 {
		return true
	}
	switch lvl {
	case LevelError:
		return mask&LevelBitError != 0
	case LevelWarn:
		return mask&LevelBitWarn != 0
	case LevelInfo:
		return mask&LevelBitInfo != 0
	case LevelDebug:
		return mask&LevelBitDebug != 0
	default:
		return false
	}
}

// Options controls streaming log line filtering.
type Options struct {
	Pattern        string
	ExcludePattern string
	LevelMask      uint8
	Regex          bool
	MatchCase      bool
	Invert         bool
	MaxLines       int
}

// Match records one kept line from a filtered stream.
type Match struct {
	Line   int
	Offset int64
	End    int64
	Text   string
	Level  Level
}

// Result summarizes a completed streaming filter run.
type Result struct {
	Matches      []Match
	TotalScanned int
	Truncated    bool
}

func compileLineMatcher(pattern string, regex, matchCase bool) (func(string) bool, error) {
	if pattern == "" {
		return nil, nil
	}
	if regex {
		p := pattern
		if !matchCase {
			p = "(?i)" + p
		}
		compiled, err := regexp.Compile(p)
		if err != nil {
			return nil, err
		}
		return compiled.MatchString, nil
	}
	if matchCase {
		return func(line string) bool { return strings.Contains(line, pattern) }, nil
	}
	needle := strings.ToLower(pattern)
	return func(line string) bool { return strings.Contains(strings.ToLower(line), needle) }, nil
}

// FilterReader streams r line-by-line and returns lines matching opts.
func FilterReader(ctx context.Context, r io.Reader, opts Options) (Result, error) {
	if opts.Pattern == "" && opts.ExcludePattern == "" && opts.LevelMask == 0 {
		return Result{}, errors.New("enter a filter pattern")
	}
	maxLines := opts.MaxLines
	if maxLines <= 0 {
		maxLines = DefaultMaxLines
	} else if maxLines > HardMaxLines {
		maxLines = HardMaxLines
	}

	matchFn, err := compileLineMatcher(opts.Pattern, opts.Regex, opts.MatchCase)
	if err != nil {
		return Result{}, err
	}
	excludeFn, err := compileLineMatcher(opts.ExcludePattern, opts.Regex, opts.MatchCase)
	if err != nil {
		return Result{}, err
	}

	reader := bufio.NewReaderSize(r, 128<<10)
	var (
		res    Result
		offset int64
		lineNo int
	)
	for {
		if lineNo&511 == 0 {
			if err := ctx.Err(); err != nil {
				return res, err
			}
		}
		chunk, err := readLine(ctx, reader)
		if errors.Is(err, ErrLineTooLarge) {
			return res, err
		}
		if len(chunk) > 0 {
			lineNo++
			lineStart := offset
			offset += int64(len(chunk))
			raw := strings.TrimSuffix(string(chunk), "\n")
			raw = strings.TrimSuffix(raw, "\r")
			lvl := DetectLevel(raw)
			keep := levelMatchesMask(lvl, opts.LevelMask)
			if keep && matchFn != nil {
				keep = matchFn(raw) != opts.Invert
			}
			if keep && excludeFn != nil && excludeFn(raw) {
				keep = false
			}
			if keep {
				if len(res.Matches) >= maxLines {
					res.Truncated = true
					res.TotalScanned = lineNo
					return res, nil
				}
				res.Matches = append(res.Matches, Match{
					Line:   lineNo,
					Offset: lineStart,
					End:    lineStart + int64(len(raw)),
					Text:   clipUTF8(raw, maxPreviewBytes),
					Level:  lvl,
				})
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return res, err
		}
	}
	res.TotalScanned = lineNo
	return res, nil
}

func readLine(ctx context.Context, reader *bufio.Reader) ([]byte, error) {
	var line []byte
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		part, err := reader.ReadSlice('\n')
		if len(part) > MaxLineBytes+2-len(line) {
			return nil, ErrLineTooLarge
		}
		line = append(line, part...)
		if !errors.Is(err, bufio.ErrBufferFull) {
			length := len(line)
			if length > 0 && line[length-1] == '\n' {
				length--
			}
			if length > 0 && line[length-1] == '\r' {
				length--
			}
			if length > MaxLineBytes {
				return nil, ErrLineTooLarge
			}
			return line, err
		}
	}
}

// ExportLines rereads complete records; Match.Text is only a display preview.
func ExportLines(ctx context.Context, source io.ReaderAt, matches []Match) (string, error) {
	total := int64(max(0, len(matches)-1))
	for _, match := range matches {
		length := match.End - match.Offset
		if match.Offset < 0 || length < 0 || length > MaxLineBytes {
			return "", ErrLineTooLarge
		}
		total += length
		if total > MaxExportBytes {
			return "", errors.New("filtered export exceeds the 16 MiB safety limit")
		}
	}
	var out strings.Builder
	out.Grow(int(total))
	for i, match := range matches {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if i > 0 {
			out.WriteByte('\n')
		}
		if _, err := io.CopyN(&out, io.NewSectionReader(source, match.Offset, match.End-match.Offset), match.End-match.Offset); err != nil {
			return "", err
		}
	}
	return out.String(), nil
}

// FilterString filters an in-memory text buffer.
func FilterString(ctx context.Context, text string, opts Options) (Result, error) {
	return FilterReader(ctx, strings.NewReader(text), opts)
}

// FilterFilePath streams a file from disk in read-only mode.
func FilterFilePath(ctx context.Context, path string, opts Options) (Result, error) {
	f, err := os.Open(path)
	if err != nil {
		return Result{}, err
	}
	defer f.Close()
	return FilterReader(ctx, f, opts)
}

// FilterReadAt streams any io.ReaderAt (such as an active large-file Overlay).
func FilterReadAt(ctx context.Context, r io.ReaderAt, size int64, opts Options) (Result, error) {
	return FilterReader(ctx, io.NewSectionReader(r, 0, size), opts)
}

// FormatLines formats filtered matches for export into a new tab or clipboard.
func FormatLines(matches []Match, includeLineNumbers bool) string {
	if len(matches) == 0 {
		return ""
	}
	var b strings.Builder
	for i, m := range matches {
		if i > 0 {
			b.WriteByte('\n')
		}
		if includeLineNumbers {
			b.WriteByte('L')
			b.WriteString(strconv.Itoa(m.Line))
			b.WriteString(": ")
		}
		b.WriteString(m.Text)
	}
	return b.String()
}

func clipUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	n := maxBytes
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
