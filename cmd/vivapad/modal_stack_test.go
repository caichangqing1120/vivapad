package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/logmerge"
)

func TestModalRegistryConsistencyAcrossAllGates(t *testing.T) {
	dropPath := filepath.Join(t.TempDir(), "modal_drop.txt")
	if err := os.WriteFile(dropPath, []byte("drop payload"), 0600); err != nil {
		t.Fatal(err)
	}
	dropEvent := gfx.FileDropEvent{Phase: gfx.FileDropDrop, Paths: []string{dropPath}}
	newDocShortcut := gfx.KeyEvent{Key: gfx.KeyUnknown, Text: "n", Modifiers: primary(), Target: editorID}
	plainKey := gfx.KeyEvent{Key: gfx.KeyUnknown, Text: "x", Target: editorID}

	activators := map[string]func(*model){
		"large-overlay": func(s *model) {
			s.overlayEnableDoc = s.space.Current()
		},
		"hex-view": func(s *model) {
			s.hexView = &hexDialog{}
		},
		"command-palette": func(s *model) {
			s.openCommandPalette("", editorID)
		},
		"npp-import": func(s *model) {
			s.nppImport = &nppImportDialog{root: text.NewEditor("")}
		},
		"batch-convert": func(s *model) {
			s.batchConvert = &batchConvertDialog{root: text.NewEditor(""), glob: text.NewEditor("")}
		},
		"m5-dialog": func(s *model) {
			s.openM5Dialog(udlManagerCommand, -1, "", "", "", "", "", "", "")
		},
		"shortcut-mapper": func(s *model) {
			s.openShortcutMapper()
		},
		"update-prompt": func(s *model) {
			s.updates.autoPrompt = true
		},
		"save-session-options": func(s *model) {
			s.saveSessionOptionsOpen = true
		},
		"column-dialog": func(s *model) {
			s.columnDialogOpen = true
		},
		"preferences": func(s *model) {
			s.preferencesOpen = true
		},
		"run-dialog": func(s *model) {
			s.runDialogOpen = true
		},
		"extensions": func(s *model) {
			s.openExtensionsDialog()
		},
		"share-pack": func(s *model) {
			s.openSharePackDialog()
		},
		"log-merge": func(s *model) {
			s.openLogMergeDialog()
		},
		"local-history": func(s *model) {
			s.localHistoryUI = &localHistoryUIState{open: true}
		},
		"draft-trash": func(s *model) {
			s.draftTrashUI = &draftTrashUIState{open: true, selected: -1}
		},
		"time-slice": func(s *model) {
			s.timeSliceUI = &timeSliceUIState{open: true}
		},
		"clipboard-ring": func(s *model) {
			s.clipboardRingUI = &clipboardRingUIState{open: true, filter: text.NewEditor("")}
		},
		"snippets": func(s *model) {
			s.openSnippetsDialog()
		},
		"onboarding": func(s *model) {
			s.onboarding.open = true
		},
		"feedback": func(s *model) {
			s.feedback.open = true
		},
		"help": func(s *model) {
			s.helpMode = aboutHelp
		},
		"web-search": func(s *model) {
			s.webSearchOpen = true
		},
		"summary": func(s *model) {
			s.summaryOpen = true
		},
		"windows-dialog": func(s *model) {
			s.windowsDialogOpen = true
		},
		"tab-picker": func(s *model) {
			s.openTabOverflowPicker()
		},
		"macro-dialog": func(s *model) {
			s.macroSaveOpen = true
			s.macroName = text.NewEditor("")
		},
		"hash-dialog": func(s *model) {
			s.hashDialogOpen = true
		},
		"date-time-dialog": func(s *model) {
			s.dateTimeDialogOpen = true
		},
		"rename-dialog": func(s *model) {
			s.renameDoc = s.space.Current()
			s.renameField = text.NewEditor("renamed")
		},
		"trash-confirm": func(s *model) {
			s.pendingTrash = &trashRequest{doc: s.space.Current()}
		},
		"replace-confirm": func(s *model) {
			s.replaceConfirmOpen = true
		},
		"large-replace-confirm": func(s *model) {
			s.largeReplaceConfirmOpen = true
		},
		"pending-close": func(s *model) {
			s.pendingClose = 0
		},
		"pending-reload": func(s *model) {
			s.pendingReload = 0
		},
	}

	if len(activators) != len(modalRegistry) {
		t.Fatalf("test activator map (%d) out of sync with modalRegistry (%d)", len(activators), len(modalRegistry))
	}

	// Verify idle model has no active modal and passes all gates cleanly.
	idle := newModel()
	if idle.activeBlockingModal() != nil || idle.hasBlockingModal() || idle.blocksFileDrop() || idle.blocksShortcuts() || idle.blocksCloseRequest() || idle.otherDialogOpen() {
		t.Fatal("fresh model unexpectedly reported an active blocking modal")
	}

	for _, desc := range modalRegistry {
		desc := desc
		activate, ok := activators[desc.name]
		if !ok {
			t.Fatalf("missing test activator for modalRegistry entry %q", desc.name)
		}
		t.Run(desc.name, func(t *testing.T) {
			state := newModel()
			activate(state)
			beforeDocs := len(state.space.Documents)

			active := state.activeBlockingModal()
			if active == nil || active.name != desc.name {
				t.Fatalf("activeBlockingModal() = %v, want %q", active, desc.name)
			}
			if !state.hasBlockingModal() {
				t.Fatal("hasBlockingModal() = false, want true")
			}
			if state.blocksShortcuts() != desc.blocksShortcuts {
				t.Fatalf("blocksShortcuts() = %v, want %v", state.blocksShortcuts(), desc.blocksShortcuts)
			}
			if state.blocksFileDrop() != desc.blocksFileDrop {
				t.Fatalf("blocksFileDrop() = %v, want %v", state.blocksFileDrop(), desc.blocksFileDrop)
			}
			if state.otherDialogOpen() != desc.blocksFocus {
				t.Fatalf("otherDialogOpen() = %v, want %v", state.otherDialogOpen(), desc.blocksFocus)
			}
			if !state.editorCommandFocusBlocked() {
				t.Fatal("editorCommandFocusBlocked() = false, want true")
			}
			if state.blocksCloseRequest() != desc.blocksClose {
				t.Fatalf("blocksCloseRequest() = %v, want %v", state.blocksCloseRequest(), desc.blocksClose)
			}

			// Shortcut targeting editor must never execute editor commands.
			scRes := state.handleShortcut(newDocShortcut)
			if !scRes.Handled || len(state.space.Documents) != beforeDocs {
				t.Fatalf("handleShortcut leaked through modal %q: res=%+v docs=%d->%d", desc.name, scRes, beforeDocs, len(state.space.Documents))
			}

			// Plain key targeting editor must be intercepted.
			keyRes := state.handleKey(plainKey)
			if !keyRes.Handled {
				t.Fatalf("handleKey leaked plain key through modal %q: res=%+v", desc.name, keyRes)
			}

			// File drop must be rejected without opening any file.
			dropRes := state.handleFileDrop(dropEvent)
			if dropRes.Handled || len(state.space.Documents) != beforeDocs {
				t.Fatalf("handleFileDrop leaked through modal %q: res=%+v docs=%d->%d", desc.name, dropRes, beforeDocs, len(state.space.Documents))
			}

			// Close request must respect blocksClose.
			if desc.blocksClose {
				allowed := false
				state.handleCloseRequest(func() { allowed = true })
				if allowed {
					t.Fatalf("handleCloseRequest allowed window close while blocking modal %q was open", desc.name)
				}
			}
		})
	}
}

