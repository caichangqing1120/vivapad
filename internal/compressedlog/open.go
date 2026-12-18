package compressedlog

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const MaxDecompressedBytes int64 = 2 << 30

var (
	ErrArchiveTooLarge      = errors.New("compressed stream exceeds 2 GiB safety limit")
	ErrBinaryArchivePayload = errors.New("compressed archive contains binary payload")
	ErrEmptyZipArchive      = errors.New("archive contains no readable text or log files")
)

// EntryInfo describes one readable text/log member inside a compressed archive.
type EntryInfo struct {
	Path  string
	Name  string
	Bytes int64
	IsLog bool
}

// Extracted holds metadata and a cleanup callback for a session-scoped decompressed file.
type Extracted struct {
	ArchivePath string
	TempPath    string
	DisplayName string
	InnerName   string
	EntryPath   string
	Entries     []string
	EntryInfos  []EntryInfo
	Bytes       int64
	Cleanup     func() error
}

// IsCompressedLogPath reports whether path is a supported .gz, .tar.gz, .tgz, or .zip archive.
func IsCompressedLogPath(path string) bool {
	base := strings.ToLower(filepath.Base(path))
	return strings.HasSuffix(base, ".gz") ||
		strings.HasSuffix(base, ".tgz") ||
		strings.HasSuffix(base, ".zip")
}

// OpenToTemp stream-decompresses the primary text/log entry of a .gz, .tar.gz, .tgz, or .zip
// archive into a private 0700 temp directory without writing anything into the source directory.
func OpenToTemp(archivePath string, maxBytes int64) (*Extracted, error) {
	return OpenEntryToTemp(archivePath, "", maxBytes)
}

