package syntax

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vivaui/viva/components"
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
		case <-time.After(3 * time.Second):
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