func TestModalRegistryRenamePlanAndModelessByteRange(t *testing.T) {
	state := newModel()
	state.renamePlan = &document.RenamePlan{Target: "/tmp/example.txt"}
	if active := state.activeBlockingModal(); active == nil || active.name != "rename-dialog" {
		t.Fatalf("renamePlan activeBlockingModal = %v, want rename-dialog", active)
	}

	modeless := newModel()
	modeless.byteRangeOpen = true
	if modeless.hasBlockingModal() {
		t.Fatal("modeless byte-range panel should not be reported as a blocking modal")
	}
	if !modeless.blocksFileDrop() {
		t.Fatal("modeless byte-range panel should still block file drop")
	}
	if modeless.blocksCloseRequest() {
		t.Fatal("modeless byte-range panel should not block window close")
	}

	filesModeless := newModel()
	filesModeless.openFilesDialog()
	if filesModeless.hasBlockingModal() || filesModeless.hasFocusBlockingModal() || filesModeless.otherDialogOpen() || filesModeless.editorCommandFocusBlocked() {
		t.Fatal("modeless Find in Files should not report as a blocking or focus-blocking modal")
	}
	if filesModeless.blocksFileDrop() || filesModeless.blocksShortcuts() || filesModeless.blocksCloseRequest() {
		t.Fatal("modeless Find in Files should not block file drop, editor shortcuts, or window close")
	}
}

