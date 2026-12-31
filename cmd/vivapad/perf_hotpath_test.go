package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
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

func TestPerfHotpathLightweightCJKUsesGridWithoutLigatures(t *testing.T) {
	state, _ := startDriver(t)
	state.fontLigatures = false
	oldThreshold := document.LightweightThreshold
	document.LightweightThreshold = 1024
	t.Cleanup(func() { document.LightweightThreshold = oldThreshold })
	path := filepath.Join(t.TempDir(), "cjk-grid.txt")
	if err := os.WriteFile(path, []byte(strings.Repeat("中文自动换行文档末尾编辑，确保稳定的网格布局。\n", 80)), 0o600); err != nil {
		t.Fatal(err)
	}
	if !state.openDocumentPaths([]string{path}) {
		t.Fatalf("openDocumentPaths failed: %s", state.notice)
	}
	doc := state.space.Current()
	if !doc.Lightweight() {
		t.Fatal("fixture must be lightweight")
	}
	value := state.cachedDocText(doc)
	if !lightweightGridSafe(value) {
		t.Fatal("CJK fixture was classified as unsafe for the grid")
	}
	if state.shouldUseShapedEditor(doc, value) {
		t.Fatal("lightweight CJK without ligatures should use the grid path")
	}
}

func TestPerfHotpathMultilineHighlightPreservedUpToLightweightThreshold(t *testing.T) {
	state, _ := startDriver(t)

	// 1.5 MiB regular in-memory Go document (> 1 MiB, < 16 MiB LightweightThreshold)
	// must keep stateful MultilineHighlighter rather than stateless AsyncLineHighlighter.
	var src strings.Builder
	src.Grow(1600 << 10)
	src.WriteString("package bigdemo\n// header single line comment\n/*\nmultiline block comment interior line\n*/\nvar raw = `first raw line\nsecond raw string line`\n")
	paddingLine := "func helperFunc(x int) int { return x + 42 }\n"
	for src.Len() < 1536<<10 {
		src.WriteString(paddingLine)
	}
	doc := state.space.NewDocument()
	doc.Name = "big.go"
	state.languages[doc] = ".go"
	doc.Editor.Insert(src.String())
	if doc.Lightweight() {
		t.Fatal("1.5 MiB regular document must not be marked Lightweight")
	}

	canvas := &gfx.Canvas{}
	state.paintPane(canvas, gfx.Rect{Width: 1000, Height: 700}, 0, doc)

	if state.asyncHighlighters[doc] != nil {
		t.Fatal("1.5 MiB regular document (< 16 MiB) must not switch to stateless AsyncLineHighlighter")
	}
	hl := state.lineHighlighters[doc]
	if hl == nil {
		t.Fatal("expected stateful LineHighlighter (MultilineHighlighter) for 1.5 MiB Go document")
	}
	lineFn := hl.ForText(state.cachedDocText(doc))
	singleCommentRuns := lineFn(".go", 1, "// header single line comment", nil)
	multiCommentRuns := lineFn(".go", 3, "multiline block comment interior line", nil)
	if len(singleCommentRuns) == 0 || len(multiCommentRuns) == 0 {
		t.Fatalf("expected comment runs on single (%+v) and multiline (%+v) lines", singleCommentRuns, multiCommentRuns)
	}
	if multiCommentRuns[0].Color != singleCommentRuns[0].Color {
		t.Fatalf("multiline comment interior token color %+v != comment color %+v", multiCommentRuns, singleCommentRuns)
	}

	// Lightweight document (>= LightweightThreshold) switches to AsyncLineHighlighter.
	oldThreshold := document.LightweightThreshold
	document.LightweightThreshold = 1024
	t.Cleanup(func() { document.LightweightThreshold = oldThreshold })
	lightPath := filepath.Join(t.TempDir(), "lightweight.go")
	if err := os.WriteFile(lightPath, []byte(strings.Repeat(paddingLine, 60)), 0o600); err != nil {
		t.Fatal(err)
	}
	if !state.openDocumentPaths([]string{lightPath}) {
		t.Fatalf("openDocumentPaths failed: %s", state.notice)
	}
	lightDoc := state.space.Current()
	if !lightDoc.Lightweight() {
		t.Fatal("expected lightDoc to open in Lightweight mode")
	}
	canvas.Reset()
	state.paintPane(canvas, gfx.Rect{Width: 1000, Height: 700}, 0, lightDoc)
	if state.asyncHighlighters[lightDoc] == nil || state.lineHighlighters[lightDoc] != nil {
		t.Fatalf("Lightweight document should use AsyncLineHighlighter (async=%v, line=%v)",
			state.asyncHighlighters[lightDoc], state.lineHighlighters[lightDoc])
	}
}

