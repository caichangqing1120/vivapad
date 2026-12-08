package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"vivapad/internal/hashops"
	"vivapad/internal/preferences"
	"vivapad/internal/recent"
)

func mustHitBounds(t *testing.T, driver *app.Driver, id gfx.ID) gfx.Rect {
	t.Helper()
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == id {
			return hit.Bounds
		}
	}
	t.Fatalf("missing hit %v in snapshot", id)
	return gfx.Rect{}
}

func moveToHitCenter(t *testing.T, driver *app.Driver, id gfx.ID) gfx.Point {
	t.Helper()
	b := mustHitBounds(t, driver, id)
	pt := gfx.Point{X: b.X + b.Width/2, Y: b.Y + b.Height/2}
	if err := driver.Move(pt.X, pt.Y); err != nil {
		t.Fatal(err)
	}
	return pt
}

// pressAndReleaseMenuKey simulates a full physical key press (KeyDown + KeyUp)
// and explicitly delivers the Release=true event through OnKey when the focused
// non-terminal control does not request raw driver key releases.
func pressAndReleaseMenuKey(t *testing.T, state *model, driver *app.Driver, key gfx.Key) {
	t.Helper()
	heldTarget := driver.Snapshot().Focused
	wantsRawReleases := driver.HoldsKeys()
	if err := driver.KeyDown(key, ""); err != nil {
		t.Fatal(err)
	}
	if err := driver.KeyUp(key, ""); err != nil {
		t.Fatal(err)
	}
	if !wantsRawReleases {
		res := state.handleKey(gfx.KeyEvent{
			Key:     key,
			Target:  heldTarget,
			Release: true,
		})
		if res.Repaint {
			state.invalidator.Invalidate()
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSubmenuHoverAutoExpandAndToolsFlyouts(t *testing.T) {
	state := newModel()
	session, err := headless.Open(newConfig(state), nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if err := session.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	driver := session.Driver()

	// 1. Open Edit menu -> hovering "Convert Case" auto-expands flyout without clicking.
	clickID(t, driver, menuScope.At(menuIndexEdit))
	caseIdx := slices.Index(menuCommands[menuIndexEdit], "Convert Case")
	if caseIdx < 0 {
		t.Fatal("Edit menu missing Convert Case")
	}
	moveToHitCenter(t, driver, menuItemScope.At(caseIdx))
	if !state.caseMenuOpen || state.menuOpen != menuIndexEdit {
		t.Fatalf("hovering Convert Case did not auto-open flyout: menuOpen=%d caseMenuOpen=%t", state.menuOpen, state.caseMenuOpen)
	}
	_ = mustHitBounds(t, driver, caseScope.At(0))
	if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
		t.Fatalf("Edit -> Convert Case hover layout problems: %+v", problems)
	}

	// 2. Open Tools menu -> hover JSON / XML, Hash (+ SHA-256 Level-2), and Extensions & Ecosystem.
	clickID(t, driver, menuScope.At(menuIndexTools))
	jsonIdx := slices.Index(menuCommands[menuIndexTools], structuredToolsMenu)
	hashIdx := slices.Index(menuCommands[menuIndexTools], hashToolsMenu)
	ecoIdx := slices.Index(menuCommands[menuIndexTools], ecosystemSubmenuCommand)
	if jsonIdx < 0 || hashIdx < 0 || ecoIdx < 0 {
		t.Fatalf("Tools missing submenu entries: json=%d hash=%d eco=%d", jsonIdx, hashIdx, ecoIdx)
	}

	moveToHitCenter(t, driver, menuItemScope.At(jsonIdx))
	if state.menuOpen != menuIndexTools || state.productivityMenu != structuredToolsMenu {
		t.Fatalf("hovering JSON / XML did not open flyout: menuOpen=%d prod=%q", state.menuOpen, state.productivityMenu)
	}
	_ = mustHitBounds(t, driver, productivityScope.At(0))
	if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
		t.Fatalf("Tools -> JSON / XML layout problems: %+v", problems)
	}

	// Move straight down inside Tools to Hash -> switches flyout to Hash (4 algorithms).
	moveToHitCenter(t, driver, menuItemScope.At(hashIdx))
	if state.menuOpen != menuIndexTools || state.productivityMenu != hashToolsMenu {
		t.Fatalf("hovering Hash did not switch to Hash flyout: menuOpen=%d prod=%q", state.menuOpen, state.productivityMenu)
	}
	for i := range hashAlgorithmCommands {
		_ = mustHitBounds(t, driver, productivityScope.At(i))
	}
	if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
		t.Fatalf("Tools -> Hash flyout layout problems: %+v", problems)
	}

	// Move right into Hash flyout onto SHA-256 -> auto-expands Level-2 Generate... flyout.
	moveToHitCenter(t, driver, productivityScope.At(2))
	if !state.hashMenuOpen || state.hashAlgorithm != hashops.SHA256 || state.menuOpen != menuIndexTools {
		t.Fatalf("hovering SHA-256 did not auto-open Level-2 hash actions: open=%t alg=%v", state.hashMenuOpen, state.hashAlgorithm)
	}
	_ = mustHitBounds(t, driver, hashScope.At(0))
	if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
		t.Fatalf("Tools -> Hash -> SHA-256 layout problems: %+v", problems)
	}

	// Move back onto Tools -> Extensions & Ecosystem -> closes Hash and opens Extensions & Ecosystem flyout.
	moveToHitCenter(t, driver, menuItemScope.At(ecoIdx))
	if state.menuOpen != menuIndexTools || state.productivityMenu != ecosystemSubmenuCommand || state.hashMenuOpen {
		t.Fatalf("hovering Extensions & Ecosystem did not switch cleanly: menuOpen=%d prod=%q hashOpen=%t", state.menuOpen, state.productivityMenu, state.hashMenuOpen)
	}
	for i := range ecosystemCommands {
		_ = mustHitBounds(t, driver, productivityScope.At(i))
	}
	if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
		t.Fatalf("Tools -> Extensions & Ecosystem layout problems: %+v", problems)
	}

	// Dismiss before compact viewport check (640x480) where flyouts flip left when needed.
	if err := driver.Click(900, 500); err != nil {
		t.Fatal(err)
	}
	if err := session.Resize(640, 480); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, menuScope.At(menuIndexTools))
	moveToHitCenter(t, driver, menuItemScope.At(ecoIdx))
	if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
		t.Fatalf("640x480 Extensions & Ecosystem flyout layout problems: %+v", problems)
	}
}

