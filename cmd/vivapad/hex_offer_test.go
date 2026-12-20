package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"vivapad/internal/document"
	"vivapad/internal/preferences"
)

func hexOfferWrite(t *testing.T, path, value string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(value), 0600); err != nil {
		t.Fatal(err)
	}
}

func hexOfferReloadFixture(t *testing.T, state *model, path string) *document.Document {
	t.Helper()
	hexOfferWrite(t, path, "original text")
	if !state.openDocumentPaths([]string{path}) {
		t.Fatal(state.notice)
	}
	doc := state.space.Current()
	// Release file resources before changing the fixture, including on Windows.
	if err := doc.Close(); err != nil {
		t.Fatal(err)
	}
	hexOfferWrite(t, path, "private binary payload\x00\xff")
	return doc
}

func requireHexOfferText(t *testing.T, state *model, driver *app.Driver, path, reason string) {
	t.Helper()
	if state.hexOffer == nil || !sameHexPath(state.hexOffer.path, path) || state.hexOffer.reason != reason {
		t.Fatalf("offer = %+v, want %s (%s)", state.hexOffer, path, reason)
	}
	pumpHex(t, driver)
	want := fmt.Sprintf(state.tr("Cannot open %s as text (%s)", "%s 无法按文本打开(%s)"), filepath.Base(path), reason)
	found := false
	for _, label := range driver.Snapshot().Texts {
		if label.Value == want {
			found = true
		}
		if strings.Contains(label.Value, "private binary payload") || strings.ContainsRune(label.Value, 0) {
			t.Fatal("file bytes leaked into the interface")
		}
	}
	if !found {
		t.Fatalf("missing offer text %q", want)
	}
	if hit := batchConvertHit(t, driver, hexOfferOpenID); hit.Label != state.tr("Open in Hex View", "以 Hex 视图打开") || hit.Role != gfx.RoleButton || hit.Disabled {
		t.Fatalf("open button = %+v", hit)
	}
	if hit := batchConvertHit(t, driver, hexOfferDismissID); hit.Label != state.tr("Dismiss", "忽略") || hit.Role != gfx.RoleButton || hit.Disabled {
		t.Fatalf("dismiss button = %+v", hit)
	}
}

func TestHexOfferDecodeEntrypoints(t *testing.T) {
	for _, entry := range []string{"batch", "arguments", "reload"} {
		for _, chinese := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/chinese=%t", entry, chinese), func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "binary.bin")
				state, driver := startDriver(t)
				defer state.discardHexView()
				if err := driver.Resize(1280, 760); err != nil {
					t.Fatal(err)
				}
				state.chineseUI = chinese
				if chinese {
					state.themeChoice = preferences.ModernDark
				}
				original := state.space.Current()
				if entry == "reload" {
					original = hexOfferReloadFixture(t, state, path)
				} else {
					hexOfferWrite(t, path, "private binary payload\x00\xff")
				}
				before := original.Editor.String()
				switch entry {
				case "batch":
					if state.openDocumentBatch([]string{path}, state.space.OpenInteractive) {
						t.Fatal("binary opened as text")
					}
				case "arguments":
					state.openArguments([]string{path}, nil)
				case "reload":
					state.command("Reload from Disk")
				}
				requireHexOfferText(t, state, driver, path, "not a UTF-8 text file")
				canonical := state.hexOffer.path
				wantNotice := canonical + ": not a UTF-8 text file"
				decodeErr := &document.DecodeError{Path: canonical, Err: errors.New("not a UTF-8 text file")}
				if entry == "reload" {
					wantNotice = "Reload failed: not a UTF-8 text file (" + canonical + ")"
				}
				if entry != "arguments" {
					wantNotice += state.hexDecodeHint(decodeErr)
				}
				if state.notice != wantNotice {
					t.Fatalf("notice changed: %q, want %q", state.notice, wantNotice)
				}
				clickID(t, driver, hexOfferOpenID)
				if state.hexView == nil || state.hexView.source == nil || state.hexView.failed || !sameHexPath(state.hexView.filename, path) || !sameHexPath(state.hexView.path.String(), path) || state.hexOffer != nil {
					t.Fatalf("Hex did not load the offered path: %+v, offer=%+v", state.hexView, state.hexOffer)
				}
				if state.space.Current() != original || original.Editor.String() != before || original.Dirty() {
					t.Fatal("opening bytes changed the text document")
				}
			})
		}
	}
}

