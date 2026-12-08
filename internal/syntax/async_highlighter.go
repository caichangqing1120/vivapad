package syntax

import (
	"cmp"
	"slices"
	"strings"
	"sync"

	"github.com/vivaui/viva/components"
)

// AsyncCheckpointStride sets how many lines separate saved lexer checkpoints
// in AsyncLineHighlighter for 16–64 MiB documents.
const AsyncCheckpointStride = 2000

const (
	asyncMaxCachedLines    = 4096
	asyncEvictBatch        = 256
	asyncMaxPendingTargets = 16
	asyncWindowBefore      = 60
	asyncWindowAfter       = 160
)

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
	lineTouch           map[int]uint64
	accessSeq           uint64
	activeTarget        int
	pendingLine         int
	pendingTargets      []int
	lastScanStartLine   int
	lastScanStartOffset int
	scanning            bool
	ready               bool
	cancelCh            chan struct{}
}

// NewAsyncLineHighlighter constructs an async line highlighter for mode.
func NewAsyncLineHighlighter(mode string, shared *Highlighter, onReady func()) *AsyncLineHighlighter {
	return &AsyncLineHighlighter{
		mode:         strings.ToLower(strings.TrimSpace(mode)),
		shared:       shared,
		onReady:      onReady,
		checkpoints:  map[int]int{0: 0},
		lineCache:    make(map[int][]components.CodeEditorRun, 256),
		lineTouch:    make(map[int]uint64, 256),
		activeTarget: -1,
		pendingLine:  -1,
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
	clear(a.lineTouch)
	a.accessSeq = 0
	a.ready = false
	a.activeTarget = -1
	a.pendingLine = -1
	a.pendingTargets = a.pendingTargets[:0]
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
	a.activeTarget = -1
	a.pendingLine = -1
	a.pendingTargets = a.pendingTargets[:0]
}

func coversWindow(target, line int) bool {
	if target < 0 {
		return false
	}
	return line >= max(0, target-asyncWindowBefore) && line <= target+asyncWindowAfter
}

// HighlightLine returns cached runs immediately if available; otherwise schedules
// a background checkpoint window scan and returns dst unchanged (never blocking Paint).
func (a *AsyncLineHighlighter) HighlightLine(lang string, index int, line string, dst []components.CodeEditorRun) []components.CodeEditorRun {
	if index < 0 || len(line) > components.CodeEditorMaxHighlightedLine {
		return dst
	}
	a.mu.Lock()
	if runs, ok := a.lineCache[index]; ok {
		a.accessSeq++
		a.lineTouch[index] = a.accessSeq
		out := append(dst, runs...)
		a.mu.Unlock()
		return out
	}
	if !a.scanning {
		a.pendingTargets = a.pendingTargets[:0]
		a.pendingLine = -1
		a.activeTarget = index
		a.startWorkerLocked(index)
	} else if !a.isTargetCoveredLocked(index) {
		if len(a.pendingTargets) >= asyncMaxPendingTargets {
			copy(a.pendingTargets, a.pendingTargets[1:])
			a.pendingTargets[len(a.pendingTargets)-1] = index
		} else {
			a.pendingTargets = append(a.pendingTargets, index)
		}
		a.pendingLine = a.pendingTargets[0]
	}
	a.mu.Unlock()
	return dst
}

func (a *AsyncLineHighlighter) isTargetCoveredLocked(line int) bool {
	if coversWindow(a.activeTarget, line) {
		return true
	}
	for _, t := range a.pendingTargets {
		if coversWindow(t, line) {
			return true
		}
	}
	return false
}

func (a *AsyncLineHighlighter) nearestCheckpointLocked(windowStart, textLen int) (startLine, startOffset int) {
	for cpLine, cpOffset := range a.checkpoints {
		if cpLine <= windowStart && cpLine > startLine && cpOffset >= 0 && cpOffset <= textLen {
			startLine = cpLine
			startOffset = cpOffset
		}
	}
	return startLine, startOffset
}

func (a *AsyncLineHighlighter) evictSurplusLocked(latestTarget int) {
	if len(a.lineCache) <= asyncMaxCachedLines {
		return
	}
	keepGoal := max(len(a.lineCache)-(len(a.lineCache)-asyncMaxCachedLines+asyncEvictBatch), asyncMaxCachedLines/2)
	toEvict := len(a.lineCache) - keepGoal
	if toEvict <= 0 {
		return
	}
	type candidate struct {
		line  int
		touch uint64
		dist  int
	}
	cands := make([]candidate, 0, len(a.lineCache))
	for line := range a.lineCache {
		if coversWindow(latestTarget, line) {
			continue
		}
		dist := line - latestTarget
		if dist < 0 {
			dist = -dist
		}
		cands = append(cands, candidate{
			line:  line,
			touch: a.lineTouch[line],
			dist:  dist,
		})
	}
	// Evict least-recently-used lines first; break ties by farthest distance from latestTarget.
	slices.SortFunc(cands, func(x, y candidate) int {
		if c := cmp.Compare(x.touch, y.touch); c != 0 {
			return c
		}
		return cmp.Compare(y.dist, x.dist)
	})
	if toEvict > len(cands) {
		toEvict = len(cands)
	}
	for i := 0; i < toEvict; i++ {
		line := cands[i].line
		delete(a.lineCache, line)
		delete(a.lineTouch, line)
	}
}

func (a *AsyncLineHighlighter) popNextPendingLocked() (int, bool) {
	for len(a.pendingTargets) > 0 {
		next := a.pendingTargets[0]
		a.pendingTargets = a.pendingTargets[1:]
		if _, ok := a.lineCache[next]; !ok {
			if len(a.pendingTargets) > 0 {
				a.pendingLine = a.pendingTargets[0]
			} else {
				a.pendingLine = -1
			}
			return next, true
		}
	}
	if a.pendingLine >= 0 {
		next := a.pendingLine
		a.pendingLine = -1
		if _, ok := a.lineCache[next]; !ok {
			return next, true
		}
	}
	a.pendingLine = -1
	return -1, false
}

func (a *AsyncLineHighlighter) startWorkerLocked(initialTarget int) {
	rev := a.revision
	mode := a.mode
	text := a.text
	hasHighlighter := a.shared != nil
	onReady := a.onReady
	initWinStart := max(0, initialTarget-asyncWindowBefore)
	startLine, startOffset := a.nearestCheckpointLocked(initWinStart, len(text))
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
				a.activeTarget = -1
				a.cancelCh = nil
			}
			a.mu.Unlock()
		}()

		var workerHighlighter Highlighter
		var scratch []components.CodeEditorRun
		targetLine := initialTarget
		curStartLine := startLine
		curStartOffset := startOffset

		for {
			windowStart := max(0, targetLine-asyncWindowBefore)
			windowEnd := targetLine + asyncWindowAfter

			// Resume scanning from the nearest saved checkpoint <= windowStart instead of byte 0.
			checkpoints := make(map[int]int, 16)
			lineIdx := curStartLine
			offset := curStartOffset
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

			a.mu.Lock()
			if a.revision != rev || a.cancelCh != ch {
				a.mu.Unlock()
				return
			}
			for k, v := range checkpoints {
				a.checkpoints[k] = v
			}
			for k, v := range computed {
				a.lineCache[k] = v
				a.accessSeq++
				a.lineTouch[k] = a.accessSeq
			}
			if len(a.lineCache) > asyncMaxCachedLines {
				a.evictSurplusLocked(targetLine)
			}

			if nextTarget, ok := a.popNextPendingLocked(); ok {
				a.activeTarget = nextTarget
				nextWinStart := max(0, nextTarget-asyncWindowBefore)
				curStartLine, curStartOffset = a.nearestCheckpointLocked(nextWinStart, len(text))
				a.lastScanStartLine = curStartLine
				a.lastScanStartOffset = curStartOffset
				targetLine = nextTarget
				a.mu.Unlock()
				continue
			}

			a.ready = true
			a.scanning = false
			a.activeTarget = -1
			a.cancelCh = nil
			notify := onReady
			a.mu.Unlock()
			if notify != nil {
				notify()
			}
			return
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