func TestSubmenuSiblingOrdinaryRowClickNeverLocked(t *testing.T) {
	state, driver := startDriver(t)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	doc := state.space.Current()
	doc.Editor.Insert("line one\nline two")
	doc.Editor.MoveTo(0, false)

	// 1. Edit menu: expand Convert Case, then move directly to an ordinary item below ("Select All" / "Character Panel") and click.
	clickID(t, driver, menuScope.At(menuIndexEdit))
	caseIdx := slices.Index(menuCommands[menuIndexEdit], "Convert Case")
	charIdx := slices.Index(menuCommands[menuIndexEdit], characterPanelCommand)
	moveToHitCenter(t, driver, menuItemScope.At(caseIdx))
	if !state.caseMenuOpen {
		t.Fatal("Convert Case flyout did not open")
	}

	// Move straight down to Character Panel (an ordinary action item below Convert Case).
	charPt := moveToHitCenter(t, driver, menuItemScope.At(charIdx))
	if state.caseMenuOpen {
		t.Fatal("moving to ordinary sibling row below Convert Case did not auto-close Convert Case flyout")
	}
	if err := driver.Click(charPt.X, charPt.Y); err != nil {
		t.Fatal(err)
	}
	if !state.characterVisible || state.menuOpen != -1 {
		t.Fatalf("clicking ordinary sibling row below open submenu failed: characterVisible=%t menuOpen=%d", state.characterVisible, state.menuOpen)
	}

	// 2. Tools menu: expand JSON / XML (7-row tall flyout), then move straight down to "Filter Lines..."
	// (whose Y lies within the vertical span of the open JSON / XML panel!) and click.
	clickID(t, driver, menuScope.At(menuIndexTools))
	jsonIdx := slices.Index(menuCommands[menuIndexTools], structuredToolsMenu)
	filterIdx := slices.Index(menuCommands[menuIndexTools], filterLinesCommand)
	moveToHitCenter(t, driver, menuItemScope.At(jsonIdx))
	if state.productivityMenu != structuredToolsMenu {
		t.Fatal("JSON / XML flyout did not open")
	}
	filterPt := moveToHitCenter(t, driver, menuItemScope.At(filterIdx))
	if state.productivityMenu != "" {
		t.Fatalf("moving vertically down to Filter Lines... kept productivityMenu=%q open", state.productivityMenu)
	}
	if err := driver.Click(filterPt.X, filterPt.Y); err != nil {
		t.Fatal(err)
	}
	if state.logFilter == nil || !state.logFilter.open || state.menuOpen != -1 {
		t.Fatalf("clicking Filter Lines... below JSON / XML failed: logFilter=%+v menuOpen=%d", state.logFilter, state.menuOpen)
	}
}

