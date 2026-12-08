package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"vivapad/internal/document"
)

func TestPerfHotpathShapedEditorThreshold(t *testing.T) {
	state, _ := startDriver(t)
	state.fontLigatures = true

	// Small ASCII document (< 256 KiB) keeps ShapedBidi enabled for ligatures.
	smallDoc := state.space.NewDocument()
	smallDoc.Editor.Insert("func small(a, b int) bool { return a != b && a >= b }\n")
	if !state.shouldUseShapedEditor(smallDoc, smallDoc.Editor.String()) {
		t.Fatal("small ASCII doc with fontLigatures=true should keep ShapedBidi enabled")
	}

	// Medium/large pure-ASCII document (>= 256 KiB) drops to fast non-ShapedBidi path.
	largeASCII := strings.Repeat("func fastPath(x int) int { return x + 1 }\n", 7000)
	if len(largeASCII) < plainASCIICacheThresholdBytes {
		t.Fatalf("test fixture too small: %d < %d", len(largeASCII), plainASCIICacheThresholdBytes)
	}
	largeDoc := state.space.NewDocument()
	largeDoc.Editor.Insert(largeASCII)
	if state.shouldUseShapedEditor(largeDoc, state.cachedDocText(largeDoc)) {
		t.Fatal("medium/large pure-ASCII doc (>= 256 KiB) should bypass ShapedBidi fast path")
	}

	// Single-edit ASCII insertion keeps fast path; inserting non-ASCII re-enables ShapedBidi.
	largeDoc.Editor.Insert("// plain ascii comment\n")
	if state.shouldUseShapedEditor(largeDoc, state.cachedDocText(largeDoc)) {
		t.Fatal("pure-ASCII edit on large doc should remain on non-ShapedBidi fast path")
	}
	largeDoc.Editor.Insert("// 中文注释\n")
	if !state.shouldUseShapedEditor(largeDoc, state.cachedDocText(largeDoc)) {
		t.Fatal("large doc containing non-ASCII text must re-enable ShapedBidi")
	}

	// RTL document always uses ShapedBidi even when large and pure ASCII.
	rtlDoc := state.space.NewDocument()
	rtlDoc.Editor.Insert(largeASCII)
	rtlDoc.RTL = true
	if !state.shouldUseShapedEditor(rtlDoc, state.cachedDocText(rtlDoc)) {
		t.Fatal("RTL document must always use ShapedBidi")
	}
}

func TestPerfHotpathStickyScrollCache(t *testing.T) {
	t.Cleanup(stickyScrollCache.reset)

	state, _ := startDriver(t)
	stickyScrollCache.reset()
	var b strings.Builder
	b.WriteString("package demo\r\nfunc handle(req string) {\r\n")
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&b, "\tv%d := %d\r\n", i, i)
	}
	b.WriteString("}\r\n")
	doc := state.space.NewDocument()
	doc.Editor.Insert(b.String())
	val := doc.Editor.String()

	// First call misses; subsequent frames with same (doc, revision, topLine) hit cache.
	s1 := state.cachedStickyScopes(doc, ".go", val, 20)
	if len(s1) != 1 || s1[0].line != 2 || !strings.Contains(s1[0].label, "func handle") {
		t.Fatalf("unexpected sticky scopes: %+v", s1)
	}
	n1 := state.cachedStickyTotalLines(doc, val)
	if n1 != strings.Count(val, "\n")+1 {
		t.Fatalf("cachedStickyTotalLines = %d, want %d", n1, strings.Count(val, "\n")+1)
	}

	for i := 0; i < 5; i++ {
		s := state.cachedStickyScopes(doc, ".go", val, 20)
		if len(s) != 1 || s[0].line != 2 {
			t.Fatalf("cached scopes mismatch on frame %d: %+v", i, s)
		}
		if n := state.cachedStickyTotalLines(doc, val); n != n1 {
			t.Fatalf("cached totalLines mismatch on frame %d: got %d want %d", i, n, n1)
		}
	}
	sh, sm, lh, lm := stickyScrollCache.stats()
	if sh != 5 || sm != 1 || lh != 5 || lm != 1 {
		t.Fatalf("cache stats after repeated frames = (scopeHits=%d, scopeMisses=%d, lineHits=%d, lineMisses=%d)", sh, sm, lh, lm)
	}

	// Scrolling to another topLine misses scopes cache but still hits totalLines cache.
	_ = state.cachedStickyScopes(doc, ".go", val, 30)
	_ = state.cachedStickyTotalLines(doc, val)
	sh, sm, lh, lm = stickyScrollCache.stats()
	if sm != 2 || lm != 1 || lh != 6 {
		t.Fatalf("cache stats after scroll = (scopeHits=%d, scopeMisses=%d, lineHits=%d, lineMisses=%d)", sh, sm, lh, lm)
	}

	// Editing the document advances revision and invalidates both caches.
	doc.Editor.Insert("\n// extra line\n")
	val2 := doc.Editor.String()
	n2 := state.cachedStickyTotalLines(doc, val2)
	if n2 != n1+2 {
		t.Fatalf("totalLines after edit = %d, want %d", n2, n1+2)
	}
	_ = state.cachedStickyScopes(doc, ".go", val2, 30)
	sh, sm, lh, lm = stickyScrollCache.stats()
	if sm != 3 || lm != 2 {
		t.Fatalf("cache stats after edit = (scopeHits=%d, scopeMisses=%d, lineHits=%d, lineMisses=%d)", sh, sm, lh, lm)
	}

	// Verify CRLF streaming scan produces identical results to LF.
	crlfScopes := stickyScopesAtLine(".go", b.String(), 20)
	if len(crlfScopes) != 1 || crlfScopes[0].line != 2 || crlfScopes[0].label != "func handle(req string)" {
		t.Fatalf("CRLF stickyScopesAtLine = %+v", crlfScopes)
	}
}

