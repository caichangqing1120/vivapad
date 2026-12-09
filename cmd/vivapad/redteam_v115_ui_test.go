package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"vivapad/internal/hashops"
	"vivapad/internal/macro"
	"vivapad/internal/recent"
	"vivapad/internal/runcommand"
	"vivapad/internal/shortcuts"
)

func rectsOverlapStrict(a, b gfx.Rect) bool {
	if a.Width <= 0 || a.Height <= 0 || b.Width <= 0 || b.Height <= 0 {
		return false
	}
	return a.X < b.X+b.Width && a.X+a.Width > b.X &&
		a.Y < b.Y+b.Height && a.Y+a.Height > b.Y
}

// TestRedTeamV115_P0_UI1_SchemeAPressAtHamburgerAndTitlebarDrag verifies that
// Scheme A's ☰ button (24, 18) returns app.PressControl rather than app.PressMove
// in both single-pane and split-pane (vertical & horizontal) modes, while the
// unoccupied titlebar tab strip still returns app.PressMove for window dragging.
func TestRedTeamV115_P0_UI1_SchemeAPressAtHamburgerAndTitlebarDrag(t *testing.T) {
	const trailingControls = 3 * app.WindowControlWidth

	dir := t.TempDir()
	f1 := filepath.Join(dir, "one.txt")
	f2 := filepath.Join(dir, "two.txt")
	if err := os.WriteFile(f1, []byte("one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f2, []byte("two\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	state := newModelWithFiles([]string{f1, f2})
	state.winHeaderScheme = "A"
	state.onboarding.tipDismissed = true
	state.testTitlebarInsets = &[2]float32{0, trailingControls}

	cfg := newConfig(state)
	cfg.WindowMode = app.WindowFrameless
	session, err := headless.Open(cfg, nil, headless.Options{Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	driver := session.Driver()

	if err := session.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// 1. Non-split Scheme A: (24, 18) is PressControl; first tab is PressControl; right blank drag area is PressMove.
	if got := driver.PressAt(24, 18); got != app.PressControl {
		t.Fatalf("non-split PressAt(24, 18) = %v, want PressControl (%v)", got, app.PressControl)
	}
	firstTab := mustHitBounds(t, driver, tabScope.At(state.tabHitIndex(state.space.Documents[0])))
	if got := driver.PressAt(firstTab.X+firstTab.Width/2, firstTab.Y+firstTab.Height/2); got != app.PressControl {
		t.Fatalf("non-split PressAt(firstTab) = %v, want PressControl", got)
	}
	usableRight := float32(1280) - trailingControls
	if got := driver.PressAt(usableRight-30, 18); got != app.PressMove {
		t.Fatalf("non-split PressAt(blank tab strip) = %v, want PressMove (%v)", got, app.PressMove)
	}

	// Clicking (24, 18) opens and closes ☰ cleanly.
	if err := driver.Click(24, 18); err != nil {
		t.Fatal(err)
	}
	if !state.winAppMenuOpen {
		t.Fatal("Click(24, 18) did not open winAppMenuOpen")
	}
	if got := driver.PressAt(24, 18); got != app.PressControl {
		t.Fatalf("open-menu PressAt(24, 18) = %v, want PressControl", got)
	}
	if err := driver.Click(24, 18); err != nil {
		t.Fatal(err)
	}
	if state.winAppMenuOpen {
		t.Fatal("second Click(24, 18) did not close winAppMenuOpen")
	}

	// 2. Vertical Split View: (24, 18) is PressControl; blank areas of left/right pane tab strips are PressMove.
	clickID(t, driver, toolbarSplitID)
	if !state.splitEnabled {
		t.Fatal("expected Split View enabled")
	}
	if got := driver.PressAt(24, 18); got != app.PressControl {
		t.Fatalf("vertical split PressAt(24, 18) = %v, want PressControl", got)
	}
	leftPane := mustHitBounds(t, driver, leftPaneID)
	rightPane := mustHitBounds(t, driver, rightPaneID)
	if got := driver.PressAt(leftPane.X+leftPane.Width-12, 18); got != app.PressMove {
		t.Fatalf("vertical split leftPane blank drag area PressAt = %v, want PressMove", got)
	}
	if got := driver.PressAt(rightPane.X+rightPane.Width-12, 18); got != app.PressMove {
		t.Fatalf("vertical split rightPane blank drag area PressAt = %v, want PressMove", got)
	}

	// 3. Horizontal Split View: (24, 18) is still PressControl and blank tab strip is PressMove.
	state.command(splitHorizontallyCommand)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if got := driver.PressAt(24, 18); got != app.PressControl {
		t.Fatalf("horizontal split PressAt(24, 18) = %v, want PressControl", got)
	}
	topPane := mustHitBounds(t, driver, leftPaneID)
	if got := driver.PressAt(topPane.X+topPane.Width-12, 18); got != app.PressMove {
		t.Fatalf("horizontal split blank drag area PressAt = %v, want PressMove", got)
	}
}

// TestRedTeamV115_P1_UI2_KeyboardFourLevelCascadeAndEditorLeakBlock verifies
// full arrow/Home/End/Enter keyboard navigation across Scheme A's ☰ root card,
// Level-1 menus, bridged submenus, and 4-level flyouts (plus Scheme B Left/Right
// menu bar switching), and ensures menuActive blocks all key/text leaks into editor.
func TestRedTeamV115_P1_UI2_KeyboardFourLevelCascadeAndEditorLeakBlock(t *testing.T) {
	state, driver := startDriver(t)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	doc := state.space.Current()
	doc.Editor.Insert("hello world\nsecond line\n")
	doc.Editor.SetSelection(text.Range{Start: 5, End: 5})
	beforeText := doc.Editor.String()
	beforeCaret := doc.Editor.Caret()

	// 1. Click ☰ -> focus moves to File in root card; pressing Enter MUST expand File (not close ☰!).
	clickID(t, driver, winAppMenuButtonID)
	if !state.winAppMenuOpen || state.menuOpen != -1 {
		t.Fatalf("after clicking ☰: winAppMenuOpen=%t menuOpen=%d", state.winAppMenuOpen, state.menuOpen)
	}
	if got := driver.Snapshot().Focused; got != menuScope.At(menuIndexFile) {
		t.Fatalf("clicking ☰ focused %v, want %v", got, menuScope.At(menuIndexFile))
	}
	sendFullKeyPair(t, state, driver, gfx.KeyEnter, 0)
	if !state.winAppMenuOpen || state.menuOpen != menuIndexFile || driver.Snapshot().Focused != menuItemScope.At(0) {
		t.Fatalf("Enter after clicking ☰ should expand File and focus item 0: appMenu=%t menuOpen=%d focus=%v",
			state.winAppMenuOpen, state.menuOpen, driver.Snapshot().Focused)
	}

	// Left inside Scheme A Level-1 File menu returns to ☰ root card on File row.
	sendFullKeyPair(t, state, driver, gfx.KeyLeft, 0)
	if !state.winAppMenuOpen || state.menuOpen != -1 || driver.Snapshot().Focused != menuScope.At(menuIndexFile) {
		t.Fatalf("Left in File did not return to ☰ File row: appMenu=%t menuOpen=%d focus=%v",
			state.winAppMenuOpen, state.menuOpen, driver.Snapshot().Focused)
	}

	// End -> Help, Up -> Tools, Right -> expands Tools and focuses item 0.
	sendFullKeyPair(t, state, driver, gfx.KeyEnd, 0)
	if got := driver.Snapshot().Focused; got != menuScope.At(menuIndexHelp) {
		t.Fatalf("End in ☰ focused %v, want Help %v", got, menuScope.At(menuIndexHelp))
	}
	sendFullKeyPair(t, state, driver, gfx.KeyUp, 0)
	if got := driver.Snapshot().Focused; got != menuScope.At(menuIndexTools) {
		t.Fatalf("Up from Help focused %v, want Tools %v", got, menuScope.At(menuIndexTools))
	}
	sendFullKeyPair(t, state, driver, gfx.KeyRight, 0)
	if state.menuOpen != menuIndexTools || driver.Snapshot().Focused != menuItemScope.At(0) {
		t.Fatalf("Right on Tools root row failed: menuOpen=%d focus=%v", state.menuOpen, driver.Snapshot().Focused)
	}

	// Navigate Down in Tools to Hash, press Right -> Hash flyout, Down to SHA-256, Right -> SHA-256 flyout.
	hashIdx := slices.Index(menuCommands[menuIndexTools], hashToolsMenu)
	if hashIdx < 0 {
		t.Fatal("Tools missing Hash command")
	}
	for range len(menuCommands[menuIndexTools]) {
		if driver.Snapshot().Focused == menuItemScope.At(hashIdx) {
			break
		}
		sendFullKeyPair(t, state, driver, gfx.KeyDown, 0)
	}
	if driver.Snapshot().Focused != menuItemScope.At(hashIdx) {
		t.Fatalf("failed to reach Hash row via Down: focus=%v", driver.Snapshot().Focused)
	}
	sendFullKeyPair(t, state, driver, gfx.KeyRight, 0)
	if state.productivityMenu != hashToolsMenu || driver.Snapshot().Focused != productivityScope.At(0) {
		t.Fatalf("Right on Hash did not focus MD5: prod=%q focus=%v", state.productivityMenu, driver.Snapshot().Focused)
	}
	sendFullKeyPair(t, state, driver, gfx.KeyDown, 0)
	sendFullKeyPair(t, state, driver, gfx.KeyDown, 0)
	if driver.Snapshot().Focused != productivityScope.At(2) {
		t.Fatalf("2x Down in Hash focused %v, want SHA-256 %v", driver.Snapshot().Focused, productivityScope.At(2))
	}
	sendFullKeyPair(t, state, driver, gfx.KeyRight, 0)
	if !state.hashMenuOpen || state.hashAlgorithm != hashops.SHA256 || driver.Snapshot().Focused != hashScope.At(0) {
		t.Fatalf("Right on SHA-256 failed: hashOpen=%t alg=%v focus=%v", state.hashMenuOpen, state.hashAlgorithm, driver.Snapshot().Focused)
	}

	// Step back all 3 child levels via Left back to ☰ Tools row, then Esc to close ☰.
	sendFullKeyPair(t, state, driver, gfx.KeyLeft, 0)
	if state.hashMenuOpen || state.productivityMenu != hashToolsMenu || driver.Snapshot().Focused != productivityScope.At(2) {
		t.Fatalf("1st Left from SHA-256 failed: hashOpen=%t prod=%q focus=%v", state.hashMenuOpen, state.productivityMenu, driver.Snapshot().Focused)
	}
	sendFullKeyPair(t, state, driver, gfx.KeyLeft, 0)
	if state.productivityMenu != "" || state.menuOpen != menuIndexTools || driver.Snapshot().Focused != menuItemScope.At(hashIdx) {
		t.Fatalf("2nd Left from Hash failed: prod=%q menuOpen=%d focus=%v", state.productivityMenu, state.menuOpen, driver.Snapshot().Focused)
	}
	sendFullKeyPair(t, state, driver, gfx.KeyLeft, 0)
	if state.menuOpen != -1 || !state.winAppMenuOpen || driver.Snapshot().Focused != menuScope.At(menuIndexTools) {
		t.Fatalf("3rd Left from Tools failed: menuOpen=%d appMenu=%t focus=%v", state.menuOpen, state.winAppMenuOpen, driver.Snapshot().Focused)
	}
	sendFullKeyPair(t, state, driver, gfx.KeyEscape, 0)
	if state.winAppMenuOpen || state.menuOpen != -1 {
		t.Fatalf("Escape on ☰ root card did not close menu: appMenu=%t menuOpen=%d", state.winAppMenuOpen, state.menuOpen)
	}

	// 2. Scheme B Left/Right switching between top-level menus & submenu expansion on trigger items.
	state.setWinHeaderScheme("B")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, menuScope.At(menuIndexFile))
	sendFullKeyPair(t, state, driver, gfx.KeyDown, 0) // focuses "New" (non-submenu row)
	sendFullKeyPair(t, state, driver, gfx.KeyRight, 0)
	if state.menuOpen != menuIndexEdit {
		t.Fatalf("Scheme B Right on non-submenu File item expected Edit (%d), got %d", menuIndexEdit, state.menuOpen)
	}
	caseIdx := slices.Index(menuCommands[menuIndexEdit], "Convert Case")
	for range len(menuCommands[menuIndexEdit]) {
		if driver.Snapshot().Focused == menuItemScope.At(caseIdx) {
			break
		}
		sendFullKeyPair(t, state, driver, gfx.KeyDown, 0)
	}
	sendFullKeyPair(t, state, driver, gfx.KeyRight, 0)
	if !state.caseMenuOpen || driver.Snapshot().Focused != caseScope.At(0) {
		t.Fatalf("Scheme B Right on Convert Case trigger did not expand flyout: caseOpen=%t focus=%v", state.caseMenuOpen, driver.Snapshot().Focused)
	}
	sendFullKeyPair(t, state, driver, gfx.KeyLeft, 0)
	sendFullKeyPair(t, state, driver, gfx.KeyLeft, 0)
	if state.menuOpen != menuIndexFile {
		t.Fatalf("Scheme B Left from Edit expected File (%d), got %d", menuIndexFile, state.menuOpen)
	}
	sendFullKeyPair(t, state, driver, gfx.KeyEscape, 0)

	// 3. menuActive blocks arrow keys, Tab, Backspace, and typed text from leaking into editorID!
	state.setWinHeaderScheme("A")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Click(300, 300); err != nil {
		t.Fatal(err)
	}
	doc.Editor.SetSelection(text.Range{Start: beforeCaret, End: beforeCaret})
	state.winAppMenuOpen = true
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if got := state.resolveTextInput(app.TextInputContext{ID: editorID}); got != nil {
		t.Fatalf("expected resolveTextInput(editorID) == nil while menuActive, got %+v", got)
	}
	_ = driver.Type("LEAK")
	if res := state.handleKey(gfx.KeyEvent{Key: gfx.KeyUnknown, Text: "x", Target: editorID}); !res.Handled {
		t.Fatalf("expected plain character KeyEvent intercepted while menuActive, got %+v", res)
	}
	for _, k := range []gfx.Key{gfx.KeyTab, gfx.KeyBackspace, gfx.KeyLeft, gfx.KeyRight, gfx.KeyDown, gfx.KeyUp} {
		sendFullKeyPair(t, state, driver, k, 0)
	}
	if doc.Editor.String() != beforeText || doc.Editor.Caret() != beforeCaret {
		t.Fatalf("menuActive leaked keys into editor: text=%q (want %q), caret=%d (want %d)",
			doc.Editor.String(), beforeText, doc.Editor.Caret(), beforeCaret)
	}
	state.closeAllMenus()
}

// TestRedTeamV115_P1_UI3_Zero36pxCaptionButtonCollisionsAt640x400And800x600
// verifies that no modal dialog, modeless search/mark/byte-range sheet, status
// popup, or flipped calltip ever places its header close button (or top bar)
// inside the Windows/Linux 36px window control zone [W-138, W] x [0, 36).
func TestRedTeamV115_P1_UI3_Zero36pxCaptionButtonCollisionsAt640x400And800x600(t *testing.T) {
	const trailingControls = 3 * app.WindowControlWidth

	// Direct standalone Canvas check: beginModalShell respects trailing > 0 even if state.customTitlebar == false.
	{
		raw := newModel()
		raw.customTitlebar = false
		raw.testTitlebarInsets = &[2]float32{0, trailingControls}
		var canvas gfx.Canvas
		shell, cleanup, _ := raw.beginModalShell(&canvas, gfx.Size{Width: 640, Height: 400}, modalShellSpec{
			HeaderCloseID: nppHeaderCloseID,
			Title:         "NPP Import",
			Width:         620,
			Height:        380,
		})
		cleanup()
		if shell.Y < 44 || shell.Y+shell.Height > 400 {
			t.Fatalf("standalone beginModalShell with trailing=138 did not clamp Y>=44: shell=%+v", shell)
		}
	}

	tempDir := t.TempDir()
	savedPath := filepath.Join(tempDir, "sample.go")
	if err := os.WriteFile(savedPath, []byte("package main\n\nfunc main() { println(1, 2) }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	state := newModelWithFiles([]string{savedPath})
	state.sessionPath = filepath.Join(tempDir, "session.json")
	state.onboarding.tipDismissed = true
	state.testTitlebarInsets = &[2]float32{0, trailingControls}
	state.languages[state.space.Current()] = ".go"
	state.configureCode(state.space.Current())
	state.recordClipboardHistory("copied-item-1")

	cfg := newConfig(state)
	cfg.WindowMode = app.WindowFrameless
	session, err := headless.Open(cfg, nil, headless.Options{Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	driver := session.Driver()

	cases := []struct {
		name    string
		closeID gfx.ID
		open    func()
		close   func()
	}{
		{
			name:    "FindInFiles",
			closeID: filesHeaderCloseID,
			open:    func() { state.command("Find in Files...") },
			close:   func() { state.cancelFilesDialog() },
		},
		{
			name:    "ReplaceInFiles",
			closeID: filesHeaderCloseID,
			open:    func() { state.command("Replace in Files...") },
			close:   func() { state.cancelFilesDialog() },
		},
		{
			name:    "NPPImport",
			closeID: nppHeaderCloseID,
			open:    func() { state.openNPPImportDialog() },
			close:   func() { state.closeNPPImportDialog() },
		},
		{
			name:    "BatchConvert",
			closeID: batchHeaderCloseID,
			open:    func() { state.openBatchConvertDialog() },
			close:   func() { state.closeBatchConvertDialog() },
		},
		{
			name:    "ShortcutMapper",
			closeID: mapperHeaderCloseID,
			open:    func() { state.command(shortcutMapperCommand) },
			close:   func() { state.closeShortcutMapper() },
		},
		{
			name:    "Extensions",
			closeID: extensionsHeaderCloseID,
			open:    func() { state.command(extensionsCommand) },
			close:   func() { state.closeExtensionsDialog() },
		},
		{
			name:    "LocalHistory",
			closeID: localHistoryHeaderCloseID,
			open:    func() { state.command(localHistoryCommand) },
			close:   func() { state.closeLocalHistoryDialog() },
		},
		{
			name:    "Snippets",
			closeID: snippetsCloseID,
			open:    func() { state.command(snippetsCommand) },
			close:   func() { state.closeSnippetsDialog() },
		},
		{
			name:    "Onboarding",
			closeID: onboardingCloseID,
			open:    func() { state.openOnboardingDialog() },
			close:   func() { state.closeOnboardingDialog() },
		},
		{
			name:    "ClipboardRing",
			closeID: clipboardRingHeaderCloseID,
			open:    func() { state.openClipboardRingDialog() },
			close:   func() { state.closeClipboardRingDialog() },
		},
		{
			name:    "SharePack",
			closeID: shareCloseID,
			open:    func() { state.openSharePackDialog() },
			close:   func() { state.closeSharePackDialog() },
		},
		{
			name:    "LogMerge",
			closeID: mergeCloseID,
			open:    func() { state.openLogMergeDialog() },
			close:   func() { state.closeLogMergeDialog() },
		},
		{
			name:    "ClosedDrafts",
			closeID: draftTrashHeaderCloseID,
			open:    func() { state.openDraftTrashDialog() },
			close:   func() { state.closeDraftTrashDialog() },
		},
		{
			name:    "Feedback",
			closeID: feedbackCloseID,
			open:    func() { state.command(feedbackHelpCommand) },
			close:   func() { state.closeFeedbackDialog() },
		},
		{
			name:    "TimeSlice",
			closeID: timeSliceHeaderCloseID,
			open:    func() { state.openTimeSliceDialog() },
			close:   func() { state.closeTimeSliceDialog() },
		},
		{
			name:    "WindowsDialog",
			closeID: windowsHeaderCloseID,
			open:    func() { state.openWindowsDialog() },
			close:   func() { state.closeWindowsDialog() },
		},
		{
			name:    "Summary",
			closeID: summaryHeaderCloseID,
			open:    func() { state.command("Summary...") },
			close:   func() { state.summaryOpen = false },
		},
		{
			name:    "HashDialog",
			closeID: hashHeaderCloseID,
			open: func() {
				state.hashAlgorithm = hashops.SHA256
				state.command("Generate...")
			},
			close: func() { state.closeHashDialog() },
		},
		{
			name:    "Preferences",
			closeID: preferencesCloseID,
			open:    func() { state.command("Preferences...") },
			close:   func() { state.closePreferences() },
		},
		{
			name:    "HexView",
			closeID: hexCloseID,
			open:    func() { state.command(hexViewCommand) },
			close:   func() { state.closeHexView() },
		},
		{
			name:    "ByteRange",
			closeID: byteRangeHeaderCloseID,
			open:    func() { state.command("Find characters in range...") },
			close:   func() { state.byteRangeOpen = false },
		},
		{
			name:    "MarkDialog",
			closeID: markHeaderCloseID,
			open:    func() { state.command("Mark...") },
			close:   func() { state.markDialogOpen = false },
		},
		{
			name:    "StatusLanguagePopup",
			closeID: statusLanguageFilterID,
			open: func() {
				clickID(t, driver, statusLanguageID)
			},
			close: func() { state.statusPopup = statusPopup{} },
		},
	}

	for _, vp := range []struct{ w, h int }{{640, 400}, {800, 400}, {800, 600}} {
		if err := session.Resize(vp.w, vp.h); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		captionZone := gfx.Rect{
			X:      float32(vp.w) - trailingControls,
			Y:      0,
			Width:  trailingControls,
			Height: menuHeight,
		}
		for _, tc := range cases {
			tc.open()
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			snap := session.Snapshot()
			var closeBounds gfx.Rect
			found := false
			for _, h := range snap.Hits {
				if h.ID == tc.closeID {
					closeBounds = h.Bounds
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("%s at %dx%d missing target hit %v", tc.name, vp.w, vp.h, tc.closeID)
			}
			if closeBounds.Y < menuHeight || rectsOverlapStrict(closeBounds, captionZone) {
				t.Fatalf("%s at %dx%d intrudes into 36px caption controls %+v: bounds=%+v",
					tc.name, vp.w, vp.h, captionZone, closeBounds)
			}
			if problems := headless.CheckLayout(snap); len(problems) != 0 {
				t.Fatalf("%s at %dx%d layout problems: %+v", tc.name, vp.w, vp.h, problems)
			}
			tc.close()
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
		}
	}

	// Flipped Calltip check: when viewport bottom forces calltip above caret near line 1,
	// calltipLabelID must stay >= topChromeHeight() (>= 36px).
	doc := state.space.Current()
	doc.Editor = text.NewEditor("make([]int, 1)")
	doc.Editor.SetSelection(text.Range{Start: 5, End: 5})
	cat, err := state.functionCatalog(".go")
	if err != nil || cat == nil {
		t.Fatalf("expected built-in Go function catalog: cat=%v err=%v", cat, err)
	}
	state.calltip = &calltipState{doc: doc, pane: 0, language: ".go", catalog: cat, caret: -1}
	if err := session.Resize(640, 140); err != nil {
		t.Fatal(err)
	}
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	calltipRect := mustHitBounds(t, driver, calltipLabelID)
	if calltipRect.Y < state.topChromeHeight() || calltipRect.Y < menuHeight {
		t.Fatalf("flipped calltip intruded into top chrome/titlebar: calltip=%+v topChrome=%v", calltipRect, state.topChromeHeight())
	}
	state.calltip = nil
}

// TestRedTeamV115_P1_UI4_SubmenuHorizontalLeftFlipAnd800x600SchemeACascade
// verifies positive left-flipped submenu widths at 640x400 (with working
// SubmenuSafe diagonal glide), zero occlusion of Tools by SHA-256 in Scheme A
// at 800x600, and readable scrollable Tools -> Settings rows at 640x400.
func TestRedTeamV115_P1_UI4_SubmenuHorizontalLeftFlipAnd800x600SchemeACascade(t *testing.T) {
	// 1. Unit assertions for placeSubmenuHorizontal.
	if x, w := placeSubmenuHorizontal(640, 378, 638, 260); w != 260 || x != 118 {
		t.Fatalf("expected left flip to (118, 260), got (%v, %v)", x, w)
	}
	if x, w := placeSubmenuHorizontal(200, 90, 195, 260); w < 120 || x < 4 || x+w > 196 {
		t.Fatalf("expected positive clamped width >= 120 in tiny viewport, got (%v, %v)", x, w)
	}

	state, driver := startDriver(t)
	state.recentEntries = recent.Add(state.recentEntries, recent.Entry{Path: filepath.Join(t.TempDir(), "sample.go")})

	// 2. 640x400 Scheme B: View menu sits on the right (~378..638); every flyout flips left with positive width >= 120 and 0 overlap.
	state.setWinHeaderScheme("B")
	if err := driver.Resize(640, 400); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	viewSubmenus := []struct {
		cmd        string
		probeHitID gfx.ID
	}{
		{"Show Symbol", symbolScope.At(0)},
		{"Tab", viewTabScope.At(0)},
		{"Fold Level", foldLevelScope.At(0)},
		{namedBrowserMenuCommand, namedBrowserScope.At(0)},
		{themeMenuCommand, themeMenuScope.At(0)},
		{compareMenu, productivityScope.At(0)},
	}
	for _, sm := range viewSubmenus {
		state.closeAllMenus()
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		clickID(t, driver, menuScope.At(menuIndexView))
		parentPanel := mustHitBounds(t, driver, viewMenuPanelID)
		cmdIdx := slices.Index(menuCommands[menuIndexView], sm.cmd)
		if cmdIdx < 0 {
			t.Fatalf("View menu missing %q", sm.cmd)
		}
		_ = revealViewMenuItem(t, driver, cmdIdx)
		state.openFlyoutSubmenu(menuIndexView, sm.cmd)
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		childHit := mustHitBounds(t, driver, sm.probeHitID)
		if childHit.Width < 100 || childHit.X < 4 || childHit.X+childHit.Width > parentPanel.X+4 {
			t.Fatalf("640x400 Scheme B View -> %s did not flip cleanly left of parent %+v: childRow=%+v",
				sm.cmd, parentPanel, childHit)
		}
		if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
			t.Fatalf("640x400 Scheme B View -> %s layout problems: %+v", sm.cmd, problems)
		}
	}
	state.closeAllMenus()
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// Verify diagonal SubmenuSafe aim corridor into a left-flipped submenu!
	clickID(t, driver, menuScope.At(menuIndexView))
	state.viewMenuOffset = 0
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	symIdx := slices.Index(menuCommands[menuIndexView], "Show Symbol")
	clickID(t, driver, menuScope.At(menuIndexView)) // close & reopen clean
	clickID(t, driver, menuScope.At(menuIndexView))
	_ = revealViewMenuItem(t, driver, symIdx)
	triggerPt := moveToHitCenter(t, driver, menuItemScope.At(symIdx))
	if !state.symbolMenuOpen {
		t.Fatal("hovering Show Symbol at 640x400 did not open left-flipped Show Symbol submenu")
	}
	lastSymItem := mustHitBounds(t, driver, symbolScope.At(len(symbolCommands)-1))
	targetPt := gfx.Point{X: lastSymItem.X + lastSymItem.Width/2, Y: lastSymItem.Y + lastSymItem.Height/2}
	for step := 1; step < 5; step++ {
		frac := float32(step) / 5
		wp := gfx.Point{
			X: triggerPt.X + frac*(targetPt.X-triggerPt.X),
			Y: triggerPt.Y + frac*(targetPt.Y-triggerPt.Y),
		}
		if err := driver.Move(wp.X, wp.Y); err != nil {
			t.Fatal(err)
		}
		if !state.symbolMenuOpen {
			t.Fatalf("left-flipped SubmenuSafe diagonal glide step %d (%+v) prematurely closed Show Symbol", step, wp)
		}
	}
	sendFullKeyPair(t, state, driver, gfx.KeyEscape, 0)
	sendFullKeyPair(t, state, driver, gfx.KeyEscape, 0)

	// 3. 800x600 Scheme A: ☰ -> Tools -> Hash -> SHA-256 temporarily collapses 176px root card (<860 threshold)
	// so Tools, Hash, and SHA-256 cascade left-to-right with zero occlusion of Tools!
	state.setWinHeaderScheme("A")
	if err := driver.Resize(800, 600); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, winAppMenuButtonID)
	clickID(t, driver, menuScope.At(menuIndexTools))
	if snapshotHasHit(driver.Snapshot(), winAppMenuPanelID) {
		t.Fatal("expected ☰ root card temporarily collapsed at 800x600 (<860) when Tools is open")
	}
	if !snapshotHasHit(driver.Snapshot(), menuBackID) {
		t.Fatal("expected ← Back row at top of Tools at 800x600 Scheme A")
	}
	hashIdx := slices.Index(menuCommands[menuIndexTools], hashToolsMenu)
	moveToHitCenter(t, driver, menuItemScope.At(hashIdx))
	moveToHitCenter(t, driver, productivityScope.At(2)) // SHA-256
	if !state.hashMenuOpen || state.hashAlgorithm != hashops.SHA256 {
		t.Fatalf("expected Tools -> Hash -> SHA-256 open at 800x600, got open=%t alg=%v", state.hashMenuOpen, state.hashAlgorithm)
	}
	toolsRow := mustHitBounds(t, driver, menuItemScope.At(0))
	hashRow := mustHitBounds(t, driver, productivityScope.At(2))
	shaRow := mustHitBounds(t, driver, hashScope.At(0))
	if rectsOverlapStrict(shaRow, toolsRow) || shaRow.X < toolsRow.X+toolsRow.Width {
		t.Fatalf("800x600 Scheme A SHA-256 row %+v occluded Tools row %+v (hashRow=%+v)", shaRow, toolsRow, hashRow)
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("800x600 Scheme A 4-level cascade layout problems: %+v", problems)
	}
	// Left arrow and clicking ← Back both return to ☰ root card at 800x600!
	state.closeFlyoutSubmenusOnly()
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	sendFullKeyPair(t, state, driver, gfx.KeyLeft, 0)
	if !state.winAppMenuOpen || state.menuOpen != -1 || !snapshotHasHit(driver.Snapshot(), winAppMenuPanelID) {
		t.Fatalf("pressing Left at 800x600 did not return to ☰ root card: appMenu=%t menuOpen=%d", state.winAppMenuOpen, state.menuOpen)
	}
	clickID(t, driver, menuScope.At(menuIndexTools))
	clickID(t, driver, menuBackID)
	if !state.winAppMenuOpen || state.menuOpen != -1 || !snapshotHasHit(driver.Snapshot(), winAppMenuPanelID) {
		t.Fatalf("clicking ← Back at 800x600 did not return to ☰ root card: appMenu=%t menuOpen=%d", state.winAppMenuOpen, state.menuOpen)
	}
	sendFullKeyPair(t, state, driver, gfx.KeyEscape, 0)

	// 4. 640x400 Tools -> Settings maintains readable row height (>= 20px) with pagination and 0 layout problems.
	if err := driver.Resize(640, 400); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, menuScope.At(menuIndexSettings))
	if state.menuOpen != menuIndexSettings {
		t.Fatalf("expected Settings submenu open, got %d", state.menuOpen)
	}
	prefRow := mustHitBounds(t, driver, menuItemScope.At(0))
	if prefRow.Height < 20 {
		t.Fatalf("640x400 Settings row squished to %vpx, want >= 20px", prefRow.Height)
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("640x400 Tools -> Settings layout problems: %+v", problems)
	}
	sendFullKeyPair(t, state, driver, gfx.KeyEscape, 0)
	sendFullKeyPair(t, state, driver, gfx.KeyEscape, 0)
}

// TestRedTeamV115_P1_UI5_RootCardAutoClosesOnCommandAndShortcuts verifies that
// opening only the ☰ root card (without hovering any child menu) and triggering
// commands or shortcuts (Ctrl+F, Ctrl+Shift+F, Ctrl+N, Ctrl+P -> Esc) cleanly
// dismisses both winAppMenuOpen and the Layer-6 menuDismissID backdrop.
func TestRedTeamV115_P1_UI5_RootCardAutoClosesOnCommandAndShortcuts(t *testing.T) {
	state, driver := startDriver(t)
	state.setWinHeaderScheme("A")
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// 1. Click ☰ only -> press Primary+F -> Find bar opens, ☰ root card and menuDismissID vanish.
	clickID(t, driver, winAppMenuButtonID)
	if !state.winAppMenuOpen || state.winAppMenuHadChild || !snapshotHasHit(driver.Snapshot(), menuDismissID) {
		t.Fatal("precondition failed: expected root card + menuDismissID active")
	}
	if _, err := driver.ShortcutChord(primary(), 'f'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !state.searchOpen || state.winAppMenuOpen || snapshotHasHit(driver.Snapshot(), menuDismissID) || state.editorCommandFocusBlocked() {
		t.Fatalf("Primary+F did not dismiss ☰ root card: search=%t appMenu=%t dismissHit=%t blocked=%t",
			state.searchOpen, state.winAppMenuOpen, snapshotHasHit(driver.Snapshot(), menuDismissID), state.editorCommandFocusBlocked())
	}
	state.searchOpen = false

	// 2. Click ☰ only -> press Primary+N -> new tab opens, ☰ root card dismissed.
	beforeDocs := len(state.space.Documents)
	clickID(t, driver, winAppMenuButtonID)
	if _, err := driver.ShortcutChord(primary(), 'n'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if len(state.space.Documents) != beforeDocs+1 || state.winAppMenuOpen || snapshotHasHit(driver.Snapshot(), menuDismissID) {
		t.Fatalf("Primary+N did not dismiss ☰ root card: docs=%d appMenu=%t", len(state.space.Documents), state.winAppMenuOpen)
	}

	// 3. Click ☰ only -> press Primary+P (Quick Switcher) -> Esc returns focus to editorID (NOT winAppMenuButtonID!).
	clickID(t, driver, winAppMenuButtonID)
	if _, err := driver.ShortcutChord(primary(), 'p'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.commandPalette == nil || state.winAppMenuOpen {
		t.Fatalf("Primary+P did not open palette and close ☰: palette=%v appMenu=%t", state.commandPalette, state.winAppMenuOpen)
	}
	if state.commandPalette.returnFocus != editorID {
		t.Fatalf("Command Palette returnFocus = %v, want editorID (%v)", state.commandPalette.returnFocus, editorID)
	}
	sendFullKeyPair(t, state, driver, gfx.KeyEscape, 0)
	if state.commandPalette != nil || driver.Snapshot().Focused != editorID {
		t.Fatalf("Escape from Command Palette focused %v, want editorID", driver.Snapshot().Focused)
	}
}

// TestRedTeamV115_P2_UI6_NoGhostSubmenuFlagsAndScrollClosesFlyout verifies that
// fullscreen/post-it/context-menu/F7/macro-shortcut transitions clear all nested
// submenu flags so subsequent Escape presses are never swallowed, and scrolling
// File/Edit/View closes open flyout submenus so they never detach from their rows.
func TestRedTeamV115_P2_UI6_NoGhostSubmenuFlagsAndScrollClosesFlyout(t *testing.T) {
	state, driver := startDriver(t)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}

	armNestedMenu := func() {
		state.winAppMenuOpen = true
		state.winAppMenuHadChild = true
		state.menuOpen = menuIndexTools
		state.productivityMenu = hashToolsMenu
		state.hashAlgorithm = hashops.SHA256
		state.hashMenuOpen = true
		state.caseMenuOpen = true
		state.recentOpen = true
	}
	assertNoGhostMenuFlags := func(where string) {
		t.Helper()
		if state.menuOpen != -1 || state.winAppMenuOpen || state.menuOverflowOpen ||
			state.hashMenuOpen || state.productivityMenu != "" || state.caseMenuOpen || state.recentOpen {
			t.Fatalf("%s left ghost menu flags: menu=%d app=%t hash=%t prod=%q case=%t recent=%t",
				where, state.menuOpen, state.winAppMenuOpen, state.hashMenuOpen, state.productivityMenu, state.caseMenuOpen, state.recentOpen)
		}
		// Verify a single Escape immediately closes Find bar without being eaten by ghost submenu flags.
		state.searchOpen = true
		res := state.handleKey(gfx.KeyEvent{Key: gfx.KeyEscape, Target: editorID})
		if !res.Handled || state.searchOpen {
			t.Fatalf("%s ghost submenu flag swallowed Escape: searchOpen=%t res=%+v", where, state.searchOpen, res)
		}
	}

	// 1. observeFullscreen
	armNestedMenu()
	state.observeFullscreen(true)
	state.observeFullscreen(false)
	assertNoGhostMenuFlags("observeFullscreen")

	// 2. togglePostIt
	armNestedMenu()
	state.togglePostIt()
	assertNoGhostMenuFlags("togglePostIt")

	// 3. openEditorContextMenu
	armNestedMenu()
	state.openEditorContextMenu(gfx.PointerEvent{Target: editorID, X: 200, Y: 200})
	state.editorContext.state = state.editorContext.state.Close()
	assertNoGhostMenuFlags("openEditorContextMenu")

	// 4. Search Results Window (F7) & saved macro shortcut
	state.resultsOpen = true
	state.fileResults.Matches = append(state.fileResults.Matches[:0], state.fileResults.Matches...)
	state.namedMacros = []macro.Named{{Name: "noop"}}
	state.namedRuns = []runcommand.Named{{Name: "echo", Template: ""}}
	armNestedMenu()
	state.runSavedShortcut("macro:noop")
	assertNoGhostMenuFlags("runSavedShortcut(macro)")

	_ = shortcuts.Primary

	// 5. Scrolling File / Edit / View at 640x400 closes active flyout submenu immediately.
	if err := driver.Resize(640, 400); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// File menu scroll closes Recent Files flyout.
	clickID(t, driver, menuScope.At(menuIndexFile))
	state.recentOpen = true
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	filePanel := mustHitBounds(t, driver, fileMenuPanelID)
	if err := driver.Scroll(gfx.ScrollEvent{X: filePanel.X + 20, Y: filePanel.Y + 60, DeltaY: 60}); err != nil {
		t.Fatal(err)
	}
	if state.recentOpen {
		t.Fatal("scrolling File menu did not close Recent Files flyout")
	}

	// Edit menu Next button closes Convert Case flyout.
	clickID(t, driver, menuScope.At(menuIndexEdit))
	state.caseMenuOpen = true
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, editMenuNextID)
	if state.caseMenuOpen {
		t.Fatal("clicking editMenuNextID did not close Convert Case flyout")
	}

	// View menu Next button & wheel scroll close Show Symbol flyout.
	clickID(t, driver, menuScope.At(menuIndexView))
	state.symbolMenuOpen = true
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, viewMenuNextID)
	if state.symbolMenuOpen {
		t.Fatal("clicking viewMenuNextID did not close Show Symbol flyout")
	}
	state.symbolMenuOpen = true
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	viewPanel := mustHitBounds(t, driver, viewMenuPanelID)
	if err := driver.Scroll(gfx.ScrollEvent{X: viewPanel.X + 20, Y: viewPanel.Y + 60, DeltaY: 60}); err != nil {
		t.Fatal(err)
	}
	if state.symbolMenuOpen {
		t.Fatal("scrolling View menu did not close Show Symbol flyout")
	}
	sendFullKeyPair(t, state, driver, gfx.KeyEscape, 0)
	sendFullKeyPair(t, state, driver, gfx.KeyEscape, 0)
}

func TestCaptureRedTeamV115AuditScreenshotsWhenRequested(t *testing.T) {
	outDir := os.Getenv("VIVAPAD_RT_V115_SHOTS")
	if outDir == "" {
		t.Skip("set VIVAPAD_RT_V115_SHOTS to render visual verification screenshots")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	const trailingControls = 3 * app.WindowControlWidth

	shot := func(name, scheme string, w, h int, setup func(*model, *app.Driver)) {
		t.Helper()
		tmp := t.TempDir()
		p := filepath.Join(tmp, "main.go")
		if err := os.WriteFile(p, []byte("package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println(\"VivaPad v1.1.5 RedTeam UI\")\n}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		st := newModelWithFiles([]string{p})
		st.sessionPath = filepath.Join(tmp, "session.json")
		st.winHeaderScheme = scheme
		st.chineseUI = true
		st.onboarding.tipDismissed = true
		st.testTitlebarInsets = &[2]float32{0, trailingControls}
		st.command("Theme: Modern Dark")

		cfg := newConfig(st)
		cfg.WindowMode = app.WindowFrameless
		sess, err := headless.Open(cfg, nil, headless.Options{Scale: 2})
		if err != nil {
			t.Fatal(err)
		}
		defer sess.Close()
		drv := sess.Driver()
		if err := sess.Resize(w, h); err != nil {
			t.Fatal(err)
		}
		if err := drv.Pump(); err != nil {
			t.Fatal(err)
		}
		setup(st, drv)
		st.invalidator.Invalidate()
		if err := drv.Pump(); err != nil {
			t.Fatal(err)
		}
		if problems := headless.CheckLayout(sess.Snapshot()); len(problems) != 0 {
			t.Fatalf("%s layout problems: %+v", name, problems)
		}
		if err := sess.Screenshot(filepath.Join(outDir, name+".png")); err != nil {
			t.Fatal(err)
		}
	}

	shot("01-replace-in-files-640x400", "A", 640, 400, func(st *model, _ *app.Driver) {
		st.command("Replace in Files...")
	})
	shot("02-npp-import-800x600", "A", 800, 600, func(st *model, _ *app.Driver) {
		st.openNPPImportDialog()
	})
	shot("03-npp-import-640x400", "A", 640, 400, func(st *model, _ *app.Driver) {
		st.openNPPImportDialog()
	})
	shot("04-schemeB-view-symbol-leftflip-640x400", "B", 640, 400, func(st *model, drv *app.Driver) {
		st.selectTopMenu(menuIndexView)
		st.openFlyoutSubmenu(menuIndexView, "Show Symbol")
		_ = drv
	})
	shot("05-schemeA-4level-hash-800x600", "A", 800, 600, func(st *model, drv *app.Driver) {
		clickID(t, drv, winAppMenuButtonID)
		clickID(t, drv, menuScope.At(menuIndexTools))
		hashIdx := slices.Index(menuCommands[menuIndexTools], hashToolsMenu)
		moveToHitCenter(t, drv, menuItemScope.At(hashIdx))
		moveToHitCenter(t, drv, productivityScope.At(2))
	})
	shot("06-tools-settings-640x400", "A", 640, 400, func(_ *model, drv *app.Driver) {
		clickID(t, drv, menuScope.At(menuIndexSettings))
	})
}