func TestSubmenuOutsideAndTitlebarSingleClickDismiss(t *testing.T) {
	state, driver := startDriver(t)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}

	// 1. Submenu open -> single click on editor blank area dismisses both parent menu and submenu.
	clickID(t, driver, menuScope.At(menuIndexEdit))
	moveToHitCenter(t, driver, menuItemScope.At(slices.Index(menuCommands[menuIndexEdit], "Convert Case")))
	if !state.caseMenuOpen || state.menuOpen != menuIndexEdit {
		t.Fatal("expected Edit -> Convert Case open")
	}
	if err := driver.Click(860, 460); err != nil {
		t.Fatal(err)
	}
	if state.menuOpen != -1 || state.caseMenuOpen {
		t.Fatalf("outside editor click did not cleanly close menu & submenu: menuOpen=%d caseOpen=%t", state.menuOpen, state.caseMenuOpen)
	}

	// 2. 2-level submenu open (Tools -> Hash -> SHA-256) -> single click on empty top menu bar strip dismisses all.
	clickID(t, driver, menuScope.At(menuIndexTools))
	moveToHitCenter(t, driver, menuItemScope.At(slices.Index(menuCommands[menuIndexTools], hashToolsMenu)))
	moveToHitCenter(t, driver, productivityScope.At(2))
	if state.menuOpen != menuIndexTools || state.productivityMenu != hashToolsMenu || !state.hashMenuOpen {
		t.Fatal("expected Tools -> Hash -> SHA-256 open")
	}
	if err := driver.Click(900, 12); err != nil {
		t.Fatal(err)
	}
	if state.menuOpen != -1 || state.productivityMenu != "" || state.hashMenuOpen {
		t.Fatalf("empty menu bar strip click did not close menus: menuOpen=%d prod=%q hash=%t", state.menuOpen, state.productivityMenu, state.hashMenuOpen)
	}

	// 3. Submenu open -> clicking the active top-level menu title button again dismisses all in one click.
	clickID(t, driver, menuScope.At(menuIndexTools))
	moveToHitCenter(t, driver, menuItemScope.At(slices.Index(menuCommands[menuIndexTools], structuredToolsMenu)))
	if state.menuOpen != menuIndexTools || state.productivityMenu != structuredToolsMenu {
		t.Fatal("expected Tools -> JSON / XML open")
	}
	clickID(t, driver, menuScope.At(menuIndexTools))
	if state.menuOpen != -1 || state.productivityMenu != "" {
		t.Fatalf("re-clicking Tools menu button did not close menu & submenu: menuOpen=%d prod=%q", state.menuOpen, state.productivityMenu)
	}
}

