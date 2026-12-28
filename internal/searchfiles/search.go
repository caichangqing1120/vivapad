package searchfiles

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/largefile"
	"vivapad/internal/regexengine"
)

type Options struct {
	Pattern           string
	Exclude           string
	RespectGitignore  bool
	Recursive         bool
	MaxFileBytes      int64
	StreamLargeFiles  bool
	MaxLargeFileBytes int64
	MaxMatches        int
	Encoding          document.Encoding
}

func parseExcludePatterns(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';'
	})
	var out []string
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if f != "" {
			dirOnly := strings.HasSuffix(f, "/")
			f = strings.TrimSuffix(f, "/")
			if f != "" {
				norm := filepath.ToSlash(f)
				if dirOnly {
					norm += "/"
				}
				out = append(out, norm)
			}
		}
	}
	return out
}

func loadRootGitignorePatterns(root string) []string {
	raw, err := os.ReadFile(filepath.Join(root, ".gitignore"))
	if err != nil || len(raw) > 256<<10 {
		return nil
	}
	var out []string
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		negated := strings.HasPrefix(line, "!")
		if negated {
			line = strings.TrimPrefix(line, "!")
		}
		anchored := strings.HasPrefix(line, "/")
		dirOnly := strings.HasSuffix(line, "/")
		line = strings.TrimPrefix(line, "/")
		line = strings.TrimSuffix(line, "/")
		if line != "" {
			norm := filepath.ToSlash(line)
			if anchored {
				norm = "/" + norm
			}
			if dirOnly {
				norm += "/"
			}
			if negated {
				norm = "!" + norm
			}
			out = append(out, norm)
		}
	}
	return out
}

// GitignoreLayer holds one directory's .gitignore rules relative to a walk root.
type GitignoreLayer struct {
	BaseDir  string
	Patterns []string
}

// MatchesGitignoreLayers evaluates ordered outer-to-inner .gitignore layers for relSlash.
func MatchesGitignoreLayers(relSlash, baseName string, layers []GitignoreLayer, isDir bool) bool {
	return matchesGitignoreLayers(relSlash, baseName, layers, isDir)
}

func matchesGitignoreLayers(relSlash, baseName string, layers []GitignoreLayer, isDir bool) bool {
	ignored := false
	for _, layer := range layers {
		localRel := relSlash
		if layer.BaseDir != "" {
			prefix := layer.BaseDir + "/"
			if !strings.HasPrefix(relSlash, prefix) {
				continue
			}
			localRel = relSlash[len(prefix):]
		}
		ignored = evalExcludePatterns(localRel, baseName, layer.Patterns, isDir, ignored)
	}
	return ignored
}

func matchesAnyExcludeEntry(relSlash, baseName string, excludes []string, isDir bool) bool {
	if len(excludes) == 0 {
		return false
	}
	return evalExcludePatterns(relSlash, baseName, excludes, isDir, false)
}

func evalExcludePatterns(relSlash, baseName string, excludes []string, isDir, ignored bool) bool {
	for _, raw := range excludes {
		if raw == "" {
			continue
		}
		negated := strings.HasPrefix(raw, "!")
		pat := raw
		if negated {
			pat = strings.TrimPrefix(raw, "!")
		}
		if matchesExcludePattern(relSlash, baseName, pat, isDir, negated) {
			ignored = !negated
		}
	}
	return ignored
}

