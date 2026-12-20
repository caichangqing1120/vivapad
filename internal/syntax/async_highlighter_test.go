package syntax

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/text"
)

func TestAsyncLineHighlighterConcurrentRevisionsNoDataRace(t *testing.T) {
	var shared Highlighter
	h1 := NewAsyncLineHighlighter(".go", &shared, func() {})
	h2 := NewAsyncLineHighlighter(".json", &shared, func() {})
	defer h1.Close()
	defer h2.Close()

	goSrc := strings.Repeat("package main\nfunc work(x int) int { return x + 1 }\n", 80)
	jsonSrc := strings.Repeat("{\"status\": 200, \"ok\": true}\n", 80)

	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		var buf []components.CodeEditorRun
		for rev := uint64(1); rev <= 40; rev++ {
			h1.Update(".go", rev, goSrc)
			buf = h1.HighlightLine(".go", int(rev%60), "func work(x int) int { return x + 1 }", buf[:0])
		}
	}()
	go func() {
		defer wg.Done()
		var buf []components.CodeEditorRun
		for rev := uint64(1); rev <= 40; rev++ {
			h2.Update(".json", rev, jsonSrc)
			buf = h2.HighlightLine(".json", int(rev%60), "{\"status\": 200, \"ok\": true}", buf[:0])
		}
	}()
	go func() {
		defer wg.Done()
		var buf []components.CodeEditorRun
		for i := 0; i < 40; i++ {
			buf = shared.Highlight(".go", "func main() {}", buf[:0])
		}
	}()
	wg.Wait()
}

func TestAsyncLineHighlighterReusesCheckpointsAndResetsOnRevisionChange(t *testing.T) {
	var shared Highlighter
	readyCh := make(chan struct{}, 16)
	h := NewAsyncLineHighlighter(".go", &shared, func() {
		select {
		case readyCh <- struct{}{}:
		default:
		}
	})
	defer h.Close()

	const totalLines = 6500
	var b strings.Builder
	lineOffsets := make([]int, totalLines)
	lines := make([]string, totalLines)
	for i := 0; i < totalLines; i++ {
		lineOffsets[i] = b.Len()
		line := fmt.Sprintf("func fn%04d(v int) int { return v + %d }", i, i)
		lines[i] = line
		b.WriteString(line)
		b.WriteByte('\n')
	}
	src := b.String()
	h.Update(".go", 1, src)

	waitReady := func(step string) {
		t.Helper()
		select {
		case <-readyCh:
		case <-time.After(10 * time.Second):
			t.Fatalf("timed out waiting for async highlight at %s", step)
		}
	}

	// First scan targeting line 4500 starts from byte 0 and builds checkpoints {0, 2000, 4000}.
	_ = h.HighlightLine(".go", 4500, lines[4500], nil)
	waitReady("initial line 4500")
	if startLine, startOffset := h.LastScanStart(); startLine != 0 || startOffset != 0 {
		t.Fatalf("initial scan start = (%d, %d), want (0, 0)", startLine, startOffset)
	}
	if count := h.CheckpointCount(); count < 3 {
		t.Fatalf("CheckpointCount after line 4500 = %d, want >= 3", count)
	}
	got4500 := h.HighlightLine(".go", 4500, lines[4500], nil)
	want4500 := shared.Highlight(".go", lines[4500], nil)
	if len(got4500) == 0 || !slices.Equal(got4500, want4500) {
		t.Fatalf("line 4500 runs = %+v, want %+v", got4500, want4500)
	}

	// Scroll to line 4750 (outside initial windowEnd=4660): must resume from checkpoint 4000, not byte 0.
	_ = h.HighlightLine(".go", 4750, lines[4750], nil)
	waitReady("scroll line 4750")
	if startLine, startOffset := h.LastScanStart(); startLine != 4000 || startOffset != lineOffsets[4000] {
		t.Fatalf("scroll 4750 scan start = (%d, %d), want (4000, %d)", startLine, startOffset, lineOffsets[4000])
	}
	got4750 := h.HighlightLine(".go", 4750, lines[4750], nil)
	want4750 := shared.Highlight(".go", lines[4750], nil)
	if len(got4750) == 0 || !slices.Equal(got4750, want4750) {
		t.Fatalf("line 4750 runs = %+v, want %+v", got4750, want4750)
	}

	// Scroll further to line 6200 (builds checkpoint 6000), then line 6400 must resume from 6000.
	_ = h.HighlightLine(".go", 6200, lines[6200], nil)
	waitReady("scroll line 6200")
	if startLine, startOffset := h.LastScanStart(); startLine != 4000 || startOffset != lineOffsets[4000] {
		t.Fatalf("scroll 6200 scan start = (%d, %d), want (4000, %d)", startLine, startOffset, lineOffsets[4000])
	}
	_ = h.HighlightLine(".go", 6400, lines[6400], nil)
	waitReady("scroll line 6400")
	if startLine, startOffset := h.LastScanStart(); startLine != 6000 || startOffset != lineOffsets[6000] {
		t.Fatalf("scroll 6400 scan start = (%d, %d), want (6000, %d)", startLine, startOffset, lineOffsets[6000])
	}
	got6400 := h.HighlightLine(".go", 6400, lines[6400], nil)
	want6400 := shared.Highlight(".go", lines[6400], nil)
	if len(got6400) == 0 || !slices.Equal(got6400, want6400) {
		t.Fatalf("line 6400 runs = %+v, want %+v", got6400, want6400)
	}

	// Revision change must clear saved checkpoints and restart from byte 0.
	modifiedSrc := "// edited header\n" + src
	h.Update(".go", 2, modifiedSrc)
	if count := h.CheckpointCount(); count != 1 {
		t.Fatalf("CheckpointCount after revision update = %d, want 1", count)
	}
	_ = h.HighlightLine(".go", 4501, lines[4500], nil)
	waitReady("after revision update")
	if startLine, startOffset := h.LastScanStart(); startLine != 0 || startOffset != 0 {
		t.Fatalf("post-revision scan start = (%d, %d), want (0, 0)", startLine, startOffset)
	}
}

