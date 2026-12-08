package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/hashops"
)

func findTargetBounds(t *testing.T, snap app.Snapshot, id gfx.ID) gfx.Rect {
	t.Helper()
	for _, target := range snap.Hits {
		if target.ID == id {
			return target.Bounds
		}
	}
	t.Fatalf("target %v not found in snapshot", id)
	return gfx.Rect{}
}

func TestModalShellUnifiedLayoutAndButtonOrder(t *testing.T) {
	cases := []struct {
		name        string
		open        func(*model)
		secondaryID gfx.ID
		primaryID   gfx.ID
		headerClose gfx.ID
	}{
		{
			name: "hash-text",
			open: func(s *model) {
				s.hashAlgorithm = hashops.SHA256
				s.openHashDialog(hashFromText)
			},
			secondaryID: hashCloseID,
			primaryID:   hashCopyID,
			headerClose: hashHeaderCloseID,
		},
		{
			name: "hash-files",
			open: func(s *model) {
				s.hashAlgorithm = hashops.SHA256
				s.openHashDialog(hashFromFiles)
			},
			secondaryID: hashCloseID,
			primaryID:   hashCopyID,
			headerClose: hashHeaderCloseID,
		},
		{
			name: "rename-untitled",
			open: func(s *model) {
				s.renameDoc = s.space.Current()
				s.renameField = text.NewEditor("notes.txt")
			},
			secondaryID: renameCancelID,
			primaryID:   renameApplyID,
			headerClose: renameHeaderCloseID,
		},
		{
			name: "rename-replace-confirm",
			open: func(s *model) {
				s.renamePlan = &document.RenamePlan{Target: "/tmp/existing.txt"}
			},
			secondaryID: renameCancelID,
			primaryID:   renameConfirmID,
			headerClose: renameHeaderCloseID,
		},
		{
			name: "save-session-options",
			open: func(s *model) {
				s.saveSessionOptionsOpen = true
			},
			secondaryID: saveSessionCancelID,
			primaryID:   saveSessionConfirmID,
			headerClose: saveSessionHeaderCloseID,
		},
		{
			name: "run-dialog",
			open: func(s *model) {
				s.openRunDialog()
			},
			secondaryID: runDialogCancelID,
			primaryID:   runDialogExecuteID,
			headerClose: runDialogHeaderCloseID,
		},
		{
			name: "run-dialog-save",
			open: func(s *model) {
				s.openRunDialog()
				s.runSaveMode = true
				s.runName = text.NewEditor("Build")
			},
			secondaryID: runDialogCancelID,
			primaryID:   runDialogSaveID,
			headerClose: runDialogHeaderCloseID,
		},
		{
			name: "npp-import",
			open: func(s *model) {
				s.nppImport = &nppImportDialog{root: text.NewEditor("")}
			},
			secondaryID: nppCloseID,
			primaryID:   nppApplyID,
			headerClose: nppHeaderCloseID,
		},
		{
			name: "batch-convert",
			open: func(s *model) {
				s.batchConvert = &batchConvertDialog{root: text.NewEditor(""), glob: text.NewEditor("")}
			},
			secondaryID: batchCloseID,
			primaryID:   batchApplyID,
			headerClose: batchHeaderCloseID,
		},
		{
			name: "udl-manager",
			open: func(s *model) {
				s.openUDLManager(-1)
			},
			secondaryID: m5CancelID,
			primaryID:   udlSaveID,
			headerClose: m5HeaderCloseID,
		},
		{
			name: "windows-dialog",
			open: func(s *model) {
				s.openWindowsDialog()
			},
			primaryID:   windowsOKID,
			headerClose: windowsHeaderCloseID,
		},
		{
			name: "reload-confirm",
			open: func(s *model) {
				s.pendingReload = 0
			},
			secondaryID: reloadCancelID,
			primaryID:   reloadConfirmID,
			headerClose: reloadHeaderCloseID,
		},
		{
			name: "trash-confirm",
			open: func(s *model) {
				doc := s.space.Current()
				doc.Path = "/tmp/sample.txt"
				s.pendingTrash = &trashRequest{doc: doc}
			},
			secondaryID: trashCancelID,
			primaryID:   trashConfirmID,
			headerClose: trashHeaderCloseID,
		},
		{
			name: "date-time",
			open: func(s *model) {
				s.openDateTimeDialog()
			},
			secondaryID: dateTimeCancelID,
			primaryID:   dateTimeApplyID,
			headerClose: dateTimeHeaderCloseID,
		},
		{
			name: "summary",
			open: func(s *model) {
				s.command("Summary...")
			},
			primaryID:   summaryCloseID,
			headerClose: summaryHeaderCloseID,
		},
		{
			name: "macro-save",
			open: func(s *model) {
				s.macroSaveOpen = true
				s.macroName = text.NewEditor("my-macro")
			},
			secondaryID: macroCancelID,
			primaryID:   macroSaveID,
			headerClose: macroHeaderCloseID,
		},
		{
			name: "column-editor",
			open: func(s *model) {
				s.openColumnDialog()
			},
			secondaryID: columnCancelID,
			primaryID:   columnApplyID,
			headerClose: columnHeaderCloseID,
		},
		{
			name: "web-search",
			open: func(s *model) {
				s.openWebSearchSettings()
			},
			secondaryID: webSearchCancelID,
			primaryID:   webSearchSaveID,
			headerClose: webSearchHeaderCloseID,
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			state, driver := startDriver(t)
			tc.open(state)
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			snap := driver.Snapshot()
			if problems := headless.CheckLayout(snap); len(problems) != 0 {
				t.Fatalf("%s layout problems: %+v", tc.name, problems)
			}
			if tc.headerClose != (gfx.ID{}) {
				_ = findTargetBounds(t, snap, tc.headerClose)
			}
			if tc.secondaryID != (gfx.ID{}) && tc.primaryID != (gfx.ID{}) {
				sec := findTargetBounds(t, snap, tc.secondaryID)
				pri := findTargetBounds(t, snap, tc.primaryID)
				if sec.X >= pri.X {
					t.Fatalf("%s button order mismatch: secondary X=%.1f must be left of primary X=%.1f", tc.name, sec.X, pri.X)
				}
			}
		})
	}
}