func TestHexOfferPersistsAndDismisses(t *testing.T) {
	state, driver := startDriver(t)
	path := hexFixture(t, []byte{0, 0xff})
	before := batchConvertHit(t, driver, editorID).Bounds
	state.openDocumentPaths([]string{path})
	state.notice = "A later status message"
	pumpHex(t, driver)
	if state.hexOffer == nil || state.notice != "A later status message" {
		t.Fatal("later notice replaced the offer")
	}
	clickID(t, driver, hexOfferDismissID)
	if state.hexOffer != nil || state.hexView != nil {
		t.Fatal("dismiss did not remove only the offer")
	}
	pumpHex(t, driver)
	if after := batchConvertHit(t, driver, editorID).Bounds; after != before {
		t.Fatalf("dismiss left editor displaced: %+v, before %+v", after, before)
	}
}

func TestHexOfferLatestFailureAndTextSuccess(t *testing.T) {
	for _, entry := range []string{"batch", "arguments", "reload"} {
		t.Run(entry, func(t *testing.T) {
			state, driver := startDriver(t)
			first, second := hexFixture(t, []byte{0}), hexFixture(t, []byte{0, 1})
			if entry == "reload" {
				hexOfferReloadFixture(t, state, second)
			}
			state.openDocumentPaths([]string{first})
			switch entry {
			case "batch":
				state.openDocumentPaths([]string{first, second})
			case "arguments":
				state.openArguments([]string{first, second}, nil)
			case "reload":
				state.reloadDocument(state.space.Active, false)
			}
			if state.hexOffer == nil || !sameHexPath(state.hexOffer.path, second) {
				t.Fatal("new failure did not replace the earlier offer")
			}
			pumpHex(t, driver)
			buttons := 0
			for _, hit := range driver.Snapshot().Hits {
				if hit.ID == hexOfferOpenID {
					buttons++
				}
			}
			if buttons != 1 {
				t.Fatalf("offer count = %d", buttons)
			}
			// Opening an unrelated text file must not discard the offered path.
			if entry != "reload" {
				other := hexFixture(t, []byte("unrelated text"))
				state.openDocumentPaths([]string{other})
				if state.hexOffer == nil {
					t.Fatal("unrelated text open cleared the offer")
				}
			}
			// The binary failed to open. For reload, its old text document was
			// already closed before rewriting the file in the fixture.
			hexOfferWrite(t, second, "now plain text")
			switch entry {
			case "batch":
				state.openDocumentPaths([]string{second})
			case "arguments":
				state.openArguments([]string{second}, nil)
			case "reload":
				state.reloadDocument(state.space.Active, false)
			}
			pumpHex(t, driver)
			if state.hexOffer != nil || state.space.Current().Editor.String() != "now plain text" {
				t.Fatal("successful text open/reload did not clear the matching offer")
			}
		})
	}
}

func TestHexOfferIgnoresOtherErrors(t *testing.T) {
	for _, entry := range []string{"batch", "arguments", "reload"} {
		t.Run(entry, func(t *testing.T) {
			state, driver := startDriver(t)
			path := filepath.Join(t.TempDir(), "missing.txt")
			if entry == "arguments" {
				// New non-existent files with an existing parent open as bound tabs;
				// use a missing parent directory to keep exercising the error path.
				path = filepath.Join(t.TempDir(), "missing-parent", "missing.txt")
			}
			if entry == "reload" {
				hexOfferWrite(t, path, "text")
				state.openDocumentPaths([]string{path})
				if err := state.space.Current().Close(); err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			}
			switch entry {
			case "batch":
				state.openDocumentPaths([]string{path})
			case "arguments":
				state.openArguments([]string{path}, nil)
			case "reload":
				state.reloadDocument(state.space.Active, false)
			}
			pumpHex(t, driver)
			if state.hexOffer != nil || state.notice == "" {
				t.Fatal("non-decode error created an offer or lost its notice")
			}
		})
	}
}