// OpenEntryToTemp stream-decompresses a specific entry (or best log entry when entryName is empty)
// from a supported compressed archive into a private 0700 temp directory.
func OpenEntryToTemp(archivePath, entryName string, maxBytes int64) (*Extracted, error) {
	if maxBytes <= 0 {
		maxBytes = MaxDecompressedBytes
	}
	abs, err := filepath.Abs(archivePath)
	if err != nil {
		return nil, err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	lower := strings.ToLower(filepath.Base(abs))
	switch {
	case strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz"):
		return extractTarGzip(abs, entryName, maxBytes)
	case strings.HasSuffix(lower, ".gz"):
		return extractGzip(abs, maxBytes)
	case strings.HasSuffix(lower, ".zip"):
		return extractZip(abs, entryName, maxBytes)
	default:
		return nil, fmt.Errorf("unsupported compressed format: %s", filepath.Base(abs))
	}
}

func extractGzip(absPath string, maxBytes int64) (*Extracted, error) {
	f, err := os.Open(absPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, fmt.Errorf("invalid gzip stream: %w", err)
	}
	defer gz.Close()

	archiveBase := filepath.Base(absPath)
	inner := strings.TrimSuffix(archiveBase, filepath.Ext(archiveBase))
	if inner == "" || inner == archiveBase {
		inner = archiveBase + ".log"
	}
	if filepath.Ext(inner) == "" && gz.Name != "" && filepath.Ext(gz.Name) != "" {
		inner = sanitizeFileName(filepath.Base(gz.Name))
	} else {
		inner = sanitizeFileName(inner)
	}
	ext, err := streamIntoTempFile(absPath, archiveBase, inner, inner, []string{inner}, nil, gz, maxBytes)
	if err != nil {
		return nil, err
	}
	ext.EntryInfos = []EntryInfo{{
		Path:  inner,
		Name:  inner,
		Bytes: ext.Bytes,
		IsLog: entryTextPriority(inner) >= 3,
	}}
	return ext, nil
}

func extractZip(absPath, targetEntry string, maxBytes int64) (*Extracted, error) {
	zr, err := zip.OpenReader(absPath)
	if err != nil {
		return nil, fmt.Errorf("invalid zip archive: %w", err)
	}
	defer zr.Close()

	var (
		chosen     *zip.File
		chosenPri  int
		entries    []string
		entryInfos []EntryInfo
	)
	for _, entry := range zr.File {
		if entry.FileInfo().IsDir() {
			continue
		}
		clean := filepath.ToSlash(entry.Name)
		base := filepath.Base(clean)
		if strings.HasPrefix(clean, "__MACOSX/") || strings.HasPrefix(base, "._") || base == ".DS_Store" {
			continue
		}
		pri := entryTextPriority(base)
		if pri < 0 {
			continue
		}
		entries = append(entries, clean)
		entryInfos = append(entryInfos, EntryInfo{
			Path:  clean,
			Name:  base,
			Bytes: int64(entry.UncompressedSize64),
			IsLog: isLogEntryName(base),
		})
		if targetEntry != "" {
			if clean == targetEntry {
				chosen = entry
			}
			continue
		}
		if chosen == nil || pri > chosenPri || (pri == chosenPri && entry.UncompressedSize64 > chosen.UncompressedSize64) {
			chosen = entry
			chosenPri = pri
		}
	}
	if chosen == nil {
		return nil, ErrEmptyZipArchive
	}
	if maxBytes > 0 && chosen.UncompressedSize64 > uint64(maxBytes) {
		return nil, ErrArchiveTooLarge
	}

	rc, err := chosen.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	archiveBase := filepath.Base(absPath)
	cleanChosen := filepath.ToSlash(chosen.Name)
	inner := sanitizeFileName(filepath.Base(cleanChosen))
	display := archiveBase
	if len(entries) > 1 {
		display = fmt.Sprintf("%s · %s", archiveBase, inner)
	}
	return streamIntoTempFile(absPath, display, inner, cleanChosen, entries, entryInfos, rc, maxBytes)
}

func extractTarGzip(absPath, targetEntry string, maxBytes int64) (*Extracted, error) {
	// First pass: enumerate text/log entries and select best candidate.
	f1, err := os.Open(absPath)
	if err != nil {
		return nil, err
	}
	gz1, err := gzip.NewReader(f1)
	if err != nil {
		_ = f1.Close()
		return nil, fmt.Errorf("invalid tar.gz stream: %w", err)
	}
	tr1 := tar.NewReader(gz1)
	var (
		chosenName string
		chosenSize int64
		chosenPri  int
		entries    []string
		entryInfos []EntryInfo
	)
	for {
		hdr, herr := tr1.Next()
		if errors.Is(herr, io.EOF) {
			break
		}
		if herr != nil {
			_ = gz1.Close()
			_ = f1.Close()
			return nil, fmt.Errorf("invalid tar header: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		clean := strings.TrimPrefix(filepath.ToSlash(hdr.Name), "./")
		base := filepath.Base(clean)
		if strings.HasPrefix(clean, "__MACOSX/") || strings.HasPrefix(base, "._") || base == ".DS_Store" {
			continue
		}
		pri := entryTextPriority(base)
		if pri < 0 {
			continue
		}
		entries = append(entries, clean)
		entryInfos = append(entryInfos, EntryInfo{
			Path:  clean,
			Name:  base,
			Bytes: hdr.Size,
			IsLog: isLogEntryName(base),
		})
		if targetEntry != "" {
			if clean == targetEntry {
				chosenName = clean
				chosenSize = hdr.Size
			}
			continue
		}
		if chosenName == "" || pri > chosenPri || (pri == chosenPri && hdr.Size > chosenSize) {
			chosenName = clean
			chosenSize = hdr.Size
			chosenPri = pri
		}
	}
	_ = gz1.Close()
	_ = f1.Close()

	if chosenName == "" {
		return nil, ErrEmptyZipArchive
	}
	if maxBytes > 0 && chosenSize > maxBytes {
		return nil, ErrArchiveTooLarge
	}

	// Second pass: stream the selected entry into a private 0700 temp file.
	f2, err := os.Open(absPath)
	if err != nil {
		return nil, err
	}
	defer f2.Close()
	gz2, err := gzip.NewReader(f2)
	if err != nil {
		return nil, err
	}
	defer gz2.Close()
	tr2 := tar.NewReader(gz2)
	for {
		hdr, herr := tr2.Next()
		if errors.Is(herr, io.EOF) {
			break
		}
		if herr != nil {
			return nil, herr
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		clean := strings.TrimPrefix(filepath.ToSlash(hdr.Name), "./")
		if clean == chosenName {
			archiveBase := filepath.Base(absPath)
			inner := sanitizeFileName(filepath.Base(clean))
			display := archiveBase
			if len(entries) > 1 {
				display = fmt.Sprintf("%s · %s", archiveBase, inner)
			}
			return streamIntoTempFile(absPath, display, inner, clean, entries, entryInfos, tr2, maxBytes)
		}
	}
	return nil, ErrEmptyZipArchive
}

func streamIntoTempFile(absArchive, display, inner, entryPath string, entries []string, entryInfos []EntryInfo, r io.Reader, maxBytes int64) (*Extracted, error) {
	tmpDir, err := os.MkdirTemp("", "vivapad-compressed-*")
	if err != nil {
		return nil, err
	}
	_ = os.Chmod(tmpDir, 0o700)
	cleanup := func() error {
		return os.RemoveAll(tmpDir)
	}

	tempPath := filepath.Join(tmpDir, inner)
	out, err := os.OpenFile(tempPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		_ = cleanup()
		return nil, err
	}

	buf := make([]byte, 64<<10)
	var (
		written     int64
		probedBytes []byte
	)
	for {
		n, rerr := r.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			if len(probedBytes) < 4096 {
				need := min(len(chunk), 4096-len(probedBytes))
				probedBytes = append(probedBytes, chunk[:need]...)
				if looksBinarySample(probedBytes) {
					_ = out.Close()
					_ = cleanup()
					return nil, ErrBinaryArchivePayload
				}
			}
			written += int64(n)
			if written > maxBytes {
				_ = out.Close()
				_ = cleanup()
				return nil, ErrArchiveTooLarge
			}
			if _, werr := out.Write(chunk); werr != nil {
				_ = out.Close()
				_ = cleanup()
				return nil, werr
			}
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				break
			}
			_ = out.Close()
			_ = cleanup()
			return nil, rerr
		}
	}
	if err := out.Close(); err != nil {
		_ = cleanup()
		return nil, err
	}
	return &Extracted{
		ArchivePath: absArchive,
		TempPath:    tempPath,
		DisplayName: display,
		InnerName:   inner,
		EntryPath:   entryPath,
		Entries:     entries,
		EntryInfos:  entryInfos,
		Bytes:       written,
		Cleanup:     cleanup,
	}, nil
}

// ExtractEntriesToTemp extracts multiple selected entries from a .zip or .tar.gz/.tgz archive
// in a single pass into one private 0700 temp directory, enforcing maxTotalBytes across the
// entire batch and returning the extracted items in the caller's requested order along with
// a combined cleanup function.
func ExtractEntriesToTemp(archivePath string, entryPaths []string, maxTotalBytes int64) ([]*Extracted, func() error, error) {
	return ExtractEntriesToTempContext(context.Background(), archivePath, entryPaths, maxTotalBytes)
}

func ExtractEntriesToTempContext(ctx context.Context, archivePath string, entryPaths []string, maxTotalBytes int64) ([]*Extracted, func() error, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if maxTotalBytes <= 0 {
		maxTotalBytes = MaxDecompressedBytes
	}
	var ordered []string
	wanted := make(map[string]int, len(entryPaths))
	for _, p := range entryPaths {
		clean := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(p)), "./")
		if clean == "" {
			continue
		}
		if _, dup := wanted[clean]; dup {
			continue
		}
		wanted[clean] = len(ordered)
		ordered = append(ordered, clean)
	}
	if len(ordered) == 0 {
		return nil, nil, ErrEmptyZipArchive
	}
	abs, err := filepath.Abs(archivePath)
	if err != nil {
		return nil, nil, err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	tmpDir, err := os.MkdirTemp("", "vivapad-archive-batch-*")
	if err != nil {
		return nil, nil, err
	}
	_ = os.Chmod(tmpDir, 0o700)
	cleanup := func() error { return os.RemoveAll(tmpDir) }

	var totalWritten int64
	writeOne := func(idx int, entryPath string, r io.Reader) (*Extracted, error) {
		inner := sanitizeFileName(filepath.Base(entryPath))
		tempPath := filepath.Join(tmpDir, fmt.Sprintf("%03d-%s", idx, inner))
		out, err := os.OpenFile(tempPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return nil, err
		}
		buf := make([]byte, 64<<10)
		var (
			written     int64
			probedBytes []byte
		)
		for {
			if err := ctx.Err(); err != nil {
				_ = out.Close()
				return nil, err
			}
			n, rerr := r.Read(buf)
			if n > 0 {
				chunk := buf[:n]
				if len(probedBytes) < 4096 {
					need := min(len(chunk), 4096-len(probedBytes))
					probedBytes = append(probedBytes, chunk[:need]...)
					if looksBinarySample(probedBytes) {
						_ = out.Close()
						return nil, ErrBinaryArchivePayload
					}
				}
				written += int64(n)
				totalWritten += int64(n)
				if totalWritten > maxTotalBytes {
					_ = out.Close()
					return nil, ErrArchiveTooLarge
				}
				if _, werr := out.Write(chunk); werr != nil {
					_ = out.Close()
					return nil, werr
				}
			}
			if rerr != nil {
				if errors.Is(rerr, io.EOF) {
					break
				}
				_ = out.Close()
				return nil, rerr
			}
		}
		if err := out.Close(); err != nil {
			return nil, err
		}
		return &Extracted{
			ArchivePath: abs,
			TempPath:    tempPath,
			DisplayName: fmt.Sprintf("%s · %s", filepath.Base(abs), inner),
			InnerName:   inner,
			EntryPath:   entryPath,
			Bytes:       written,
		}, nil
	}

	results := make([]*Extracted, len(ordered))
	lower := strings.ToLower(filepath.Base(abs))
	switch {
	case strings.HasSuffix(lower, ".zip"):
		zr, zerr := zip.OpenReader(abs)
		if zerr != nil {
			_ = cleanup()
			return nil, nil, fmt.Errorf("invalid zip archive: %w", zerr)
		}
		defer zr.Close()
		for _, entry := range zr.File {
			if err := ctx.Err(); err != nil {
				_ = cleanup()
				return nil, nil, err
			}
			if entry.FileInfo().IsDir() {
				continue
			}
			clean := strings.TrimPrefix(filepath.ToSlash(entry.Name), "./")
			idx, ok := wanted[clean]
			if !ok || results[idx] != nil {
				continue
			}
			if entry.UncompressedSize64 > uint64(maxTotalBytes-totalWritten) {
				_ = cleanup()
				return nil, nil, ErrArchiveTooLarge
			}
			rc, oerr := entry.Open()
			if oerr != nil {
				_ = cleanup()
				return nil, nil, oerr
			}
			ext, werr := writeOne(idx, clean, rc)
			_ = rc.Close()
			if werr != nil {
				_ = cleanup()
				return nil, nil, werr
			}
			results[idx] = ext
		}
	case strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz"):
		f, ferr := os.Open(abs)
		if ferr != nil {
			_ = cleanup()
			return nil, nil, ferr
		}
		defer f.Close()
		gz, gerr := gzip.NewReader(f)
		if gerr != nil {
			_ = cleanup()
			return nil, nil, fmt.Errorf("invalid tar.gz stream: %w", gerr)
		}
		defer gz.Close()
		tr := tar.NewReader(gz)
		remaining := len(ordered)
		for remaining > 0 {
			hdr, herr := tr.Next()
			if errors.Is(herr, io.EOF) {
				break
			}
			if herr != nil {
				_ = cleanup()
				return nil, nil, herr
			}
			if hdr.Typeflag != tar.TypeReg {
				continue
			}
			clean := strings.TrimPrefix(filepath.ToSlash(hdr.Name), "./")
			idx, ok := wanted[clean]
			if !ok || results[idx] != nil {
				continue
			}
			if hdr.Size > maxTotalBytes-totalWritten {
				_ = cleanup()
				return nil, nil, ErrArchiveTooLarge
			}
			ext, werr := writeOne(idx, clean, tr)
			if werr != nil {
				_ = cleanup()
				return nil, nil, werr
			}
			results[idx] = ext
			remaining--
		}
	default:
		_ = cleanup()
		return nil, nil, fmt.Errorf("multi-entry extraction requires .zip or .tar.gz: %s", filepath.Base(abs))
	}

	out := make([]*Extracted, 0, len(results))
	for _, r := range results {
		if r != nil {
			out = append(out, r)
		}
	}
	if len(out) == 0 {
		_ = cleanup()
		return nil, nil, ErrEmptyZipArchive
	}
	return out, cleanup, nil
}

// FilterEntries returns entries matching case-insensitive substring query on Path or Name.
func FilterEntries(entries []EntryInfo, query string) []EntryInfo {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return entries
	}
	out := make([]EntryInfo, 0, len(entries))
	for _, item := range entries {
		if strings.Contains(strings.ToLower(item.Path), q) || strings.Contains(strings.ToLower(item.Name), q) {
			out = append(out, item)
		}
	}
	return out
}