func TestAsyncLineHighlighterFoldAllDisjointLinesRelayAndNoPingPong(t *testing.T) {
	var shared Highlighter
	readyCh := make(chan struct{}, 32)
	var readyMu sync.Mutex
	readyCalls := 0
	var h *AsyncLineHighlighter

	const totalLines = 12000
	var b strings.Builder
	lines := make([]string, totalLines)
	for i := 0; i < totalLines; i++ {
		line := fmt.Sprintf("func folded%05d(x int) int { return x * %d }", i, i+1)
		lines[i] = line
		b.WriteString(line)
		b.WriteByte('\n')
	}
	src := b.String()

	visibleLines := []int{10, 1000, 3000}

	// Simulate UI invalidation callback: whenever onReady fires, the UI repaints all 3
	// Fold-All visible header lines (10, 1000, 3000) in one paint pass.
	h = NewAsyncLineHighlighter(".go", &shared, func() {
		readyMu.Lock()
		readyCalls++
		readyMu.Unlock()
		for _, ln := range visibleLines {
			_ = h.HighlightLine(".go", ln, lines[ln], nil)
		}
		select {
		case readyCh <- struct{}{}:
		default:
		}
	})
	defer h.Close()
	h.Update(".go", 1, src)

	// Initial paint frame requests disjoint folded header lines 10, 1000, and 3000.
	for _, ln := range visibleLines {
		_ = h.HighlightLine(".go", ln, lines[ln], nil)
	}

	select {
	case <-readyCh:
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for async relay scan")
	}

	// Wait until any follow-up relay (if line 10 finished before 1000/3000 were queued) settles.
	deadline := time.Now().Add(2 * time.Second)
	for {
		h.mu.Lock()
		busy := h.scanning
		h.mu.Unlock()
		if !busy {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("worker remained busy instead of going idle")
		}
		time.Sleep(5 * time.Millisecond)
	}

	// Verify all three disjoint lines hit cache simultaneously with exact runs.
	for _, ln := range visibleLines {
		got := h.HighlightLine(".go", ln, lines[ln], nil)
		want := shared.Highlight(".go", lines[ln], nil)
		if len(got) == 0 || !slices.Equal(got, want) {
			t.Fatalf("line %d missed cache or mismatched runs: got=%+v want=%+v", ln, got, want)
		}
	}

	// Verify worker stays completely stationary (no redraw ping-pong loop).
	readyMu.Lock()
	settledCalls := readyCalls
	readyMu.Unlock()
	if settledCalls > 2 {
		t.Fatalf("expected merged relay onReady calls <= 2, got %d", settledCalls)
	}
	time.Sleep(50 * time.Millisecond)
	readyMu.Lock()
	afterIdleCalls := readyCalls
	readyMu.Unlock()
	h.mu.Lock()
	stillScanning := h.scanning
	h.mu.Unlock()
	if afterIdleCalls != settledCalls || stillScanning {
		t.Fatalf("worker entered redraw loop: settled=%d afterIdle=%d scanning=%v", settledCalls, afterIdleCalls, stillScanning)
	}

	// Also verify local LRU eviction above asyncMaxCachedLines preserves recently hit lines 10/1000/3000.
	for target := 4000; target <= 11500; target += 250 {
		_ = h.HighlightLine(".go", target, lines[target], nil)
		select {
		case <-readyCh:
		case <-time.After(10 * time.Second):
			t.Fatalf("timed out populating cache at line %d", target)
		}
		// Touch visible lines as a real viewport paint does.
		for _, ln := range visibleLines {
			if got := h.HighlightLine(".go", ln, lines[ln], nil); len(got) == 0 {
				t.Fatalf("local eviction wiped active visible line %d after scanning %d", ln, target)
			}
		}
	}
	h.mu.Lock()
	cachedCount := len(h.lineCache)
	busyAfterEvict := h.scanning
	h.mu.Unlock()
	if cachedCount > asyncMaxCachedLines || cachedCount < asyncMaxCachedLines/2 || busyAfterEvict {
		t.Fatalf("unexpected cache state after local eviction: count=%d max=%d scanning=%v", cachedCount, asyncMaxCachedLines, busyAfterEvict)
	}
}

