package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"vivapad/internal/document"
	"vivapad/internal/recovery"
)

func TestActionQueueMaintenanceNeverRunsInsidePaint(t *testing.T) {
	dir := t.TempDir()
	sessionPath := filepath.Join(dir, "session.json")
	openedPath := filepath.Join(dir, "opened.txt")
	queuedPath := filepath.Join(dir, "queued.txt")
	if err := os.WriteFile(openedPath, []byte("opened body"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(queuedPath, []byte("queued body"), 0600); err != nil {
		t.Fatal(err)
	}

	state := newStartupModel([]string{openedPath}, sessionPath)
	t.Cleanup(func() {
		newConfig(state).OnClosed()
	})
	state.space.Current().Editor.Insert("unsaved ")

	// Stage all maintenance side-effect producers before calling state.paint directly.
	state.queueSystemDocument(queuedPath)
	job := &csvStatsJob{source: captureDocumentSnapshot(state.space.Current()), title: "stats.md"}
	_, gen := job.slot.Start(nil)
	job.slot.Publish(gen, csvStatsResult{markdown: "# CSV Stats\n\nok\n"})
	state.csvStats = job
	panicMsg := "synthetic worker panic"
	state.workerPanicNotice.Store(&panicMsg)

	var observedInPaint []bool
	q := state.actionQueue()
	q.onBeforeMaintenance = func(inPaint bool) {
		observedInPaint = append(observedInPaint, inPaint)
	}

	// 1. Direct state.paint() must stay pure: no maintenance side effects run mid-paint.
	var canvas gfx.Canvas
	state.paint(&canvas, gfx.Size{Width: 1024, Height: 640})

	if len(state.pendingSystemDocuments) != 1 {
		t.Fatalf("paint() consumed pendingSystemDocuments prematurely: len=%d", len(state.pendingSystemDocuments))
	}
	if state.csvStats == nil {
		t.Fatal("paint() consumed csvStatsPending prematurely")
	}
	if state.workerPanicNotice.Load() == nil {
		t.Fatal("paint() consumed workerPanicNotice prematurely")
	}
	if state.externalWatcher != nil {
		t.Fatal("paint() initialized externalWatcher synchronously inside paint")
	}
	if q.maintenanceEpoch != 0 {
		t.Fatalf("maintenanceEpoch after direct paint() = %d, want 0", q.maintenanceEpoch)
	}

	// 2. Re-entering runMaintenancePass while inPaint is true must defer instead of mutating.
	q.inPaint = true
	state.runMaintenancePass()
	if q.maintenanceEpoch != 0 || !q.maintenanceQueued {
		t.Fatalf("mid-paint runMaintenancePass did not defer: epoch=%d queued=%v", q.maintenanceEpoch, q.maintenanceQueued)
	}
	q.inPaint = false

	// 3. Running maintenance outside paint consumes every staged item cleanly.
	state.runMaintenancePass()
	if q.maintenanceEpoch != 1 {
		t.Fatalf("maintenanceEpoch = %d, want 1", q.maintenanceEpoch)
	}
	if len(observedInPaint) != 1 || observedInPaint[0] {
		t.Fatalf("observed inPaint during maintenance = %v, want [false]", observedInPaint)
	}
	if len(state.pendingSystemDocuments) != 0 {
		t.Fatalf("pendingSystemDocuments not consumed: %v", state.pendingSystemDocuments)
	}
	// Opening the queued system document cancels the old CSV job without consuming it.
	for _, doc := range state.space.Documents {
		if doc.Name == "stats.md" {
			t.Fatal("maintenance opened CSV result outside wake")
		}
	}
	state.handleWake()
	if state.csvStats != nil {
		t.Fatal("wake did not consume or discard CSV stats")
	}
	if state.workerPanicNotice.Load() != nil {
		t.Fatal("workerPanicNotice not consumed")
	}
	if !strings.Contains(state.notice, panicMsg) {
		t.Fatalf("worker panic notice not surfaced: %q", state.notice)
	}
	if state.externalWatcher == nil || len(state.externalBindings) == 0 {
		t.Fatalf("externalWatcher not synchronized: watcher=%v bindings=%d", state.externalWatcher, len(state.externalBindings))
	}
	if err := state.recoveryWriter.Wait(); err != nil {
		t.Fatalf("recoveryWriter.Wait: %v", err)
	}
	stored, err := recovery.Load(state.recoveryPath)
	if err != nil || len(stored.Tabs) == 0 {
		t.Fatalf("recovery backup not written after maintenance pass: stored=%+v err=%v", stored, err)
	}
}

func TestActionQueueDeferActionOrderDedupAndReentrancy(t *testing.T) {
	t.Run("event-pass-fifo-and-dedup", func(t *testing.T) {
		state := newModel()
		t.Cleanup(state.releaseActionQueue)

		var canvas gfx.Canvas
		var order []string
		canvas.BeginEventPass(fullscreenRestoreID, gfx.ClickInfo{})
		state.deferAction(&canvas, func() { order = append(order, "first") })
		state.deferAction(&canvas, func() { order = append(order, "second") })
		state.deferActionOnce(&canvas, "dup-key", func() { order = append(order, "dedup-1") })
		state.deferActionOnce(&canvas, "dup-key", func() { order = append(order, "dedup-2-should-skip") })
		state.deferAction(&canvas, func() { order = append(order, "third") })
		canvas.EndEventPass()

		if len(order) != 0 {
			t.Fatalf("deferred actions ran before RunAfterPaint: %v", order)
		}
		if !canvas.RunAfterPaint() {
			t.Fatal("expected AfterPaint callback to be armed during event pass")
		}
		want := []string{"first", "second", "dedup-1", "third"}
		if !slices.Equal(order, want) {
			t.Fatalf("action execution order = %v, want %v", order, want)
		}
	})

	t.Run("reentrant-enqueue-and-drain-guard", func(t *testing.T) {
		state := newModel()
		t.Cleanup(state.releaseActionQueue)

		var order []string
		reentrantDrainCount := -1
		state.enqueueAction("", func() {
			order = append(order, "a")
			// Nested drainActions call must be blocked by the re-entrancy guard.
			reentrantDrainCount = state.drainActions()
			state.enqueueAction("nested", func() {
				order = append(order, "a-nested")
			})
			state.enqueueAction("nested", func() {
				order = append(order, "a-nested-dup-should-skip")
			})
		})
		state.enqueueAction("", func() {
			order = append(order, "b")
		})

		if got := state.drainActions(); got != 3 {
			t.Fatalf("drainActions executed %d actions, want 3", got)
		}
		if reentrantDrainCount != 0 {
			t.Fatalf("re-entrant drainActions executed %d actions, want 0", reentrantDrainCount)
		}
		want := []string{"a", "b", "a-nested"}
		if !slices.Equal(order, want) {
			t.Fatalf("order = %v, want %v", order, want)
		}
	})

	t.Run("infinite-reenqueue-bounded", func(t *testing.T) {
		state := newModel()
		t.Cleanup(state.releaseActionQueue)

		runs := 0
		var self func()
		self = func() {
			runs++
			state.enqueueAction("loop", self)
		}
		state.enqueueAction("loop", self)
		executed := state.drainActions()
		if executed != maxActionDrainPasses || runs != maxActionDrainPasses {
			t.Fatalf("drain passes = %d (runs=%d), want bounded %d", executed, runs, maxActionDrainPasses)
		}
		if len(state.actionQueue().pending) == 0 {
			t.Fatal("expected overflowed action to remain queued for next wake turn")
		}
	})
}

func TestActionQueueWakeCoalescingAndThrottle(t *testing.T) {
	dir := t.TempDir()
	sessionPath := filepath.Join(dir, "session.json")
	incoming := filepath.Join(dir, "incoming.txt")
	if err := os.WriteFile(incoming, []byte("hello from system"), 0600); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	state := newStartupModel(nil, sessionPath)
	state.clock = func() time.Time { return now }

	var inPaintViolations int
	q := state.actionQueue()
	q.onBeforeMaintenance = func(inPaint bool) {
		if inPaint {
			inPaintViolations++
		}
	}

	session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 1})
	if err != nil {
		t.Fatalf("headless.Open: %v", err)
	}
	defer session.Close()
	driver := session.Driver()

	if inPaintViolations != 0 {
		t.Fatalf("maintenance ran inside paint %d times", inPaintViolations)
	}
	initialEpoch := q.maintenanceEpoch
	if initialEpoch != 1 {
		t.Fatalf("initial maintenanceEpoch = %d, want 1", initialEpoch)
	}

	// Steady-state repaints (e.g. scrolling/hover/cursor blink) with no document
	// changes must not trigger redundant maintenance passes.
	for i := 0; i < 5; i++ {
		now = now.Add(16 * time.Millisecond)
		if err := driver.Paint(); err != nil {
			t.Fatal(err)
		}
	}
	// Note: driver.Paint() calls driver.redraw() -> OnWake -> runMaintenancePassFromWake,
	// whereas direct config.Paint without wake should be throttled by fingerprint.
	epochBeforeDirectPaints := q.maintenanceEpoch
	var scratch gfx.Canvas
	cfg := newConfig(state)
	for i := 0; i < 5; i++ {
		now = now.Add(16 * time.Millisecond)
		cfg.Paint(&scratch, gfx.Size{Width: 1024, Height: 640})
	}
	if q.maintenanceEpoch != epochBeforeDirectPaints {
		t.Fatalf("steady-state config.Paint ran redundant maintenance: before=%d after=%d", epochBeforeDirectPaints, q.maintenanceEpoch)
	}

	// Queueing a system document and calling driver.Pump() must run maintenance
	// once in handleWake() and NOT duplicate it in the immediately following paint.
	epochBeforeWake := q.maintenanceEpoch
	state.queueSystemDocument(incoming)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if q.maintenanceEpoch != epochBeforeWake+1 {
		t.Fatalf("Pump() ran maintenance %d times, want exactly 1", q.maintenanceEpoch-epochBeforeWake)
	}
	if state.space.Current().Editor.String() != "hello from system" {
		t.Fatalf("queued system document not opened via wake maintenance: %q", state.space.Current().Editor.String())
	}
	if inPaintViolations != 0 {
		t.Fatalf("maintenance ran inside paint %d times", inPaintViolations)
	}
}

