package main

import (
	"math"
	"sync"
	"time"

	"github.com/vivaui/viva/gfx"
)

const (
	actionKeyMaintenance       = "vivapad.maintenance"
	defaultMaintenanceThrottle = 120 * time.Millisecond
	maxActionDrainPasses       = 8
)

type queuedAction struct {
	key string
	fn  func()
}

type frameActionQueue struct {
	inPaint           bool
	inDrain           bool
	inMaintenance     bool
	afterPaintArmed   bool
	maintainedInWake  bool
	ranBeforePaint    bool
	maintenanceQueued bool
	maintenanceEpoch  uint64
	lastMaintAt       time.Time
	lastFingerprint   uint64
	hasFingerprint    bool
	throttle          time.Duration

	pending   []queuedAction
	dedupKeys map[string]struct{}

	// Optional observation hooks used by tests to verify execution ordering and
	// non-reentrancy without adding fields to model.go.
	onBeforeMaintenance func(inPaint bool)
}

var (
	actionQueuesMu sync.Mutex
	actionQueues   = make(map[*model]*frameActionQueue)
)

func (state *model) actionQueue() *frameActionQueue {
	if state == nil {
		return nil
	}
	actionQueuesMu.Lock()
	q := actionQueues[state]
	if q == nil {
		q = &frameActionQueue{
			throttle: defaultMaintenanceThrottle,
		}
		actionQueues[state] = q
	}
	actionQueuesMu.Unlock()
	return q
}

func (state *model) releaseActionQueue() {
	if state == nil {
		return
	}
	actionQueuesMu.Lock()
	delete(actionQueues, state)
	actionQueuesMu.Unlock()
}

func canvasInEventPass(canvas *gfx.Canvas) bool {
	if canvas == nil {
		return false
	}
	if _, ok := canvas.ClickInfo(); ok {
		return true
	}
	_, _, ok := canvas.PointerPass()
	return ok
}

// deferAction schedules fn to run outside paint(), preserving FIFO order.
// When called during a click/pointer event pass, it arms a single canvas.AfterPaint
// drain callback for the frame so multiple deferred actions coalesce cleanly.
func (state *model) deferAction(canvas *gfx.Canvas, fn func()) {
	state.deferActionOnce(canvas, "", fn)
}

// deferActionOnce is like deferAction, but deduplicates queued actions within the
// current pending batch by non-empty key.
func (state *model) deferActionOnce(canvas *gfx.Canvas, key string, fn func()) {
	if state == nil || fn == nil {
		return
	}
	q := state.actionQueue()
	enqueued := q.enqueue(key, fn)
	if !enqueued {
		return
	}
	if canvasInEventPass(canvas) {
		if !q.afterPaintArmed {
			q.afterPaintArmed = true
			canvas.AfterPaint(func() {
				q.afterPaintArmed = false
				state.drainActions()
			})
		}
		return
	}
	// Outside an event pass: if we are inside a normal paint(), endPaintFrame
	// will drain the queue right after paint() returns. If called outside paint
	// and outside drain, ask the UI loop to wake and drain.
	if !q.inPaint && !q.inDrain {
		state.invalidator.Invalidate()
	}
}

// enqueueAction queues a deferred action without a canvas reference, deduplicated
// by non-empty key within the current batch.
func (state *model) enqueueAction(key string, fn func()) bool {
	if state == nil || fn == nil {
		return false
	}
	q := state.actionQueue()
	return q.enqueue(key, fn)
}

func (q *frameActionQueue) enqueue(key string, fn func()) bool {
	if fn == nil {
		return false
	}
	if key != "" {
		if q.dedupKeys == nil {
			q.dedupKeys = make(map[string]struct{}, 4)
		}
		if _, exists := q.dedupKeys[key]; exists {
			return false
		}
		q.dedupKeys[key] = struct{}{}
	}
	q.pending = append(q.pending, queuedAction{key: key, fn: fn})
	return true
}

// drainActions executes queued actions in FIFO order while preventing re-entrant
// drain recursion and bounding chained re-enqueues per pass.
func (state *model) drainActions() int {
	if state == nil {
		return 0
	}
	q := state.actionQueue()
	if q.inPaint || q.inDrain {
		return 0
	}
	if len(q.pending) == 0 {
		return 0
	}
	q.inDrain = true
	defer func() {
		q.inDrain = false
	}()

	executed := 0
	var batch []queuedAction
	for pass := 0; pass < maxActionDrainPasses && len(q.pending) > 0; pass++ {
		batch = append(batch[:0], q.pending...)
		clear(q.pending)
		q.pending = q.pending[:0]
		if len(q.dedupKeys) > 0 {
			clear(q.dedupKeys)
		}
		for _, item := range batch {
			if item.fn != nil {
				item.fn()
				executed++
			}
		}
	}
	if len(q.pending) > 0 {
		// Safety valve: carry remaining chained actions to the next wake turn.
		state.invalidator.Invalidate()
	}
	return executed
}