func TestPerfHotpathLightweightDocumentsSkipExpensiveIndentMeasurement(t *testing.T) {
	state, driver := startDriver(t)
	state.showIndentGuides = true
	oldThreshold := document.LightweightThreshold
	document.LightweightThreshold = 1024
	t.Cleanup(func() { document.LightweightThreshold = oldThreshold })
	path := filepath.Join(t.TempDir(), "lightweight-indent.txt")
	if err := os.WriteFile(path, []byte(strings.Repeat("    value = 1\n", 200)), 0o600); err != nil {
		t.Fatal(err)
	}
	if !state.openDocumentPaths([]string{path}) {
		t.Fatalf("openDocumentPaths failed: %s", state.notice)
	}
	doc := state.space.Current()
	if !doc.Lightweight() {
		t.Fatal("fixture must be lightweight")
	}
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.showIndentGuides != true {
		t.Fatal("lightweight paint changed the user preference")
	}
}

func TestPerfHotpathStickyScrollCache(t *testing.T) {
	state, _ := startDriver(t)
	var b strings.Builder
	b.WriteString("package demo\r\nfunc handle(req string) {\r\n")
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&b, "\tv%d := %d\r\n", i, i)
	}
	b.WriteString("}\r\n")
	doc := state.space.NewDocument()
	doc.Editor.Insert(b.String())
	val := doc.Editor.String()

	// First call misses; subsequent frames with same (doc, revision, topLine) hit docSession cache.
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
	sh, sm, lh, lm := state.ensureDocSession(doc).stickyScroll.stats()
	if sh != 5 || sm != 1 || lh != 5 || lm != 1 {
		t.Fatalf("cache stats after repeated frames = (scopeHits=%d, scopeMisses=%d, lineHits=%d, lineMisses=%d)", sh, sm, lh, lm)
	}

	// Scrolling to another topLine misses scopes cache but still hits totalLines cache.
	_ = state.cachedStickyScopes(doc, ".go", val, 30)
	_ = state.cachedStickyTotalLines(doc, val)
	sh, sm, lh, lm = state.ensureDocSession(doc).stickyScroll.stats()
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
	sh, sm, lh, lm = state.ensureDocSession(doc).stickyScroll.stats()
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
	state, _ := startDriver(t)
	doc := state.space.NewDocument()
	doc.Editor.Insert(`{"alpha":1,"beta":2,"gamma":"hello world","delta":[1,2,3,4,5],"epsilon":{"nested":true,"ok":1}}`)
	val := doc.Editor.String()

	// Repeated detectSmartPill calls on the same (doc, revision) hit docSession cache.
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
	hits, misses, slow := state.ensureDocSession(doc).smartPill.stats()
	if hits != 6 || misses != 1 || slow != 1 {
		t.Fatalf("smartPill stats = (hits=%d, misses=%d, slow=%d), want (6, 1, 1)", hits, misses, slow)
	}

	// Dismissing the pill invalidates the cached result even without changing text revision.
	state.ensureDocSession(doc).dismissedSmartPill = "minified-json"
	if _, ok := state.detectSmartPill(doc, val); ok {
		t.Fatal("dismissed smart pill should not be returned from stale cache")
	}

	// Editing the document invalidates the cached result via revision change.
	state.ensureDocSession(doc).dismissedSmartPill = ""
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

	// 200 KiB single-line minified JSON (> 64 KiB) restores Format Smart Pill and caches result after 1 validation.
	json200KB := `{"status":200,"items":[{"id":1,"blob":"` + strings.Repeat("a", 200<<10) + `"}]}`
	hugeJSONDoc := state.space.NewDocument()
	hugeJSONDoc.Editor.Insert(json200KB)
	state.showInActivePane(hugeJSONDoc)
	spec, ok = state.detectSmartPill(hugeJSONDoc, hugeJSONDoc.Editor.String())
	if !ok || spec.kind != "minified-json" {
		t.Fatalf("200 KiB minified JSON detectSmartPill = (%+v, %t), want minified-json", spec, ok)
	}
	for i := 0; i < 5; i++ {
		if s, ok := state.detectSmartPill(hugeJSONDoc, hugeJSONDoc.Editor.String()); !ok || s.kind != "minified-json" {
			t.Fatalf("200 KiB minified JSON cached frame %d = (%+v, %t)", i, s, ok)
		}
	}
	if h, m, sl := state.ensureDocSession(hugeJSONDoc).smartPill.stats(); h != 5 || m != 1 || sl != 1 {
		t.Fatalf("200 KiB JSON cache stats = (hits=%d, misses=%d, slow=%d), want (5, 1, 1)", h, m, sl)
	}
	spec.cmd1(state, hugeJSONDoc)
	if !strings.Contains(hugeJSONDoc.Editor.String(), "\n  \"status\": 200") {
		t.Fatal("200 KiB minified JSON Format action did not pretty-print document")
	}

	// > 64 KiB escaped JSON (quoted & unquoted) and single-line minified XML also offer one-click Format pills.
	escaped200KB := `"{\"code\":200,\"data\":\"` + strings.Repeat("e", 180<<10) + `\"}"`
	escapedDoc := state.space.NewDocument()
	escapedDoc.Editor.Insert(escaped200KB)
	if s, ok := state.detectSmartPill(escapedDoc, escapedDoc.Editor.String()); !ok || s.kind != "escaped-json" {
		t.Fatalf("200 KiB quoted escaped JSON detectSmartPill = (%+v, %t), want escaped-json", s, ok)
	}

	xml200KB := `<response><meta code="200"/><payload>` + strings.Repeat("<item id=\"1\">ok</item>", 9500) + `</payload></response>`
	if len(xml200KB) <= 200<<10 {
		t.Fatalf("xml200KB fixture too small: %d", len(xml200KB))
	}
	xmlDoc := state.space.NewDocument()
	xmlDoc.Editor.Insert(xml200KB)
	if s, ok := state.detectSmartPill(xmlDoc, xmlDoc.Editor.String()); !ok || s.kind != "minified-xml" {
		t.Fatalf("200 KiB minified XML detectSmartPill = (%+v, %t), want minified-xml", s, ok)
	}

	// 2 MiB multi-line Go source file is rejected in O(1) structural pre-filter with 0 slow scans.
	var goBuf strings.Builder
	goBuf.Grow(2100 << 10)
	goBuf.WriteString("package main\n\nimport \"fmt\"\n\n")
	for i := 0; goBuf.Len() < 2<<20; i++ {
		fmt.Fprintf(&goBuf, "func worker%d() string { return fmt.Sprintf(\"{\\\"k\\\":%d}\") }\n", i, i)
	}
	goDoc := state.space.NewDocument()
	goDoc.Name = "service.go"
	state.languages[goDoc] = ".go"
	goDoc.Editor.Insert(goBuf.String())
	goText := goDoc.Editor.String()
	for i := 0; i < 4; i++ {
		if s, ok := state.detectSmartPill(goDoc, goText); ok {
			t.Fatalf("2 MiB multi-line Go file should not show smart pill, got %+v", s)
		}
	}
	if h, m, sl := state.ensureDocSession(goDoc).smartPill.stats(); h != 3 || m != 1 || sl != 0 {
		t.Fatalf("2 MiB multi-line Go file stats = (hits=%d, misses=%d, slowScans=%d), want (3, 1, 0)", h, m, sl)
	}

	// Oversized CSV (> 64 KiB) with newline in prefix still offers tabular smart pill without full scan.
	hugeCSVDoc := state.space.NewDocument()
	hugeCSVDoc.Editor.Insert(strings.Repeat("col1,col2,col3\n", 6000))
	state.languages[hugeCSVDoc] = ".csv"
	if spec, ok := state.detectSmartPill(hugeCSVDoc, hugeCSVDoc.Editor.String()); !ok || spec.kind != "csv" {
		t.Fatalf("huge CSV detectSmartPill = (%+v, %t), want csv", spec, ok)
	}
}