func TestHexOfferReasonSanitization(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"\x00bad\n\r\t text\x1b\u007f\u0085\u202e", "bad text"},
		{strings.Repeat("界", 120), strings.Repeat("界", 120)},
		{strings.Repeat("界", 121), strings.Repeat("界", 119) + "…"},
	} {
		got := hexOfferReason(tc.input)
		if got != tc.want || utf8.RuneCountInString(got) > 120 {
			t.Fatalf("sanitized reason = %q, want %q", got, tc.want)
		}
		for _, r := range got {
			if !unicode.IsPrint(r) {
				t.Fatalf("non-printable character %U", r)
			}
		}
	}
	state, driver := startDriver(t)
	if err := driver.Resize(1280, 760); err != nil {
		t.Fatal(err)
	}
	path := hexFixture(t, []byte{0})
	state.offerHexForDecodeError(fmt.Errorf("wrapped: %w", &document.DecodeError{Path: path, Err: errors.New("bad\n\x00 encoding")}))
	requireHexOfferText(t, state, driver, path, "bad encoding")
}

func TestHexOfferKeyboardButtons(t *testing.T) {
	for _, button := range []gfx.ID{hexOfferOpenID, hexOfferDismissID} {
		for _, key := range []gfx.Key{gfx.KeyEnter, gfx.KeySpace} {
			t.Run(fmt.Sprintf("%v/%v", button, key), func(t *testing.T) {
				state, driver := startDriver(t)
				defer state.discardHexView()
				path := hexFixture(t, []byte{0})
				state.openDocumentPaths([]string{path})
				pumpHex(t, driver)
				// Start in the tab controls: Tab in the text editor intentionally
				// remains the existing indentation command.
				clickID(t, driver, tabPinScope.At(state.tabHitIndex(state.space.Current())))
				for steps := 0; driver.Snapshot().Focused != button && steps < 256; steps++ {
					if err := driver.Key(gfx.KeyTab, 0); err != nil {
						t.Fatal(err)
					}
				}
				if driver.Snapshot().Focused != button {
					t.Fatal("button is not reachable through Tab navigation")
				}
				if err := driver.Key(key, 0); err != nil {
					t.Fatal(err)
				}
				if state.hexOffer != nil || (state.hexView != nil) != (button == hexOfferOpenID) {
					t.Fatal("keyboard did not activate the focused button")
				}
				if state.space.Current().Editor.String() != "" {
					t.Fatal("button navigation edited the document")
				}
			})
		}
	}
}

