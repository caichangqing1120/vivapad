package searchfiles

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"unicode/utf8"

	"vivapad/internal/document"
	"vivapad/internal/fastsearch"
	"vivapad/internal/largefile"
	"vivapad/internal/regexengine"
)

func streamFindDiskFile(ctx context.Context, filePath, query string, search document.SearchOptions, maxMatches int) ([]Match, bool, bool, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return nil, false, true, nil
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, false, true, nil
	}
	size := info.Size()
	if size == 0 {
		return nil, false, false, nil
	}

	// Probe leading 4 KiB to skip binary files, UTF-16 BOMs, or non-UTF8 legacy files.
	probeLen := int(min(int64(4096), size))
	probe := make([]byte, probeLen)
	n, _ := f.ReadAt(probe, 0)
	probe = probe[:n]
	if bytes.IndexByte(probe, 0) >= 0 {
		return nil, false, true, nil
	}
	if len(probe) >= 2 && ((probe[0] == 0xFF && probe[1] == 0xFE) || (probe[0] == 0xFE && probe[1] == 0xFF)) {
		return nil, false, true, nil
	}
	validProbe := trimIncompleteUTF8Tail(probe)
	if !utf8.Valid(validProbe) {
		return nil, false, true, nil
	}

	if search.Regex && regexengine.RequiresPCRE(query) {
		if !largefile.IsLineScopedPCRE(query) {
			// Multiline PCRE is unsupported on >8 MiB streaming disk files; skip gracefully
			// instead of aborting matches found in smaller files.
			return nil, false, true, nil
		}
		lres, err := largefile.SearchLinePCREReaderAt(ctx, f, size, query, largefile.SearchOptions(search), maxMatches)
		if err != nil {
			if ctx.Err() != nil {
				return nil, false, false, ctx.Err()
			}
			return nil, false, false, err
		}
		res := convertLargeSearchResult(filePath, document.UTF8, lres, size, 0, false)
		return res.Matches, res.Truncated, false, nil
	}

	fres, err := fastsearch.SearchReaderAt(ctx, f, size, query, fastsearch.Options{
		MatchCase:  search.MatchCase,
		WholeWord:  search.WholeWord,
		Regex:      search.Regex,
		MaxMatches: maxMatches,
	}, nil)
	if err != nil {
		if ctx.Err() != nil {
			return nil, false, false, ctx.Err()
		}
		return nil, false, false, err
	}
	matches := make([]Match, len(fres.Matches))
	for i, m := range fres.Matches {
		matches[i] = Match{
			Path:        filePath,
			Encoding:    document.UTF8,
			Line:        m.Line,
			Column:      m.Column,
			Preview:     m.Preview,
			Start:       int(m.Offset),
			End:         int(m.End),
			LargeMatch:  true,
			LargeOffset: m.Offset,
			LargeEnd:    m.End,
			LargeSize:   size,
		}
	}
	return matches, fres.Truncated, false, nil
}

// FindLargeDocument streams matches across an open >64 MiB LargeFile document
// (or its active edit overlay) without loading the file into RAM.
func FindLargeDocument(ctx context.Context, doc *document.Document, query string, search document.SearchOptions, maxMatches int) (Result, error) {
	if doc == nil || doc.LargeFile() == nil || query == "" {
		return Result{}, fmt.Errorf("enter text to find in an open document")
	}
	if maxMatches <= 0 {
		maxMatches = 2000
	}
	lf := doc.LargeFile()
	overlay := doc.Overlay()
	overlayMode := doc.OverlayEditing() && overlay != nil
	var (
		size = lf.Progress().Size
		rev  = lf.Progress().Revision
	)
	if overlayMode {
		size = overlay.Len()
		rev = overlay.Version()
	}

	return FindLargeSource(ctx, doc.Path, doc.Encoding(), lf, overlay, size, rev, query, search, maxMatches)
}

