package largefile

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

func (file *File) ReplaceAll(ctx context.Context, query, replacement string, options SearchOptions) (int, error) {
	return file.replace(ctx, query, replacement, options, nil)
}

func (file *File) ReplaceOne(ctx context.Context, query, replacement string, options SearchOptions, selected Match) (bool, error) {
	count, err := file.replace(ctx, query, replacement, options, &selected)
	return count != 0, err
}

func (file *File) replace(ctx context.Context, query, replacement string, options SearchOptions, selected *Match) (int, error) {
	if !file.begin() {
		return 0, os.ErrClosed
	}
	defer file.work.Done()
	if err := file.replaceCanceled(ctx); err != nil {
		return 0, err
	}
	expression, err := compileLargeExpression(query, options)
	if err != nil {
		return 0, err
	}
	file.mu.RLock()
	snapshot, revision, openedStamp, stampErr := file.info, file.progress.Revision, file.openedStamp, file.stampErr
	file.mu.RUnlock()
	if stampErr != nil {
		return 0, fmt.Errorf("%w: source change tracking unavailable: %v", ErrChanged, stampErr)
	}
	resolved, err := filepath.EvalSymlinks(file.path)
	if err != nil {
		return 0, fmt.Errorf("%w: %v", ErrChanged, err)
	}
	if err := file.verifyReplaceSource(ctx, snapshot, revision, resolved, openedStamp); err != nil {
		return 0, err
	}
	size := snapshot.Size()
	originalDigest, err := file.hashReplaceSource(ctx, size)
	if err != nil {
		return 0, err
	}
	if err := file.verifyReplaceSource(ctx, snapshot, revision, resolved, openedStamp); err != nil {
		return 0, err
	}

	temp, err := os.CreateTemp(filepath.Dir(file.path), ".vivapad-*")
	if err != nil {
		return 0, err
	}
	defer os.Remove(temp.Name())
	defer temp.Close()
	outputDigest := sha256.New()
	output := io.MultiWriter(temp, outputDigest)
	var count int
	var cursor int64
	var writeErr error
	selectedMissing := selected != nil
	err = file.scanMatchesWithGroups(ctx, query, options, false, func(hit Match, groups []int, base int64) bool {
		if hit.Offset == hit.End {
			return true
		}
		if selected != nil {
			if hit.Offset < selected.Offset {
				return true
			}
			if hit.Offset != selected.Offset || hit.End != selected.End || hit.Line != selected.Line {
				return false
			}
			selectedMissing = false
		}
		if writeErr = file.copyReplaceRange(ctx, output, cursor, hit.Offset); writeErr != nil {
			return false
		}
		if options.Regex {
			if options.PreserveCase {
				style := classifyLargeRangeCase(ctx, file, hit.Offset, hit.End)
				if err := ctx.Err(); err != nil {
					writeErr = err
				} else {
					var expanded bytes.Buffer
					const maxRegexPreserveBuf = 16 << 20
					limited := &boundedWriter{buf: &expanded, limit: maxRegexPreserveBuf}
					if writeErr = file.writeExpandedReplacement(ctx, limited, expression, replacement, groups, base); writeErr == nil {
						_, writeErr = io.WriteString(output, applyLargeCaseStyle(style, expanded.String()))
					}
				}
			} else {
				writeErr = file.writeExpandedReplacement(ctx, output, expression, replacement, groups, base)
			}
		} else {
			outStr := replacement
			if options.PreserveCase && hit.End > hit.Offset {
				style := classifyLargeRangeCase(ctx, file, hit.Offset, hit.End)
				if err := ctx.Err(); err != nil {
					writeErr = err
				} else {
					outStr = applyLargeCaseStyle(style, replacement)
				}
			}
			if writeErr == nil {
				_, writeErr = io.WriteString(output, outStr)
			}
		}
		if writeErr != nil {
			return false
		}
		cursor = hit.End
		count++
		return selected == nil
	})
	if writeErr != nil {
		return 0, writeErr
	}
	if err != nil {
		return 0, err
	}
	if selectedMissing {
		return 0, ErrChanged
	}
	if count == 0 {
		if err := file.verifyReplaceSource(ctx, snapshot, revision, resolved, openedStamp); err != nil {
			return 0, err
		}
		currentDigest, err := file.hashReplaceSource(ctx, size)
		if err != nil {
			return 0, err
		}
		if !bytes.Equal(originalDigest, currentDigest) {
			return 0, ErrChanged
		}
		if err := file.verifyReplaceSource(ctx, snapshot, revision, resolved, openedStamp); err != nil {
			return 0, err
		}
		return 0, nil
	}
	if err := file.copyReplaceRange(ctx, output, cursor, size); err != nil {
		return 0, err
	}
	if err := temp.Chmod(snapshot.Mode().Perm()); err != nil {
		return 0, err
	}
	if err := temp.Sync(); err != nil {
		return 0, err
	}
	if err := temp.Close(); err != nil {
		return 0, err
	}
	if err := file.verifyReplaceSource(ctx, snapshot, revision, resolved, openedStamp); err != nil {
		return 0, err
	}
	currentDigest, err := file.hashReplaceSource(ctx, size)
	if err != nil {
		return 0, err
	}
	if !bytes.Equal(originalDigest, currentDigest) {
		return 0, ErrChanged
	}
	if err := file.verifyReplaceSource(ctx, snapshot, revision, resolved, openedStamp); err != nil {
		return 0, err
	}
	if bytes.Equal(originalDigest, outputDigest.Sum(nil)) {
		return 0, nil
	}
	if err := commitReplacement(temp.Name(), file.path); err != nil {
		return 0, err
	}
	return count, nil
}