func matchesExcludePattern(relSlash, baseName, pat string, isDir, negated bool) bool {
	if pat == "" {
		return false
	}
	dirOnly := strings.HasSuffix(pat, "/")
	if dirOnly {
		pat = strings.TrimSuffix(pat, "/")
		if pat == "" {
			return false
		}
	}
	if strings.HasPrefix(pat, "/") {
		anchored := strings.TrimPrefix(pat, "/")
		if anchored == "" {
			return false
		}
		if !negated && strings.HasPrefix(relSlash, anchored+"/") {
			return true
		}
		if dirOnly && !isDir {
			return false
		}
		if relSlash == anchored {
			return true
		}
		if ok, _ := filepath.Match(anchored, relSlash); ok {
			return true
		}
		return false
	}
	if strings.Contains(pat, "/") {
		if !negated && strings.HasPrefix(relSlash, pat+"/") {
			return true
		}
		if dirOnly && !isDir {
			return false
		}
		if relSlash == pat {
			return true
		}
		if ok, _ := filepath.Match(pat, relSlash); ok {
			return true
		}
		return false
	}
	if !negated && (strings.HasPrefix(relSlash, pat+"/") || strings.Contains(relSlash, "/"+pat+"/")) {
		return true
	}
	if dirOnly && !isDir {
		return false
	}
	if baseName == pat || relSlash == pat {
		return true
	}
	if ok, _ := filepath.Match(pat, baseName); ok {
		return true
	}
	if ok, _ := filepath.Match(pat, relSlash); ok {
		return true
	}
	return false
}

// LoadRootGitignorePatterns loads patterns (including negated !rules) from root/.gitignore.
func LoadRootGitignorePatterns(root string) []string {
	return loadRootGitignorePatterns(root)
}

// MatchesAnyExclude reports whether a regular file matches any exclusion pattern.
func MatchesAnyExclude(relSlash, baseName string, excludes []string) bool {
	return matchesAnyExcludeEntry(relSlash, baseName, excludes, false)
}

// MatchesAnyExcludeEntry reports whether a file or directory entry matches any exclusion pattern.
func MatchesAnyExcludeEntry(relSlash, baseName string, excludes []string, isDir bool) bool {
	return matchesAnyExcludeEntry(relSlash, baseName, excludes, isDir)
}

func (options Options) fileByteLimit() int64 {
	if options.MaxFileBytes > 0 {
		return options.MaxFileBytes
	}
	return 8 << 20
}

func (options Options) largeByteLimit() int64 {
	if options.MaxLargeFileBytes > 0 {
		return options.MaxLargeFileBytes
	}
	return 2 << 30
}

type Match struct {
	Path       string
	DiskDigest string
	// Source and Text share an open document's immutable snapshot.
	Source        string
	Encoding      document.Encoding
	Line          int
	Column        int
	Preview       string
	Text          string
	Start         int
	End           int
	LargeMatch    bool
	LargeOffset   int64
	LargeEnd      int64
	LargeSize     int64
	LargeRevision uint64
	LargeOverlay  bool
	fileSnapshot  *fileSnapshot
}

type fileSnapshot struct {
	length int
	digest [sha256.Size]byte
}

func (match Match) MatchesSource(value string) bool {
	if snapshot := match.fileSnapshot; snapshot != nil {
		return snapshot.length == len(value) && snapshot.digest == sha256.Sum256([]byte(value))
	}
	return match.Source == value
}

func (match Match) MatchesRange(value string) bool {
	return match.Start >= 0 && match.Start < match.End && match.End <= len(value) &&
		match.MatchesSource(value) && (match.fileSnapshot != nil || value[match.Start:match.End] == match.Text)
}

type matchSnapshot uint8

const (
	previewOnly matchSnapshot = iota
	directorySnapshot
	documentSnapshot
)

type Result struct {
	Matches       []Match
	FilesSearched int
	FilesSkipped  int
	Truncated     bool
}

var errLimit = errors.New("match limit reached")

func Find(ctx context.Context, root, query string, search document.SearchOptions, options Options) (Result, error) {
	return find(ctx, root, query, search, options, directorySnapshot)
}

