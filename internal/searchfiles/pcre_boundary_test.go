package searchfiles

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"vivapad/internal/document"
	"vivapad/internal/regexengine"
)

func TestDirectorySupportsLineScopedPCREAndRejectsMultilinePCRE(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "test.txt"), []byte("aaa\nfoobar\n"))

	// Line-scoped PCRE (lookarounds, backreferences) works in both Find and PreviewReplace.
	for _, tc := range []struct {
		pattern     string
		wantMatches int
	}{
		{`(?=a)a`, 4}, // 3 in "aaa", 1 in "foobar"
		{`(?<=foo)bar`, 1},
		{`(a)\1`, 1},
	} {
		t.Run("line_pcre_"+tc.pattern, func(t *testing.T) {
			found, err := Find(context.Background(), root, tc.pattern, document.SearchOptions{Regex: true}, Options{})
			if err != nil {
				t.Fatalf("Find(%q) error = %v", tc.pattern, err)
			}
			if len(found.Matches) != tc.wantMatches || found.FilesSearched != 1 {
				t.Fatalf("Find(%q) = %+v, want %d matches in 1 file", tc.pattern, found, tc.wantMatches)
			}
			plan, err := PreviewReplace(context.Background(), root, tc.pattern, "X", document.SearchOptions{Regex: true}, Options{})
			if err != nil || plan == nil || plan.Replacements != tc.wantMatches {
				t.Fatalf("PreviewReplace(%q) = %+v, %v", tc.pattern, plan, err)
			}
		})
	}

	// Cross-line / multiline PCRE is still blocked before scanning files.
	for _, pattern := range []string{`(?s)(?=a)a`, `(?=a\nb)a`, `(?<=a)[\s\S]b`} {
		t.Run("multiline_pcre_"+pattern, func(t *testing.T) {
			found, err := Find(context.Background(), root, pattern, document.SearchOptions{Regex: true}, Options{})
			if !errors.Is(err, regexengine.ErrRE2OnlySearch) || len(found.Matches) != 0 || found.FilesSearched != 0 {
				t.Fatalf("Find(%q) = %+v, %v; want ErrRE2OnlySearch", pattern, found, err)
			}
			plan, err := PreviewReplace(context.Background(), root, pattern, "x", document.SearchOptions{Regex: true}, Options{})
			if plan != nil || !errors.Is(err, regexengine.ErrRE2OnlySearch) {
				t.Fatalf("PreviewReplace(%q) = %+v, %v; want ErrRE2OnlySearch", pattern, plan, err)
			}
			if _, err := Find(context.Background(), root, pattern, document.SearchOptions{}, Options{}); err != nil {
				t.Fatalf("literal search rejected: %v", err)
			}
		})
	}

	// Unsupported PCRE syntax returns regexengine.ErrUnsupportedFeature cleanly.
	for _, pattern := range []string{`a\K`, `(?R)`, `a++`} {
		t.Run("unsupported_pcre_"+pattern, func(t *testing.T) {
			found, err := Find(context.Background(), root, pattern, document.SearchOptions{Regex: true}, Options{})
			if !errors.Is(err, regexengine.ErrUnsupportedFeature) || len(found.Matches) != 0 || found.FilesSearched != 0 {
				t.Fatalf("Find(%q) = %+v, %v; want ErrUnsupportedFeature", pattern, found, err)
			}
			plan, err := PreviewReplace(context.Background(), root, pattern, "x", document.SearchOptions{Regex: true}, Options{})
			if plan != nil || !errors.Is(err, regexengine.ErrUnsupportedFeature) {
				t.Fatalf("PreviewReplace(%q) = %+v, %v; want ErrUnsupportedFeature", pattern, plan, err)
			}
		})
	}

	// Open documents retain the document engine's PCRE support.
	doc := document.New("test")
	doc.Editor.Insert("aaa")
	if found, err := FindDocument(doc, `(?=a)a`, document.SearchOptions{Regex: true}, 10); err != nil || len(found.Matches) != 3 {
		t.Fatalf("FindDocument = %+v, %v", found, err)
	}
}
