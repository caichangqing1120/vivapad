package syntax

import (
	"cmp"
	"slices"
	"strings"
	"sync"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/text"
)

// AsyncCheckpointStride sets how many lines separate saved lexer checkpoints
// in AsyncLineHighlighter for 16–64 MiB documents.
const AsyncCheckpointStride = 2000

const (
	asyncMaxCachedLines     = 4096
	asyncEvictBatch         = 256
	asyncMaxPendingTargets  = 16
	asyncWindowBefore       = 60
	asyncWindowAfter        = 160
	asyncConvergenceMaxScan = 4096
)

type lineLexKind uint8

const (
	lineLexStateless lineLexKind = iota
	lineLexGo
	lineLexJSON5
	lineLexMultiline
)

// lineLexState is the comparable cross-line lexical state at a line boundary.
// Only the field matching the mode's lexer kind is used; the zero value is the
// root state for every lexer.
type lineLexState struct {
	goState    byte
	json5State byte
	mlState    multilineState
}

// lineLexer couples a mode's cross-line state advance with its per-line paint.
type lineLexer struct {
	kind          lineLexKind
	mode          string
	multilineNorm string
	scan          scanLine[multilineState]
}

func newLineLexer(mode string) lineLexer {
	norm := strings.ToLower(strings.TrimSpace(mode))
	switch norm {
	case ".go":
		return lineLexer{kind: lineLexGo, mode: norm}
	case ".json5", ".jsonc":
		return lineLexer{kind: lineLexJSON5, mode: norm}
	}
	if SupportsMultilineContext(norm) {
		mlNorm := normalizeModeKey(norm)
		return lineLexer{
			kind:          lineLexMultiline,
			mode:          norm,
			multilineNorm: mlNorm,
			scan:          makeMultilineScanner(mlNorm),
		}
	}
	return lineLexer{kind: lineLexStateless, mode: norm}
}

func (lex lineLexer) advance(state lineLexState, line string) lineLexState {
	switch lex.kind {
	case lineLexGo:
		state.goState = scanGoLine(line, state.goState, nil)
	case lineLexJSON5:
		state.json5State = json5NextLineState(line, state.json5State)
	case lineLexMultiline:
		state.mlState = lex.scan(line, state.mlState, nil)
	}
	return state
}

func (lex lineLexer) paint(shared *Highlighter, state lineLexState, line string, dst []components.CodeEditorRun) (lineLexState, []components.CodeEditorRun) {
	switch lex.kind {
	case lineLexGo:
		next, out := paintGoLine(shared, state.goState, line, dst)
		state.goState = next
		return state, out
	case lineLexJSON5:
		next, out := paintJSON5Line(shared, state.json5State, line, dst)
		state.json5State = next
		return state, out
	case lineLexMultiline:
		next, out := paintMultilineLine(lex.multilineNorm, lex.scan, shared, state.mlState, line, dst)
		state.mlState = next
		return state, out
	default:
		return state, shared.Highlight(lex.mode, line, dst)
	}
}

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
	lexer               lineLexer
	checkpoints         map[int]int // checkpointLine -> start byte offset
	checkpointState     map[int]lineLexState
	lineCache           map[int][]components.CodeEditorRun
	lineState           map[int]lineLexState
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

	// editEditor/editCursor track the editor's line journal so UpdateWithEditor
	// can retain the checkpoints and caches before an edit instead of clearing
	// the whole document and rescanning from byte zero.
	editEditor *text.Editor
	editCursor uint64
	editBuf    []text.LineEdit
}