// beginPaintFrame marks entry into state.paint() so maintenance and deferred
// actions never execute re-entrantly mid-paint.
func (state *model) beginPaintFrame() {
	if state == nil {
		return
	}
	q := state.actionQueue()
	q.inPaint = true
	q.afterPaintArmed = false
	q.ranBeforePaint = q.maintainedInWake
	q.maintainedInWake = false
}

// abortPaintFrame resets inPaint on abnormal exit (e.g. panic inside paint).
func (state *model) abortPaintFrame() {
	if state == nil {
		return
	}
	q := state.actionQueue()
	q.inPaint = false
	q.afterPaintArmed = false
}

// endPaintFrame runs after state.paint() has completely returned.
//   - In a click/pointer event pass, maintenance is queued onto canvas.AfterPaint
//     behind any deferred click actions so it executes once the event pass exits.
//   - In a normal paint pass, any queued actions drain first; then maintenance
//     runs outside paint() if not already satisfied by the preceding handleWake()
//     and not suppressed by throttling.
func (state *model) endPaintFrame(canvas *gfx.Canvas) {
	if state == nil {
		return
	}
	q := state.actionQueue()
	q.inPaint = false

	if canvasInEventPass(canvas) {
		if q.maintenanceQueued || state.shouldRunPostPaintMaintenance(q) {
			q.maintenanceQueued = false
			state.deferActionOnce(canvas, actionKeyMaintenance, func() {
				state.runMaintenancePassWithRepaint(true)
			})
		}
		if len(q.pending) > 0 && !q.afterPaintArmed {
			q.afterPaintArmed = true
			canvas.AfterPaint(func() {
				q.afterPaintArmed = false
				state.drainActions()
			})
		}
		return
	}

	if len(q.pending) > 0 {
		if state.drainActions() > 0 {
			state.invalidator.Invalidate()
		}
	}

	if q.ranBeforePaint && !q.maintenanceQueued {
		return
	}
	if q.maintenanceQueued || state.shouldRunPostPaintMaintenance(q) {
		q.maintenanceQueued = false
		state.runMaintenancePassWithRepaint(true)
	}
}

// scheduleMaintenance records that background maintenance should run after the
// current paint frame finishes. It never executes I/O synchronously inside paint().
func (state *model) scheduleMaintenance(canvas *gfx.Canvas) {
	if state == nil {
		return
	}
	q := state.actionQueue()
	q.maintenanceQueued = true
	if canvasInEventPass(canvas) {
		state.deferActionOnce(canvas, actionKeyMaintenance, func() {
			state.runMaintenancePassWithRepaint(true)
		})
	}
}

// runMaintenancePass executes deferred background/IO maintenance outside paint().
// Intended as the primary maintenance entry point from handleWake() as well as
// explicit callers/tests.
func (state *model) runMaintenancePass() {
	if state == nil {
		return
	}
	state.runMaintenancePassWithRepaint(false)
}

func (state *model) runMaintenancePassFromWake() {
	if state == nil {
		return
	}
	q := state.actionQueue()
	if len(q.pending) > 0 {
		state.drainActions()
	}
	if state.runMaintenancePassWithRepaint(false) {
		q.maintainedInWake = true
	}
}

func (state *model) runMaintenancePassWithRepaint(invalidateOnChange bool) bool {
	if state == nil {
		return false
	}
	q := state.actionQueue()
	if q.inPaint || q.inMaintenance {
		q.maintenanceQueued = true
		return false
	}
	q.inMaintenance = true
	defer func() {
		q.inMaintenance = false
	}()
	if q.onBeforeMaintenance != nil {
		q.onBeforeMaintenance(q.inPaint)
	}
	q.maintenanceQueued = false

	beforeFingerprint := state.maintenanceFingerprint()
	var beforeDocs int
	var beforeCurrent any
	if state.space != nil {
		beforeDocs = len(state.space.Documents)
		beforeCurrent = state.space.Current()
	}
	beforeNotice := state.notice
	beforeToast := state.toast.message

	state.consumeSystemDocuments()
	state.consumeCSVStatsResult()
	state.consumeWorkerPanicNotice()
	state.syncExternalWatches()
	state.tickAutoSave()
	state.snapshotRecovery()

	afterFingerprint := state.maintenanceFingerprint()
	q.lastMaintAt = state.nowTime()
	q.maintenanceEpoch++
	q.lastFingerprint = afterFingerprint
	q.hasFingerprint = true

	if invalidateOnChange && state.space != nil {
		if afterFingerprint != beforeFingerprint ||
			len(state.space.Documents) != beforeDocs ||
			state.space.Current() != beforeCurrent ||
			state.notice != beforeNotice ||
			state.toast.message != beforeToast {
			state.invalidator.Invalidate()
		}
	}
	return true
}

