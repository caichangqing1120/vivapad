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
	"vivapad/internal/hashops"
)

func sendFullKeyPair(t *testing.T, state *model, driver *app.Driver, key gfx.Key, modifiers gfx.Modifiers) {
	t.Helper()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	target := driver.Snapshot().Focused
	if target.IsZero() {
		target = state.commandEditorFocusID()
	}
	downRes := state.handleKey(gfx.KeyEvent{
		Key:       key,
		Modifiers: modifiers,
		Target:    target,
		Release:   false,
	})
	if downRes.Repaint || !downRes.Focus.IsZero() {
		state.invalidator.Invalidate()
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	upTarget := target
	if !downRes.Focus.IsZero() {
		upTarget = downRes.Focus
	} else if focused := driver.Snapshot().Focused; !focused.IsZero() {
		upTarget = focused
	}
	upRes := state.handleKey(gfx.KeyEvent{
		Key:       key,
		Modifiers: modifiers,
		Target:    upTarget,
		Release:   true,
	})
	if upRes.Repaint || !upRes.Focus.IsZero() {
		state.invalidator.Invalidate()
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
}

func TestTrapFocusModalBackdropClickDismissesInOneShot(t *testing.T) {
	state := newModel()
	session, err := headless.Open(newConfig(state), nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	driver := session.Driver()
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	hexPath := hexFixture(t, []byte{0x12, 0x34, 0x56, 0x78})

	cases := []struct {
		name         string
		open         func()
		isOpen       func() bool
		wantBackdrop gfx.ID
		cleanup      func()
	}{
		{
			name: "Onboarding",
			open: func() { state.openOnboardingDialog() },
			isOpen: func() bool {
				return state.onboarding.open
			},
			wantBackdrop: dialogBackdropID,
		},
		{
			name: "SharePack",
			open: func() { state.openSharePackDialog() },
			isOpen: func() bool {
				return state.sharePackUI.open
			},
			wantBackdrop: dialogBackdropID,
		},
		{
			name: "Hash",
			open: func() {
				state.hashAlgorithm = hashops.MD5
				state.openHashDialog(hashFromText)
			},
			isOpen: func() bool {
				return state.hashDialogOpen
			},
			wantBackdrop: dialogBackdropID,
		},
		{
			name: "Rename",
			open: func() {
				state.renameDoc = state.space.Current()
				state.renameField = text.NewEditor("renamed-note")
				state.renameFocus = true
			},
			isOpen: func() bool {
				return state.renameDoc != nil
			},
			wantBackdrop: dialogBackdropID,
		},
		{
			name: "ClipboardRing",
			open: func() {
				state.recordClipboardHistory("alpha snippet")
				state.openClipboardRingDialog()
			},
			isOpen: func() bool {
				return state.clipboardRingUI != nil && state.clipboardRingUI.open
			},
			wantBackdrop: dialogBackdropID,
		},
		{
			name: "Help",
			open: func() { state.openHelp(aboutHelp) },
			isOpen: func() bool {
				return state.helpMode != noHelp
			},
			wantBackdrop: dialogBackdropID,
		},
		{
			name: "HexConfirm",
			open: func() {
				openHexFixture(t, state, driver, hexPath)
				clickID(t, driver, hexEditID)
				if err := driver.Type("ab"); err != nil {
					t.Fatal(err)
				}
				clickID(t, driver, hexCloseID)
			},
			isOpen: func() bool {
				return state.hexView != nil && state.hexView.confirmClose
			},
			wantBackdrop: hexConfirmID,
			cleanup: func() {
				if state.hexView != nil && !state.hexView.dirty() {
					t.Fatal("HexConfirm backdrop dismiss should preserve unsaved hex edits")
				}
				state.discardHexView()
				state.invalidator.Invalidate()
				if err := driver.Pump(); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "CommandPalette",
			open: func() { state.openCommandPalette("", editorID) },
			isOpen: func() bool {
				return state.commandPalette != nil
			},
			wantBackdrop: paletteDismissID,
		},
		{
			name: "UpdatePrompt",
			open: func() { state.updates.autoPrompt = true },
			isOpen: func() bool {
				return state.updates.autoPrompt
			},
			wantBackdrop: dialogBackdropID,
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			if tc.cleanup != nil {
				defer tc.cleanup()
			}
			tc.open()
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			if !tc.isOpen() {
				t.Fatalf("%s failed to open", tc.name)
			}
			for _, sz := range []struct{ w, h int }{{800, 600}, {1280, 800}} {
				if err := driver.Resize(sz.w, sz.h); err != nil {
					t.Fatal(err)
				}
				state.invalidator.Invalidate()
				if err := driver.Pump(); err != nil {
					t.Fatal(err)
				}
				if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
					t.Fatalf("%s layout problems at %dx%d: %+v", tc.name, sz.w, sz.h, problems)
				}
			}
			if shotDir := os.Getenv("VIVAPAD_TRAPFOCUS_SHOT_DIR"); shotDir != "" {
				if err := os.MkdirAll(shotDir, 0o755); err != nil {
					t.Fatal(err)
				}
				shotPath := filepath.Join(shotDir, "trapfocus-"+strings.ToLower(tc.name)+".png")
				if err := session.Screenshot(shotPath); err != nil && !strings.Contains(err.Error(), "no offscreen renderer") {
					t.Fatalf("%s screenshot failed: %v", tc.name, err)
				}
			}

			// Verify TrapFocus no longer blocks pointer hit-testing on the top-left backdrop at (6, 6).
			hitID, ok := driver.HitTest(6, 6)
			if !ok || hitID != tc.wantBackdrop {
				t.Fatalf("%s HitTest(6, 6) = (%v, %v), want (%v, true) inside TrapFocus scope", tc.name, hitID, ok, tc.wantBackdrop)
			}

			// Clicking the top-left outside backdrop (6, 6) must dismiss the dialog in one click.
			if err := driver.Click(6, 6); err != nil {
				t.Fatal(err)
			}
			if tc.isOpen() {
				t.Fatalf("%s remained open after single backdrop click at (6, 6)", tc.name)
			}
		})
	}
}

func TestKeyUpEscapeAndNavigationDoNotDoubleFire(t *testing.T) {
	t.Run("SubmenuEscapeClosesOnlySubmenuKeepingParentMenuOpen", func(t *testing.T) {
		state, driver := startDriver(t)
		if err := driver.Resize(1280, 800); err != nil {
			t.Fatal(err)
		}

		// Case 1: Edit -> Case Conversion submenu.
		state.menuOpen = menuIndexEdit
		state.caseMenuOpen = true
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}

		sendFullKeyPair(t, state, driver, gfx.KeyEscape, 0)
		if state.caseMenuOpen {
			t.Fatal("expected first Escape (KeyDown+KeyUp) to close Case Conversion submenu")
		}
		if state.menuOpen != menuIndexEdit {
			t.Fatalf("expected parent Edit menu (%d) to stay open after submenu Escape KeyUp, got menuOpen=%d", menuIndexEdit, state.menuOpen)
		}

		sendFullKeyPair(t, state, driver, gfx.KeyEscape, 0)
		if state.menuOpen >= 0 {
			t.Fatalf("expected second Escape (KeyDown+KeyUp) to close parent Edit menu, got menuOpen=%d", state.menuOpen)
		}

		// Case 2: Tools -> JSON / XML productivity submenu.
		state.menuOpen = menuIndexTools
		state.productivityMenu = structuredToolsMenu
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}

		sendFullKeyPair(t, state, driver, gfx.KeyEscape, 0)
		if state.productivityMenu != "" {
			t.Fatalf("expected first Escape (KeyDown+KeyUp) to close productivity submenu, got %q", state.productivityMenu)
		}
		if state.menuOpen != menuIndexTools {
			t.Fatalf("expected parent Tools menu (%d) to stay open after productivity submenu Escape KeyUp, got menuOpen=%d", menuIndexTools, state.menuOpen)
		}

		sendFullKeyPair(t, state, driver, gfx.KeyEscape, 0)
		if state.menuOpen >= 0 {
			t.Fatalf("expected second Escape (KeyDown+KeyUp) to close parent Tools menu, got menuOpen=%d", state.menuOpen)
		}
	})

	t.Run("ModalEscapeKeepsUnderlyingFindBarOpen", func(t *testing.T) {
		state, driver := startDriver(t)
		if err := driver.Resize(1280, 800); err != nil {
			t.Fatal(err)
		}
		state.command("Find...")
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if !state.searchOpen {
			t.Fatal("expected Find bar to be open")
		}

		modals := []struct {
			name   string
			open   func()
			isOpen func() bool
		}{
			{
				name:   "Onboarding",
				open:   func() { state.openOnboardingDialog() },
				isOpen: func() bool { return state.onboarding.open },
			},
			{
				name:   "SharePack",
				open:   func() { state.openSharePackDialog() },
				isOpen: func() bool { return state.sharePackUI.open },
			},
			{
				name: "Hash",
				open: func() {
					state.hashAlgorithm = hashops.MD5
					state.openHashDialog(hashFromText)
				},
				isOpen: func() bool { return state.hashDialogOpen },
			},
			{
				name: "Rename",
				open: func() {
					state.renameDoc = state.space.Current()
					state.renameField = text.NewEditor("draft-tab")
				},
				isOpen: func() bool { return state.renameDoc != nil },
			},
			{
				name: "ClipboardRing",
				open: func() {
					state.recordClipboardHistory("clip")
					state.openClipboardRingDialog()
				},
				isOpen: func() bool { return state.clipboardRingUI != nil && state.clipboardRingUI.open },
			},
			{
				name:   "Help",
				open:   func() { state.openHelp(aboutHelp) },
				isOpen: func() bool { return state.helpMode != noHelp },
			},
			{
				name:   "CommandPalette",
				open:   func() { state.openCommandPalette("", editorID) },
				isOpen: func() bool { return state.commandPalette != nil },
			},
			{
				name:   "SaveSessionOptions",
				open:   func() { state.saveSessionOptionsOpen = true },
				isOpen: func() bool { return state.saveSessionOptionsOpen },
			},
			{
				name:   "ColumnDialog",
				open:   func() { state.openColumnDialog() },
				isOpen: func() bool { return state.columnDialogOpen },
			},
			{
				name:   "Summary",
				open:   func() { state.summaryOpen = true },
				isOpen: func() bool { return state.summaryOpen },
			},
		}

		for _, modal := range modals {
			if !state.searchOpen {
				t.Fatalf("Find bar unexpectedly closed before opening %s", modal.name)
			}
			modal.open()
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			if !modal.isOpen() {
				t.Fatalf("%s failed to open", modal.name)
			}

			sendFullKeyPair(t, state, driver, gfx.KeyEscape, 0)
			if modal.isOpen() {
				t.Fatalf("%s remained open after Escape (KeyDown+KeyUp)", modal.name)
			}
			if !state.searchOpen {
				t.Fatalf("Find bar was cascade-closed by Escape KeyUp when closing %s", modal.name)
			}
		}

		// Now with no modal open, one Escape pair closes the Find bar itself.
		sendFullKeyPair(t, state, driver, gfx.KeyEscape, 0)
		if state.searchOpen {
			t.Fatal("expected Escape with no modal open to close Find bar")
		}
	})

	t.Run("StatusLanguagePopupDownMovesExactlyOneItem", func(t *testing.T) {
		state, driver := startDriver(t)
		if err := driver.Resize(1280, 800); err != nil {
			t.Fatal(err)
		}
		clickID(t, driver, statusLanguageID)
		requireEditorCommandFocus(t, driver, statusLanguageFilterID)

		items, _ := state.statusPopupItems()
		if len(items) < 4 {
			t.Fatalf("expected >= 4 status language items, got %d", len(items))
		}
		start := state.statusPopup.selected

		// 1. Direct full KeyDown + KeyUp (Release: true) pair through handleKey.
		sendFullKeyPair(t, state, driver, gfx.KeyDown, 0)
		wantAfterOne := (start + 1) % len(items)
		if state.statusPopup.selected != wantAfterOne {
			t.Fatalf("status language selected after 1 Down (KeyDown+KeyUp) = %d, want %d (must not jump 2 items)", state.statusPopup.selected, wantAfterOne)
		}

		sendFullKeyPair(t, state, driver, gfx.KeyUp, 0)
		if state.statusPopup.selected != start {
			t.Fatalf("status language selected after 1 Up (KeyDown+KeyUp) = %d, want %d", state.statusPopup.selected, start)
		}

		// 2. Driver KeyDown + KeyUp pair.
		if err := driver.KeyDown(gfx.KeyDown, ""); err != nil {
			t.Fatal(err)
		}
		if err := driver.KeyUp(gfx.KeyDown, ""); err != nil {
			t.Fatal(err)
		}
		if state.statusPopup.selected != wantAfterOne {
			t.Fatalf("status language selected after driver.KeyDown+KeyUp = %d, want %d", state.statusPopup.selected, wantAfterOne)
		}
	})

	t.Run("FunctionListAndPipelineNoKeyUpCascade", func(t *testing.T) {
		state, driver := startDriver(t)
		if err := driver.Resize(1280, 800); err != nil {
			t.Fatal(err)
		}
		doc := state.space.Current()
		doc.Name = "sample.go"
		doc.Editor.Insert("package p\nfunc Alpha() {}\nfunc Beta() {}\nfunc Gamma() {}\n")
		state.setLeftDockVisible("functions", true)
		state.functionFilter = text.NewEditor("a")
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		clickID(t, driver, functionFilterID)
		if len(state.functionMatches) < 3 {
			t.Fatalf("expected >= 3 function matches, got %d", len(state.functionMatches))
		}
		state.functionSelected = 0

		sendFullKeyPair(t, state, driver, gfx.KeyDown, 0)
		if state.functionSelected != 1 {
			t.Fatalf("functionSelected after 1 Down (KeyDown+KeyUp) = %d, want 1", state.functionSelected)
		}

		// Escape with non-empty filter clears the filter on KeyDown and must NOT eject focus to editorID on KeyUp.
		sendFullKeyPair(t, state, driver, gfx.KeyEscape, 0)
		if state.functionFilter.String() != "" {
			t.Fatalf("expected functionFilter cleared, got %q", state.functionFilter.String())
		}
		if got := driver.Snapshot().Focused; got != functionFilterID {
			t.Fatalf("expected focus to stay on functionFilterID after clearing filter, got %v", got)
		}

		// Open Find bar + Text Pipeline; Escape on Pipeline closes only Pipeline and keeps Find bar open.
		state.command("Find...")
		state.toggleTextPipeline()
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if !state.searchOpen || !state.pipelineVisible() {
			t.Fatalf("expected searchOpen and pipelineVisible, got search=%v pipeline=%v", state.searchOpen, state.pipelineVisible())
		}
		clickID(t, driver, pipelineQueryID)
		sendFullKeyPair(t, state, driver, gfx.KeyEscape, 0)
		if state.pipelineVisible() {
			t.Fatal("expected Escape to close Text Pipeline")
		}
		if !state.searchOpen {
			t.Fatal("Find bar was cascade-closed by Escape KeyUp when closing Text Pipeline")
		}
	})
}