// NewAsyncLineHighlighter constructs an async line highlighter for mode.
func NewAsyncLineHighlighter(mode string, shared *Highlighter, onReady func()) *AsyncLineHighlighter {
	norm := strings.ToLower(strings.TrimSpace(mode))
	return &AsyncLineHighlighter{
		mode:            norm,
		shared:          shared,
		onReady:         onReady,
		lexer:           newLineLexer(norm),
		checkpoints:     map[int]int{0: 0},
		checkpointState: map[int]lineLexState{0: {}},
		lineCache:       make(map[int][]components.CodeEditorRun, 256),
		lineState:       make(map[int]lineLexState, 256),
		lineTouch:       make(map[int]uint64, 256),
		activeTarget:    -1,
		pendingLine:     -1,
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

// Update binds the highlighter to a new document revision and text snapshot
// without edit context. Any revision or mode change invalidates all cached
// checkpoints. Prefer UpdateWithEditor when an editor and its line journal are
// available so edits only invalidate the affected region.
func (a *AsyncLineHighlighter) Update(mode string, revision uint64, text string) {
	norm := strings.ToLower(strings.TrimSpace(mode))
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.mode == norm && a.revision == revision && a.text == text {
		return
	}
	a.resetLocked(norm, revision, text, nil)
}

// UpdateWithEditor binds the highlighter to editor's current revision, using
// the editor's line journal to keep the checkpoints and highlighted lines
// before the first changed line. Lines whose lexical state may have changed are
// re-lexed from the nearest safe checkpoint before the edit; when the re-lexed
// exit state at a line matches the old checkpoint or cached-line state, every
// following line keeps the same entry state and its cached runs remain valid,
// so the scan stops early. Line-inserting/removing edits, incomplete or expired
// journal data (ring overflow, editor replacement) and long scans fall back to
// invalidating the suffix or the whole document.
func (a *AsyncLineHighlighter) UpdateWithEditor(mode string, editor *text.Editor, text string) {
	if editor == nil {
		a.Update(mode, 0, text)
		return
	}
	norm := strings.ToLower(strings.TrimSpace(mode))
	revision := editor.TrackEdits()
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.mode == norm && a.revision == revision && a.text == text && a.editEditor == editor {
		return
	}
	if a.mode != norm || a.editEditor != editor {
		a.resetLocked(norm, revision, text, editor)
		return
	}
	edits, next, complete := editor.LineEditsSince(a.editCursor, a.editBuf[:0])
	a.editBuf = edits[:0]
	if !complete {
		a.resetLocked(norm, revision, text, editor)
		return
	}
	if len(edits) == 0 {
		// Selection-only repaint: nothing invalidated.
		a.revision, a.text = revision, text
		a.editCursor = next
		return
	}
	first, last := edits[0].Line, edits[0].Line
	lineShift := false
	for _, edit := range edits {
		if edit.Line < first {
			first = edit.Line
		}
		if edit.Line > last {
			last = edit.Line
		}
		if edit.RemovedLines != 0 || edit.InsertedLines != 0 {
			lineShift = true
		}
	}
	if first < 0 {
		first, lineShift = 0, true
	}
	if last < first {
		last = first
	}
	if lineShift {
		// Line numbers after the edit shift, so suffix caches cannot be reused
		// by index. Keep everything strictly before the changed line.
		a.invalidateSuffixLocked(first)
	} else if a.lexer.kind == lineLexStateless {
		// Stateless modes always have the root state, so every line after the
		// last changed line is immediately converged without re-lexing.
		a.reconcileStatelessLocked(first, last, edits)
	} else {
		a.reconcileEditLocked(first, last, edits, text)
	}
	a.cancelLocked()
	a.revision, a.text = revision, text
	a.editCursor = next
	a.ready = false
	a.lastScanStartLine, a.lastScanStartOffset = 0, 0
}

// adjustLineEditOffset applies sequential primitive edits to a byte offset that
// is known not to be a line start removed by an edit. It reports false when the
// offset falls strictly inside a removed byte span.
func adjustLineEditOffset(off int64, edits []text.LineEdit) (int64, bool) {
	for _, edit := range edits {
		start := int64(edit.Start)
		removed := int64(edit.Removed)
		inserted := int64(edit.Inserted)
		if off <= start {
			continue
		}
		if off >= start+removed {
			off += inserted - removed
			continue
		}
		return 0, false
	}
	return off, true
}

// invalidateSuffixLocked drops caches at or after first and checkpoints after
// first. The checkpoint at first itself keeps its entry state and byte offset
// because every edit starts at or after that line's start.
func (a *AsyncLineHighlighter) invalidateSuffixLocked(first int) {
	if first < 0 {
		first = 0
	}
	for line := range a.lineCache {
		if line >= first {
			delete(a.lineCache, line)
		}
	}
	for line := range a.lineState {
		if line >= first {
			delete(a.lineState, line)
		}
	}
	for line := range a.lineTouch {
		if line >= first {
			delete(a.lineTouch, line)
		}
	}
	for checkpoint := range a.checkpoints {
		if checkpoint > first {
			delete(a.checkpoints, checkpoint)
			delete(a.checkpointState, checkpoint)
		}
	}
	if a.checkpoints == nil {
		a.checkpoints = make(map[int]int, 8)
	}
	if a.checkpointState == nil {
		a.checkpointState = make(map[int]lineLexState, 8)
	}
	if _, ok := a.checkpoints[0]; !ok {
		a.checkpoints[0] = 0
	}
	a.checkpointState[0] = lineLexState{}
}

type editCheckpoint struct {
	line   int
	offset int
	state  lineLexState
}

// reconcileStatelessLocked drops caches for the changed line span and shifts
// checkpoint byte offsets. Stateless lexers never carry cross-line state, so
// lines after last keep their cached runs.
func (a *AsyncLineHighlighter) reconcileStatelessLocked(first, last int, edits []text.LineEdit) {
	for line := first; line <= last; line++ {
		delete(a.lineCache, line)
		delete(a.lineTouch, line)
		delete(a.lineState, line)
	}
	for checkpoint, off := range a.checkpoints {
		if checkpoint <= first {
			continue
		}
		adjusted, ok := adjustLineEditOffset(int64(off), edits)
		if !ok {
			delete(a.checkpoints, checkpoint)
			delete(a.checkpointState, checkpoint)
			continue
		}
		a.checkpoints[checkpoint] = int(adjusted)
	}
}

// reconcileEditLocked handles an edit batch that changes bytes inside existing
// lines without adding or removing line breaks. It re-lexes from the nearest
// safe checkpoint before first until the state converges with an old checkpoint
// or cached line, then keeps the verified suffix caches.
func (a *AsyncLineHighlighter) reconcileEditLocked(first, last int, edits []text.LineEdit, newText string) {
	cpLine, cpOffset, cpState := 0, 0, lineLexState{}
	foundCheckpoint := false
	for line, offset := range a.checkpoints {
		if line > first || offset < 0 || offset > len(newText) {
			continue
		}
		if line == 0 {
			if !foundCheckpoint {
				cpLine, cpOffset, cpState, foundCheckpoint = 0, offset, lineLexState{}, true
			}
			continue
		}
		state, ok := a.checkpointState[line]
		if !ok {
			continue
		}
		if !foundCheckpoint || line > cpLine {
			cpLine, cpOffset, cpState, foundCheckpoint = line, offset, state, true
		}
	}
	if !foundCheckpoint {
		a.invalidateSuffixLocked(first)
		return
	}

	maxOldLine := last
	for line := range a.checkpoints {
		if line > maxOldLine {
			maxOldLine = line
		}
	}
	for line := range a.lineState {
		if line > maxOldLine {
			maxOldLine = line
		}
	}
	for line := range a.lineCache {
		if line > maxOldLine {
			maxOldLine = line
		}
	}
	if maxOldLine <= first {
		a.invalidateSuffixLocked(first)
		return
	}

	newCheckpoints := make([]editCheckpoint, 0, 4)
	line := cpLine
	offset := cpOffset
	state := cpState
	converge := -1
	for line <= maxOldLine && line-cpLine <= asyncConvergenceMaxScan {
		if line > first && line%AsyncCheckpointStride == 0 {
			newCheckpoints = append(newCheckpoints, editCheckpoint{line: line, offset: offset, state: state})
		}
		if line > cpLine && line > last {
			if old, ok := a.checkpointState[line]; ok && old == state {
				converge = line
				break
			}
		}
		if offset > len(newText) {
			break
		}
		var lineText string
		if offset == len(newText) {
			lineText = ""
			offset = len(newText) + 1
		} else if nl := strings.IndexByte(newText[offset:], '\n'); nl < 0 {
			lineText = newText[offset:]
			offset = len(newText) + 1
		} else {
			lineText = newText[offset : offset+nl]
			offset += nl + 1
		}
		state = a.lexer.advance(state, lineText)
		if line >= last {
			if old, ok := a.lineState[line]; ok && old == state {
				converge = line + 1
				break
			}
		}
		line++
	}
	if converge < 0 {
		a.invalidateSuffixLocked(first)
		return
	}

	for cached := range a.lineCache {
		if cached >= first && cached < converge {
			delete(a.lineCache, cached)
			delete(a.lineTouch, cached)
			delete(a.lineState, cached)
		}
	}
	for cached := range a.lineState {
		if cached >= first && cached < converge {
			delete(a.lineState, cached)
		}
	}
	for checkpoint, off := range a.checkpoints {
		switch {
		case checkpoint <= first:
			continue
		case checkpoint < converge:
			delete(a.checkpoints, checkpoint)
			delete(a.checkpointState, checkpoint)
		default:
			adjusted, ok := adjustLineEditOffset(int64(off), edits)
			if !ok {
				delete(a.checkpoints, checkpoint)
				delete(a.checkpointState, checkpoint)
				continue
			}
			a.checkpoints[checkpoint] = int(adjusted)
		}
	}
	for _, cp := range newCheckpoints {
		a.checkpoints[cp.line] = cp.offset
		a.checkpointState[cp.line] = cp.state
	}
}

func (a *AsyncLineHighlighter) resetLocked(norm string, revision uint64, text string, editor *text.Editor) {
	a.cancelLocked()
	a.mode, a.revision, a.text = norm, revision, text
	a.lexer = newLineLexer(norm)
	if a.checkpoints == nil {
		a.checkpoints = make(map[int]int, 8)
	} else {
		clear(a.checkpoints)
	}
	a.checkpoints[0] = 0
	if a.checkpointState == nil {
		a.checkpointState = make(map[int]lineLexState, 8)
	} else {
		clear(a.checkpointState)
	}
	a.checkpointState[0] = lineLexState{}
	if a.lineCache == nil {
		a.lineCache = make(map[int][]components.CodeEditorRun, 256)
	} else {
		clear(a.lineCache)
	}
	if a.lineState == nil {
		a.lineState = make(map[int]lineLexState, 256)
	} else {
		clear(a.lineState)
	}
	if a.lineTouch == nil {
		a.lineTouch = make(map[int]uint64, 256)
	} else {
		clear(a.lineTouch)
	}
	a.accessSeq = 0
	a.ready = false
	a.activeTarget, a.pendingLine = -1, -1
	a.pendingTargets = a.pendingTargets[:0]
	a.lastScanStartLine, a.lastScanStartOffset = 0, 0
	a.editEditor = editor
	if editor != nil {
		a.editCursor = editor.TrackLineEdits()
	} else {
		a.editCursor = 0
	}
	a.editBuf = a.editBuf[:0]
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

func (a *AsyncLineHighlighter) nearestCheckpointLocked(windowStart, textLen int) (startLine, startOffset int, state lineLexState) {
	for cpLine, cpOffset := range a.checkpoints {
		if cpLine <= windowStart && cpLine > startLine && cpOffset >= 0 && cpOffset <= textLen {
			if cpLine != 0 {
				st, ok := a.checkpointState[cpLine]
				if !ok {
					continue
				}
				startLine, startOffset, state = cpLine, cpOffset, st
			} else {
				startLine, startOffset, state = cpLine, cpOffset, lineLexState{}
			}
		}
	}
	return startLine, startOffset, state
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
		delete(a.lineState, line)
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

type asyncComputedLine struct {
	runs  []components.CodeEditorRun
	state lineLexState
}

type asyncWindowLine struct {
	idx   int
	text  string
	state lineLexState
	exit  lineLexState
}

func (a *AsyncLineHighlighter) startWorkerLocked(initialTarget int) {
	rev := a.revision
	text := a.text
	hasHighlighter := a.shared != nil
	onReady := a.onReady
	lexer := a.lexer
	initWinStart := max(0, initialTarget-asyncWindowBefore)
	startLine, startOffset, startState := a.nearestCheckpointLocked(initWinStart, len(text))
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
		curStartState := startState

		for {
			windowStart := max(0, targetLine-asyncWindowBefore)
			windowEnd := targetLine + asyncWindowAfter

			// Resume scanning from the nearest saved checkpoint <= windowStart instead of byte 0.
			checkpoints := make(map[int]int, 16)
			checkpointStates := make(map[int]lineLexState, 16)
			lineIdx := curStartLine
			offset := curStartOffset
			state := curStartState
			windowLines := make([]asyncWindowLine, 0, windowEnd-windowStart+1)

			for offset <= len(text) && lineIdx <= windowEnd {
				select {
				case <-ch:
					return
				default:
				}
				if lineIdx%AsyncCheckpointStride == 0 {
					checkpoints[lineIdx] = offset
					checkpointStates[lineIdx] = state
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
				entryState := state
				state = lexer.advance(state, line)
				if lineIdx >= windowStart && lineIdx <= windowEnd && len(line) <= components.CodeEditorMaxHighlightedLine {
					windowLines = append(windowLines, asyncWindowLine{idx: lineIdx, text: line, state: entryState, exit: state})
				}
				lineIdx++
			}

			// Highlight the visible window lines outside the mutex using a worker-local
			// Highlighter so concurrent revisions and UI-thread paints never race on
			// Highlighter's internal lexer/line maps.
			computed := make(map[int]asyncComputedLine, len(windowLines))
			for _, wl := range windowLines {
				select {
				case <-ch:
					return
				default:
				}
				scratch = scratch[:0]
				nextState := wl.exit
				if hasHighlighter {
					nextState, scratch = lexer.paint(&workerHighlighter, wl.state, wl.text, scratch)
				}
				cp := make([]components.CodeEditorRun, len(scratch))
				copy(cp, scratch)
				computed[wl.idx] = asyncComputedLine{runs: cp, state: nextState}
			}

			a.mu.Lock()
			if a.revision != rev || a.cancelCh != ch {
				a.mu.Unlock()
				return
			}
			for k, v := range checkpoints {
				a.checkpoints[k] = v
				a.checkpointState[k] = checkpointStates[k]
			}
			for k, v := range computed {
				a.lineCache[k] = v.runs
				a.lineState[k] = v.state
				a.accessSeq++
				a.lineTouch[k] = a.accessSeq
			}
			if len(a.lineCache) > asyncMaxCachedLines {
				a.evictSurplusLocked(targetLine)
			}

			if nextTarget, ok := a.popNextPendingLocked(); ok {
				a.activeTarget = nextTarget
				nextWinStart := max(0, nextTarget-asyncWindowBefore)
				curStartLine, curStartOffset, curStartState = a.nearestCheckpointLocked(nextWinStart, len(text))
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
