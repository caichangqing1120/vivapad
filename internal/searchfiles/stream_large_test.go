package searchfiles

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"vivapad/internal/document"
)

func TestFindStreamsLargeFilesWithoutSkippingWhenEnabled(t *testing.T) {
	root := t.TempDir()
	smallPath := filepath.Join(root, "small.log")
	largePath := filepath.Join(root, "giant.log")
	binPath := filepath.Join(root, "binary.log")

	writeTestFile(t, smallPath, []byte("2026-12-06 INFO trace_id=req-7788 start\n"))
	largeBody := strings.Repeat("2026-12-06 INFO heartbeat ok\n", 120) +
		"2026-12-06 ERROR trace_id=req-7788 upstream timeout\n" +
		strings.Repeat("2026-12-06 INFO trailing line\n", 40)
	writeTestFile(t, largePath, []byte(largeBody))
	writeTestFile(t, binPath, append([]byte("trace_id=req-7788\x00"), make([]byte, 512)...))

	skippedRes, err := Find(context.Background(), root, "req-7788", document.SearchOptions{}, Options{
		Pattern:      "*.log",
		Recursive:    true,
		MaxFileBytes: 256,
		MaxMatches:   20,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(skippedRes.Matches) != 1 || skippedRes.FilesSkipped != 2 {
		t.Fatalf("expected 1 match and 2 skipped without StreamLargeFiles, got %+v", skippedRes)
	}

	streamRes, err := Find(context.Background(), root, "req-7788", document.SearchOptions{}, Options{
		Pattern:          "*.log",
		Recursive:        true,
		MaxFileBytes:     256,
		StreamLargeFiles: true,
		MaxMatches:       20,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(streamRes.Matches) != 2 || streamRes.FilesSearched != 2 || streamRes.FilesSkipped != 1 {
		t.Fatalf("expected 2 matches (small + streamed giant) and 1 binary skipped, got %+v", streamRes)
	}
	foundLarge := false
	for _, m := range streamRes.Matches {
		if filepath.Base(m.Path) == "giant.log" {
			foundLarge = true
			if !m.LargeMatch || m.Line != 121 || !strings.Contains(m.Preview, "upstream timeout") {
				t.Fatalf("unexpected streamed large match metadata: %+v", m)
			}
		}
	}
	if !foundLarge {
		t.Fatal("missing match from giant.log")
	}
}

func TestFindLargeDocumentSupportsLiteralRegexAndLinePCRE(t *testing.T) {
	oldThr := document.LargeFileThreshold
	document.LargeFileThreshold = 128
	t.Cleanup(func() { document.LargeFileThreshold = oldThr })

	path := filepath.Join(t.TempDir(), "pod.log")
	content := strings.Repeat("2026-12-06 INFO normal line\n", 10) +
		"2026-12-06 ERROR trace=abc-999 status=502\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	doc, err := document.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	if doc.LargeFile() == nil {
		t.Fatal("expected doc to open as LargeFile")
	}

	res, err := FindLargeDocument(context.Background(), doc, "abc-999", document.SearchOptions{}, 100)
	if err != nil || len(res.Matches) != 1 || res.Matches[0].Line != 11 {
		t.Fatalf("literal FindLargeDocument = %+v, err=%v", res, err)
	}

	pcreRes, err := FindLargeDocument(context.Background(), doc, `(?<=trace=)abc-\d+`, document.SearchOptions{Regex: true}, 100)
	if err != nil || len(pcreRes.Matches) != 1 || pcreRes.Matches[0].Line != 11 {
		t.Fatalf("line-PCRE FindLargeDocument = %+v, err=%v", pcreRes, err)
	}
}

func TestFindStreamsLargeDiskFileLineScopedPCREAndSkipsMultilinePCRE(t *testing.T) {
	root := t.TempDir()
	largePath := filepath.Join(root, "giant.log")

	largeBody := strings.Repeat("padding info heartbeat ok line\n", 40) +
		"target foobar ok\nfoo\nbar\n" +
		strings.Repeat("trailing info line\n", 20)
	writeTestFile(t, largePath, []byte(largeBody))

	// Line-scoped PCRE lookahead works directly on streamed disk files via SearchLinePCREReaderAt.
	matches, truncated, skipped, err := streamFindDiskFile(context.Background(), largePath, `foo(?=bar)`, document.SearchOptions{Regex: true}, 50)
	if err != nil {
		t.Fatalf("line-scoped PCRE streamFindDiskFile failed: %v", err)
	}
	if skipped || truncated || len(matches) != 1 || matches[0].Line != 41 {
		t.Fatalf("expected 1 match on line 41 (skipped=%t truncated=%t), got %+v", skipped, truncated, matches)
	}

	// Multiline PCRE gracefully reports skipped=true instead of returning an RE2 syntax error.
	multiMatches, _, multiSkipped, err := streamFindDiskFile(context.Background(), largePath, `foo\n(?=bar)`, document.SearchOptions{Regex: true}, 50)
	if err != nil {
		t.Fatalf("multiline PCRE streamFindDiskFile returned error instead of skip: %v", err)
	}
	if !multiSkipped || len(multiMatches) != 0 {
		t.Fatalf("expected skipped=true and 0 matches for multiline PCRE, got skipped=%t matches=%+v", multiSkipped, multiMatches)
	}
}

func TestFindSourcePageCountsFilteredMatchesAndPreservesPositions(t *testing.T) {
	src := document.SearchSource{Text: strings.Repeat("猫 cat cats cat\n", 2500)}
	for _, query := range []string{"cat", "c[a]t", "cat(?= |\\n)"} {
		opts := document.SearchOptions{WholeWord: true, Regex: query != "cat"}
		for _, skip := range []int{0, 4096, 5000} {
			hits, total, err := FindSourcePage(t.Context(), src, query, opts, skip, 2)
			if err != nil || total != 5000 || len(hits) != min(2, 5000-skip) {
				t.Fatalf("%q skip=%d count=%d rows=%d err=%v", query, skip, total, len(hits), err)
			}
			if skip < 5000 && (hits[0].Line != skip/2+1 || hits[1].Column != 12 || hits[0].Text != "cat") {
				t.Fatalf("wrong offsets for %q skip=%d", query, skip)
			}
		}
	}
}

func TestFindLargePageAnchorParity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "anchors.log")
	const body = "hit\r\nhit\r\nhit"
	writeTestFile(t, path, []byte(body))
	doc, err := document.OpenLarge(path)
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	for _, pattern := range []string{"^hit$", "hit$", "^hit", "(?-m)^hit", `\Ahit`, `hit\z`} {
		opts := document.SearchOptions{Regex: true}
		file := doc.LargeFile()
		p := file.Progress()
		all, err := FindLargeSource(t.Context(), path, doc.Encoding(), file, nil, p.Size, p.Revision, pattern, opts, 10)
		if err != nil {
			t.Fatal(err)
		}
		for skip := 0; skip <= len(all.Matches); skip++ {
			page, total, err := FindLargePage(t.Context(), file, path, doc.Encoding(), file, nil, p.Size, p.Revision, pattern, opts, skip, 1)
			if err != nil || total != len(all.Matches) || len(page) != min(1, total-skip) || (len(page) > 0 && page[0].LargeOffset != all.Matches[skip].LargeOffset) {
				t.Fatalf("pattern=%q skip=%d total=%d want=%d page=%v err=%v", pattern, skip, total, len(all.Matches), page, err)
			}
		}
	}
}