func TestSubmenuDiagonalCorridorGlideAndClick(t *testing.T) {
	state, driver := startDriver(t)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	doc := state.space.Current()
	doc.Editor.Insert(`{"z":1,"a":2}`)
	doc.Editor.SetSelection(text.Range{Start: 0, End: doc.Editor.RuneCount()})

	clickID(t, driver, menuScope.At(menuIndexTools))
	jsonIdx := slices.Index(menuCommands[menuIndexTools], structuredToolsMenu)
	startPt := moveToHitCenter(t, driver, menuItemScope.At(jsonIdx))
	if state.productivityMenu != structuredToolsMenu {
		t.Fatal("JSON / XML flyout did not open")
	}

	items := productivityCommands(structuredToolsMenu)
	sortKeyIdx := slices.Index(items, "Sort JSON Keys")
	if sortKeyIdx <= 0 {
		t.Fatalf("unexpected Sort JSON Keys index %d in %v", sortKeyIdx, items)
	}
	triggerRect := mustHitBounds(t, driver, menuItemScope.At(jsonIdx))
	targetItemRect := mustHitBounds(t, driver, productivityScope.At(sortKeyIdx))
	geo := state.menuHoverGeo()
	subPanelRect := geo.subPanelRect
	if subPanelRect.Width <= 0 {
		t.Fatal("expected recorded subPanelRect for JSON / XML flyout")
	}

	endPt := gfx.Point{X: targetItemRect.X + targetItemRect.Width/2, Y: targetItemRect.Y + targetItemRect.Height/2}
	crossedSiblingRow := false
	const steps = 6
	for step := 1; step < steps; step++ {
		frac := float32(step) / float32(steps)
		wp := gfx.Point{
			X: startPt.X + frac*(endPt.X-startPt.X),
			Y: startPt.Y + frac*(endPt.Y-startPt.Y),
		}
		if !components.SubmenuSafe(triggerRect, subPanelRect, wp) {
			t.Fatalf("diagonal waypoint %d (%+v) unexpectedly outside components.SubmenuSafe", step, wp)
		}
		if hitID, ok := driver.HitTest(wp.X, wp.Y); ok && hitID.Scope() == menuItemScope && hitID != menuItemScope.At(jsonIdx) {
			crossedSiblingRow = true
		}
		if err := driver.Move(wp.X, wp.Y); err != nil {
			t.Fatal(err)
		}
		if state.menuOpen != menuIndexTools || state.productivityMenu != structuredToolsMenu {
			t.Fatalf("diagonal glide step %d (%+v) prematurely closed/switched JSON / XML submenu: menuOpen=%d prod=%q",
				step, wp, state.menuOpen, state.productivityMenu)
		}
	}
	if !crossedSiblingRow {
		t.Fatal("diagonal trajectory test setup did not cross any sibling row in Tools")
	}

	if err := driver.Click(endPt.X, endPt.Y); err != nil {
		t.Fatal(err)
	}
	got := doc.Editor.String()
	if state.menuOpen != -1 || !strings.Contains(got, `"a": 2`) || strings.Index(got, `"a"`) > strings.Index(got, `"z"`) {
		t.Fatalf("clicking Sort JSON Keys after diagonal glide failed: menuOpen=%d text=%q", state.menuOpen, got)
	}
}

