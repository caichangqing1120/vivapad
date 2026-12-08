package syntax

import (
	"strings"
	"sync"

	"github.com/vivaui/viva/components"
)

// AsyncCheckpointStride sets how many lines separate saved lexer checkpoints
// in AsyncLineHighlighter for 16–64 MiB documents.
const AsyncCheckpointStride = 2000

const asyncMaxCachedLines = 512

// AsyncLineHighlighter provides non-blocking, revision-cancellable syntax
// highlighting for large in-memory documents (16–64 MiB). Paint calls never
// block on full-file scanning: unready lines fall back to plain text until the
// background worker finishes scanning their checkpoint window and invokes onReady.
type AsyncLineHighlighter struct {
	mu                  sync.Mutex
	mode                string
	revision            uint64
	shared              *Highlighter
	text                string
	onReady             func()
	checkpoints         map[int]int // checkpointLine -> start byte offset
	lineCache           map[int][]components.CodeEditorRun
	pendingLine         int
	lastScanStartLine   int
	lastScanStartOffset int
	scanning            bool
	ready               bool
	cancelCh            chan struct{}
}

// NewAsyncLineHighlighter constructs an async line highlighter for mode.
func NewAsyncLineHighlighter(mode string, shared *Highlighter, onReady func()) *AsyncLineHighlighter {
	return &AsyncLineHighlighter{
		mode:        strings.ToLower(strings.TrimSpace(mode)),
		shared:      shared,
		onReady:     onReady,
		checkpoints: map[int]int{0: 0},
		lineCache:   make(map[int][]components.CodeEditorRun, 128),
		pendingLine: -1,
	}
}

// Mode returns the canonical lowercase mode of this highlighter.
func (a *AsyncLineHighlighter) Mode() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.mode
}

// Ready reports whether initial checkpoint scanning for the current revision completed.
func (a *AsyncLineHighlighter) Ready() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.ready
}

// Update binds the highlighter to a new document revision and text snapshot.
// If revision and mode match the existing state, cached runs are preserved.
func (a *AsyncLineHighlighter) Update(mode string, revision uint64, text string) {
	norm := strings.ToLower(strings.TrimSpace(mode))
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.mode == norm && a.revision == revision && a.text == text {
		return
	}
	a.cancelLocked()
	a.mode = norm
	a.revision = revision
	a.text = text
	a.checkpoints = map[int]int{0: 0}
	clear(a.lineCache)
	a.ready = false
	a.pendingLine = -1
	a.lastScanStartLine = 0
	a.lastScanStartOffset = 0
}

// Close cancels any running background worker.
func (a *AsyncLineHighlighter) Close() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.cancelLocked()
}

func (a *AsyncLineHighlighter) cancelLocked() {
	if a.cancelCh != nil {
		close(a.cancelCh)
		a.cancelCh = nil
	}
	a.scanning = false
}

// HighlightLine returns cached runs immediately if available; otherwise falls back
// to quick single-line highlighting for simple tokens or schedules a background
// checkpoint window scan and returns dst unchanged (never blocking Paint).
func (a *AsyncLineHighlighter) HighlightLine(lang string, index int, line string, dst []components.CodeEditorRun) []components.CodeEditorRun {
	if index < 0 || len(line) > components.CodeEditorMaxHighlightedLine {
		return dst
	}
	a.mu.Lock()
	if runs, ok := a.lineCache[index]; ok {
		out := append(dst, runs...)
		a.mu.Unlock()
		return out
	}
	if !a.scanning {
		a.pendingLine = index
		a.startWorkerLocked(index)
	} else if a.pendingLine < 0 || index < a.pendingLine || index > a.pendingLine+200 {
		a.pendingLine = index
	}
	a.mu.Unlock()
	return dst
}

func (a *AsyncLineHighlighter) startWorkerLocked(targetLine int) {
	rev := a.revision
	mode := a.mode
	text := a.text
	hasHighlighter := a.shared != nil
	onReady := a.onReady
	windowStart := max(0, targetLine-60)
	windowEnd := targetLine + 160
	startLine := 0
	startOffset := 0
	for cpLine, cpOffset := range a.checkpoints {
		if cpLine <= windowStart && cpLine > startLine && cpOffset >= 0 && cpOffset <= len(text) {
			startLine = cpLine
			startOffset = cpOffset
		}
	}
	a.lastScanStartLine = startLine
	a.lastScanStartOffset = startOffset
	ch := make(chan struct{})
	a.cancelCh = ch
	a.scanning = true

	go func() {
		defer func() {
			// Guard worker goroutine against unexpected lexer panics.
			_ = recover()
			a.mu.Lock()
			if a.cancelCh == ch {
				a.scanning = false
			}
			a.mu.Unlock()
		}()

		// Resume scanning from the nearest saved checkpoint <= windowStart instead of byte 0.
		checkpoints := make(map[int]int, 16)
		lineIdx := startLine
		offset := startOffset
		windowLines := make([]struct {
			idx  int
			text string
		}, 0, windowEnd-windowStart+1)

		for offset <= len(text) && lineIdx <= windowEnd {
			select {
			case <-ch:
				return
			default:
			}
			if lineIdx%AsyncCheckpointStride == 0 {
				checkpoints[lineIdx] = offset
			}
			nl := strings.IndexByte(text[offset:], '\n')
			var line string
			if nl < 0 {
				line = text[offset:]
				offset = len(text) + 1
			} else {
				line = text[offset : offset+nl]
				offset += nl + 1
			}
			if lineIdx >= windowStart && lineIdx <= windowEnd && len(line) <= components.CodeEditorMaxHighlightedLine {
				windowLines = append(windowLines, struct {
					idx  int
					text string
				}{idx: lineIdx, text: line})
			}
			lineIdx++
		}

		// Highlight the visible window lines outside the mutex using a worker-local
		// Highlighter so concurrent revisions and UI-thread paints never race on
		// Highlighter's internal lexer/line maps.
		computed := make(map[int][]components.CodeEditorRun, len(windowLines))
		var workerHighlighter Highlighter
		var scratch []components.CodeEditorRun
		for _, wl := range windowLines {
			select {
			case <-ch:
				return
			default:
			}
			scratch = scratch[:0]
			if hasHighlighter {
				scratch = workerHighlighter.Highlight(mode, wl.text, scratch)
			}
			cp := make([]components.CodeEditorRun, len(scratch))
			copy(cp, scratch)
			computed[wl.idx] = cp
		}

		var notify func()
		a.mu.Lock()
		if a.revision == rev && a.cancelCh == ch {
			for k, v := range checkpoints {
				a.checkpoints[k] = v
			}
			if len(a.lineCache)+len(computed) > asyncMaxCachedLines {
				clear(a.lineCache)
			}
			for k, v := range computed {
				a.lineCache[k] = v
			}
			a.ready = true
			a.scanning = false
			notify = onReady
		}
		a.mu.Unlock()
		if notify != nil {
			notify()
		}
	}()
}

// CheckpointCount returns the number of indexed line checkpoints (for diagnostics/tests).
func (a *AsyncLineHighlighter) CheckpointCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.checkpoints)
}

// LastScanStart returns the checkpoint line and byte offset used to start the most recent scan.
func (a *AsyncLineHighlighter) LastScanStart() (line, offset int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.lastScanStartLine, a.lastScanStartOffset
}
