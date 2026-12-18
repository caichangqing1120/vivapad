package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"vivapad/internal/document"
	"vivapad/internal/searchfiles"
	"vivapad/internal/shortcuts"
)

func TestToolbarCommandCenterAndQuickToggles(t *testing.T) {
	state, driver := startDriver(t)
	state.chineseUI = false
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(driver.Snapshot().Hits, func(h gfx.Hit) bool { return h.ID == toolbarCommandCenterID }) {
		t.Fatal("missing centered Command Center pill at 1280x800")
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("toolbar layout problems at 1280x800: %+v", problems)
	}
	clickID(t, driver, toolbarWrapID)
	if !state.wrap {
		t.Fatal("toolbar wrap toggle did not enable Word Wrap")
	}
	clickID(t, driver, toolbarSplitID)
	if !state.splitEnabled {
		t.Fatal("toolbar split toggle did not enable Split View")
	}
	clickID(t, driver, toolbarCommandCenterID)
	if state.commandPalette == nil || state.commandPalette.mode != shortcuts.QuickSwitcher {
		t.Fatalf("Command Center click did not open Quick Switcher: %+v", state.commandPalette)
	}
}

func TestMenuBarHoverSwitchAndRightAlignedShortcuts(t *testing.T) {
	state, driver := startDriver(t)
	state.chineseUI = false
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, menuScope.At(0))
	if state.menuOpen != 0 {
		t.Fatalf("expected File menu open, got %d", state.menuOpen)
	}
	// Hovering over Edit menu while File is open should switch seamlessly.
	var editBounds gfx.Rect
	for _, h := range driver.Snapshot().Hits {
		if h.ID == menuScope.At(1) {
			editBounds = h.Bounds
			break
		}
	}
	if err := driver.Move(editBounds.X+editBounds.Width/2, editBounds.Y+editBounds.Height/2); err != nil {
		t.Fatal(err)
	}
	if state.menuOpen != 1 {
		t.Fatalf("hovering Edit menu did not switch open menu: got %d", state.menuOpen)
	}
	wantUndo := formatShortcut(state.shortcuts.Binding("Undo"))
	if !slices.ContainsFunc(driver.Snapshot().Texts, func(label gfx.Text) bool {
		return label.Layer > 0 && label.Value == wantUndo
	}) {
		t.Fatalf("Edit menu missing right-aligned shortcut %q", wantUndo)
	}
}

