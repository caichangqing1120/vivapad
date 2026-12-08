package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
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
		"files-dialog": func(s *model) {
			s.filesDialogOpen = true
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
}