func (state *model) shouldRunPostPaintMaintenance(q *frameActionQueue) bool {
	if state == nil || state.space == nil {
		return false
	}
	// 1. Always process ready async/system notifications promptly.
	if state.hasReadySystemDocuments() || state.workerPanicNotice.Load() != nil {
		return true
	}
	if state.csvStatsPending != nil {
		return true
	}
	// 2. Always synchronize external watches when document bindings are out of date.
	if state.hasUnsyncedExternalWatches() {
		return true
	}
	// 3. First maintenance pass establishes baseline fingerprint and recovery state.
	if !q.hasFingerprint {
		return true
	}
	// 4. Run immediately if workspace/document maintenance-relevant state changed
	// (e.g. text edit, selection move, split toggle, read-only/encoding/fold change).
	fp := state.maintenanceFingerprint()
	if fp != q.lastFingerprint {
		return true
	}
	// 5. For steady-state repaints (scrolling, hover, blink), throttle periodic
	// maintenance (such as delayed auto-save polling) to avoid frame-loop churn.
	if state.autoSave.normalizedMode() == "afterDelay" {
		if q.throttle <= 0 || state.nowTime().Sub(q.lastMaintAt) >= q.throttle {
			return true
		}
	}
	return false
}

func (state *model) hasReadySystemDocuments() bool {
	return len(state.pendingSystemDocuments) > 0 && !state.closingAccepted && !state.batchActive &&
		!state.editorCommandFocusBlocked() && !state.goToOpen && !state.markDialogOpen && !state.byteRangeOpen
}

func (state *model) hasUnsyncedExternalWatches() bool {
	if state.space == nil {
		return false
	}
	for _, doc := range state.space.Documents {
		binding, watching := state.externalBindings[doc]
		if watching && (binding.path != doc.Path || doc.LargeFile() != nil || state.monitors[doc] != nil) {
			return true
		}
		if doc.Path == "" || doc.DiskDigest() == "" || doc.LargeFile() != nil || state.monitors[doc] != nil {
			continue
		}
		if watching {
			if binding.baseline != doc.DiskDigest() {
				return true
			}
			continue
		}
		if !state.externalWatchFailed {
			return true
		}
	}
	return false
}

const (
	fnvOffset64 = 14695981039346656037
	fnvPrime64  = 1099511628211
)

func fnvMixUint64(h, v uint64) uint64 {
	for i := 0; i < 8; i++ {
		h ^= (v >> (i * 8)) & 0xff
		h *= fnvPrime64
	}
	return h
}

func fnvMixString(h uint64, s string) uint64 {
	h = fnvMixUint64(h, uint64(len(s)))
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= fnvPrime64
	}
	return h
}

func fnvMixBool(h uint64, b bool) uint64 {
	if b {
		return fnvMixUint64(h, 1)
	}
	return fnvMixUint64(h, 0)
}

func (state *model) maintenanceFingerprint() uint64 {
	h := uint64(fnvOffset64)
	if state == nil || state.space == nil {
		return h
	}
	h = fnvMixUint64(h, uint64(len(state.space.Documents)))
	h = fnvMixBool(h, state.splitEnabled)
	h = fnvMixUint64(h, uint64(state.activePane))
	h = fnvMixUint64(h, uint64(math.Float32bits(state.splitRatio)))
	h = fnvMixBool(h, state.closingAccepted)
	h = fnvMixString(h, state.autoSave.normalizedMode())
	h = fnvMixUint64(h, uint64(len(state.externalBindings)))
	h = fnvMixUint64(h, uint64(len(state.legacyRecovery)))
	h = fnvMixBool(h, state.provisional.doc != nil)

	current := state.space.Current()
	for idx, doc := range state.space.Documents {
		h = fnvMixUint64(h, uint64(idx))
		h = fnvMixBool(h, doc == current)
		if doc == nil {
			continue
		}
		h = fnvMixString(h, doc.Path)
		h = fnvMixString(h, doc.Name)
		h = fnvMixString(h, doc.DiskDigest())
		h = fnvMixBool(h, doc.Dirty())
		h = fnvMixBool(h, doc.Lightweight())
		h = fnvMixBool(h, doc.LargeFile() != nil)
		h = fnvMixUint64(h, uint64(doc.Encoding()))
		h = fnvMixUint64(h, uint64(doc.SavedEncoding()))
		h = fnvMixUint64(h, uint64(doc.LineEnding()))
		if doc.Editor != nil {
			rev, _ := doc.Editor.LFLabelRevision()
			sel := doc.Editor.Selection()
			h = fnvMixUint64(h, rev)
			h = fnvMixUint64(h, uint64(sel.Start))
			h = fnvMixUint64(h, uint64(sel.End))
			h = fnvMixUint64(h, uint64(doc.Editor.Caret()))
			h = fnvMixBool(h, doc.Editor.CompositionActive())
		}
		h = fnvMixUint64(h, uint64(state.paneOwner[doc]))
		h = fnvMixBool(h, state.readOnly[doc])
		h = fnvMixBool(h, state.isPinned(doc))
		h = fnvMixUint64(h, uint64(state.tabColors[doc]))
		lang, langSelected := state.languages[doc]
		h = fnvMixBool(h, langSelected)
		h = fnvMixString(h, lang)
		if folds := state.folded[doc]; len(folds) > 0 {
			h = fnvMixUint64(h, uint64(len(folds)))
			var foldXor uint64
			for line, active := range folds {
				if active {
					foldXor ^= uint64(line+1) * 0x9e3779b97f4a7c15
				}
			}
			h = fnvMixUint64(h, foldXor)
		}
	}
	return h
}