func TestTabsDragReorderAndWheelScroll(t *testing.T) {
	state, driver := startDriver(t)
	first := state.space.Current()
	first.Name = "first.txt"
	second := state.space.NewDocument()
	second.Name = "second.txt"
	third := state.space.NewDocument()
	third.Name = "third.txt"
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}

	var firstBounds, thirdBounds gfx.Rect
	firstID := tabScope.At(state.tabHitIndex(first))
	thirdID := tabScope.At(state.tabHitIndex(third))
	for _, h := range driver.Snapshot().Hits {
		if h.ID == firstID {
			firstBounds = h.Bounds
		} else if h.ID == thirdID {
			thirdBounds = h.Bounds
		}
	}
	if err := driver.Press(firstBounds.X+firstBounds.Width/2, firstBounds.Y+firstBounds.Height/2, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(thirdBounds.X+thirdBounds.Width-8, thirdBounds.Y+thirdBounds.Height/2); err != nil {
		t.Fatal(err)
	}
	if !state.tabDragging {
		t.Fatal("tab dragging did not activate on horizontal move")
	}
	if err := driver.Release(thirdBounds.X+thirdBounds.Width-8, thirdBounds.Y+thirdBounds.Height/2, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if state.space.Documents[0] == first {
		t.Fatalf("dragging first tab did not reorder tabs: %+v", state.space.Documents)
	}

	// Open enough tabs to overflow and verify horizontal wheel scroll changes tabOffset.
	for i := range 8 {
		doc := state.space.NewDocument()
		doc.Name = string(rune('a'+i)) + ".txt"
	}
	state.space.Select(0)
	state.tabOffset = 0
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Scroll(gfx.ScrollEvent{X: 200, Y: state.tabBarTopY() + tabHeight/2, DeltaY: 120}); err != nil {
		t.Fatal(err)
	}
	if state.tabOffset <= 0 {
		t.Fatalf("scrolling tab bar did not advance tabOffset: %d", state.tabOffset)
	}
}

func TestFileResultsResizableAndKeywordHighlight(t *testing.T) {
	state, driver := startDriver(t)
	state.chineseUI = false
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	state.resultQuery = "needle"
	state.resultsOpen = true
	state.replaceFileResults(searchfiles.Result{
		FilesSearched: 1,
		Matches: []searchfiles.Match{
			{Path: "/tmp/demo.go", Line: 12, Column: 8, Preview: "value := needle + 1"},
		},
	})
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	accent := state.palette().accent
	if !slices.ContainsFunc(driver.Snapshot().Texts, func(label gfx.Text) bool {
		return label.Value == "needle" && label.Style.Color == accent && label.Style.Weight == gfx.WeightSemibold
	}) {
		t.Fatal("find results row did not highlight matched keyword")
	}
	var splitter gfx.Rect
	for _, h := range driver.Snapshot().Hits {
		if h.ID == resultsSplitterID {
			splitter = h.Bounds
			break
		}
	}
	if splitter.Width == 0 {
		t.Fatal("missing resultsSplitterID")
	}
	before := state.activeResultPaneHeight(800)
	if err := driver.Press(splitter.X+100, splitter.Y+2, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(splitter.X+100, splitter.Y-90); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(splitter.X+100, splitter.Y-90, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if after := state.activeResultPaneHeight(800); after <= before+40 {
		t.Fatalf("dragging results splitter did not grow height: before=%v after=%v", before, after)
	}
}

func TestLeftDockResizableAndShortcutToggle(t *testing.T) {
	state, driver := startDriver(t)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, editorID)
	if handled, err := driver.ShortcutChord(primary()|gfx.ModifierShift, 'e'); !handled || err != nil {
		t.Fatalf("Primary+Shift+E handled=%t: %v", handled, err)
	}
	if !state.folderVisible {
		t.Fatal("Primary+Shift+E did not open workspace sidebar")
	}
	var splitter gfx.Rect
	for _, h := range driver.Snapshot().Hits {
		if h.ID == leftDockSplitterID {
			splitter = h.Bounds
			break
		}
	}
	if splitter.Width == 0 {
		t.Fatal("missing leftDockSplitterID")
	}
	before := state.folderPanelWidth(1280)
	if err := driver.Press(splitter.X+3, splitter.Y+80, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(splitter.X+90, splitter.Y+80); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(splitter.X+90, splitter.Y+80, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if after := state.folderPanelWidth(1280); after <= before+40 {
		t.Fatalf("dragging left dock splitter did not resize sidebar: before=%v after=%v", before, after)
	}
}

func TestCompareHeaderControlsAndInlineCharDiff(t *testing.T) {
	state, driver := startDriver(t)
	state.chineseUI = false
	left := state.space.Current()
	left.Name = "left.txt"
	left.Editor.Insert("hello alpha world\n")
	right := state.space.NewDocument()
	right.Name = "right.txt"
	right.Editor.Insert("hello bravo world\n")
	state.paneOwner[left], state.paneOwner[right] = 0, 1
	state.toggleSplit()
	state.paneDocs = [2]*document.Document{left, right}
	state.command(compareSplitCommand)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	view := state.activeComparison()
	if view == nil || len(view.marks[0]) < 4 || len(view.marks[0][3].Spans) == 0 {
		t.Fatalf("missing inline char diff highlight spans: %+v", view)
	}
	clickID(t, driver, compareNextID)
	if state.comparison == nil || state.comparison.current != 0 {
		t.Fatalf("compareNextID did not jump to first diff: %+v", state.comparison)
	}
	clickID(t, driver, compareCloseID)
	if state.comparison != nil {
		t.Fatal("compareCloseID did not clear comparison")
	}
}

func TestHexCompactToolbarAndDataInspector(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.bin")
	if err := os.WriteFile(path, []byte{0x41, 0x01, 0x00, 0x00, 0x02, 0x00, 0x00, 0x00}, 0600); err != nil {
		t.Fatal(err)
	}
	state, driver := startDriver(t)
	state.chineseUI = false
	if err := driver.Resize(640, 400); err != nil {
		t.Fatal(err)
	}
	state.openHexViewPath(path)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(driver.Snapshot().Texts, func(label gfx.Text) bool {
		return strings.Contains(label.Value, "u8: 0x41 (65)") && strings.Contains(label.Value, "UTF-8: 'A'")
	}) {
		t.Fatal("Hex view Data Inspector missing live byte decoding")
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("Hex compact layout problems at 640x400: %+v", problems)
	}
}

func TestQuickSwitcherMultimodalLineSymbolAndCommand(t *testing.T) {
	state, driver := startDriver(t)
	state.chineseUI = false
	doc := state.space.Current()
	doc.Name = "main.go"
	state.languages[doc] = ".go"
	doc.Editor.Insert("package main\n\nfunc alphaHelper() {}\n\nfunc betaTarget() {}\n")
	doc.Editor.MoveTo(0, false)
	clickID(t, driver, editorID)

	// :line jump
	pressPaletteShortcut(t, driver, 0)
	if err := driver.Type(":5"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if line, _ := doc.Position(); line != 5 {
		t.Fatalf(":5 did not jump to line 5: got line %d", line)
	}

	// @symbol jump
	pressPaletteShortcut(t, driver, 0)
	if err := driver.Type("@alpha"); err != nil {
		t.Fatal(err)
	}
	if len(state.commandPalette.matches) == 0 || !strings.Contains(state.commandPalette.matches[0].label, "alphaHelper") {
		t.Fatalf("@alpha did not match symbol: %+v", state.commandPalette.matches)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if line, _ := doc.Position(); line != 3 {
		t.Fatalf("@alpha did not jump to line 3: got line %d", line)
	}

	// >command execution
	pressPaletteShortcut(t, driver, 0)
	if err := driver.Type(">split"); err != nil {
		t.Fatal(err)
	}
	var gotMatches []string
	var rawQuery, inputVal string
	if state.commandPalette != nil {
		rawQuery = state.commandPalette.rawQuery
		inputVal = state.commandPalette.input.String()
		for _, m := range state.commandPalette.matches {
			gotMatches = append(gotMatches, m.command+":"+m.label)
		}
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if !state.splitEnabled {
		t.Fatalf(">split in Quick Switcher did not toggle Split View (matches=%v, rawQuery=%q, input=%q, focused=%v, notice=%q)", gotMatches, rawQuery, inputVal, driver.Snapshot().Focused == paletteInputID, state.notice)
	}
}

func TestLargeTailFollowPauseAndResumePill(t *testing.T) {
	threshold := document.LargeFileThreshold
	document.LargeFileThreshold = 128
	t.Cleanup(func() { document.LargeFileThreshold = threshold })
	path := filepath.Join(t.TempDir(), "tail.log")
	if err := os.WriteFile(path, []byte(strings.Repeat("log line entry\n", 120)), 0600); err != nil {
		t.Fatal(err)
	}
	state := newModelWithFiles([]string{path})
	driver, err := app.NewDriver(newConfig(state), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	state.chineseUI = false
	doc := state.space.Current()
	if doc.LargeFile() == nil {
		t.Fatal("test file did not enter large-file mode")
	}
	if err := driver.Resize(900, 600); err != nil {
		t.Fatal(err)
	}
	state.command("Monitoring (tail -f)")
	state.followLargeTail(doc)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Scroll(gfx.ScrollEvent{X: 300, Y: 200, DeltaY: -300}); err != nil {
		t.Fatal(err)
	}
	if !state.monitorPaused[doc] {
		t.Fatal("scrolling up on monitored large file did not pause tail follow")
	}
	if !slices.ContainsFunc(driver.Snapshot().Hits, func(h gfx.Hit) bool { return h.ID == largeFollowResumeID }) {
		t.Fatal("missing Resume Follow pill while paused")
	}
	clickID(t, driver, largeFollowResumeID)
	if state.monitorPaused[doc] {
		t.Fatal("clicking Resume Follow pill did not unpause")
	}
}

func TestContextMenuSmartTimestampAction(t *testing.T) {
	state, driver := startDriver(t)
	state.chineseUI = false
	clickID(t, driver, editorID)
	if err := driver.Type("1700000000"); err != nil {
		t.Fatal(err)
	}
	if err := driver.SelectText(0, 10); err != nil {
		t.Fatal(err)
	}
	rightClickEditor(t, driver, editorID)
	var smartLabel string
	for _, h := range driver.Snapshot().Hits {
		if h.Role == gfx.RoleMenuItem && strings.HasPrefix(h.Label, "Timestamp → ") {
			smartLabel = h.Label
			break
		}
	}
	if smartLabel == "" {
		t.Fatal("context menu missing smart Timestamp conversion item")
	}
	clickContextMenu(t, driver, smartLabel)
	if docText := state.space.Current().Editor.String(); docText == "1700000000" {
		t.Fatal("smart Timestamp menu action did not convert selection")
	}
}

func TestMenuIconsRenderAcrossMenusAndContextMenu(t *testing.T) {
	for _, cmd := range []string{"New", "Save", "Find...", "Split View", "Preferences...", formatDocumentCommand, "Record Macro", "Run...", "Sort By", aboutHelpCommand} {
		icon, ok := menuCommandIcon(cmd)
		if !ok || len(icon.Commands) == 0 {
			t.Fatalf("missing vector menu icon for %q", cmd)
		}
	}

	state, driver := startDriver(t)
	state.chineseUI = false
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	for _, menuIndex := range []int{0, 3, 9, 11} {
		clickID(t, driver, menuScope.At(menuIndex))
		if state.menuOpen != menuIndex {
			t.Fatalf("expected menu %d open, got %d", menuIndex, state.menuOpen)
		}
		if !slices.ContainsFunc(driver.Snapshot().Primitives, func(p app.Primitive) bool { return p.Layer >= 8 }) {
			t.Fatalf("menu %d did not paint elevated primitives on layer >= 8", menuIndex)
		}
		if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
			t.Fatalf("menu %d layout problems with icons: %+v", menuIndex, problems)
		}
		if err := driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
	}

	clickID(t, driver, editorID)
	rightClickEditor(t, driver, editorID)
	if !slices.ContainsFunc(driver.Snapshot().Primitives, func(p app.Primitive) bool { return p.Layer >= 6 }) {
		t.Fatal("editor context menu did not paint primitives on layer >= 6")
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("editor context menu layout problems with icons: %+v", problems)
	}
}

func TestChineseSubmenusAndEntrypointDiscoverability(t *testing.T) {
	state, driver := startDriver(t)
	state.chineseUI = true
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}

	// 1. Edit -> Read-Only on Current Document renders Chinese label in Chinese UI mode.
	clickID(t, driver, menuScope.At(1))
	revealEditMenuItem(t, driver, slices.Index(menuCommands[1], readOnlyCurrentCommand))
	if !slices.ContainsFunc(driver.Snapshot().Texts, func(label gfx.Text) bool { return strings.Contains(label.Value, "当前文档只读") }) {
		t.Fatal("Read-Only menu item did not render Chinese label")
	}
	if slices.ContainsFunc(driver.Snapshot().Texts, func(label gfx.Text) bool {
		return strings.Contains(label.Value, "Read-Only on Current Document") || strings.Contains(label.Value, "Read-Only in Notepad++")
	}) {
		t.Fatal("Read-Only menu item leaked raw English label in Chinese mode")
	}
	clickID(t, driver, menuScope.At(1))

	// 2. View menu renders Chinese labels in Chinese UI mode.
	clickID(t, driver, menuScope.At(3))
	if !slices.ContainsFunc(driver.Snapshot().Texts, func(label gfx.Text) bool { return strings.Contains(label.Value, "显示行号") }) {
		t.Fatal("View menu did not render Chinese label")
	}
	if slices.ContainsFunc(driver.Snapshot().Texts, func(label gfx.Text) bool { return label.Value == "Show Line Numbers" }) {
		t.Fatal("View menu leaked raw English label in Chinese mode")
	}
	clickID(t, driver, menuScope.At(3))

	// 3. Preferences > Shortcuts integrates the Shortcut Mapper & Keymap Preset switcher directly.
	state.command("Preferences...")
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, preferencesShortcutsID)
	if state.preferencesPage != preferencesShortcutsPage || state.prefMapper == nil {
		t.Fatalf("Preferences Shortcuts page did not initialize embedded mapper: page=%d mapper=%v", state.preferencesPage, state.prefMapper != nil)
	}
	clickID(t, driver, preferencesCloseID)

	// 4. Large file shows statusLargeEditID pill in status bar and clicking opens overlay confirmation.
	threshold := document.LargeFileThreshold
	document.LargeFileThreshold = 128
	t.Cleanup(func() { document.LargeFileThreshold = threshold })
	path := filepath.Join(t.TempDir(), "large-status.log")
	if err := os.WriteFile(path, []byte(strings.Repeat("log line\n", 40)), 0600); err != nil {
		t.Fatal(err)
	}
	largeState := newModelWithFiles([]string{path})
	largeDriver, err := app.NewDriver(newConfig(largeState), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(largeDriver.Close)
	largeState.chineseUI = true
	if err := largeDriver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	doc := largeState.space.Current()
	deadline := false
	for range 20 {
		if doc.LargeProgress().Done {
			deadline = true
			break
		}
		if err := largeDriver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	if !deadline {
		t.Fatal("large file index did not complete")
	}
	if !slices.ContainsFunc(largeDriver.Snapshot().Hits, func(h gfx.Hit) bool { return h.ID == statusLargeEditID }) {
		t.Fatal("missing statusLargeEditID pill in large file status bar")
	}
	clickID(t, largeDriver, statusLargeEditID)
	if largeState.overlayEnableDoc != doc {
		t.Fatalf("clicking statusLargeEditID did not open large edit confirm dialog: overlayEnableDoc=%v", largeState.overlayEnableDoc)
	}
}
