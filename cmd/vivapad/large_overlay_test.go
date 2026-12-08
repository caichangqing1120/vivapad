package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"vivapad/internal/document"
	"vivapad/internal/largefile"
	"vivapad/internal/shortcuts"
	"vivapad/internal/updater"
)

func openOverlayTab(t *testing.T, state *model) *document.Document {
	t.Helper()
	old := document.LargeFileThreshold
	document.LargeFileThreshold = 1
	t.Cleanup(func() { document.LargeFileThreshold = old })
	path := filepath.Join(t.TempDir(), "large.txt")
	if err := os.WriteFile(path, []byte("base\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if !state.openDocumentPaths([]string{path}) {
		t.Fatal(state.notice)
	}
	doc := state.space.Current()
	// Registered after TempDir: release every file handle before Windows
	// cleanup removes the fixture (the driver's cleanup was registered first).
	t.Cleanup(func() {
		if job := state.largeSave; job != nil && job.doc == doc {
			job.cancel()
			<-job.done
			_ = doc.FinishOverlaySave(job.work)
			state.largeSave = nil
		}
		_ = doc.Close()
	})
	return doc
}

func editOverlayTab(t *testing.T, state *model) *document.Document {
	t.Helper()
	doc := openOverlayTab(t, state)
	if err := doc.EnableOverlayEdit(); err != nil {
		t.Fatal(err)
	}
	if err := doc.Overlay().Insert(0, []byte("draft ")); err != nil {
		t.Fatal(err)
	}
	return doc
}

func awaitOverlaySave(t *testing.T, state *model, driver *app.Driver) {
	t.Helper()
	job := state.largeSave
	if job == nil {
		return // the driver may already have consumed a completed save
	}
	<-job.done // completion signal, no clock-dependent polling/short timeout
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	state.consumeOverlaySave()
	if state.largeSave == job {
		t.Fatal("save did not finish")
	}
}

func checkOverlaySaved(t *testing.T, path, want string) {
	t.Helper()
	f, err := largefile.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	o := largefile.NewOverlay(f)
	b := make([]byte, len(want))
	if n, err := o.ReadAt(b, 0); err != nil || n != len(want) || string(b) != want || o.Len() != int64(len(want)) {
		t.Fatalf("disk = %q (%d), %v; want %q", b, n, err, want)
	}
}

func TestLargeOverlayCloseGates(t *testing.T) {
	for _, mode := range []string{"tab", "exit", "update", "batch"} {
		for _, choice := range []string{"save", "discard", "cancel"} {
			t.Run(mode+"/"+choice, func(t *testing.T) {
				state, driver := startDriver(t)
				doc := editOverlayTab(t, state)
				closed := 0
				switch mode {
				case "tab":
					state.closeTab(state.space.Active)
				case "batch":
					state.startBatchClose(nil)
				case "exit":
					newConfig(state).OnCloseRequest(func() { closed++ })
				case "update":
					state.updates.engine = testM6Updater{install: func(quit func()) error {
						quit()
						return nil
					}}
					state.updates.prepared = &updater.Prepared{}
					config := newConfig(state)
					state.closeWindow = func() { config.OnCloseRequest(func() { closed++ }) }
					state.requestUpdateInstall()
				}
				if state.pendingClose != state.documentIndex(doc) || closed != 0 || !doc.Dirty() {
					t.Fatal("dirty close bypassed confirmation")
				}
				if err := driver.Pump(); err != nil {
					t.Fatal(err)
				}
				switch choice {
				case "cancel":
					clickID(t, driver, cancelCloseID)
					if state.pendingClose >= 0 || state.documentIndex(doc) < 0 || !doc.Dirty() || closed != 0 {
						t.Fatal("cancel lost draft")
					}
				case "discard":
					clickID(t, driver, discardID)
					if mode == "update" {
						if !doc.Dirty() || closed != 1 {
							t.Fatal("update discard gate")
						}
					} else if state.documentIndex(doc) >= 0 {
						t.Fatal("discard did not close")
					}
				case "save":
					clickID(t, driver, saveCloseID)
					awaitOverlaySave(t, state, driver)
					if doc.Dirty() {
						t.Fatal("saved document remains dirty")
					}
					checkOverlaySaved(t, doc.Path, "draft base\n")
					if mode == "update" {
						if closed != 1 {
							t.Fatal("update did not resume")
						}
					} else if state.documentIndex(doc) >= 0 {
						t.Fatal("save did not resume close")
					}
				}
				if choice != "save" {
					checkOverlaySaved(t, doc.Path, "base\n")
				}
			})
		}
	}
}

func TestLargeOverlayEnableConfirmation(t *testing.T) {
	state, driver := startDriver(t)
	state.command(enableLargeEditCommand)
	if state.overlayEnableDoc != nil {
		t.Fatal("enabled ordinary tab")
	}
	doc := openOverlayTab(t, state)
	state.command(enableLargeEditCommand)
	if doc.OverlayEditing() || state.overlayEnableDoc != doc {
		t.Fatal("missing explicit confirmation")
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, overlayCancelID)
	if doc.OverlayEditing() {
		t.Fatal("cancel enabled overlay")
	}
	state.command(enableLargeEditCommand)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, overlayEnableID)
	if !doc.OverlayEditing() || !strings.Contains(state.largeStatus(doc), "Large File (Overlay Edit)") {
		t.Fatal("enable/status failed")
	}
	assertEditorHitReadOnly(t, driver, editorID, false)
	state.toggleMonitoring()
	if state.monitors[doc] != nil {
		t.Fatal("overlay and tail monitoring became active together")
	}
	state.query.Insert("base")
	state.prepareLargeReplace(false)
	if state.largeReplace != nil {
		t.Fatal("overlay permitted streaming replacement")
	}
	for _, command := range []string{"Sort Lines Ascending", "Delete Line", "Unix (LF)", "UTF-16 LE", "Replace All in Open Documents"} {
		state.command(command)
		if doc.Editor.String() != "" || !strings.Contains(state.notice, "Read-Only") && command != "Replace All in Open Documents" {
			t.Fatalf("mutation guard %s: %s", command, state.notice)
		}
	}
}