func TestBlockingModalsRejectNativeTypeAndBackdropClickPenetration(t *testing.T) {
	cases := []struct {
		name  string
		open  func(*model)
		close func(*model)
	}{
		{
			name:  "Feedback",
			open:  func(s *model) { s.openFeedbackDialog() },
			close: func(s *model) { s.closeFeedbackDialog() },
		},
		{
			name:  "LogMerge",
			open:  func(s *model) { s.openLogMergeDialog() },
			close: func(s *model) { s.closeLogMergeDialog() },
		},
		{
			name:  "SharePack",
			open:  func(s *model) { s.openSharePackDialog() },
			close: func(s *model) { s.closeSharePackDialog() },
		},
		{
			name:  "Onboarding",
			open:  func(s *model) { s.openOnboardingDialog() },
			close: func(s *model) { s.closeOnboardingDialog() },
		},
		{
			name:  "Extensions",
			open:  func(s *model) { s.openExtensionsDialog() },
			close: func(s *model) { s.closeExtensionsDialog() },
		},
		{
			name: "UpdatePrompt",
			open: func(s *model) { s.updates.autoPrompt = true },
			close: func(s *model) {
				s.updates.autoPrompt = false
				s.updates.downgradePrompt = false
			},
		},
		{
			name: "DowngradePrompt",
			open: func(s *model) { s.updates.downgradePrompt = true },
			close: func(s *model) {
				s.updates.autoPrompt = false
				s.updates.downgradePrompt = false
			},
		},
		{
			name:  "Help",
			open:  func(s *model) { s.openHelp(aboutHelp) },
			close: func(s *model) { s.closeHelp() },
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			state := newModel()
			doc := state.space.Current()
			doc.Editor.Insert("ORIGINAL\n")
			session, err := headless.Open(newConfig(state), nil, headless.Options{})
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()
			driver := session.Driver()
			if err := driver.Resize(1280, 800); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, editorID)

			// Locate the top toolbar Word Wrap button (outside every centered modal card)
			// while idle so we can click its exact coordinates through the backdrop once the modal opens.
			beforeWrap := state.wrap
			var wrapBtnHit gfx.Hit
			foundToolbarBtn := false
			for _, h := range driver.Snapshot().Hits {
				if h.ID == toolbarWrapID {
					wrapBtnHit = h
					foundToolbarBtn = true
					break
				}
			}
			if !foundToolbarBtn {
				t.Fatal("missing toolbarWrapID button hit in idle snapshot")
			}

			tc.open(state)
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			if shotDir := os.Getenv("VIVAPAD_MODAL_AUDIT_SHOT_DIR"); shotDir != "" {
				if err := os.MkdirAll(shotDir, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := session.Screenshot(filepath.Join(shotDir, "modal-"+tc.name+".png")); err != nil && !strings.Contains(err.Error(), "no offscreen renderer") {
					t.Fatalf("screenshot %s: %v", tc.name, err)
				}
			}

			// 1. Direct resolveTextInput gate check even if a platform message arrives
			// targeting editorID before focus moves.
			if got := state.resolveTextInput(app.TextInputContext{ID: editorID}); got != nil {
				t.Fatalf("%s: resolveTextInput(editorID) = %+v, want nil", tc.name, got)
			}

			// 2. Real driver.Type("LEAK") and driver.Compose("LEAK") must never mutate underlying doc.
			_ = driver.Type("LEAK")
			_ = driver.Compose("LEAK")
			if doc.Editor.String() != "ORIGINAL\n" {
				t.Fatalf("%s leaked native typing into underlying document: got %q", tc.name, doc.Editor.String())
			}

			// 3. Layout check at both 1280x800 and 640x400.
			for _, sz := range []struct{ w, h int }{{1280, 800}, {640, 400}} {
				if err := driver.Resize(sz.w, sz.h); err != nil {
					t.Fatal(err)
				}
				state.invalidator.Invalidate()
				if err := driver.Pump(); err != nil {
					t.Fatal(err)
				}
				if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
					t.Fatalf("%s layout issues at %dx%d: %+v", tc.name, sz.w, sz.h, problems)
				}
			}
			if err := driver.Resize(1280, 800); err != nil {
				t.Fatal(err)
			}
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			if shotDir := os.Getenv("VIVAPAD_MODAL_AUDIT_SHOT_DIR"); shotDir != "" {
				if err := os.MkdirAll(shotDir, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := session.Screenshot(filepath.Join(shotDir, "modal-"+tc.name+".png")); err != nil && !strings.Contains(err.Error(), "no offscreen renderer") {
					t.Fatalf("screenshot %s: %v", tc.name, err)
				}
			}

			// 4. Backdrop and panel hits must exist; clicking header padding inside the centered card
			// keeps the modal open, while clicking the toolbar button outside the card dismisses
			// the modal without penetrating to toolbarWrapID.
			snap := driver.Snapshot()
			if !snapshotHasHit(snap, dialogBackdropID) {
				t.Fatalf("%s missing dialogBackdropID fullscreen hit", tc.name)
			}
			var panelRect gfx.Rect
			for _, h := range snap.Hits {
				if h.ID != dialogBackdropID && h.Role == gfx.RoleGroup && h.Bounds.Width > 200 && h.Bounds.Width < 1200 && h.Bounds.Height > 100 {
					panelRect = h.Bounds
					break
				}
			}
			if panelRect.Width == 0 {
				t.Fatalf("%s missing centered modal panel hit", tc.name)
			}
			if err := driver.Click(panelRect.X+24, panelRect.Y+16); err != nil {
				t.Fatal(err)
			}
			if !state.hasBlockingModal() {
				t.Fatalf("%s closed when clicking inside centered modal surface", tc.name)
			}
			_ = driver.Type("LEAK")
			if doc.Editor.String() != "ORIGINAL\n" {
				t.Fatalf("%s leaked typing after in-panel click: got %q", tc.name, doc.Editor.String())
			}

			tx := wrapBtnHit.Bounds.X + wrapBtnHit.Bounds.Width/2
			ty := wrapBtnHit.Bounds.Y + wrapBtnHit.Bounds.Height/2
			if err := driver.Click(tx, ty); err != nil {
				t.Fatal(err)
			}
			if state.wrap != beforeWrap {
				t.Fatalf("%s backdrop click penetrated to toolbarWrapID button: wrap=%v->%v", tc.name, beforeWrap, state.wrap)
			}
			if state.hasBlockingModal() {
				t.Fatalf("%s remained open after clicking outside backdrop", tc.name)
			}

			tc.close(state)
		})
	}
}