func find(ctx context.Context, root, query string, search document.SearchOptions, options Options, snapshot matchSnapshot) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if query == "" {
		return Result{}, fmt.Errorf("enter text to find")
	}
	if search.Regex && regexengine.RequiresPCRE(query) && !largefile.IsLineScopedPCRE(query) {
		return Result{}, regexengine.ErrRE2OnlySearch
	}
	if options.Encoding != document.UTF8 && !options.Encoding.IsLegacy() {
		return Result{}, fmt.Errorf("unsupported directory search encoding %d", options.Encoding)
	}
	if _, err := document.New("").MatchesWith(query, search); err != nil {
		return Result{}, err
	}
	patterns := strings.Split(options.Pattern, ";")
	if options.Pattern == "" {
		patterns = []string{"*"}
	}
	for index, pattern := range patterns {
		patterns[index] = strings.TrimSpace(pattern)
		if patterns[index] == "" {
			return Result{}, fmt.Errorf("empty file pattern")
		}
		if _, err := filepath.Match(patterns[index], "example.txt"); err != nil {
			return Result{}, err
		}
	}
	maxFileBytes := options.fileByteLimit()
	if options.MaxMatches <= 0 {
		options.MaxMatches = 2000
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		return Result{}, err
	}
	absolute, err = filepath.EvalSymlinks(absolute)
	if err != nil {
		return Result{}, err
	}
	info, err := os.Stat(absolute)
	if err != nil || !info.IsDir() {
		return Result{}, fmt.Errorf("search root is not a directory: %s", absolute)
	}
	excludes := parseExcludePatterns(options.Exclude)
	var gitLayers []GitignoreLayer
	if options.RespectGitignore {
		excludes = append(excludes, ".git")
		if rootPats := loadRootGitignorePatterns(absolute); len(rootPats) > 0 {
			gitLayers = append(gitLayers, GitignoreLayer{BaseDir: "", Patterns: rootPats})
		}
	}
	type walkItem struct {
		path        string
		skipped     bool
		streamLarge bool
	}
	var items []walkItem
	visit := func(path string, entry fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			if path == absolute {
				return walkErr
			}
			items = append(items, walkItem{skipped: true})
			return nil
		}
		relSlash := ""
		if path != absolute {
			if rel, rerr := filepath.Rel(absolute, path); rerr == nil {
				relSlash = filepath.ToSlash(rel)
			}
		}
		if options.RespectGitignore {
			for len(gitLayers) > 0 {
				top := gitLayers[len(gitLayers)-1].BaseDir
				if top == "" || relSlash == top || strings.HasPrefix(relSlash, top+"/") {
					break
				}
				gitLayers = gitLayers[:len(gitLayers)-1]
			}
		}
		if entry.IsDir() {
			if path != absolute {
				if !options.Recursive {
					return filepath.SkipDir
				}
				if matchesAnyExcludeEntry(relSlash, entry.Name(), excludes, true) || matchesGitignoreLayers(relSlash, entry.Name(), gitLayers, true) {
					return filepath.SkipDir
				}
				if options.RespectGitignore {
					if nested := loadRootGitignorePatterns(path); len(nested) > 0 {
						gitLayers = append(gitLayers, GitignoreLayer{BaseDir: relSlash, Patterns: nested})
					}
				}
			}
			return nil
		}
		if matchesAnyExcludeEntry(relSlash, entry.Name(), excludes, false) || matchesGitignoreLayers(relSlash, entry.Name(), gitLayers, false) {
			return nil
		}
		matched := false
		for _, pattern := range patterns {
			matches, _ := filepath.Match(pattern, entry.Name())
			matched = matched || matches
		}
		if !matched {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 || !entry.Type().IsRegular() {
			items = append(items, walkItem{skipped: true})
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			items = append(items, walkItem{skipped: true})
			return nil
		}
		if info.Size() > maxFileBytes {
			if options.StreamLargeFiles && options.Encoding == document.UTF8 && info.Size() <= options.largeByteLimit() {
				items = append(items, walkItem{path: path, streamLarge: true})
				return nil
			}
			items = append(items, walkItem{skipped: true})
			return nil
		}
		items = append(items, walkItem{path: path})
		return nil
	}
	if err := filepath.WalkDir(absolute, visit); err != nil {
		return Result{}, err
	}

	result := Result{}
	workers := max(1, min(runtime.NumCPU(), 8))
	waveSize := workers * 2
	type fileOutcome struct {
		readSkipped bool
		matches     []Match
		truncated   bool
		err         error
	}

	for base := 0; base < len(items); {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		for base < len(items) && items[base].skipped {
			result.FilesSkipped++
			base++
		}
		if base >= len(items) {
			break
		}
		end := min(len(items), base+waveSize)
		batch := items[base:end]
		outcomes := make([]fileOutcome, len(batch))
		remainingBudget := options.MaxMatches - len(result.Matches)

		var wg sync.WaitGroup
		sem := make(chan struct{}, workers)
		for i, it := range batch {
			if it.skipped {
				continue
			}
			wg.Add(1)
			sem <- struct{}{}
			go func(idx int, item walkItem) {
				defer wg.Done()
				defer func() { <-sem }()
				if err := ctx.Err(); err != nil {
					outcomes[idx].err = err
					return
				}
				if item.streamLarge {
					matches, truncated, skipped, err := streamFindDiskFile(ctx, item.path, query, search, max(1, remainingBudget))
					if err != nil {
						outcomes[idx].err = err
						return
					}
					if skipped {
						outcomes[idx].readSkipped = true
						return
					}
					outcomes[idx].matches = matches
					outcomes[idx].truncated = truncated
					return
				}
				source, err := document.ReadSearchSource(item.path, options.Encoding, maxFileBytes)
				if err != nil {
					outcomes[idx].readSkipped = true
					return
				}
				spans, truncated, err := document.MatchesInTextWithLimit(ctx, source.Text, query, search, max(1, remainingBudget))
				if err != nil {
					outcomes[idx].err = err
					return
				}
				var local Result
				if err := appendMatches(ctx, &local, source, spans, max(1, remainingBudget), snapshot); err != nil && !errors.Is(err, errLimit) {
					outcomes[idx].err = err
					return
				}
				outcomes[idx].matches = local.Matches
				outcomes[idx].truncated = truncated || local.Truncated
			}(i, it)
		}
		wg.Wait()

		for i, it := range batch {
			if it.skipped {
				result.FilesSkipped++
				continue
			}
			out := outcomes[i]
			if out.err != nil {
				return result, out.err
			}
			if out.readSkipped {
				result.FilesSkipped++
				continue
			}
			if len(result.Matches) >= options.MaxMatches {
				if len(out.matches) > 0 || out.truncated {
					result.FilesSearched++
					result.Truncated = true
					return result, nil
				}
				result.FilesSearched++
				continue
			}
			result.FilesSearched++
			room := options.MaxMatches - len(result.Matches)
			if len(out.matches) > room {
				result.Matches = append(result.Matches, out.matches[:room]...)
				result.Truncated = true
				return result, nil
			}
			result.Matches = append(result.Matches, out.matches...)
			if out.truncated {
				result.Truncated = true
				return result, nil
			}
		}
		base = end
	}
	return result, nil
}