func (file *File) replaceCanceled(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return file.ctx.Err()
}

func (file *File) verifyReplaceSource(ctx context.Context, snapshot os.FileInfo, revision uint64, resolved string, openedStamp changeStamp) error {
	if err := file.replaceCanceled(ctx); err != nil {
		return err
	}
	current, err := os.Lstat(file.path)
	if err != nil || !current.Mode().IsRegular() || !os.SameFile(snapshot, current) ||
		current.Size() != snapshot.Size() || !current.ModTime().Equal(snapshot.ModTime()) ||
		current.Mode().Perm() != snapshot.Mode().Perm() {
		return ErrChanged
	}
	if current.Mode().Perm()&0222 == 0 {
		return fmt.Errorf("%s: %w", file.path, os.ErrPermission)
	}
	path, err := filepath.EvalSymlinks(file.path)
	if err != nil || path != resolved {
		return ErrChanged
	}
	held, err := file.handle.Stat()
	if err != nil || !os.SameFile(snapshot, held) || held.Size() != snapshot.Size() || !held.ModTime().Equal(snapshot.ModTime()) {
		return ErrChanged
	}
	heldStamp, err := readChangeStamp(file.handle, held)
	if err != nil || heldStamp != openedStamp {
		return ErrChanged
	}
	pathHandle, err := openShared(file.path)
	if err != nil {
		return ErrChanged
	}
	pathInfo, pathErr := pathHandle.Stat()
	var pathStamp changeStamp
	if pathErr == nil {
		pathStamp, pathErr = readChangeStamp(pathHandle, pathInfo)
	}
	closeErr := pathHandle.Close()
	if pathErr != nil || closeErr != nil || !os.SameFile(snapshot, pathInfo) || pathStamp != openedStamp {
		return ErrChanged
	}
	if openedStamp.degraded {
		// The path and the held handle agree, but without a change time a
		// same-size, same-mtime rewrite is invisible. Compare the bounded
		// head/tail baseline taken at open against the path now.
		if err := verifyContentSample(file.path, file.stampSample, file.stampSampleErr); err != nil {
			return ErrChanged
		}
	}
	progress := file.Progress()
	if progress.Revision != revision || progress.Size != snapshot.Size() {
		return ErrChanged
	}
	return file.replaceCanceled(ctx)
}

func (file *File) hashReplaceSource(ctx context.Context, size int64) ([]byte, error) {
	digest := sha256.New()
	if err := file.copyReplaceRange(ctx, digest, 0, size); err != nil {
		return nil, err
	}
	return digest.Sum(nil), nil
}