func TestPerfHotpathSmartBarCacheAndPrefixBound(t *testing.T) {
	t.Cleanup(smartPillCache.reset)

	state, _ := startDriver(t)
	smartPillCache.reset()
	doc := state.space.NewDocument()
	doc.Editor.Insert(`{"alpha":1,"beta":2,"gamma":"hello world","delta":[1,2,3,4,5],"epsilon":{"nested":true,"ok":1}}`)
	val := doc.Editor.String()

	// Repeated detectSmartPill calls on the same (doc, revision) hit cache.
	spec, ok := state.detectSmartPill(doc, val)
	if !ok || spec.kind != "minified-json" {
		t.Fatalf("initial detectSmartPill = (%+v, %t), want minified-json", spec, ok)
	}
	for i := 0; i < 6; i++ {
		s, ok := state.detectSmartPill(doc, val)
		if !ok || s.kind != "minified-json" {
			t.Fatalf("cached detectSmartPill[%d] = (%+v, %t)", i, s, ok)
		}
	}
	hits, misses := smartPillCache.stats()
	if hits != 6 || misses != 1 {
		t.Fatalf("smartPillCache stats = (hits=%d, misses=%d), want (6, 1)", hits, misses)
	}

	// Dismissing the pill invalidates the cached result even without changing text revision.
	if state.dismissedSmartPill == nil {
		state.dismissedSmartPill = make(map[*document.Document]string)
	}
	state.dismissedSmartPill[doc] = "minified-json"
	if _, ok := state.detectSmartPill(doc, val); ok {
		t.Fatal("dismissed smart pill should not be returned from stale cache")
	}

	// Editing the document invalidates the cached result via revision change.
	delete(state.dismissedSmartPill, doc)
	doc.Editor.MoveTo(1, false)
	doc.Editor.Insert("\n")
	if _, ok := state.detectSmartPill(doc, doc.Editor.String()); ok {
		t.Fatal("multi-line JSON after edit should invalidate minified-json cache")
	}

	// Prefix boundary safety: multi-byte UTF-8 rune spanning smartPillScanLimit must not split into U+FFFD.
	boundaryStr := strings.Repeat("a", smartPillScanLimit-1) + "中" + "tail"
	prefix := smartPillPrefix(boundaryStr, smartPillScanLimit)
	if !utf8.ValidString(prefix) || strings.ContainsRune(prefix, '\ufffd') {
		t.Fatalf("smartPillPrefix split UTF-8 rune across limit: valid=%t len=%d", utf8.ValidString(prefix), len(prefix))
	}

	// Large (> 64 KiB) clean UTF-8 file with replacement rune only beyond 64 KiB must not scan full file.
	gbkLatePath := filepath.Join(t.TempDir(), "late-fffd.txt")
	lateContent := strings.Repeat("plain ascii line 1234567890\n", 3000) + "\ufffd\ufffd"
	if len(lateContent) <= smartPillScanLimit {
		t.Fatalf("lateContent too small: %d", len(lateContent))
	}
	if err := os.WriteFile(gbkLatePath, []byte(lateContent), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := state.space.Open(gbkLatePath); err != nil {
		t.Fatal(err)
	}
	lateDoc := state.space.Current()
	if spec, ok := state.detectSmartPill(lateDoc, lateDoc.Editor.String()); ok && spec.kind == "possible-gbk" {
		t.Fatalf("expected prefix-bounded GBK scan to skip replacement rune beyond %d bytes", smartPillScanLimit)
	}

	// Oversized single-line JSON (> 64 KiB) skips expensive full-file json.Valid scan.
	hugeJSON := `{"payload":"` + strings.Repeat("x", smartPillScanLimit+1024) + `"}`
	hugeJSONDoc := state.space.NewDocument()
	hugeJSONDoc.Editor.Insert(hugeJSON)
	state.languages[hugeJSONDoc] = ".json"
	if spec, ok := state.detectSmartPill(hugeJSONDoc, hugeJSONDoc.Editor.String()); ok && spec.kind == "minified-json" {
		t.Fatalf("expected oversized single-line JSON (> %d bytes) to skip full json.Valid scan", smartPillScanLimit)
	}

	// Oversized CSV (> 64 KiB) with newline in prefix still offers tabular smart pill without full scan.
	hugeCSVDoc := state.space.NewDocument()
	hugeCSVDoc.Editor.Insert(strings.Repeat("col1,col2,col3\n", 6000))
	state.languages[hugeCSVDoc] = ".csv"
	if spec, ok := state.detectSmartPill(hugeCSVDoc, hugeCSVDoc.Editor.String()); !ok || spec.kind != "csv" {
		t.Fatalf("huge CSV detectSmartPill = (%+v, %t), want csv", spec, ok)
	}
}