func TestActionQueueAutoSaveExternalRecoveryAndCommandFocus(t *testing.T) {
	dir := t.TempDir()
	sessionPath := filepath.Join(dir, "config", "session.json")
	filePath := filepath.Join(dir, "work.txt")
	if err := os.WriteFile(filePath, []byte("v1"), 0600); err != nil {
		t.Fatal(err)
	}

	state := newStartupModel([]string{filePath}, sessionPath)
	session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 1})
	if err != nil {
		t.Fatalf("headless.Open: %v", err)
	}
	defer session.Close()
	driver := session.Driver()

	// 1. External change watcher must be active right after first frame outside paint.
	doc := state.space.Current()
	if state.externalWatcher == nil || state.externalBindings[doc].path != doc.Path {
		t.Fatalf("external watch missing after initial frame: watcher=%v binding=%+v", state.externalWatcher, state.externalBindings[doc])
	}
	if err := os.WriteFile(filePath, []byte("v1-external"), 0600); err != nil {
		t.Fatal(err)
	}
	waitM5ExternalChange(t, state, driver)
	if state.externalChanges[doc] == "" {
		t.Fatal("expected external change to be detected")
	}
	clickID(t, driver, externalIgnoreID)
	if state.externalChanges[doc] != "" {
		t.Fatal("expected external change banner cleared after Ignore")
	}

	// 2. Recovery snapshot must flush promptly after typing without requiring Pump().
	clickID(t, driver, editorID)
	if err := driver.Type(" edited"); err != nil {
		t.Fatal(err)
	}
	if err := state.recoveryWriter.Wait(); err != nil {
		t.Fatalf("recoveryWriter.Wait: %v", err)
	}
	stored, err := recovery.Load(state.recoveryPath)
	if err != nil || len(stored.Tabs) != 1 || !strings.Contains(stored.Tabs[0].Content, "edited") {
		t.Fatalf("recovery backup missing typed edit: stored=%+v err=%v", stored, err)
	}

	// 3. Auto-save afterDelay saves once elapsed exceeds configured delay.
	autoSavePath := filepath.Join(dir, "autosave.txt")
	if err := os.WriteFile(autoSavePath, []byte("base"), 0600); err != nil {
		t.Fatal(err)
	}
	if !state.openDocumentPaths([]string{autoSavePath}) {
		t.Fatalf("openDocumentPaths: %s", state.notice)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	autoDoc := state.space.Current()
	autoDoc.Editor.Insert("edited ")
	state.autoSave.mode = "afterDelay"
	state.autoSave.delayMs = 500
	state.runMaintenancePass()
	state.autoSave.lastEditAt[autoDoc] = time.Now().Add(-600 * time.Millisecond)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if autoDoc.Dirty() {
		t.Fatalf("expected afterDelay auto-save via wake maintenance to clear dirty flag: eligible=%v notice=%q",
			state.autoSaveEligible(autoDoc), state.notice)
	}
	diskBytes, err := os.ReadFile(autoSavePath)
	if err != nil || string(diskBytes) != "edited base" {
		t.Fatalf("auto-saved disk content = %q (err=%v), want %q", diskBytes, err, "edited base")
	}

	// 4. Command focus settlement returns focus to active split editor.
	right := state.space.NewDocument()
	right.Editor.Insert("right pane")
	state.toggleSplit()
	state.paneDocs = [2]*document.Document{doc, right}
	state.paneOwner[doc], state.paneOwner[right] = 0, 1
	state.activePane = 1
	state.space.Select(1)
	state.requestEditorCommandFocus()
	if !state.focusViewRequested || state.focusViewArmed {
		t.Fatalf("requestEditorCommandFocus state = requested:%v armed:%v, want true/false", state.focusViewRequested, state.focusViewArmed)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if got := driver.Snapshot().Focused; got != rightEditorID || state.focusViewRequested || state.focusViewArmed {
		t.Fatalf("settled split editor focus = %v (requested=%v armed=%v), want %v", got, state.focusViewRequested, state.focusViewArmed, rightEditorID)
	}
}

func TestFocusSettlementStateMachine(t *testing.T) {
	var requested, armed bool
	settlement := focusSettlement{requested: &requested, armed: &armed}

	invalidations := 0
	invalidate := func() { invalidations++ }

	// Two-frame handoff: frame 1 arms and invalidates; frame 2 focuses and clears.
	settlement.request(false, invalidate)
	if !requested || armed || invalidations != 1 {
		t.Fatalf("after request(false): requested=%v armed=%v inv=%d", requested, armed, invalidations)
	}
	var frame1 gfx.Canvas
	if settled := settlement.settle(&frame1, editorID, false, invalidate); settled {
		t.Fatal("two-frame settlement must not request focus on frame 1")
	}
	if !requested || !armed || invalidations != 2 || frame1.FocusRequest() != (gfx.ID{}) {
		t.Fatalf("after frame 1: requested=%v armed=%v inv=%d focusReq=%v", requested, armed, invalidations, frame1.FocusRequest())
	}
	var frame2 gfx.Canvas
	if settled := settlement.settle(&frame2, editorID, false, invalidate); !settled {
		t.Fatal("two-frame settlement did not request focus on frame 2")
	}
	if requested || armed || frame2.FocusRequest() != editorID {
		t.Fatalf("after frame 2: requested=%v armed=%v focusReq=%v", requested, armed, frame2.FocusRequest())
	}

	// Blocked request cancels cleanly without issuing RequestFocus.
	settlement.request(true, nil)
	var blockedCanvas gfx.Canvas
	if settled := settlement.settle(&blockedCanvas, editorID, true, invalidate); settled {
		t.Fatal("blocked settlement must not request focus")
	}
	if requested || armed || blockedCanvas.FocusRequest() != (gfx.ID{}) {
		t.Fatalf("after blocked settle: requested=%v armed=%v focusReq=%v", requested, armed, blockedCanvas.FocusRequest())
	}

	// Immediate first-frame request issues focus immediately.
	settlement.request(true, nil)
	var immediateCanvas gfx.Canvas
	if settled := settlement.settle(&immediateCanvas, rightEditorID, false, invalidate); !settled {
		t.Fatal("immediate settlement did not issue focus on first frame")
	}
	if requested || armed || immediateCanvas.FocusRequest() != rightEditorID {
		t.Fatalf("after immediate settle: requested=%v armed=%v focusReq=%v", requested, armed, immediateCanvas.FocusRequest())
	}
}

func TestActionQueueFrameHandoffFixes(t *testing.T) {
	t.Run("non-event-pass-drain-invalidates", func(t *testing.T) {
		state, driver := startDriver(t)
		ran := false

		// Enqueue an action inside a simulated normal paint pass and verify endPaintFrame
		// drains it AND triggers state.invalidator.Invalidate() so Wakes() receives a signal.
		drainWakeChannel := func() {
			for {
				select {
				case <-driver.Wakes():
				default:
					return
				}
			}
		}
		drainWakeChannel()

		var canvas gfx.Canvas
		state.beginPaintFrame()
		state.enqueueAction("post-paint-ui-update", func() {
			ran = true
			state.notice = "updated after paint"
		})
		state.endPaintFrame(&canvas)

		if !ran {
			t.Fatal("expected non-event-pass endPaintFrame to drain pending action")
		}
		select {
		case <-driver.Wakes():
		default:
			t.Fatal("expected endPaintFrame to call Invalidate() when drainActions() > 0")
		}
	})

	t.Run("event-pass-unarmed-pending-arms-afterpaint", func(t *testing.T) {
		state := newModel()
		t.Cleanup(state.releaseActionQueue)

		// Establish baseline fingerprint so shouldRunPostPaintMaintenance is false.
		state.runMaintenancePass()

		// Queue an action without a canvas reference before beginPaintFrame resets afterPaintArmed.
		ran := false
		state.enqueueAction("pre-queued", func() {
			ran = true
		})

		var canvas gfx.Canvas
		canvas.BeginEventPass(fullscreenRestoreID, gfx.ClickInfo{})
		state.beginPaintFrame()
		state.endPaintFrame(&canvas)
		canvas.EndEventPass()

		if ran {
			t.Fatal("pending action ran before RunAfterPaint")
		}
		if !canvas.RunAfterPaint() {
			t.Fatal("expected endPaintFrame in EventPass to arm canvas.AfterPaint for pre-queued pending action")
		}
		if !ran {
			t.Fatal("expected RunAfterPaint to drain pre-queued pending action")
		}
	})

	t.Run("second-autosave-fingerprint-change-invalidates-dirty-dot", func(t *testing.T) {
		dir := t.TempDir()
		sessionPath := filepath.Join(dir, "config", "session.json")
		filePath := filepath.Join(dir, "notes.txt")
		if err := os.WriteFile(filePath, []byte("base"), 0600); err != nil {
			t.Fatal(err)
		}

		state := newStartupModel([]string{filePath}, sessionPath)
		state.autoSave.mode = "afterDelay"
		state.autoSave.delayMs = 500

		session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 1})
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		driver := session.Driver()
		doc := state.space.Current()

		// First edit + first afterDelay auto-save (sets state.notice = "Auto-saved notes.txt").
		clickID(t, driver, editorID)
		if err := driver.Type(" one"); err != nil {
			t.Fatal(err)
		}
		state.runMaintenancePass()
		state.autoSave.lastEditAt[doc] = time.Now().Add(-700 * time.Millisecond)
		state.runMaintenancePass()
		if doc.Dirty() {
			t.Fatalf("expected first afterDelay auto-save to clear dirty state: notice=%q", state.notice)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}

		// Second edit on the SAME file while state.notice is already "Auto-saved notes.txt".
		if err := driver.Type(" two"); err != nil {
			t.Fatal(err)
		}
		if !doc.Dirty() {
			t.Fatal("expected second edit to mark document dirty")
		}
		state.runMaintenancePass()
		for {
			select {
			case <-driver.Wakes():
			default:
				goto drained
			}
		}
	drained:
		// Backdate lastEditAt past delayMs and run post-paint maintenance with repaint=true:
		// notice stays identical ("Auto-saved notes.txt"), only doc.Dirty()/DiskDigest() in fingerprint changes!
		state.autoSave.lastEditAt[doc] = time.Now().Add(-700 * time.Millisecond)
		if !state.runMaintenancePassWithRepaint(true) {
			t.Fatal("expected runMaintenancePassWithRepaint(true) to execute")
		}
		if doc.Dirty() {
			t.Fatal("expected second afterDelay auto-save to clear doc.Dirty()")
		}
		select {
		case <-driver.Wakes():
		default:
			t.Fatal("expected runMaintenancePassWithRepaint(true) to trigger Invalidate() when maintenanceFingerprint changes on second auto-save")
		}
	})
}