func TestSubmenuKeyUpDoubleTriggerAndLayeredEscape(t *testing.T) {
	root := t.TempDir()
	sampleA := filepath.Join(root, "alpha.txt")
	sampleB := filepath.Join(root, "beta.txt")
	for _, p := range []string{sampleA, sampleB} {
		if err := os.WriteFile(p, []byte("hello"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	state, driver := startDriver(t)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	state.recentEntries = []recent.Entry{{Path: sampleA}, {Path: sampleB}}
	doc := state.space.Current()
	doc.Editor.Insert(`{"b":1,"a":2}`)
	doc.Editor.SetSelection(text.Range{Start: 0, End: doc.Editor.RuneCount()})
	beforeText := doc.Editor.String()

	// 1. Layered Escape (KeyDown + KeyUp) on Edit -> Convert Case:
	// 1st Escape closes only Convert Case and focuses Convert Case trigger row; 2nd Escape closes Edit menu.
	clickID(t, driver, menuScope.At(menuIndexEdit))
	caseIdx := slices.Index(menuCommands[menuIndexEdit], "Convert Case")
	caseParentID := menuItemScope.At(caseIdx)
	moveToHitCenter(t, driver, caseParentID)
	if !state.caseMenuOpen {
		t.Fatal("Convert Case did not open on hover")
	}
	pressAndReleaseMenuKey(t, state, driver, gfx.KeyEscape)
	if state.caseMenuOpen || state.menuOpen != menuIndexEdit || driver.Snapshot().Focused != caseParentID {
		t.Fatalf("1st Escape (KeyDown+KeyUp) should close only submenu and focus parent: menuOpen=%d caseOpen=%t focus=%v want=%v",
			state.menuOpen, state.caseMenuOpen, driver.Snapshot().Focused, caseParentID)
	}
	pressAndReleaseMenuKey(t, state, driver, gfx.KeyEscape)
	if state.menuOpen != -1 {
		t.Fatalf("2nd Escape (KeyDown+KeyUp) did not close parent Edit menu: menuOpen=%d", state.menuOpen)
	}

	// 2. Tools -> JSON / XML: Enter (KeyDown + KeyUp) on parent opens submenu and focuses row 0 WITHOUT executing row 0 on KeyUp;
	// Down (KeyDown + KeyUp) moves exactly 1 row (0 -> 1, not 0 -> 2); Escape (KeyDown + KeyUp) closes only submenu.
	clickID(t, driver, menuScope.At(menuIndexTools))
	jsonParentID := menuItemScope.At(slices.Index(menuCommands[menuIndexTools], structuredToolsMenu))
	state.handleKey(gfx.KeyEvent{Key: gfx.KeyEnter, Target: jsonParentID})
	state.handleKey(gfx.KeyEvent{Key: gfx.KeyEnter, Target: productivityScope.At(0), Release: true})
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.menuOpen != menuIndexTools || state.productivityMenu != structuredToolsMenu || doc.Editor.String() != beforeText {
		t.Fatalf("Enter KeyDown+KeyUp on JSON / XML parent accidentally executed submenu row 0: menuOpen=%d prod=%q text=%q",
			state.menuOpen, state.productivityMenu, doc.Editor.String())
	}

	// Focus productivityScope.At(0) via keyboard Right on parent and test Down/Up/Escape with full KeyDown+KeyUp pairs.
	state.productivityMenu = ""
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	// Focus jsonParentID by pressing Tab until reached or clicking and closing flyout once.
	moveToHitCenter(t, driver, jsonParentID)
	pressAndReleaseMenuKey(t, state, driver, gfx.KeyEscape)
	if driver.Snapshot().Focused != jsonParentID {
		t.Fatalf("expected focus on jsonParentID %v, got %v", jsonParentID, driver.Snapshot().Focused)
	}
	pressAndReleaseMenuKey(t, state, driver, gfx.KeyEnter)
	if state.productivityMenu != structuredToolsMenu || driver.Snapshot().Focused != productivityScope.At(0) || doc.Editor.String() != beforeText {
		t.Fatalf("Enter KeyDown+KeyUp from focused parent failed: prod=%q focus=%v text=%q",
			state.productivityMenu, driver.Snapshot().Focused, doc.Editor.String())
	}
	pressAndReleaseMenuKey(t, state, driver, gfx.KeyDown)
	if driver.Snapshot().Focused != productivityScope.At(1) {
		t.Fatalf("Down KeyDown+KeyUp jumped to %v, want exact single step %v", driver.Snapshot().Focused, productivityScope.At(1))
	}
	pressAndReleaseMenuKey(t, state, driver, gfx.KeyUp)
	if driver.Snapshot().Focused != productivityScope.At(0) {
		t.Fatalf("Up KeyDown+KeyUp moved to %v, want %v", driver.Snapshot().Focused, productivityScope.At(0))
	}
	pressAndReleaseMenuKey(t, state, driver, gfx.KeyLeft)
	if state.productivityMenu != "" || state.menuOpen != menuIndexTools || driver.Snapshot().Focused != jsonParentID {
		t.Fatalf("Left KeyDown+KeyUp did not stay in Tools on parent row: menuOpen=%d prod=%q focus=%v",
			state.menuOpen, state.productivityMenu, driver.Snapshot().Focused)
	}
	pressAndReleaseMenuKey(t, state, driver, gfx.KeyEscape)
	if state.menuOpen != -1 {
		t.Fatalf("Escape did not close Tools menu: menuOpen=%d", state.menuOpen)
	}

	// 3. Bookmark, Change History, and Recent Files submenus: verify KeyDown+KeyUp single-step navigation and single-layer Escape.
	// 3a. Search -> Bookmark
	clickID(t, driver, menuScope.At(menuIndexSearch))
	bmParentID := menuItemScope.At(slices.Index(menuCommands[menuIndexSearch], "Bookmark"))
	moveToHitCenter(t, driver, bmParentID)
	pressAndReleaseMenuKey(t, state, driver, gfx.KeyEscape)
	pressAndReleaseMenuKey(t, state, driver, gfx.KeyEnter)
	if !state.bookmarkMenuOpen || driver.Snapshot().Focused != bookmarkScope.At(0) || len(state.bookmarkLines(doc)) != 0 {
		t.Fatalf("Bookmark Enter KeyDown+KeyUp failed: open=%t focus=%v marks=%v",
			state.bookmarkMenuOpen, driver.Snapshot().Focused, state.bookmarkLines(doc))
	}
	pressAndReleaseMenuKey(t, state, driver, gfx.KeyDown)
	if driver.Snapshot().Focused != bookmarkScope.At(1) {
		t.Fatalf("Bookmark Down KeyDown+KeyUp focused %v, want %v", driver.Snapshot().Focused, bookmarkScope.At(1))
	}
	pressAndReleaseMenuKey(t, state, driver, gfx.KeyEscape)
	if state.bookmarkMenuOpen || state.menuOpen != menuIndexSearch || driver.Snapshot().Focused != bmParentID {
		t.Fatalf("Bookmark Escape KeyDown+KeyUp did not return to Search parent: menuOpen=%d bmOpen=%t focus=%v",
			state.menuOpen, state.bookmarkMenuOpen, driver.Snapshot().Focused)
	}

	// 3b. Search -> Change History
	chParentID := menuItemScope.At(slices.Index(menuCommands[menuIndexSearch], "Change History"))
	moveToHitCenter(t, driver, chParentID)
	pressAndReleaseMenuKey(t, state, driver, gfx.KeyEscape)
	pressAndReleaseMenuKey(t, state, driver, gfx.KeyRight)
	if !state.changeHistoryMenuOpen || driver.Snapshot().Focused != changeHistoryScope.At(0) {
		t.Fatalf("Change History Right KeyDown+KeyUp failed: open=%t focus=%v", state.changeHistoryMenuOpen, driver.Snapshot().Focused)
	}
	pressAndReleaseMenuKey(t, state, driver, gfx.KeyDown)
	if driver.Snapshot().Focused != changeHistoryScope.At(1) {
		t.Fatalf("Change History Down KeyDown+KeyUp focused %v, want %v", driver.Snapshot().Focused, changeHistoryScope.At(1))
	}
	pressAndReleaseMenuKey(t, state, driver, gfx.KeyEscape)
	if state.changeHistoryMenuOpen || state.menuOpen != menuIndexSearch || driver.Snapshot().Focused != chParentID {
		t.Fatalf("Change History Escape KeyDown+KeyUp failed: menuOpen=%d chOpen=%t focus=%v",
			state.menuOpen, state.changeHistoryMenuOpen, driver.Snapshot().Focused)
	}
	pressAndReleaseMenuKey(t, state, driver, gfx.KeyEscape)

	// 3c. File -> Recent Files
	clickID(t, driver, menuScope.At(menuIndexFile))
	recParentID := menuItemScope.At(slices.Index(menuCommands[menuIndexFile], recentFilesCommand))
	moveToHitCenter(t, driver, recParentID)
	pressAndReleaseMenuKey(t, state, driver, gfx.KeyEscape)
	pressAndReleaseMenuKey(t, state, driver, gfx.KeyEnter)
	if !state.recentOpen || driver.Snapshot().Focused != recentScope.At(0) || state.space.Current() != doc {
		t.Fatalf("Recent Files Enter KeyDown+KeyUp accidentally opened file: open=%t focus=%v cur=%q",
			state.recentOpen, driver.Snapshot().Focused, state.space.Current().Path)
	}
	pressAndReleaseMenuKey(t, state, driver, gfx.KeyDown)
	if driver.Snapshot().Focused != recentScope.At(1) {
		t.Fatalf("Recent Files Down KeyDown+KeyUp focused %v, want %v", driver.Snapshot().Focused, recentScope.At(1))
	}
	pressAndReleaseMenuKey(t, state, driver, gfx.KeyEscape)
	if state.recentOpen || state.menuOpen != menuIndexFile || driver.Snapshot().Focused != recParentID {
		t.Fatalf("Recent Files Escape KeyDown+KeyUp failed: menuOpen=%d recentOpen=%t focus=%v",
			state.menuOpen, state.recentOpen, driver.Snapshot().Focused)
	}
	pressAndReleaseMenuKey(t, state, driver, gfx.KeyEscape)
	if state.menuOpen != -1 {
		t.Fatalf("2nd Escape did not close File menu: menuOpen=%d", state.menuOpen)
	}
}

func TestSubmenuTwoLevelEscapeOverFindBarAndModelessPanels(t *testing.T) {
	state, driver := startDriver(t)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	doc := state.space.Current()
	doc.Editor.Insert("alpha\nbeta\ngamma\n")

	// 1. Bottom Find bar open + Tools -> Hash -> SHA-256 (2-level flyout) open:
	// 4 consecutive full Escape presses (KeyDown + KeyUp) must close strictly 1 layer each:
	//   1st Escape -> closes SHA-256 only (Hash, Tools, Find bar remain open)
	//   2nd Escape -> closes Hash only (Tools, Find bar remain open)
	//   3rd Escape -> closes Tools only (Find bar remains open, focus returns to editorID)
	//   4th Escape -> closes Find bar
	state.command("Find...")
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !state.searchOpen {
		t.Fatal("expected bottom Find bar open")
	}

	hashParentIdx := slices.Index(menuCommands[menuIndexTools], hashToolsMenu)
	if hashParentIdx < 0 {
		t.Fatal("Tools menu missing Hash entry")
	}
	hashParentID := menuItemScope.At(hashParentIdx)

	clickID(t, driver, menuScope.At(menuIndexTools))
	moveToHitCenter(t, driver, hashParentID)
	moveToHitCenter(t, driver, productivityScope.At(2)) // SHA-256
	if state.menuOpen != menuIndexTools || state.productivityMenu != hashToolsMenu || !state.hashMenuOpen || !state.searchOpen {
		t.Fatalf("precondition failed: menu=%d prod=%q hashOpen=%t searchOpen=%t",
			state.menuOpen, state.productivityMenu, state.hashMenuOpen, state.searchOpen)
	}

	// 1st Escape (KeyDown + KeyUp): close SHA-256 only.
	pressAndReleaseMenuKey(t, state, driver, gfx.KeyEscape)
	if state.hashMenuOpen || state.productivityMenu != hashToolsMenu || state.menuOpen != menuIndexTools || !state.searchOpen {
		t.Fatalf("after 1st Escape: hashOpen=%t prod=%q menu=%d searchOpen=%t (want false, %q, %d, true)",
			state.hashMenuOpen, state.productivityMenu, state.menuOpen, state.searchOpen, hashToolsMenu, menuIndexTools)
	}
	if got := driver.Snapshot().Focused; got != productivityScope.At(2) {
		t.Fatalf("after 1st Escape focus = %v, want SHA-256 row %v", got, productivityScope.At(2))
	}

	// 2nd Escape (KeyDown + KeyUp): close Hash only.
	pressAndReleaseMenuKey(t, state, driver, gfx.KeyEscape)
	if state.hashMenuOpen || state.productivityMenu != "" || state.menuOpen != menuIndexTools || !state.searchOpen {
		t.Fatalf("after 2nd Escape: hashOpen=%t prod=%q menu=%d searchOpen=%t (want false, \"\", %d, true)",
			state.hashMenuOpen, state.productivityMenu, state.menuOpen, state.searchOpen, menuIndexTools)
	}
	if got := driver.Snapshot().Focused; got != hashParentID {
		t.Fatalf("after 2nd Escape focus = %v, want Hash parent row %v", got, hashParentID)
	}

	// 3rd Escape (KeyDown + KeyUp): close Tools only; bottom Find bar MUST stay open and focus returns to editorID.
	pressAndReleaseMenuKey(t, state, driver, gfx.KeyEscape)
	if state.menuOpen != -1 || state.productivityMenu != "" || state.hashMenuOpen || !state.searchOpen {
		t.Fatalf("after 3rd Escape: menu=%d prod=%q hashOpen=%t searchOpen=%t (want -1, \"\", false, true)",
			state.menuOpen, state.productivityMenu, state.hashMenuOpen, state.searchOpen)
	}
	if got := driver.Snapshot().Focused; got != editorID {
		t.Fatalf("after 3rd Escape focus = %v, want editorID %v", got, editorID)
	}

	// 4th Escape (KeyDown + KeyUp): close bottom Find bar.
	pressAndReleaseMenuKey(t, state, driver, gfx.KeyEscape)
	if state.searchOpen {
		t.Fatal("after 4th Escape: expected bottom Find bar to close")
	}

	// 2. Modeless Find Characters in Range (focused on byteRangeStartID / byteRangeFindID) + 2-level menu open:
	// Escape must NOT fall through to SetEscapeTarget(menuDismissID) or be swallowed by byteRangeOpen.
	for _, focusTarget := range []gfx.ID{byteRangeStartID, byteRangeFindID} {
		state.command("Find characters in range...")
		state.byteRangeMode = 2
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		clickID(t, driver, focusTarget)

		// Open Tools -> Hash -> SHA-256 while focus remains on the modeless byte-range control.
		state.selectTopMenu(menuIndexTools)
		state.openFlyoutSubmenu(menuIndexTools, hashToolsMenu)
		state.hashAlgorithm = hashops.SHA256
		state.hashMenuIndex = 2
		state.hashMenuOpen = true
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}

		sendFullKeyPair(t, state, driver, gfx.KeyEscape, 0)
		if state.hashMenuOpen || state.productivityMenu != hashToolsMenu || state.menuOpen != menuIndexTools || !state.byteRangeOpen {
			t.Fatalf("byteRange(%v) 1st Escape jumped layers: hash=%t prod=%q menu=%d byteRange=%t",
				focusTarget, state.hashMenuOpen, state.productivityMenu, state.menuOpen, state.byteRangeOpen)
		}
		sendFullKeyPair(t, state, driver, gfx.KeyEscape, 0)
		if state.productivityMenu != "" || state.menuOpen != menuIndexTools || !state.byteRangeOpen {
			t.Fatalf("byteRange(%v) 2nd Escape failed: prod=%q menu=%d byteRange=%t",
				focusTarget, state.productivityMenu, state.menuOpen, state.byteRangeOpen)
		}
		sendFullKeyPair(t, state, driver, gfx.KeyEscape, 0)
		if state.menuOpen != -1 || !state.byteRangeOpen {
			t.Fatalf("byteRange(%v) 3rd Escape failed: menu=%d byteRange=%t",
				focusTarget, state.menuOpen, state.byteRangeOpen)
		}
		sendFullKeyPair(t, state, driver, gfx.KeyEscape, 0)
		if state.byteRangeOpen {
			t.Fatalf("byteRange(%v) 4th Escape did not close byteRange dialog", focusTarget)
		}
	}
}

func TestCaptureSubmenuInteractionScreenshotsWhenRequested(t *testing.T) {
	dir := os.Getenv("VIVAPAD_SUBMENU_SHOTS")
	if dir == "" {
		t.Skip("set VIVAPAD_SUBMENU_SHOTS to render submenu visual audit screenshots")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	render := func(name string, theme preferences.Theme, chinese bool, setup func(*model, *app.Driver)) {
		t.Helper()
		state := newModel()
		state.themeChoice = theme
		state.chineseUI = chinese
		state.space.Current().Editor.Insert("package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println(\"VivaPad Submenu UX Audit\")\n}\n")
		state.languages[state.space.Current()] = "go"
		state.configureCode(state.space.Current())

		session, err := headless.Open(newConfig(state), nil, headless.Options{})
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		if err := session.Resize(1280, 800); err != nil {
			t.Fatal(err)
		}
		setup(state, session.Driver())
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			t.Fatalf("%s layout problems: %+v", name, problems)
		}
		if err := session.Screenshot(filepath.Join(dir, name+".png")); err != nil {
			t.Fatal(err)
		}
	}

	render("01-tools-hash-flyout-dark-zh", preferences.ModernDark, true, func(_ *model, d *app.Driver) {
		clickID(t, d, menuScope.At(menuIndexTools))
		moveToHitCenter(t, d, menuItemScope.At(slices.Index(menuCommands[menuIndexTools], hashToolsMenu)))
		moveToHitCenter(t, d, productivityScope.At(2))
	})
	render("02-tools-ecosystem-flyout-light-en", preferences.ClassicLight, false, func(_ *model, d *app.Driver) {
		clickID(t, d, menuScope.At(menuIndexTools))
		moveToHitCenter(t, d, menuItemScope.At(slices.Index(menuCommands[menuIndexTools], ecosystemSubmenuCommand)))
	})
	render("03-edit-case-flyout-dark-en", preferences.ModernDark, false, func(_ *model, d *app.Driver) {
		clickID(t, d, menuScope.At(menuIndexEdit))
		moveToHitCenter(t, d, menuItemScope.At(slices.Index(menuCommands[menuIndexEdit], "Convert Case")))
	})
}
