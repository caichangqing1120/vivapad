package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"vivapad/internal/document"
	"vivapad/internal/editorconfig"
	"vivapad/internal/extension"
	"vivapad/internal/recovery"
)

func TestModalGuardBlocksShortcutKeyDropAndClose(t *testing.T) {
	dropPath := filepath.Join(t.TempDir(), "dropped.txt")
	if err := os.WriteFile(dropPath, []byte("drop payload"), 0600); err != nil {
		t.Fatal(err)
	}
	dropEvent := gfx.FileDropEvent{Phase: gfx.FileDropDrop, Paths: []string{dropPath}}
	newDocShortcut := gfx.KeyEvent{Key: gfx.KeyUnknown, Text: "n", Modifiers: primary(), Target: editorID}
	plainKey := gfx.KeyEvent{Key: gfx.KeyUnknown, Text: "x", Target: editorID}
	escKey := gfx.KeyEvent{Key: gfx.KeyEscape, Target: editorID}

	t.Run("extensions", func(t *testing.T) {
		state := newModel()
		state.openExtensionsDialog()
		beforeDocs := len(state.space.Documents)

		if res := state.handleShortcut(newDocShortcut); !res.Handled || len(state.space.Documents) != beforeDocs {
			t.Fatalf("extensions dialog let shortcut pass through: res=%+v docs=%d", res, len(state.space.Documents))
		}
		if res := state.handleKey(plainKey); !res.Handled {
			t.Fatalf("extensions dialog let key pass through: %+v", res)
		}
		if res := state.handleFileDrop(dropEvent); res.Handled || len(state.space.Documents) != beforeDocs {
			t.Fatalf("extensions dialog allowed file drop: res=%+v docs=%d", res, len(state.space.Documents))
		}
		allowed := false
		state.handleCloseRequest(func() { allowed = true })
		if allowed || state.notice == "" {
			t.Fatalf("extensions dialog allowed window close: allowed=%v notice=%q", allowed, state.notice)
		}

		// Escape denies pending consent first, then closes dialog on second Escape.
		state.extensions.pending = &extConsentRequest{
			ext: extension.LoadedExtension{},
			cmd: extension.CommandSpec{ID: "sample"},
		}
		if res := state.handleKey(escKey); !res.Handled || state.extensions.pending != nil || !state.extensions.open {
			t.Fatalf("first Escape should deny consent and keep dialog open: res=%+v pending=%v open=%v",
				res, state.extensions.pending, state.extensions.open)
		}
		if res := state.handleKey(escKey); !res.Handled || state.extensions.open {
			t.Fatalf("second Escape should close extensions dialog: res=%+v open=%v", res, state.extensions.open)
		}
	})

	t.Run("snippetsUI", func(t *testing.T) {
		state := newModel()
		state.openSnippetsDialog()
		beforeDocs := len(state.space.Documents)

		if res := state.handleShortcut(newDocShortcut); !res.Handled || len(state.space.Documents) != beforeDocs {
			t.Fatalf("snippets dialog let non-input shortcut pass through: res=%+v docs=%d", res, len(state.space.Documents))
		}
		// Shortcut targeting snippet filter input returns Handled:false for native text input without executing editor command.
		inputShortcut := gfx.KeyEvent{Key: gfx.KeyUnknown, Text: "n", Modifiers: primary(), Target: snippetsFilterID}
		if res := state.handleShortcut(inputShortcut); res.Handled || len(state.space.Documents) != beforeDocs {
			t.Fatalf("snippets filter shortcut leaked to editor: res=%+v docs=%d", res, len(state.space.Documents))
		}
		if res := state.handleKey(plainKey); !res.Handled {
			t.Fatalf("snippets dialog let non-input key pass through: %+v", res)
		}
		if res := state.handleFileDrop(dropEvent); res.Handled || len(state.space.Documents) != beforeDocs {
			t.Fatalf("snippets dialog allowed file drop: res=%+v docs=%d", res, len(state.space.Documents))
		}
		allowed := false
		state.handleCloseRequest(func() { allowed = true })
		if allowed || state.notice == "" {
			t.Fatalf("snippets dialog allowed window close: allowed=%v notice=%q", allowed, state.notice)
		}
		if res := state.handleKey(escKey); !res.Handled || state.snippetsUI.open {
			t.Fatalf("Escape did not close snippets dialog: res=%+v open=%v", res, state.snippetsUI.open)
		}
	})

	t.Run("sharePackUI", func(t *testing.T) {
		state := newModel()
		state.openSharePackDialog()
		beforeDocs := len(state.space.Documents)

		if res := state.handleShortcut(newDocShortcut); !res.Handled || len(state.space.Documents) != beforeDocs {
			t.Fatalf("sharePack dialog let shortcut pass through: res=%+v docs=%d", res, len(state.space.Documents))
		}
		if res := state.handleKey(plainKey); !res.Handled {
			t.Fatalf("sharePack dialog let key pass through: %+v", res)
		}
		if res := state.handleFileDrop(dropEvent); res.Handled || len(state.space.Documents) != beforeDocs {
			t.Fatalf("sharePack dialog allowed file drop: res=%+v docs=%d", res, len(state.space.Documents))
		}
		allowed := false
		state.handleCloseRequest(func() { allowed = true })
		if allowed || state.notice == "" {
			t.Fatalf("sharePack dialog allowed window close: allowed=%v notice=%q", allowed, state.notice)
		}
		if res := state.handleKey(escKey); !res.Handled || state.sharePackUI.open {
			t.Fatalf("Escape did not close sharePack dialog: res=%+v open=%v", res, state.sharePackUI.open)
		}
	})

	t.Run("logMergeUI", func(t *testing.T) {
		state := newModel()
		state.openLogMergeDialog()
		beforeDocs := len(state.space.Documents)

		if res := state.handleShortcut(newDocShortcut); !res.Handled || len(state.space.Documents) != beforeDocs {
			t.Fatalf("logMerge dialog let shortcut pass through: res=%+v docs=%d", res, len(state.space.Documents))
		}
		if res := state.handleKey(plainKey); !res.Handled {
			t.Fatalf("logMerge dialog let key pass through: %+v", res)
		}
		if res := state.handleFileDrop(dropEvent); res.Handled || len(state.space.Documents) != beforeDocs {
			t.Fatalf("logMerge dialog allowed file drop: res=%+v docs=%d", res, len(state.space.Documents))
		}
		allowed := false
		state.handleCloseRequest(func() { allowed = true })
		if allowed || state.notice == "" {
			t.Fatalf("logMerge dialog allowed window close: allowed=%v notice=%q", allowed, state.notice)
		}
		if res := state.handleKey(escKey); !res.Handled || state.logMergeUI.open {
			t.Fatalf("Escape did not close logMerge dialog: res=%+v open=%v", res, state.logMergeUI.open)
		}
	})

	t.Run("byteRangeOpen", func(t *testing.T) {
		state := newModel()
		state.openByteRangeDialog()
		beforeDocs := len(state.space.Documents)

		// Any non-input control in the byte-range dialog blocks shortcuts and keys.
		for _, target := range []gfx.ID{byteRangePanelID, byteRangeFindID, byteRangeCloseID, byteRangeUpID, byteRangeWrapID, byteRangeModeScope.At(0)} {
			sc := gfx.KeyEvent{Key: gfx.KeyUnknown, Text: "n", Modifiers: primary(), Target: target}
			if res := state.handleShortcut(sc); !res.Handled || len(state.space.Documents) != beforeDocs {
				t.Fatalf("byteRange control %v let shortcut leak: res=%+v docs=%d", target, res, len(state.space.Documents))
			}
			key := gfx.KeyEvent{Key: gfx.KeyUnknown, Text: "a", Target: target}
			if res := state.handleKey(key); !res.Handled {
				t.Fatalf("byteRange control %v let key leak: %+v", target, res)
			}
		}
		// Input fields allow native text shortcuts without dispatching editor commands like New.
		for _, field := range []gfx.ID{byteRangeStartID, byteRangeEndID} {
			sc := gfx.KeyEvent{Key: gfx.KeyUnknown, Text: "n", Modifiers: primary(), Target: field}
			if res := state.handleShortcut(sc); res.Handled || len(state.space.Documents) != beforeDocs {
				t.Fatalf("byteRange input %v leaked shortcut to editor: res=%+v docs=%d", field, res, len(state.space.Documents))
			}
		}
		if res := state.handleFileDrop(dropEvent); res.Handled || len(state.space.Documents) != beforeDocs {
			t.Fatalf("byteRange dialog allowed file drop: res=%+v docs=%d", res, len(state.space.Documents))
		}
	})
}