func TestLogMergeBusyBlocksCloseAndBeginModalShellForcesHits(t *testing.T) {
	state, driver := startDriver(t)
	state.openLogMergeDialog()
	state.logMergeUI.sources = []logmerge.Source{
		{Label: "a.log", Path: "/tmp/a.log"},
		{Label: "b.log", Path: "/tmp/b.log"},
	}
	state.logMergeUI.busy = true
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// Clicking header X, Cancel, Remove, backdrop, or pressing Escape while busy must NOT close or mutate sources.
	clickID(t, driver, mergeCloseID)
	clickID(t, driver, mergeDelScope.At(0))
	if err := driver.Click(20, 20); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if !state.logMergeUI.open || len(state.logMergeUI.sources) != 2 {
		t.Fatalf("busy logMergeUI allowed close or source mutation: open=%v sources=%d", state.logMergeUI.open, len(state.logMergeUI.sources))
	}

	// Stop cancels immediately and releases the busy state. Escape then closes.
	clickID(t, driver, mergeCancelID)
	if state.logMergeUI.busy {
		t.Fatal("Stop did not cancel log merge")
	}
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.logMergeUI.open {
		t.Fatal("expected Escape to close logMergeUI once busy=false")
	}

	// Verify beginModalShell unconditionally registers dialogBackdropID and defaultModalPanelID even when BackdropLabel and PanelID are omitted.
	var canvas gfx.Canvas
	_, cleanup, _ := state.beginModalShell(&canvas, gfx.Size{Width: 800, Height: 600}, modalShellSpec{
		Width:  320,
		Height: 200,
	})
	cleanup()
	hasBackdrop, hasPanel := false, false
	for _, h := range canvas.Hits() {
		if h.ID == dialogBackdropID {
			hasBackdrop = true
		}
		if h.ID == defaultModalPanelID {
			hasPanel = true
		}
	}
	if !hasBackdrop || !hasPanel {
		t.Fatalf("beginModalShell missing mandatory hits: backdrop=%v panel=%v", hasBackdrop, hasPanel)
	}
}