// FormatEntrySize formats a byte count into a compact human-readable badge.
func FormatEntrySize(bytes int64) string {
	switch {
	case bytes >= 1<<30:
		return fmt.Sprintf("%.1fG", float64(bytes)/float64(1<<30))
	case bytes >= 1<<20:
		return fmt.Sprintf("%.1fM", float64(bytes)/float64(1<<20))
	case bytes >= 1<<10:
		return fmt.Sprintf("%.1fK", float64(bytes)/float64(1<<10))
	case bytes > 0:
		return fmt.Sprintf("%dB", bytes)
	default:
		return "0B"
	}
}

func looksBinarySample(sample []byte) bool {
	if len(sample) == 0 {
		return false
	}
	if len(sample) >= 2 && ((sample[0] == 0xFF && sample[1] == 0xFE) || (sample[0] == 0xFE && sample[1] == 0xFF)) {
		return false
	}
	return bytes.IndexByte(sample, 0) >= 0
}

func isLogEntryName(base string) bool {
	lower := strings.ToLower(base)
	ext := filepath.Ext(lower)
	switch ext {
	case ".log", ".jsonl", ".ndjson", ".out", ".err":
		return true
	}
	return strings.Contains(lower, "log")
}

func entryTextPriority(base string) int {
	ext := strings.ToLower(filepath.Ext(base))
	switch ext {
	case ".log", ".jsonl", ".ndjson", ".out", ".err":
		return 4
	case ".txt", ".json", ".xml", ".yaml", ".yml", ".csv", ".tsv", ".sql", ".md", ".conf", ".ini":
		return 3
	case ".exe", ".dll", ".so", ".dylib", ".png", ".jpg", ".jpeg", ".gif", ".webp", ".pdf", ".class", ".jar", ".zip", ".gz", ".tar":
		return -1
	default:
		return 1
	}
}

func sanitizeFileName(name string) string {
	name = strings.TrimSpace(name)
	name = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == ':' || r == 0 {
			return '_'
		}
		return r
	}, name)
	if name == "" || name == "." || name == ".." {
		return "decompressed.log"
	}
	return name
}
