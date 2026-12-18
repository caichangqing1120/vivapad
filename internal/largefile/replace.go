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
				var expanded bytes.Buffer
				if writeErr = file.writeExpandedReplacement(ctx, &expanded, expression, replacement, groups, base); writeErr == nil {
					matched := make([]byte, min(int64(4096), hit.End-hit.Offset))
					if n, rerr := file.ReadAt(matched, hit.Offset); rerr == nil || errors.Is(rerr, io.EOF) {
						_, writeErr = io.WriteString(output, preserveLargeCase(string(matched[:n]), expanded.String()))
					} else {
						_, writeErr = output.Write(expanded.Bytes())
					}
				}
			} else {
				writeErr = file.writeExpandedReplacement(ctx, output, expression, replacement, groups, base)
			}
		} else {
			outStr := replacement
			if options.PreserveCase && hit.End > hit.Offset && hit.End-hit.Offset <= 4096 {
				matched := make([]byte, hit.End-hit.Offset)
				if n, rerr := file.ReadAt(matched, hit.Offset); rerr == nil || errors.Is(rerr, io.EOF) {
					outStr = preserveLargeCase(string(matched[:n]), replacement)
				}
			}
			_, writeErr = io.WriteString(output, outStr)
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