func buildHighlightFixture(t *testing.T, count int) (string, []string, []int) {
	t.Helper()
	var b strings.Builder
	lines := make([]string, count)
	runeOffsets := make([]int, count)
	runePos := 0
	for i := 0; i < count; i++ {
		line := fmt.Sprintf("func fn%04d(v int) int { return v + %d }", i, i)
		lines[i] = line
		runeOffsets[i] = runePos
		b.WriteString(line)
		b.WriteByte('\n')
		runePos += len([]rune(line)) + 1
	}
	return b.String(), lines, runeOffsets
}

func buildTSFixture(count int) (string, []string, []int) {
	var b strings.Builder
	lines := make([]string, count)
	runeOffsets := make([]int, count)
	runePos := 0
	for i := 0; i < count; i++ {
		line := fmt.Sprintf("const value%04d = compute(%d);", i, i)
		lines[i] = line
		runeOffsets[i] = runePos
		b.WriteString(line)
		b.WriteByte('\n')
		runePos += len([]rune(line)) + 1
	}
	return b.String(), lines, runeOffsets
}

// referenceHighlight paints one line with the same stateful semantics the
// non-async registry uses, so state-convergence tests compare against the true
// lexical output for the whole document.
func referenceHighlight(mode, value string, line int) []components.CodeEditorRun {
	var shared Highlighter
	texts := strings.Split(value, "\n")
	if line < 0 || line >= len(texts) {
		return nil
	}
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case ".go":
		h := NewGoHighlighter(&shared)
		return h.ForText(value)(mode, line, texts[line], nil)
	case ".json5", ".jsonc":
		h := NewJSON5Highlighter(&shared)
		return h.ForText(value)(mode, line, texts[line], nil)
	}
	if SupportsMultilineContext(mode) {
		h := NewMultilineHighlighter(mode, &shared)
		return h.ForText(value)(mode, line, texts[line], nil)
	}
	return shared.Highlight(mode, texts[line], nil)
}