func TestLargeOverlaySaveAll(t *testing.T) {
	state, driver := startDriver(t)
	first := editOverlayTab(t, state)
	second := editOverlayTab(t, state)
	state.command("Save All")
	for state.largeSave != nil {
		awaitOverlaySave(t, state, driver)
	}
	if first.Dirty() || second.Dirty() {
		t.Fatal("Save All skipped an overlay")
	}
	checkOverlaySaved(t, first.Path, "draft base\n")
	checkOverlaySaved(t, second.Path, "draft base\n")
}

func TestLargeOverlayCancelSaveKeepsCloseGate(t *testing.T) {
	state, driver := startDriver(t)
	doc := editOverlayTab(t, state)
	state.closeTab(state.space.Active)
	// Reserve the real save but schedule its worker only after Cancel. This
	// tests cancellation deterministically, independent of disk/CPU speed.
	work, err := doc.BeginOverlaySave()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	job := &overlaySaveJob{doc: doc, work: work, cancel: cancel, done: make(chan struct{}), closeAfter: true}
	state.largeSave = job
	// No worker has run yet: closing/discarding/reloading must not retire the
	// base while the reserved save owns it. No latency assumption is needed.
	closed := 0
	newConfig(state).OnCloseRequest(func() { closed++ })
	state.finishClose(true)
	state.closeTab(state.space.Active)
	if state.reloadDocument(state.space.Active, true) != nil || closed != 0 || state.documentIndex(doc) < 0 || !doc.Dirty() {
		t.Fatal("pending save let a competing operation retire the document")
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, overlayCancelID)
	work.Run(ctx)
	close(job.done)
	state.consumeOverlaySave()
	if state.largeSave != nil || state.documentIndex(doc) < 0 || !doc.Dirty() || state.pendingClose < 0 {
		t.Fatal("cancel discarded draft or close gate")
	}
	checkOverlaySaved(t, doc.Path, "base\n")
}

func TestLargeOverlayPaletteAvailability(t *testing.T) {
	state, _ := startDriver(t)
	findEntry := func() *paletteEntry {
		state.openCommandPalette(shortcuts.CommandPalette, editorID)
		defer state.closeCommandPalette()
		for _, entry := range state.commandPalette.entries {
			if entry.command == enableLargeEditCommand {
				return &entry
			}
		}
		return nil
	}
	if findEntry() != nil {
		t.Fatal("entry exposed for regular document")
	}
	doc := openOverlayTab(t, state)
	for _, chinese := range []bool{false, true} {
		state.chineseUI = chinese
		entry := findEntry()
		if entry == nil || entry.label != state.tr("Enable Large File Editing", "启用大文件编辑") {
			t.Fatal("missing translated palette entry")
		}
	}
	if err := doc.EnableOverlayEdit(); err != nil {
		t.Fatal(err)
	}
	if findEntry() != nil {
		t.Fatal("entry still exposed after enabling")
	}
}

func TestLargeOverlaySaveErrors(t *testing.T) {
	state := newModel()
	message := state.overlaySaveError(fmt.Errorf("%w: need 123 bytes, available 45 bytes", largefile.ErrInsufficientSpace))
	if !strings.Contains(message, "123") || !strings.Contains(message, "45") {
		t.Fatal(message)
	}
	if message := state.overlaySaveError(largefile.ErrChanged); !strings.Contains(message, "save refused") || strings.Contains(message, "Save As") {
		t.Fatal(message)
	}
}