// FindLargeSource uses captured handles and metadata, never a mutable Document.
func FindLargeSource(ctx context.Context, path string, encoding document.Encoding, lf *largefile.File, overlay *largefile.ObservedOverlay, size int64, rev uint64, query string, search document.SearchOptions, maxMatches int) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	overlayMode := overlay != nil
	var reader io.ReaderAt = lf
	if overlayMode {
		reader = overlay
		lres, err := overlay.Search(ctx, query, largefile.SearchOptions(search), maxMatches)
		if err != nil {
			return Result{}, err
		}
		return convertLargeSearchResult(path, encoding, lres, size, rev, true), nil
	}

	if search.Regex && regexengine.RequiresPCRE(query) {
		if !largefile.IsLineScopedPCRE(query) {
			return Result{}, regexengine.ErrRE2OnlySearch
		}
		lres, err := lf.SearchLinePCRE(ctx, query, largefile.SearchOptions(search), maxMatches)
		if err != nil {
			return Result{}, err
		}
		return convertLargeSearchResult(path, encoding, lres, size, rev, false), nil
	}

	fres, err := fastsearch.SearchReaderAt(ctx, reader, size, query, fastsearch.Options{
		MatchCase:  search.MatchCase,
		WholeWord:  search.WholeWord,
		Regex:      search.Regex,
		MaxMatches: maxMatches,
	}, nil)
	if err != nil {
		return Result{}, err
	}
	matches := make([]Match, len(fres.Matches))
	for i, m := range fres.Matches {
		matches[i] = Match{
			Path:          path,
			Encoding:      encoding,
			Line:          m.Line,
			Column:        m.Column,
			Preview:       m.Preview,
			Start:         int(m.Offset),
			End:           int(m.End),
			LargeMatch:    true,
			LargeOffset:   m.Offset,
			LargeEnd:      m.End,
			LargeSize:     size,
			LargeRevision: rev,
			LargeOverlay:  overlayMode,
		}
	}
	return Result{
		Matches:       matches,
		FilesSearched: 1,
		Truncated:     fres.Truncated,
	}, nil
}

// FindLargePage keeps the fast parallel path for sparse files, falling back
// to an ordered scan only when a source itself exceeds its match budget.
func FindLargePage(ctx context.Context, reader io.ReaderAt, path string, enc document.Encoding, file *largefile.File, overlay *largefile.ObservedOverlay, size int64, rev uint64, query string, search document.SearchOptions, skip, limit int) ([]Match, int, error) {
	pcre := search.Regex && regexengine.RequiresPCRE(query)
	if pcre && !largefile.IsLineScopedPCRE(query) {
		return nil, 0, regexengine.ErrRE2OnlySearch
	}
	// The parallel scanner enables line anchors by default. Preserve those
	// semantics in the serial overflow and small edited-overlay paths too.
	// Explicit file anchors and inline (?-m) still take precedence.
	if search.Regex && !pcre {
		query = "(?m)" + query
	}
	if skip == 0 && limit > 0 && !pcre {
		part, err := FindLargeSource(ctx, path, enc, file, overlay, size, rev, query, search, limit)
		if err != nil {
			return nil, 0, err
		}
		if !part.Truncated {
			return part.Matches, len(part.Matches), nil
		}
	}
	var hits []largefile.Match
	var total int
	var err error
	if search.Regex {
		hits, total, err = largefile.RegexPage(ctx, reader, size, query, largefile.SearchOptions(search), skip, limit)
	} else {
		var page []fastsearch.Match
		page, total, err = fastsearch.LiteralPage(ctx, reader, size, query, search.MatchCase, search.WholeWord, skip, limit)
		for _, m := range page {
			hits = append(hits, largefile.Match{Line: m.Line, Column: m.Column, Offset: m.Offset, End: m.End, Preview: m.Preview})
		}
	}
	if err != nil {
		return nil, 0, err
	}
	return convertLargeSearchResult(path, enc, largefile.SearchResult{Matches: hits}, size, rev, overlay != nil).Matches, total, nil
}

func convertLargeSearchResult(path string, enc document.Encoding, lres largefile.SearchResult, size int64, rev uint64, overlayMode bool) Result {
	matches := make([]Match, len(lres.Matches))
	for i, m := range lres.Matches {
		matches[i] = Match{
			Path:          path,
			Encoding:      enc,
			Line:          m.Line,
			Column:        m.Column,
			Preview:       m.Preview,
			Start:         int(m.Offset),
			End:           int(m.End),
			LargeMatch:    true,
			LargeOffset:   m.Offset,
			LargeEnd:      m.End,
			LargeSize:     size,
			LargeRevision: rev,
			LargeOverlay:  overlayMode,
		}
	}
	return Result{
		Matches:       matches,
		FilesSearched: 1,
		Truncated:     lres.Truncated,
	}
}

func trimIncompleteUTF8Tail(b []byte) []byte {
	for i := 1; i <= 3 && len(b) >= i; i++ {
		r, width := utf8.DecodeLastRune(b)
		if r != utf8.RuneError || width != 1 {
			break
		}
		if utf8.RuneStart(b[len(b)-1]) {
			b = b[:len(b)-1]
			break
		}
		b = b[:len(b)-1]
	}
	return b
}