func (file *File) copyReplaceRange(ctx context.Context, output io.Writer, start, end int64) error {
	if start < 0 || end < start {
		return ErrChanged
	}
	var buffer [128 << 10]byte
	for start < end {
		if err := file.replaceCanceled(ctx); err != nil {
			return err
		}
		chunk := buffer[:min(int64(len(buffer)), end-start)]
		count, err := file.handle.ReadAt(chunk, start)
		if count != len(chunk) || err != nil && !errors.Is(err, io.EOF) {
			return ErrChanged
		}
		written, err := output.Write(chunk)
		if err != nil {
			return err
		}
		if written != len(chunk) {
			return io.ErrShortWrite
		}
		start += int64(count)
	}
	return file.replaceCanceled(ctx)
}

func (file *File) writeExpandedReplacement(ctx context.Context, output io.Writer, expression *regexp.Regexp, template string, groups []int, base int64) error {
	for len(template) != 0 {
		before, after, hasCapture := strings.Cut(template, "$")
		if _, err := io.WriteString(output, before); err != nil {
			return err
		}
		if !hasCapture {
			return nil
		}
		template = after
		if strings.HasPrefix(template, "$") {
			if _, err := io.WriteString(output, "$"); err != nil {
				return err
			}
			template = template[1:]
			continue
		}
		name, number, rest, valid := replacementCapture(template)
		if !valid {
			if _, err := io.WriteString(output, "$"); err != nil {
				return err
			}
			continue
		}
		template = rest
		if number < 0 {
			for index, candidate := range expression.SubexpNames() {
				if candidate == name && index < len(groups)/2 && groups[2*index] >= 0 {
					number = index
					break
				}
			}
		}
		if number >= 0 && number < len(groups)/2 && groups[2*number] >= 0 {
			if err := file.copyReplaceRange(ctx, output, base+int64(groups[2*number]), base+int64(groups[2*number+1])); err != nil {
				return err
			}
		}
	}
	return file.replaceCanceled(ctx)
}

func replacementCapture(template string) (string, int, string, bool) {
	if template == "" {
		return "", -1, "", false
	}
	braced := template[0] == '{'
	if braced {
		template = template[1:]
	}
	length := 0
	for length < len(template) {
		value, width := utf8.DecodeRuneInString(template[length:])
		if value != '_' && !unicode.IsLetter(value) && !unicode.IsDigit(value) {
			break
		}
		length += width
	}
	if length == 0 || braced && (length >= len(template) || template[length] != '}') {
		return "", -1, "", false
	}
	name := template[:length]
	if braced {
		length++
	}
	number := 0
	for index := 0; index < len(name); index++ {
		if name[index] < '0' || name[index] > '9' || number >= 1e8 {
			number = -1
			break
		}
		number = number*10 + int(name[index]-'0')
	}
	if name[0] == '0' && len(name) > 1 {
		number = -1
	}
	return name, number, template[length:], true
}

type boundedWriter struct {
	buf   *bytes.Buffer
	limit int
}

func (w *boundedWriter) Write(p []byte) (int, error) {
	if w.buf.Len()+len(p) > w.limit {
		return 0, fmt.Errorf("expanded replacement exceeds %d MiB safety limit", w.limit>>20)
	}
	return w.buf.Write(p)
}

type largeCaseStyle uint8

const (
	largeCaseMixed largeCaseStyle = iota
	largeCaseUpper
	largeCaseLower
	largeCaseTitle
	largeCaseUpperFirst
	largeCaseLowerFirst
)