func TestPerfHotpathHeadlessE2EAndMultiSizeLayout(t *testing.T) {
	shotDir := os.Getenv("VIVAPAD_PERF_REVIEW_SHOTS")
	saveShot := func(session *headless.Session, name string) {
		t.Helper()
		if shotDir == "" {
			return
		}
		if err := os.MkdirAll(shotDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := session.Screenshot(filepath.Join(shotDir, name)); err != nil && !strings.Contains(err.Error(), "no offscreen renderer") {
			t.Fatalf("screenshot %s: %v", name, err)
		}
	}

	state := newModel()
	state.chineseUI = true
	state.stickyScroll = true
	state.command("Theme: Modern Dark")

	session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	driver := session.Driver()

	// Scene 1: 1.5 MiB Go document multiline block comment & raw string highlighting + Sticky Scroll.
	var src strings.Builder
	src.Grow(1560 << 10)
	src.WriteString("package bigservice\n\n/*\n * 1.5 MiB regular document multiline block comment\n * func insideCommentShouldStayCommentColor() {}\n */\nconst bannerSQL = `SELECT id, payload\nFROM events\nWHERE status = 'OK'`\n\nfunc ServeRequests() {\n")
	for i := 0; src.Len() < 1536<<10; i++ {
		fmt.Fprintf(&src, "\tstep%d := %d\n", i, i)
	}
	src.WriteString("}\n")
	goDoc := state.space.Current()
	goDoc.Name = "big_service.go"
	state.languages[goDoc] = ".go"
	goDoc.Editor.Insert(src.String())
	goDoc.Editor.MoveTo(0, false)

	for _, sz := range [][2]int{{1280, 800}, {960, 640}} {
		if err := session.Resize(sz[0], sz[1]); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			t.Fatalf("1.5 MiB multiline highlight layout at %vx%v: %+v", sz[0], sz[1], problems)
		}
	}
	saveShot(session, "01-1.5mb-multiline-highlight.png")

	// Scene 2: 200 KiB single-line minified JSON Smart Pill click-to-format E2E.
	jsonDoc := state.space.NewDocument()
	jsonDoc.Editor.Insert(`{"service":"gateway","ok":true,"code":200,"payload":"` + strings.Repeat("A", 200<<10) + `"}`)
	state.showInActivePane(jsonDoc)
	if err := session.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
		t.Fatalf("200 KiB JSON smart pill layout: %+v", problems)
	}
	saveShot(session, "02-200kb-minified-json-smart-pill.png")
	clickID(t, driver, smartPillAction1ID)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(jsonDoc.Editor.String(), "\n  \"service\": \"gateway\"") {
		t.Fatal("clicking Format pill on 200 KiB JSON did not format buffer")
	}

	// Scene 3: NDJSON Table View focus retention on csvTableFilterID across frames & typing.
	ndDoc := state.space.NewDocument()
	ndDoc.Name = "stream.ndjson"
	ndDoc.Editor.Insert("{\"id\":101,\"service\":\"auth\",\"ms\":12}\n{\"id\":102,\"service\":\"payment\",\"ms\":48}\n{\"id\":103,\"service\":\"search\",\"ms\":9}\n")
	state.showInActivePane(ndDoc)
	state.command(cmdIDNDJSONTable)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, csvTableFilterID)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("payment"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if got := session.Snapshot().Focused; got != csvTableFilterID {
		t.Fatalf("expected csvTableFilterID to retain focus after typing, got %v", got)
	}
	if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
		t.Fatalf("NDJSON table filtered layout: %+v", problems)
	}
	saveShot(session, "03-ndjson-table-filter-focus.png")
}