func FindDocument(doc *document.Document, query string, search document.SearchOptions, maxMatches int) (Result, error) {
	if doc == nil || query == "" {
		return Result{}, fmt.Errorf("enter text to find in an open document")
	}
	if maxMatches <= 0 {
		maxMatches = 2000
	}
	source := document.SearchSource{Path: doc.Path, Text: doc.Editor.CommittedString(), DiskDigest: doc.DiskDigest(), Encoding: doc.Encoding()}
	return FindSource(context.Background(), source, query, search, maxMatches)
}

// FindSource searches an immutable UI-captured document without accessing its editor.
func FindSource(ctx context.Context, source document.SearchSource, query string, search document.SearchOptions, maxMatches int) (Result, error) {
	if query == "" {
		return Result{}, fmt.Errorf("enter text to find in an open document")
	}
	if maxMatches <= 0 {
		maxMatches = 2000
	}
	spans, truncated, err := document.MatchesInTextWithLimit(ctx, source.Text, query, search, maxMatches)
	if err != nil {
		return Result{}, err
	}
	result := Result{FilesSearched: 1}
	if err := appendMatches(ctx, &result, source, spans, maxMatches, documentSnapshot); err != nil && !errors.Is(err, errLimit) {
		return Result{}, err
	}
	result.Truncated = result.Truncated || truncated
	return result, nil
}