func classifyLargeRangeCase(ctx context.Context, file *File, start, end int64) largeCaseStyle {
	if file == nil || end <= start {
		return largeCaseMixed
	}
	var letters, uppers, lowers int
	var firstLetter rune
	hasLaterUpper := false
	buf := make([]byte, 8192)
	var carry []byte
	pos := start
	for pos < end {
		if ctx.Err() != nil {
			return largeCaseMixed
		}
		want := int(min(int64(len(buf)), end-pos))
		n, rerr := file.ReadAt(buf[:want], pos)
		if n <= 0 {
			break
		}
		pos += int64(n)
		chunk := buf[:n]
		if len(carry) > 0 {
			chunk = append(carry, chunk...)
			carry = nil
		}
		validLen := len(chunk)
		if pos < end {
			for tail := 1; tail <= 3 && tail <= len(chunk); tail++ {
				if utf8.RuneStart(chunk[len(chunk)-tail]) {
					if !utf8.FullRune(chunk[len(chunk)-tail:]) {
						validLen = len(chunk) - tail
						carry = append([]byte(nil), chunk[validLen:]...)
					}
					break
				}
			}
		}
		for _, r := range string(chunk[:validLen]) {
			if !unicode.IsLetter(r) {
				continue
			}
			if letters == 0 {
				firstLetter = r
			} else if unicode.IsUpper(r) {
				hasLaterUpper = true
			}
			letters++
			if unicode.IsUpper(r) {
				uppers++
			} else if unicode.IsLower(r) {
				lowers++
			}
			if uppers > 0 && lowers > 0 {
				if unicode.IsUpper(firstLetter) && hasLaterUpper {
					return largeCaseUpperFirst
				}
				if unicode.IsLower(firstLetter) {
					return largeCaseLowerFirst
				}
				if !unicode.IsUpper(firstLetter) {
					return largeCaseMixed
				}
			}
		}
		if rerr != nil && !errors.Is(rerr, io.EOF) {
			break
		}
	}
	if letters == 0 {
		return largeCaseMixed
	}
	if uppers == letters {
		if letters > 1 {
			return largeCaseUpper
		}
		return largeCaseTitle
	}
	if lowers == letters {
		return largeCaseLower
	}
	if unicode.IsUpper(firstLetter) && !hasLaterUpper {
		return largeCaseTitle
	}
	if unicode.IsUpper(firstLetter) {
		return largeCaseUpperFirst
	}
	if unicode.IsLower(firstLetter) {
		return largeCaseLowerFirst
	}
	return largeCaseMixed
}

func applyLargeCaseStyle(style largeCaseStyle, replacement string) string {
	if replacement == "" || style == largeCaseMixed {
		return replacement
	}
	switch style {
	case largeCaseUpper:
		return strings.ToUpper(replacement)
	case largeCaseLower:
		return strings.ToLower(replacement)
	case largeCaseTitle:
		r, size := utf8.DecodeRuneInString(replacement)
		if r == utf8.RuneError && size <= 1 {
			return replacement
		}
		return string(unicode.ToUpper(r)) + strings.ToLower(replacement[size:])
	case largeCaseUpperFirst:
		r, size := utf8.DecodeRuneInString(replacement)
		if r == utf8.RuneError && size <= 1 {
			return replacement
		}
		return string(unicode.ToUpper(r)) + replacement[size:]
	case largeCaseLowerFirst:
		r, size := utf8.DecodeRuneInString(replacement)
		if r == utf8.RuneError && size <= 1 {
			return replacement
		}
		return string(unicode.ToLower(r)) + replacement[size:]
	default:
		return replacement
	}
}

func preserveLargeCase(matched, replacement string) string {
	if matched == "" || replacement == "" {
		return replacement
	}
	var letters, uppers, lowers int
	var firstLetter rune
	hasLaterUpper := false
	for _, r := range matched {
		if !unicode.IsLetter(r) {
			continue
		}
		if letters == 0 {
			firstLetter = r
		} else if unicode.IsUpper(r) {
			hasLaterUpper = true
		}
		letters++
		if unicode.IsUpper(r) {
			uppers++
		} else if unicode.IsLower(r) {
			lowers++
		}
	}
	if letters == 0 {
		return replacement
	}
	if uppers == letters && (letters > 1 || utf8.RuneCountInString(replacement) == 1) {
		return strings.ToUpper(replacement)
	}
	if lowers == letters {
		return strings.ToLower(replacement)
	}
	r, size := utf8.DecodeRuneInString(replacement)
	if unicode.IsUpper(firstLetter) && !hasLaterUpper {
		return string(unicode.ToUpper(r)) + strings.ToLower(replacement[size:])
	}
	if unicode.IsUpper(firstLetter) {
		return string(unicode.ToUpper(r)) + replacement[size:]
	}
	if unicode.IsLower(firstLetter) {
		return string(unicode.ToLower(r)) + replacement[size:]
	}
	return replacement
}