func TestHexOfferLayoutStacksWithExternalBar(t *testing.T) {
	for _, mode := range []string{"editor", "read-only", "split-and-docks", "large", "fullscreen", "distraction-free", "post-it"} {
		t.Run(mode, func(t *testing.T) {
			state, driver := startDriver(t)
			if mode == "large" {
				threshold := document.LargeFileThreshold
				document.LargeFileThreshold = 128
				t.Cleanup(func() { document.LargeFileThreshold = threshold })
			}
			path := hexFixture(t, []byte(strings.Repeat("plain text\n", 30)))
			state.openDocumentPaths([]string{path})
			doc := state.space.Current()
			switch mode {
			case "read-only":
				state.readOnly[doc] = true
			case "split-and-docks":
				state.command("Clone to Other View")
				state.documentListVisible, state.documentMapVisible = true, true
			case "large":
				if doc.LargeFile() == nil {
					t.Fatal("fixture is not a large-file viewer")
				}
			case "fullscreen":
				state.fullscreen = true
			case "distraction-free":
				state.distractionFree = true
			case "post-it":
				state.postIt.active = true
			}
			pumpHex(t, driver)
			before := batchConvertHit(t, driver, editorID).Bounds
			var rightBefore gfx.Rect
			var mapBefore, dockBefore gfx.Rect
			if state.splitEnabled {
				rightBefore = batchConvertHit(t, driver, rightEditorID).Bounds
				mapBefore = batchConvertHit(t, driver, documentMapID).Bounds
				dockBefore = batchConvertHit(t, driver, documentListCloseID).Bounds
			}
			state.openDocumentPaths([]string{hexFixture(t, []byte{0})})
			pumpHex(t, driver)
			after := batchConvertHit(t, driver, editorID).Bounds
			if after.Y-before.Y != externalBarHeight || before.Height-after.Height != externalBarHeight || after.X != before.X || after.Width != before.Width {
				t.Fatalf("offer changed editor bounds incorrectly: before=%+v after=%+v", before, after)
			}
			state.externalChanges[doc] = "test-revision"
			state.invalidator.Invalidate()
			pumpHex(t, driver)
			stacked := batchConvertHit(t, driver, editorID).Bounds
			if stacked.Y-before.Y != 2*externalBarHeight || before.Height-stacked.Height != 2*externalBarHeight {
				t.Fatalf("bars did not stack: before=%+v after=%+v", before, stacked)
			}
			external := batchConvertHit(t, driver, externalIgnoreID).Bounds
			offer := batchConvertHit(t, driver, hexOfferDismissID).Bounds
			if offer.Y-external.Y != externalBarHeight || offer.Y+offer.Height > stacked.Y {
				t.Fatal("bars overlap each other or the editor")
			}
			if state.splitEnabled {
				right := batchConvertHit(t, driver, rightEditorID).Bounds
				if right.Y-rightBefore.Y != 2*externalBarHeight || rightBefore.Height-right.Height != 2*externalBarHeight {
					t.Fatal("right split was not displaced with the left split")
				}
				if current := batchConvertHit(t, driver, documentMapID).Bounds; current.Y-mapBefore.Y != 2*externalBarHeight || mapBefore.Height-current.Height != 2*externalBarHeight {
					t.Fatal("document map did not follow the editor layout")
				}
				if current := batchConvertHit(t, driver, documentListCloseID).Bounds; current.Y-dockBefore.Y != 2*externalBarHeight {
					t.Fatal("left dock did not follow the editor layout")
				}
			}
			clickID(t, driver, hexOfferDismissID)
			pumpHex(t, driver)
			if current := batchConvertHit(t, driver, editorID).Bounds; current != after {
				t.Fatalf("dismiss did not retain just the external bar's height: %+v, want %+v", current, after)
			}
		})
	}
}

func TestHexOfferFailedHexOpenRetainsOffer(t *testing.T) {
	state, driver := startDriver(t)
	defer state.discardHexView()
	path := hexFixture(t, []byte{0})
	state.openDocumentPaths([]string{path})
	pumpHex(t, driver)
	// A failed text open owns no source handle, so removing this file is safe.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, hexOfferOpenID)
	if state.hexView == nil || !state.hexView.failed || state.hexView.source != nil || state.hexOffer == nil {
		t.Fatal("failed Hex open lost the offer or hid the load error")
	}
	clickID(t, driver, hexCloseID)
	clickID(t, driver, hexOfferDismissID)
	if state.hexOffer != nil {
		t.Fatal("failed Hex offer cannot be dismissed")
	}
}

func TestHexOfferStartupAndUndecodableText(t *testing.T) {
	path := hexFixture(t, []byte{0xff, 0xfe, 0x01})
	// Exercise startup before app.NewDriver initializes the model's invalidator.
	state := newModelWithFiles([]string{path})
	driver, err := app.NewDriver(newConfig(state), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	defer state.discardHexView()
	requireHexOfferText(t, state, driver, path, "odd-length UTF-16 text")
	clickID(t, driver, hexOfferOpenID)
	if state.hexView == nil || state.hexView.source == nil || state.hexView.size() != 3 || state.hexOffer != nil {
		t.Fatal("startup decode failure could not open its bytes")
	}
}

func TestHexOfferReloadDiscardPreservesUnsavedText(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dirty.txt")
	state, driver := startDriver(t)
	doc := hexOfferReloadFixture(t, state, path)
	doc.Editor.Insert("local edits ")
	before := doc.Editor.String()
	state.command("Reload from Disk")
	pumpHex(t, driver)
	clickID(t, driver, reloadConfirmID)
	requireHexOfferText(t, state, driver, path, "not a UTF-8 text file")
	if state.space.Current() != doc || doc.Editor.String() != before || !doc.Dirty() {
		t.Fatal("failed discard reload lost the original unsaved text")
	}
}