func TestLargeOverlayPrimarySaveAndFailure(t *testing.T) {
	state, driver := startDriver(t)
	doc := editOverlayTab(t, state)
	if _, err := driver.ShortcutChord(primary(), 's'); err != nil {
		t.Fatal(err)
	}
	awaitOverlaySave(t, state, driver)
	if doc.Dirty() || doc.Overlay().Undo() {
		t.Fatal("save not rebased")
	}
	checkOverlaySaved(t, doc.Path, "draft base\n")
	// Start directly so no driver wake can consume this reservation before
	// the duplicate-save assertion (the worker may finish at any speed).
	state.save(state.space.Active, false)
	job := state.largeSave
	if job == nil || state.save(state.space.Active, false) || state.largeSave != job {
		t.Fatal("duplicate save started")
	}
	awaitOverlaySave(t, state, driver)
	if err := doc.Overlay().Insert(0, []byte("keep ")); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(doc.Path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := f.WriteString("external\n")
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil {
		t.Fatalf("append: %v, %v", writeErr, closeErr)
	}
	state.closeTab(state.space.Active)
	state.finishClose(false)
	awaitOverlaySave(t, state, driver)
	if state.pendingClose < 0 || !doc.Dirty() || !strings.Contains(state.notice, "changed on disk") {
		t.Fatalf("failed save lost draft/close gate: %s", state.notice)
	}
	checkOverlaySaved(t, doc.Path, "draft base\nexternal\n")
}

func TestLargeOverlayConciseSummaryCollapsibleDetailsAndButtonOrder(t *testing.T) {
	state, driver := startDriver(t)
	_ = openOverlayTab(t, state)
	state.command(enableLargeEditCommand)
	if state.overlayEnableDoc == nil {
		t.Fatal("overlay confirmation dialog did not open")
	}

	for _, chinese := range []bool{false, true} {
		state.chineseUI = chinese
		state.setOverlayDetailsExpanded(false)
		for _, sz := range []struct{ w, h int }{{1280, 800}, {640, 400}} {
			if err := driver.Resize(sz.w, sz.h); err != nil {
				t.Fatal(err)
			}
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			snap := driver.Snapshot()
			if !snapshotHasHit(snap, overlayDetailsToggleID) {
				t.Fatalf("zh=%t %dx%d: missing collapsible details toggle", chinese, sz.w, sz.h)
			}
			// Collapsed by default: technical 64 MiB bullet should be hidden.
			if searchUIContains(driver, "64 MiB") {
				t.Fatalf("zh=%t %dx%d: technical details should start collapsed", chinese, sz.w, sz.h)
			}
			// Secondary (Cancel) on LEFT, Primary (Enable Editing) on RIGHT.
			var cancelRect, enableRect gfx.Rect
			for _, hit := range snap.Hits {
				switch hit.ID {
				case overlayCancelID:
					cancelRect = hit.Bounds
				case overlayEnableID:
					enableRect = hit.Bounds
				}
			}
			if cancelRect.Width == 0 || enableRect.Width == 0 {
				t.Fatalf("missing cancel/enable buttons: cancel=%+v enable=%+v", cancelRect, enableRect)
			}
			if !(cancelRect.X+cancelRect.Width < enableRect.X) {
				t.Fatalf("expected Cancel on left of Enable Editing: cancel=%+v enable=%+v", cancelRect, enableRect)
			}
			if problems := headless.CheckLayout(snap); len(problems) != 0 {
				t.Fatalf("collapsed large overlay layout zh=%t %dx%d: %+v", chinese, sz.w, sz.h, problems)
			}
		}

		// Expand technical details and verify layout at both sizes.
		clickID(t, driver, overlayDetailsToggleID)
		if !state.overlayDetailsExpanded() {
			t.Fatal("clicking details toggle did not expand technical details")
		}
		if !searchUIContains(driver, "64 MiB") {
			t.Fatal("expanded technical details missing 64 MiB limit info")
		}
		for _, sz := range []struct{ w, h int }{{1280, 800}, {640, 400}} {
			if err := driver.Resize(sz.w, sz.h); err != nil {
				t.Fatal(err)
			}
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
				t.Fatalf("expanded large overlay layout zh=%t %dx%d: %+v", chinese, sz.w, sz.h, problems)
			}
		}
	}

	clickID(t, driver, overlayCancelID)
	if state.overlayDetailsExpanded() {
		t.Fatal("canceling overlay dialog did not reset details expanded state")
	}
}