// FindSourcePage builds previews only for the visible batch, including when
// earlier hits are skipped in the middle of a line.
func FindSourcePage(ctx context.Context, source document.SearchSource, query string, search document.SearchOptions, skip, limit int) ([]Match, int, error) {
	spans, total, err := document.MatchesInTextPage(ctx, source.Text, query, search, skip, limit)
	if err != nil {
		return nil, 0, err
	}
	var result Result
	if err := appendMatches(ctx, &result, source, spans, limit, documentSnapshot); err != nil {
		return nil, 0, err
	}
	return result.Matches, total, nil
}

func appendMatches(ctx context.Context, result *Result, source document.SearchSource, spans []text.Span, maxMatches int, snapshot matchSnapshot) error {
	value := source.Text
	var fingerprint *fileSnapshot
	if snapshot == directorySnapshot && len(spans) != 0 {
		fingerprint = &fileSnapshot{length: len(value), digest: sha256.Sum256([]byte(value))}
	}
	line, column, lineStart, scanned, lineEnd, cachedLineStart := 1, 1, 0, 0, 0, -1
	for _, span := range spans {
		if err := ctx.Err(); err != nil {
			return err
		}
		if len(result.Matches) >= maxMatches {
			result.Truncated = true
			return errLimit
		}
		for offset, character := range value[scanned:span.Start] {
			if character == '\n' {
				line++
				lineStart = scanned + offset + 1
				column = 1
			} else {
				column++
			}
		}
		scanned = span.Start
		if cachedLineStart != lineStart {
			cachedLineStart, lineEnd = lineStart, len(value)
			if newline := strings.IndexByte(value[lineStart:], '\n'); newline >= 0 {
				lineEnd = lineStart + newline
			}
		}
		preview := previewLine(value[lineStart:lineEnd], span.Start-lineStart, min(span.End, lineEnd)-lineStart)
		match := Match{
			Path: source.Path, DiskDigest: source.DiskDigest, Encoding: source.Encoding, Line: line, Column: column,
			Preview: preview, Start: span.Start, End: span.End,
		}
		if snapshot == documentSnapshot {
			match.Source, match.Text = value, value[span.Start:span.End]
		} else {
			// Short previews can be slices of the complete source string.
			match.Preview = strings.Clone(preview)
			match.fileSnapshot = fingerprint
		}
		result.Matches = append(result.Matches, match)
	}
	return nil
}

func previewLine(line string, matchStart, matchEnd int) string {
	characters := 0
	for range line {
		characters++
		if characters > 160 {
			break
		}
	}
	if characters <= 160 {
		return strings.TrimSpace(line)
	}
	matchStart = min(max(matchStart, 0), len(line))
	matchEnd = min(max(matchEnd, matchStart), len(line))
	// The window starts 60 runes before the match, or 160 before its end
	// when a longer match needs the window to include its final rune.
	startByte := matchStart
	for steps := 0; steps < 60 && startByte > 0; steps++ {
		_, width := utf8.DecodeLastRuneInString(line[:startByte])
		startByte -= width
	}
	fromEnd := matchEnd
	for steps := 0; steps < 160 && fromEnd > 0; steps++ {
		_, width := utf8.DecodeLastRuneInString(line[:fromEnd])
		fromEnd -= width
	}
	startByte = max(startByte, fromEnd)
	endByte := startByte
	for steps := 0; steps < 160 && endByte < len(line); steps++ {
		_, width := utf8.DecodeRuneInString(line[endByte:])
		endByte += width
	}
	preview := strings.TrimSpace(line[startByte:endByte])
	if startByte > 0 {
		preview = "..." + preview
	}
	if endByte < len(line) {
		preview += "..."
	}
	return preview
}