func waitAsyncIdle(t *testing.T, h *AsyncLineHighlighter) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		h.mu.Lock()
		busy := h.scanning
		h.mu.Unlock()
		if !busy {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("async highlighter stayed busy")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestAsyncUpdateWithEditorKeepsPrefixOnInlineTyping(t *testing.T) {
	var shared Highlighter
	ready := make(chan struct{}, 32)
	h := NewAsyncLineHighlighter(".go", &shared, func() {
		select {
		case ready <- struct{}{}:
		default:
		}
	})
	defer h.Close()

	src, lines, runeOffsets := buildHighlightFixture(t, 6500)
	editor := text.NewEditor(src)
	h.UpdateWithEditor(".go", editor, src)
	_ = h.HighlightLine(".go", 4500, lines[4500], nil)
	<-ready
	waitAsyncIdle(t, h)
	before := h.CheckpointCount()
	if before < 3 {
		t.Fatalf("checkpoints before edit = %d, want >= 3", before)
	}
	if got := h.HighlightLine(".go", 4500, lines[4500], nil); len(got) == 0 {
		t.Fatal("line 4500 was not cached before edit")
	}

	// Type one ASCII byte inside line 4000: no newline, so only that line changes.
	editor.MoveTo(runeOffsets[4000]+4, false)
	editor.Insert("X")
	editor.BreakUndoGroup()
	edited := editor.String()
	h.UpdateWithEditor(".go", editor, edited)

	if got := h.CheckpointCount(); got < before {
		t.Fatalf("inline typing dropped checkpoints: %d -> %d", before, got)
	}
	// Line 4500 is unchanged and must still be served from cache immediately.
	if got := h.HighlightLine(".go", 4500, lines[4500], nil); len(got) == 0 {
		t.Fatal("unchanged suffix line 4500 lost its cache after inline typing")
	}
	// The edited line must be recomputed and match a fresh highlighter.
	editedLine := strings.Split(edited, "\n")[4000]
	_ = h.HighlightLine(".go", 4000, editedLine, nil)
	select {
	case <-ready:
	case <-time.After(10 * time.Second):
		t.Fatal("timed out rescanning edited line")
	}
	waitAsyncIdle(t, h)
	got := h.HighlightLine(".go", 4000, editedLine, nil)
	want := shared.Highlight(".go", editedLine, nil)
	if len(got) == 0 || !slices.Equal(got, want) {
		t.Fatalf("edited line runs = %+v, want %+v", got, want)
	}
	// Scrolling after the edit must resume from the surviving checkpoint at 4000.
	_ = h.HighlightLine(".go", 4750, strings.Split(edited, "\n")[4750], nil)
	select {
	case <-ready:
	case <-time.After(10 * time.Second):
		t.Fatal("timed out rescanning scroll target")
	}
	if startLine, _ := h.LastScanStart(); startLine != 4000 {
		t.Fatalf("post-edit scan start = %d, want retained checkpoint 4000", startLine)
	}
}

func TestAsyncUpdateWithEditorInvalidatesSuffixAfterNewline(t *testing.T) {
	var shared Highlighter
	ready := make(chan struct{}, 32)
	h := NewAsyncLineHighlighter(".go", &shared, func() {
		select {
		case ready <- struct{}{}:
		default:
		}
	})
	defer h.Close()

	src, lines, runeOffsets := buildHighlightFixture(t, 6500)
	editor := text.NewEditor(src)
	h.UpdateWithEditor(".go", editor, src)
	_ = h.HighlightLine(".go", 4500, lines[4500], nil)
	<-ready
	waitAsyncIdle(t, h)
	if got := h.HighlightLine(".go", 4500, lines[4500], nil); len(got) == 0 {
		t.Fatal("line 4500 not cached")
	}

	// Insert a newline at the start of line 4000: every later line shifts by one.
	editor.MoveTo(runeOffsets[4000], false)
	editor.Insert("\n")
	editor.BreakUndoGroup()
	edited := editor.String()
	editedLines := strings.Split(edited, "\n")
	h.UpdateWithEditor(".go", editor, edited)

	// Suffix caches referenced stale line indices; they must not be served.
	if got := h.HighlightLine(".go", 4500, editedLines[4500], nil); len(got) != 0 {
		t.Fatal("stale suffix cache survived a newline edit")
	}
	_ = h.HighlightLine(".go", 4501, editedLines[4501], nil)
	select {
	case <-ready:
	case <-time.After(10 * time.Second):
		t.Fatal("timed out rescanning after newline edit")
	}
	waitAsyncIdle(t, h)
	for _, line := range []int{4000, 4501} {
		got := h.HighlightLine(".go", line, editedLines[line], nil)
		want := shared.Highlight(".go", editedLines[line], nil)
		if len(want) > 0 && len(got) == 0 {
			t.Fatalf("line %d not cached after newline edit", line)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("line %d runs after newline edit = %+v, want %+v", line, got, want)
		}
	}
	// A far suffix line is rebuilt from a surviving checkpoint and must match too.
	_ = h.HighlightLine(".go", 6000, editedLines[6000], nil)
	select {
	case <-ready:
	case <-time.After(10 * time.Second):
		t.Fatal("timed out rescanning far suffix after newline edit")
	}
	waitAsyncIdle(t, h)
	got := h.HighlightLine(".go", 6000, editedLines[6000], nil)
	want := shared.Highlight(".go", editedLines[6000], nil)
	if len(want) > 0 && len(got) == 0 {
		t.Fatal("far suffix line not cached after newline edit")
	}
	if !slices.Equal(got, want) {
		t.Fatalf("far suffix runs after newline edit = %+v, want %+v", got, want)
	}
	if startLine, _ := h.LastScanStart(); startLine <= 0 {
		t.Fatalf("post-newline scan start = %d, want a retained or rebuilt checkpoint", startLine)
	}
}

func TestAsyncUpdateWithEditorInlineCommentConvergesAndKeepsSuffix(t *testing.T) {
	var shared Highlighter
	ready := make(chan struct{}, 32)
	h := NewAsyncLineHighlighter(".go", &shared, func() {
		select {
		case ready <- struct{}{}:
		default:
		}
	})
	defer h.Close()

	src, lines, runeOffsets := buildHighlightFixture(t, 6500)
	editor := text.NewEditor(src)
	h.UpdateWithEditor(".go", editor, src)
	_ = h.HighlightLine(".go", 4500, lines[4500], nil)
	<-ready
	waitAsyncIdle(t, h)
	before := h.CheckpointCount()
	if before < 3 {
		t.Fatalf("checkpoints before edit = %d, want >= 3", before)
	}
	if got := h.HighlightLine(".go", 4500, lines[4500], nil); len(got) == 0 {
		t.Fatal("line 4500 was not cached before edit")
	}

	// A complete block comment inside line 4000 starts and ends on the same
	// line, so the exit state at line 4000 is unchanged. Re-lexing converges at
	// the next known state and the unchanged suffix cache stays valid.
	editor.MoveTo(runeOffsets[4000]+4, false)
	editor.Insert("/* note */")
	editor.BreakUndoGroup()
	edited := editor.String()
	editedLines := strings.Split(edited, "\n")
	h.UpdateWithEditor(".go", editor, edited)

	if got := h.CheckpointCount(); got < before {
		t.Fatalf("converged edit dropped checkpoints: %d -> %d", before, got)
	}
	if got := h.HighlightLine(".go", 4500, editedLines[4500], nil); len(got) == 0 {
		t.Fatal("converged suffix line 4500 lost its cache")
	} else if want := referenceHighlight(".go", edited, 4500); !slices.Equal(got, want) {
		t.Fatalf("line 4500 runs = %+v, want %+v", got, want)
	}
	// The edited line itself is invalidated and recomputed with comment tokens.
	if got := h.HighlightLine(".go", 4000, editedLines[4000], nil); len(got) != 0 {
		t.Fatal("edited line 4000 kept a stale cache entry")
	}
	select {
	case <-ready:
	case <-time.After(10 * time.Second):
		t.Fatal("timed out rescanning edited line")
	}
	waitAsyncIdle(t, h)
	got := h.HighlightLine(".go", 4000, editedLines[4000], nil)
	want := referenceHighlight(".go", edited, 4000)
	if len(got) == 0 || !slices.Equal(got, want) {
		t.Fatalf("edited line runs = %+v, want %+v", got, want)
	}
}

func TestAsyncUpdateWithEditorBlockCommentPropagatesAcrossLines(t *testing.T) {
	var shared Highlighter
	ready := make(chan struct{}, 32)
	h := NewAsyncLineHighlighter(".ts", &shared, func() {
		select {
		case ready <- struct{}{}:
		default:
		}
	})
	defer h.Close()

	src, lines, runeOffsets := buildTSFixture(6500)
	editor := text.NewEditor(src)
	h.UpdateWithEditor(".ts", editor, src)
	_ = h.HighlightLine(".ts", 4500, lines[4500], nil)
	<-ready
	waitAsyncIdle(t, h)
	if got := h.HighlightLine(".ts", 4500, lines[4500], nil); len(got) == 0 {
		t.Fatal("line 4500 was not cached before edit")
	}

	// Open a block comment on line 1000. Lines after it now start in comment
	// state, so the cached suffix at line 4500 must be invalidated even though
	// the edited line is only line 1000.
	editor.MoveTo(runeOffsets[1000]+4, false)
	editor.Insert("/*")
	editor.BreakUndoGroup()
	edited := editor.String()
	editedLines := strings.Split(edited, "\n")
	h.UpdateWithEditor(".ts", editor, edited)
	if got := h.HighlightLine(".ts", 4500, editedLines[4500], nil); len(got) != 0 {
		t.Fatal("suffix cache survived an unclosed multiline comment edit")
	}

	_ = h.HighlightLine(".ts", 4500, editedLines[4500], nil)
	select {
	case <-ready:
	case <-time.After(10 * time.Second):
		t.Fatal("timed out rescanning after opening block comment")
	}
	waitAsyncIdle(t, h)
	got := h.HighlightLine(".ts", 4500, editedLines[4500], nil)
	want := referenceHighlight(".ts", edited, 4500)
	if len(got) == 0 || !slices.Equal(got, want) {
		t.Fatalf("line 4500 inside opened comment = %+v, want %+v", got, want)
	}

	// Close the comment on line 2000. Every following line returns to the root
	// state, so the comment-state cache at 4500 must be replaced too.
	editedRunes := []rune(edited)
	line2000Start := 0
	for i := 0; i < 2000; i++ {
		line2000Start += len([]rune(editedLines[i])) + 1
	}
	editor.MoveTo(line2000Start+4, false)
	editor.Insert("*/")
	editor.BreakUndoGroup()
	closed := editor.String()
	if len([]rune(closed)) != len(editedRunes)+2 {
		t.Fatalf("unexpected closed length %d", len([]rune(closed)))
	}
	closedLines := strings.Split(closed, "\n")
	h.UpdateWithEditor(".ts", editor, closed)
	if got := h.HighlightLine(".ts", 4500, closedLines[4500], nil); len(got) != 0 {
		t.Fatal("comment-state suffix cache survived closing the multiline comment")
	}
	_ = h.HighlightLine(".ts", 4500, closedLines[4500], nil)
	select {
	case <-ready:
	case <-time.After(10 * time.Second):
		t.Fatal("timed out rescanning after closing block comment")
	}
	waitAsyncIdle(t, h)
	got = h.HighlightLine(".ts", 4500, closedLines[4500], nil)
	want = referenceHighlight(".ts", closed, 4500)
	if len(got) == 0 || !slices.Equal(got, want) {
		t.Fatalf("line 4500 after closing comment = %+v, want %+v", got, want)
	}
}

func TestAsyncUpdateWithEditorClosingCommentReconverges(t *testing.T) {
	var shared Highlighter
	ready := make(chan struct{}, 32)
	h := NewAsyncLineHighlighter(".ts", &shared, func() {
		select {
		case ready <- struct{}{}:
		default:
		}
	})
	defer h.Close()

	src, lines, runeOffsets := buildTSFixture(6500)
	// Open on line 1000 and close on line 1500: the document is back in the root
	// state well before the cached viewport around line 4500.
	srcLines := strings.Split(src, "\n")
	srcLines[1000] += " /*"
	srcLines[1500] += " */"
	src = strings.Join(srcLines, "\n")
	editor := text.NewEditor(src)
	h.UpdateWithEditor(".ts", editor, src)
	_ = h.HighlightLine(".ts", 4500, strings.Split(src, "\n")[4500], nil)
	<-ready
	waitAsyncIdle(t, h)
	if got := h.HighlightLine(".ts", 4500, strings.Split(src, "\n")[4500], nil); len(got) == 0 {
		t.Fatal("line 4500 was not cached before edit")
	}
	// Cache the old comment body line too so the test proves its stale entry is
	// dropped even though its exit state (after " */") happens to be root again.
	_ = h.HighlightLine(".ts", 1500, strings.Split(src, "\n")[1500], nil)
	<-ready
	waitAsyncIdle(t, h)
	if got := h.HighlightLine(".ts", 1500, strings.Split(src, "\n")[1500], nil); len(got) == 0 {
		t.Fatal("line 1500 was not cached before edit")
	}

	// Remove the comment opener. Line 1000 and the old comment body change
	// state, but the exit state is already back to root at old cached line 1500
	// (and old checkpoint 2000), so the scan converges there and keeps the
	// cached viewport at 4500.
	editor.MoveTo(runeOffsets[1000]+len([]rune(lines[1000]))+3, false)
	editor.DeleteBackward()
	editor.DeleteBackward()
	editor.DeleteBackward()
	editor.BreakUndoGroup()
	edited := editor.String()
	if strings.Contains(strings.Split(edited, "\n")[1000], "/*") {
		t.Fatal("comment opener was not removed")
	}
	h.UpdateWithEditor(".ts", editor, edited)
	if got := h.HighlightLine(".ts", 4500, strings.Split(edited, "\n")[4500], nil); len(got) == 0 {
		t.Fatal("suffix cache was not kept after state converged at old checkpoint")
	} else if want := referenceHighlight(".ts", edited, 4500); !slices.Equal(got, want) {
		t.Fatalf("line 4500 runs = %+v, want %+v", got, want)
	}
	// Line 1500 was inside the old comment and must be recomputed.
	if got := h.HighlightLine(".ts", 1500, strings.Split(edited, "\n")[1500], nil); len(got) != 0 {
		t.Fatal("old comment body line 1500 kept a stale cache entry")
	}
	_ = h.HighlightLine(".ts", 1500, strings.Split(edited, "\n")[1500], nil)
	select {
	case <-ready:
	case <-time.After(10 * time.Second):
		t.Fatal("timed out rescanning old comment body")
	}
	waitAsyncIdle(t, h)
	got := h.HighlightLine(".ts", 1500, strings.Split(edited, "\n")[1500], nil)
	want := referenceHighlight(".ts", edited, 1500)
	if len(got) == 0 || !slices.Equal(got, want) {
		t.Fatalf("line 1500 runs = %+v, want %+v", got, want)
	}
}

func TestAsyncUpdateWithEditorRawStringPropagates(t *testing.T) {
	var shared Highlighter
	ready := make(chan struct{}, 32)
	h := NewAsyncLineHighlighter(".go", &shared, func() {
		select {
		case ready <- struct{}{}:
		default:
		}
	})
	defer h.Close()

	src, lines, runeOffsets := buildHighlightFixture(t, 3000)
	editor := text.NewEditor(src)
	h.UpdateWithEditor(".go", editor, src)
	_ = h.HighlightLine(".go", 1500, lines[1500], nil)
	<-ready
	waitAsyncIdle(t, h)
	if got := h.HighlightLine(".go", 1500, lines[1500], nil); len(got) == 0 {
		t.Fatal("line 1500 was not cached")
	}

	// A backtick raw string opened on line 1000 changes the lexical state of
	// every following line until it is closed.
	editor.MoveTo(runeOffsets[1000]+4, false)
	editor.Insert("`raw")
	editor.BreakUndoGroup()
	edited := editor.String()
	editedLines := strings.Split(edited, "\n")
	h.UpdateWithEditor(".go", editor, edited)
	if got := h.HighlightLine(".go", 1500, editedLines[1500], nil); len(got) != 0 {
		t.Fatal("suffix cache survived an unclosed raw string edit")
	}
	_ = h.HighlightLine(".go", 1500, editedLines[1500], nil)
	select {
	case <-ready:
	case <-time.After(10 * time.Second):
		t.Fatal("timed out rescanning raw string line")
	}
	waitAsyncIdle(t, h)
	got := h.HighlightLine(".go", 1500, editedLines[1500], nil)
	want := referenceHighlight(".go", edited, 1500)
	if len(got) == 0 || !slices.Equal(got, want) {
		t.Fatalf("line 1500 inside raw string = %+v, want %+v", got, want)
	}
}

func TestAsyncUpdateWithEditorJournalOverflowResets(t *testing.T) {
	var shared Highlighter
	h := NewAsyncLineHighlighter(".go", &shared, func() {})
	defer h.Close()
	src := strings.Repeat("func f() {}\n", 4000)
	editor := text.NewEditor(src)
	h.UpdateWithEditor(".go", editor, src)
	_ = h.HighlightLine(".go", 2500, "func f() {}", nil)
	waitAsyncIdle(t, h)
	before := h.CheckpointCount()
	if before < 2 {
		t.Fatalf("checkpoints = %d, want >= 2", before)
	}
	for i := 0; i < 1500; i++ {
		editor.Insert("x")
		editor.BreakUndoGroup()
	}
	h.UpdateWithEditor(".go", editor, editor.String())
	if got := h.CheckpointCount(); got != 1 {
		t.Fatalf("overflow update kept %d checkpoints, want full reset to 1", got)
	}
}

func TestAsyncUpdateWithEditorReplacementResets(t *testing.T) {
	var shared Highlighter
	h := NewAsyncLineHighlighter(".go", &shared, func() {})
	defer h.Close()
	src := strings.Repeat("func f() {}\n", 4000)
	editor := text.NewEditor(src)
	h.UpdateWithEditor(".go", editor, src)
	_ = h.HighlightLine(".go", 2500, "func f() {}", nil)
	waitAsyncIdle(t, h)
	replacement := text.NewEditor(src)
	h.UpdateWithEditor(".go", replacement, src)
	if got := h.CheckpointCount(); got != 1 {
		t.Fatalf("editor replacement kept %d checkpoints, want 1", got)
	}
}

func TestAsyncUpdateWithEditorUndoRedoNoStaleRuns(t *testing.T) {
	var shared Highlighter
	ready := make(chan struct{}, 64)
	h := NewAsyncLineHighlighter(".go", &shared, func() {
		select {
		case ready <- struct{}{}:
		default:
		}
	})
	defer h.Close()

	src, lines, runeOffsets := buildHighlightFixture(t, 3000)
	editor := text.NewEditor(src)
	h.UpdateWithEditor(".go", editor, src)
	_ = h.HighlightLine(".go", 2000, lines[2000], nil)
	<-ready
	waitAsyncIdle(t, h)

	checkLine := func(line int, value string) {
		t.Helper()
		texts := strings.Split(value, "\n")
		_ = h.HighlightLine(".go", line, texts[line], nil)
		select {
		case <-ready:
		case <-time.After(10 * time.Second):
			t.Fatalf("timed out waiting for line %d", line)
		}
		waitAsyncIdle(t, h)
		got := h.HighlightLine(".go", line, texts[line], nil)
		want := referenceHighlight(".go", value, line)
		if len(want) > 0 && len(got) == 0 {
			t.Fatalf("line %d not cached", line)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("line %d runs = %+v, want %+v", line, got, want)
		}
	}

	editor.MoveTo(runeOffsets[1200]+3, false)
	editor.Insert("/* note")
	editor.BreakUndoGroup()
	edited := editor.String()
	h.UpdateWithEditor(".go", editor, edited)
	checkLine(1200, edited)
	// The unclosed comment must also change every following line, including
	// cached viewport lines, and undo/redo must restore them without stale runs.
	checkLine(2000, edited)
	checkLine(2500, edited)

	if !editor.Undo() {
		t.Fatal("undo failed")
	}
	undone := editor.String()
	h.UpdateWithEditor(".go", editor, undone)
	checkLine(1200, undone)
	checkLine(2000, undone)

	if !editor.Redo() {
		t.Fatal("redo failed")
	}
	redone := editor.String()
	h.UpdateWithEditor(".go", editor, redone)
	checkLine(1200, redone)
	checkLine(2000, redone)
}