func TestPreferencesWindowsShellIntegration(t *testing.T) {
	origEnabled := shellIntegrationEnabledFn
	origReg := registerWindowsShellFn
	origUnreg := unregisterWindowsShellFn
	t.Cleanup(func() {
		shellIntegrationEnabledFn = origEnabled
		registerWindowsShellFn = origReg
		unregisterWindowsShellFn = origUnreg
	})

	t.Run("hidden-on-non-windows", func(t *testing.T) {
		shellIntegrationEnabledFn = func() bool { return false }
		state, driver := startDriver(t)
		state.command("Preferences...")
		state.preferencesPage = preferencesGeneralPage
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		snap := driver.Snapshot()
		for _, target := range snap.Hits {
			if target.ID == windowsShellRegisterID || target.ID == windowsShellUnregisterID {
				t.Fatalf("unexpected Windows shell button %v rendered when disabled", target.ID)
			}
		}
	})

	t.Run("windows-register-and-remove-bilingual", func(t *testing.T) {
		shellIntegrationEnabledFn = func() bool { return true }
		regCalls, unregCalls := 0, 0
		var regErr, unregErr error
		registerWindowsShellFn = func() error {
			regCalls++
			return regErr
		}
		unregisterWindowsShellFn = func() error {
			unregCalls++
			return unregErr
		}

		state, driver := startDriver(t)
		state.command("Preferences...")
		state.preferencesPage = preferencesGeneralPage
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		snap := driver.Snapshot()
		if problems := headless.CheckLayout(snap); len(problems) != 0 {
			t.Fatalf("spacious Preferences layout problems: %+v", problems)
		}
		unregRect := findTargetBounds(t, snap, windowsShellUnregisterID)
		regRect := findTargetBounds(t, snap, windowsShellRegisterID)
		if unregRect.X >= regRect.X {
			t.Fatalf("Remove (%.1f) must be left of Register (%.1f)", unregRect.X, regRect.X)
		}

		// Register success (English)
		clickID(t, driver, windowsShellRegisterID)
		if regCalls != 1 {
			t.Fatalf("register calls = %d, want 1", regCalls)
		}
		if !strings.Contains(state.preferencesNotice, "Registered Explorer context menu") {
			t.Fatalf("unexpected English register notice: %q", state.preferencesNotice)
		}
		if !strings.Contains(state.toast.message, "Registered Explorer context menu") {
			t.Fatalf("unexpected English register toast: %q", state.toast.message)
		}

		// Remove success (Chinese)
		state.chineseUI = true
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		clickID(t, driver, windowsShellUnregisterID)
		if unregCalls != 1 {
			t.Fatalf("unregister calls = %d, want 1", unregCalls)
		}
		if !strings.Contains(state.preferencesNotice, "已清理资源管理器右键菜单项") {
			t.Fatalf("unexpected Chinese remove notice: %q", state.preferencesNotice)
		}

		// Error propagation
		regErr = errors.New("access denied")
		clickID(t, driver, windowsShellRegisterID)
		if !strings.Contains(state.preferencesNotice, "access denied") {
			t.Fatalf("expected error in preferencesNotice, got %q", state.preferencesNotice)
		}

		// Compact layout check
		if err := driver.Resize(700, 430); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		compactSnap := driver.Snapshot()
		if problems := headless.CheckLayout(compactSnap); len(problems) != 0 {
			t.Fatalf("compact Preferences layout problems: %+v", problems)
		}
		_ = findTargetBounds(t, compactSnap, windowsShellRegisterID)
		_ = findTargetBounds(t, compactSnap, windowsShellUnregisterID)
	})
}
