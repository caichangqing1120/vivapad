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

// Options controls streaming log line filtering.
type Options struct {
	Pattern   string
	Regex     bool
	MatchCase bool
	Invert    bool
	MaxLines  int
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

// FilterReader streams r line-by-line and returns lines matching opts.
func FilterReader(ctx context.Context, r io.Reader, opts Options) (Result, error) {
	if opts.Pattern == "" {
		return Result{}, errors.New("enter a filter pattern")
	}
	maxLines := opts.MaxLines
	if maxLines <= 0 {
		maxLines = DefaultMaxLines
	} else if maxLines > HardMaxLines {
		maxLines = HardMaxLines
	}

	var matchFn func(string) bool
	if opts.Regex {
		pattern := opts.Pattern
		if !opts.MatchCase {
			pattern = "(?i)" + pattern
		}
		compiled, err := regexp.Compile(pattern)
		if err != nil {
			return Result{}, err
		}
		matchFn = compiled.MatchString
	} else if opts.MatchCase {
		needle := opts.Pattern
		matchFn = func(line string) bool { return strings.Contains(line, needle) }
	} else {
		needle := strings.ToLower(opts.Pattern)
		matchFn = func(line string) bool { return strings.Contains(strings.ToLower(line), needle) }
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
			matched := matchFn(raw)
			if matched != opts.Invert {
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
					Level:  DetectLevel(raw),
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