func TestReleaseDocumentCleansAllLeakedMaps(t *testing.T) {
	state := newModel()
	doc := state.space.NewDocument()
	doc.Editor.Insert("sample content")

	if state.largeOpenDuration == nil {
		state.largeOpenDuration = make(map[*document.Document]time.Duration)
	}
	if state.detectedLangs == nil {
		state.detectedLangs = make(map[*document.Document]detectedLangEntry)
	}
	if state.gbkProbeCache == nil {
		state.gbkProbeCache = make(map[*document.Document]gbkProbeEntry)
	}
	if state.editorConfigs == nil {
		state.editorConfigs = make(map[*document.Document]editorconfig.Properties)
	}
	if state.dismissedSmartPill == nil {
		state.dismissedSmartPill = make(map[*document.Document]string)
	}
	if state.legacyRecovery == nil {
		state.legacyRecovery = make(map[*document.Document]*recovery.Tab)
	}
	if state.styledMarks == nil {
		state.styledMarks = make(map[*document.Document]*styleMarkState)
	}

	state.largeOpenDuration[doc] = 42 * time.Millisecond
	state.detectedLangs[doc] = detectedLangEntry{length: 14, hash: 123, mode: "JSON"}
	state.gbkProbeCache[doc] = gbkProbeEntry{length: 14, hash: 123, possible: true}
	state.editorConfigs[doc] = editorconfig.Properties{}
	state.dismissedSmartPill[doc] = "json"
	state.legacyRecovery[doc] = &recovery.Tab{}
	state.styledMarks[doc] = &styleMarkState{}
	state.ensurePipelineUI().lastDoc = doc

	state.releaseDocument(doc)

	if _, ok := state.largeOpenDuration[doc]; ok {
		t.Error("largeOpenDuration leaked closed document")
	}
	if _, ok := state.detectedLangs[doc]; ok {
		t.Error("detectedLangs leaked closed document")
	}
	if _, ok := state.gbkProbeCache[doc]; ok {
		t.Error("gbkProbeCache leaked closed document")
	}
	if _, ok := state.editorConfigs[doc]; ok {
		t.Error("editorConfigs leaked closed document")
	}
	if _, ok := state.dismissedSmartPill[doc]; ok {
		t.Error("dismissedSmartPill leaked closed document")
	}
	if _, ok := state.legacyRecovery[doc]; ok {
		t.Error("legacyRecovery leaked closed document")
	}
	if _, ok := state.styledMarks[doc]; ok {
		t.Error("styledMarks leaked closed document")
	}
	if state.pipelineUI.lastDoc != nil {
		t.Error("pipelineUI.lastDoc retained closed document")
	}
}
