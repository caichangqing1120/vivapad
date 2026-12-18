package main

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"vivapad/internal/hashops"
	"vivapad/internal/preferences"
	"vivapad/internal/shortcuts"
	"vivapad/internal/syntax"
)

func TestCustomTitlebarConfigAndWindowControlsStyle(t *testing.T) {
	state := newModel()
	cfg := newConfig(state)
	if cfg.WindowMode != app.WindowCustomTitlebar {
		t.Fatalf("WindowMode = %v, want WindowCustomTitlebar", cfg.WindowMode)
	}
	if cfg.TitlebarHeight != menuHeight {
		t.Fatalf("in-window menu TitlebarHeight = %v, want %v", cfg.TitlebarHeight, menuHeight)
	}
	if cfg.WindowControls == nil {
		t.Fatal("expected dynamic WindowControls style callback")
	}

	state.language = "en"
	state.resolveInterfaceLanguage()
	lightStyle := cfg.WindowControls()
	if lightStyle.Minimize != "Minimize" || lightStyle.CloseName != "Close" {
		t.Fatalf("unexpected English window control labels: %+v", lightStyle)
	}

	state.command("Theme: Modern Dark")
	state.language = "zh-CN"
	state.resolveInterfaceLanguage()
	darkStyle := cfg.WindowControls()
	if darkStyle.Minimize != "最小化" || darkStyle.Maximize != "最大化" || darkStyle.Restore != "还原" || darkStyle.CloseName != "关闭" {
		t.Fatalf("unexpected Chinese window control labels: %+v", darkStyle)
	}
	if darkStyle.Foreground == lightStyle.Foreground {
		t.Fatalf("expected WindowControls foreground to follow theme change, stayed %+v", darkStyle.Foreground)
	}

	state.nativeMenuBar = true
	nativeTabsCfg := newConfig(state)
	if nativeTabsCfg.TitlebarHeight != tabHeight {
		t.Fatalf("native-menu merged tabs TitlebarHeight = %v, want %v", nativeTabsCfg.TitlebarHeight, tabHeight)
	}

	nativeLaunchState := newModel()
	nativeLaunchCfg := newNativeConfig(nativeLaunchState)
	wantLaunchH := menuHeight
	if runtime.GOOS == "darwin" {
		wantLaunchH = tabHeight
	}
	if nativeLaunchCfg.WindowMode != app.WindowCustomTitlebar || nativeLaunchCfg.TitlebarHeight != wantLaunchH {
		t.Fatalf("newNativeConfig = mode:%v height:%v, want CustomTitlebar height:%v", nativeLaunchCfg.WindowMode, nativeLaunchCfg.TitlebarHeight, wantLaunchH)
	}
}

func TestCustomTitlebarMacOSMergedTabsHeadlessE2E(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS merged titlebar tabs with left traffic-light insets apply on darwin; Windows/Linux custom titlebar is covered below")
	}
	shotDir := os.Getenv("VIVAPAD_TITLEBAR_SHOTS")
	saveShot := func(session *headless.Session, name string) {
		t.Helper()
		if shotDir == "" {
			return
		}
		if err := os.MkdirAll(shotDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := session.Screenshot(filepath.Join(shotDir, name)); err != nil && !strings.Contains(err.Error(), "no offscreen renderer") {
			t.Fatalf("screenshot %s: %v", name, err)
		}
	}

	dir := t.TempDir()
	goPath := filepath.Join(dir, "server.go")
	jsonPath := filepath.Join(dir, "config.json")
	mdPath := filepath.Join(dir, "README.md")
	if err := os.WriteFile(goPath, []byte("package main\n\nimport \"net/http\"\n\nfunc StartServer(addr string) error {\n\treturn http.ListenAndServe(addr, nil)\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(jsonPath, []byte("{\n  \"service\": \"vivapad\",\n  \"customTitlebar\": true,\n  \"port\": 8080\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mdPath, []byte("# VivaPad Custom Titlebar\n\nTabs merge cleanly beside macOS traffic lights.\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	state := newModelWithFiles([]string{goPath, jsonPath, mdPath})
	state.nativeMenuBar = true
	state.testTitlebarInsets = &[2]float32{70, 0}
	state.language = "zh-CN"
	state.resolveInterfaceLanguage()
	state.command("Theme: Modern Dark")
	state.togglePinned(state.space.Documents[2], 0)
	state.space.Select(1)
	state.space.Current().Editor.Insert("// unsaved edit\n")
	state.space.Select(0)
	state.showInActivePane(state.space.Documents[0])

	session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	driver := session.Driver()

	if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
		t.Fatalf("macOS merged titlebar dark 1280x800 layout problems: %+v", problems)
	}
	saveShot(session, "16-macos-titlebar-tabs-dark-1280x800.png")

	// Verify traffic-light clearance (X >= 70), merged tab strip at Y=0, and toolbar at Y=32..70.
	var tabBarRect, firstTabRect, newBtnRect, pickerBtnRect gfx.Rect
	firstTabID := tabScope.At(state.tabHitIndex(state.space.Documents[0]))
	for _, hit := range session.Snapshot().Hits {
		switch hit.ID {
		case tabBarID:
			tabBarRect = hit.Bounds
		case firstTabID:
			firstTabRect = hit.Bounds
		case newID:
			newBtnRect = hit.Bounds
		case tabPickerBtnID:
			pickerBtnRect = hit.Bounds
		}
	}
	if tabBarRect.X != 70 || tabBarRect.Y != 0 || tabBarRect.Height != tabHeight {
		t.Fatalf("expected tabBarID at X=70 Y=0 H=%v, got %+v", tabHeight, tabBarRect)
	}
	if firstTabRect.X < 70 || firstTabRect.Y < 0 || firstTabRect.Y+firstTabRect.Height > tabHeight {
		t.Fatalf("first tab overlaps traffic lights or leaves titlebar strip: %+v", firstTabRect)
	}
	if newBtnRect.Y < tabHeight || newBtnRect.Y+newBtnRect.Height > tabHeight+toolbarHeight {
		t.Fatalf("toolbar New button not in second row [%v, %v): %+v", tabHeight, tabHeight+toolbarHeight, newBtnRect)
	}
	if pickerBtnRect.Y < 0 || pickerBtnRect.Y+pickerBtnRect.Height > tabHeight {
		t.Fatalf("tab picker button outside merged titlebar row: %+v", pickerBtnRect)
	}

	// Switch to Classic Light and verify layout & visual appearance.
	state.command("Theme: Classic Light")
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.renderTheme != syntax.ClassicLight {
		t.Fatalf("expected ClassicLight, got %v", state.renderTheme)
	}
	if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
		t.Fatalf("macOS merged titlebar light 1280x800 layout problems: %+v", problems)
	}
	saveShot(session, "17-macos-titlebar-tabs-light-1280x800.png")

	// Switch back to Modern Dark, open All Open Tabs picker ('⌄') and verify Y-anchor right below titlebar.
	state.command("Theme: Modern Dark")
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, tabPickerBtnID)
	if !state.tabPicker.open {
		t.Fatal("expected tab overflow picker to open")
	}
	var pickerPanel gfx.Rect
	for _, hit := range session.Snapshot().Hits {
		if hit.ID == tabPickerPanelID {
			pickerPanel = hit.Bounds
			break
		}
	}
	if pickerPanel.Y != tabHeight+4 {
		t.Fatalf("expected tab picker anchored below merged titlebar at Y=%v, got %+v", tabHeight+4, pickerPanel)
	}
	if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
		t.Fatalf("macOS merged titlebar tab-picker layout problems: %+v", problems)
	}
	saveShot(session, "18-macos-titlebar-tabs-picker-dark.png")
	clickID(t, driver, tabPickerBtnID)

	// Double-clicking empty space in the merged titlebar creates a new tab in headless/driver mode.
	beforeDocs := len(state.space.Documents)
	if err := driver.DoubleClick(tabBarRect.X+tabBarRect.Width-80, tabBarRect.Y+tabBarRect.Height/2); err != nil {
		t.Fatal(err)
	}
	if len(state.space.Documents) != beforeDocs+1 {
		t.Fatalf("double-clicking empty merged titlebar did not create tab: got %d want %d", len(state.space.Documents), beforeDocs+1)
	}

	// Verify Split View in merged titlebar both without and with left sidebar.
	state.command("Split View")
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	var leftSplitRect gfx.Rect
	for _, hit := range session.Snapshot().Hits {
		if hit.ID == leftPaneID {
			leftSplitRect = hit.Bounds
			break
		}
	}
	if leftSplitRect.X < 70 || leftSplitRect.Y != 0 {
		t.Fatalf("split leftPaneID without sidebar must clear traffic lights at X>=70 Y=0, got %+v", leftSplitRect)
	}

	state.folderRoots = []string{dir}
	state.folderVisible = true
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
		t.Fatalf("macOS merged titlebar split+sidebar layout problems: %+v", problems)
	}
	saveShot(session, "19-macos-titlebar-split-and-sidebar-dark.png")

	// Compact 640x400 with overflow tabs.
	state.folderVisible = false
	state.command("Split View")
	for range 3 {
		state.showInActivePane(state.space.NewDocument())
	}
	if err := session.Resize(640, 400); err != nil {
		t.Fatal(err)
	}
	if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
		t.Fatalf("macOS merged titlebar 640x400 compact layout problems: %+v", problems)
	}
	saveShot(session, "20-macos-titlebar-tabs-compact-640x400.png")

	// Fullscreen clears traffic-light leading inset to 0 and restores on exit.
	if err := driver.SetFullscreen(true); err != nil {
		t.Fatal(err)
	}
	for _, hit := range session.Snapshot().Hits {
		if hit.ID == tabBarID && hit.Bounds.X != 0 {
			t.Fatalf("fullscreen tabBarID should start at X=0, got %+v", hit.Bounds)
		}
	}
	if err := driver.SetFullscreen(false); err != nil {
		t.Fatal(err)
	}
	for _, hit := range session.Snapshot().Hits {
		if hit.ID == tabBarID && hit.Bounds.X != 70 {
			t.Fatalf("restored windowed tabBarID should return to X=70, got %+v", hit.Bounds)
		}
	}
}

func TestCustomTitlebarWindowsLinuxMenuStripHeadlessE2E(t *testing.T) {
	shotDir := os.Getenv("VIVAPAD_TITLEBAR_SHOTS")
	const trailingControls = 3 * app.WindowControlWidth // 138px on Windows/Linux

	state := newModel()
	state.winHeaderScheme = "B"
	state.language = "zh-CN"
	state.resolveInterfaceLanguage()
	state.command("Theme: Modern Dark")
	state.space.Current().Editor.Insert("package main\n\nfunc main() {\n\tprintln(\"Windows & Linux Custom Titlebar\")\n}\n")
	state.languages[state.space.Current()] = ".go"
	state.configureCode(state.space.Current())
	// Use native platform insets plus trailing WindowControls reserve so neither
	// macOS headless traffic lights nor Windows/Linux min/max/close overlap menus.
	lead := float32(0)
	if runtime.GOOS == "darwin" {
		lead = 70
	}
	state.testTitlebarInsets = &[2]float32{lead, trailingControls}

	session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	driver := session.Driver()

	for _, tc := range []struct {
		name   string
		width  int
		height int
	}{
		{"desktop", 1280, 800},
		{"compact", 640, 400},
	} {
		if err := session.Resize(tc.width, tc.height); err != nil {
			t.Fatal(err)
		}
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			t.Fatalf("%s menu-in-titlebar layout problems: %+v", tc.name, problems)
		}
		maxRight := float32(tc.width) - trailingControls
		for _, hit := range session.Snapshot().Hits {
			if hit.ID.Scope() == menuScope || hit.ID == menuOverflowID {
				if hit.Bounds.X < lead || hit.Bounds.X+hit.Bounds.Width > maxRight {
					t.Fatalf("%s menu control %v overlaps titlebar insets [%v, %v]: %+v", tc.name, hit.Label, lead, maxRight, hit.Bounds)
				}
			}
		}
		if tc.name == "desktop" && shotDir != "" {
			if err := os.MkdirAll(shotDir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := session.Screenshot(filepath.Join(shotDir, "21-inwindow-menu-titlebar-dark-1280x800.png")); err != nil && !strings.Contains(err.Error(), "no offscreen renderer") {
				t.Fatal(err)
			}
		}
	}

	// Narrow width forces menuOverflowID, which must still stay left of trailing window controls.
	if err := session.Resize(380, 400); err != nil {
		t.Fatal(err)
	}
	foundOverflow := false
	for _, hit := range session.Snapshot().Hits {
		if hit.ID == menuOverflowID {
			foundOverflow = true
			if hit.Bounds.X+hit.Bounds.Width > 380-trailingControls {
				t.Fatalf("menuOverflowID intrudes into trailing window controls: %+v", hit.Bounds)
			}
		}
	}
	if !foundOverflow {
		t.Fatal("expected menuOverflowID at narrow 380px width with trailing window controls")
	}

	// Post-It mode restore button also stays clear of trailing window controls.
	if err := session.Resize(640, 400); err != nil {
		t.Fatal(err)
	}
	state.requestAlwaysOnTop = func(bool) error { return nil }
	state.requestDecoration = func(_ bool, done func(error)) error { done(nil); return nil }
	state.command(postItCommand)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !state.postIt.active {
		t.Fatal("expected Post-It mode to activate")
	}
	for _, hit := range session.Snapshot().Hits {
		if hit.ID == postItRestoreID {
			if hit.Bounds.X+hit.Bounds.Width > 640-trailingControls {
				t.Fatalf("postItRestoreID overlaps trailing window controls: %+v", hit.Bounds)
			}
		}
	}
	clickID(t, driver, postItRestoreID)
	if state.postIt.active {
		t.Fatal("expected clicking postItRestoreID to exit Post-It mode")
	}
}

func TestWindowsTwoLayerSchemeAAndSchemeBHeadlessE2E(t *testing.T) {
	const trailingControls = 3 * app.WindowControlWidth // 138px on Windows 11
	viewports := []struct {
		name string
		w, h int
	}{
		{"1280x800", 1280, 800},
		{"800x600", 800, 600},
		{"640x400", 640, 400},
		{"380x400", 380, 400},
	}

	t.Run("SchemeA_MergedTabsAndFullLeftToolbar", func(t *testing.T) {
		dir := t.TempDir()
		jsonPath := filepath.Join(dir, "config.json")
		goPath := filepath.Join(dir, "main.go")
		if err := os.WriteFile(jsonPath, []byte("{\n  \"scheme\": \"A\"\n}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(goPath, []byte("package main\n\nfunc main() {}\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		state := newModelWithFiles([]string{jsonPath, goPath})
		if state.winHeaderScheme != "A" {
			t.Fatalf("expected default winHeaderScheme=\"A\", got %q", state.winHeaderScheme)
		}
		state.space.Select(0)
		state.showInActivePane(state.space.Documents[0])
		state.language = "zh-CN"
		state.resolveInterfaceLanguage()
		state.command("Theme: Modern Dark")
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

		for _, vp := range viewports {
			if err := session.Resize(vp.w, vp.h); err != nil {
				t.Fatal(err)
			}
			if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
				t.Fatalf("Scheme A %s layout problems: %+v", vp.name, problems)
			}
		}

		if err := session.Resize(1280, 800); err != nil {
			t.Fatal(err)
		}
		snap := session.Snapshot()
		hitOf := func(id gfx.ID) (gfx.Rect, bool) {
			for _, h := range snap.Hits {
				if h.ID == id {
					return h.Bounds, true
				}
			}
			return gfx.Rect{}, false
		}

		usableRight := float32(1280) - trailingControls
		appMenuBtn, ok := hitOf(winAppMenuButtonID)
		if !ok || appMenuBtn.X != 8 || appMenuBtn.Y != 5 || appMenuBtn.Width != 32 || appMenuBtn.Height != 26 {
			t.Fatalf("expected winAppMenuButtonID at (8,5,32,26), got %+v (ok=%t)", appMenuBtn, ok)
		}
		if got := driver.PressAt(24, 18); got != app.PressControl {
			t.Fatalf("expected Scheme A PressAt(24, 18) on winAppMenuButtonID = PressControl (%v), got %v", app.PressControl, got)
		}
		if got := driver.PressAt(usableRight-24, 18); got != app.PressMove {
			t.Fatalf("expected Scheme A PressAt(%v, 18) on blank titlebar tab strip = PressMove (%v), got %v", usableRight-24, app.PressMove, got)
		}
		tabBarRect, ok := hitOf(tabBarID)
		if !ok || tabBarRect.X != 46 || tabBarRect.Y != 0 || tabBarRect.Height != menuHeight || tabBarRect.X+tabBarRect.Width != usableRight {
			t.Fatalf("expected Scheme A Layer 1 tabBarID at X=46 Y=0 H=%v right=%v, got %+v", menuHeight, usableRight, tabBarRect)
		}
		if _, hasPicker := hitOf(tabPickerBtnID); hasPicker {
			t.Fatal("Scheme A must not render tabPickerBtnID when 2 tabs do not overflow")
		}

		// Layer 2 [36, 74): full left-hand toolbar + centered command center + right view/theme/settings buttons.
		for _, id := range []gfx.ID{
			newID, openID, saveID, undoID, redoID, searchID, toolbarCompareID, toolbarPipelineID,
			toolbarCommandCenterID,
			toolbarContextModeID, toolbarSidebarID, toolbarSplitID, toolbarWrapID,
			toolbarThemeID, toolbarSettingsID,
		} {
			r, ok := hitOf(id)
			if !ok {
				t.Fatalf("expected Scheme A Layer 2 control %v at 1280x800", id)
			}
			if r.Y < menuHeight || r.Y+r.Height > menuHeight+toolbarHeight {
				t.Fatalf("Scheme A Layer 2 control %v outside [%v, %v): %+v", id, menuHeight, menuHeight+toolbarHeight, r)
			}
		}
		saveRect, _ := hitOf(saveID)
		if saveRect.X > 120 {
			t.Fatalf("expected Scheme A saveID on comfortable left side (X <= 120), got %+v", saveRect)
		}
		editorRect, ok := hitOf(editorID)
		if state.topChromeHeight() != 74 || !ok || editorRect.Y != 74 {
			t.Fatalf("expected Scheme A editor at Y=74 (topChromeHeight=%v), got %+v", state.topChromeHeight(), editorRect)
		}

		// Verify cascading menu interaction: click ☰ -> hover Tools -> Hash -> SHA-256 without tab shift.
		firstTabID := tabScope.At(state.tabHitIndex(state.space.Documents[0]))
		firstTabBefore, _ := hitOf(firstTabID)
		clickID(t, driver, winAppMenuButtonID)
		if !state.winAppMenuOpen {
			t.Fatal("clicking winAppMenuButtonID did not open root menu card")
		}
		snap = session.Snapshot()
		rootPanelRect, ok := hitOf(winAppMenuPanelID)
		if !ok || rootPanelRect.X != 8 || rootPanelRect.Y != menuHeight || rootPanelRect.Width != 176 {
			t.Fatalf("expected root menu card at (8, %v, 176, *), got %+v (ok=%t)", menuHeight, rootPanelRect, ok)
		}
		if problems := headless.CheckLayout(snap); len(problems) != 0 {
			t.Fatalf("Scheme A root menu card layout problems: %+v", problems)
		}

		moveToHitCenter(t, driver, menuScope.At(menuIndexTools))
		if state.menuOpen != menuIndexTools {
			t.Fatalf("hovering Tools in root card did not cascade Tools menu: menuOpen=%d", state.menuOpen)
		}
		hashIdx := slices.Index(menuCommands[menuIndexTools], hashToolsMenu)
		moveToHitCenter(t, driver, menuItemScope.At(hashIdx))
		moveToHitCenter(t, driver, productivityScope.At(2))
		if !state.hashMenuOpen || state.hashAlgorithm != hashops.SHA256 {
			t.Fatalf("expected cascaded Tools -> Hash -> SHA-256 open, got open=%t alg=%v", state.hashMenuOpen, state.hashAlgorithm)
		}
		snap = session.Snapshot()
		firstTabDuring, _ := hitOf(firstTabID)
		if firstTabDuring != firstTabBefore {
			t.Fatalf("opening Scheme A menu shifted Layer 1 tab: before=%+v during=%+v", firstTabBefore, firstTabDuring)
		}
		toolsFirstItem, ok := hitOf(menuItemScope.At(0))
		if !ok || toolsFirstItem.X != 8+176+4+4 {
			t.Fatalf("expected Tools panel cascaded at X=%d (first row X=%d), got %+v", 8+176+4, 8+176+4+4, toolsFirstItem)
		}
		if problems := headless.CheckLayout(snap); len(problems) != 0 {
			t.Fatalf("Scheme A 4-level cascaded menu layout problems: %+v", problems)
		}

		// Outside click closes entire cascade cleanly.
		if err := driver.Click(920, 420); err != nil {
			t.Fatal(err)
		}
		if state.winAppMenuOpen || state.menuOpen != -1 || state.hashMenuOpen {
			t.Fatalf("outside click did not close Scheme A cascade: appMenu=%t menuOpen=%d hash=%t", state.winAppMenuOpen, state.menuOpen, state.hashMenuOpen)
		}

		// Verify SubmenuSafe diagonal corridor from root menu row ('编辑 >') across lower sibling root rows into cascaded Edit panel, plus Esc dismiss.
		clickID(t, driver, winAppMenuButtonID)
		editTriggerPt := moveToHitCenter(t, driver, menuScope.At(menuIndexEdit))
		if state.menuOpen != menuIndexEdit {
			t.Fatalf("expected Edit menu cascaded open, got %d", state.menuOpen)
		}
		snap = session.Snapshot()
		targetEditItem, ok := hitOf(menuItemScope.At(8))
		if !ok {
			t.Fatal("expected Edit menu item 8 visible for diagonal glide")
		}
		endPt := gfx.Point{X: targetEditItem.X + targetEditItem.Width/2, Y: targetEditItem.Y + targetEditItem.Height/2}
		for step := 1; step < 6; step++ {
			frac := float32(step) / 6
			wp := gfx.Point{
				X: editTriggerPt.X + frac*(endPt.X-editTriggerPt.X),
				Y: editTriggerPt.Y + frac*(endPt.Y-editTriggerPt.Y),
			}
			if err := driver.Move(wp.X, wp.Y); err != nil {
				t.Fatal(err)
			}
			if state.menuOpen != menuIndexEdit {
				t.Fatalf("diagonal glide step %d (%+v) prematurely switched root menu from Edit to %d", step, wp, state.menuOpen)
			}
		}
		if err := driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
		if state.winAppMenuOpen || state.menuOpen != -1 {
			t.Fatalf("Escape did not close Scheme A root + cascaded menu: appMenu=%t menuOpen=%d", state.winAppMenuOpen, state.menuOpen)
		}

		// Split View in Scheme A merges cleanly beside winAppMenuButtonID in Layer 1.
		clickID(t, driver, toolbarSplitID)
		if !state.splitEnabled {
			t.Fatal("clicking toolbarSplitID did not enable Split View")
		}
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			t.Fatalf("Scheme A Split View layout problems: %+v", problems)
		}
		snap = session.Snapshot()
		leftPaneRect, ok := hitOf(leftPaneID)
		if !ok || leftPaneRect.X < 46 || leftPaneRect.Y != 0 {
			t.Fatalf("Scheme A split leftPaneID must clear winAppMenuButtonID (X>=46, Y=0), got %+v", leftPaneRect)
		}
		if got := driver.PressAt(24, 18); got != app.PressControl {
			t.Fatalf("expected Scheme A Split View PressAt(24, 18) = PressControl (%v), got %v", app.PressControl, got)
		}
		if got := driver.PressAt(leftPaneRect.X+leftPaneRect.Width-12, 18); got != app.PressMove {
			t.Fatalf("expected Scheme A Split View blank leftPane drag region = PressMove (%v), got %v", app.PressMove, got)
		}
	})

	t.Run("SchemeB_DirectMenuBarAndPureTabStrip", func(t *testing.T) {
		dir := t.TempDir()
		jsonPath := filepath.Join(dir, "config.json")
		goPath := filepath.Join(dir, "main.go")
		if err := os.WriteFile(jsonPath, []byte("{\n  \"scheme\": \"B\"\n}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(goPath, []byte("package main\n\nfunc main() {}\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		state := newModelWithFiles([]string{jsonPath, goPath})
		state.winHeaderScheme = "B"
		state.space.Select(0)
		state.showInActivePane(state.space.Documents[0])
		state.language = "zh-CN"
		state.resolveInterfaceLanguage()
		state.command("Theme: Modern Dark")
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

		for _, vp := range viewports {
			if err := session.Resize(vp.w, vp.h); err != nil {
				t.Fatal(err)
			}
			if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
				t.Fatalf("Scheme B %s layout problems: %+v", vp.name, problems)
			}
		}

		if err := session.Resize(1280, 800); err != nil {
			t.Fatal(err)
		}
		snap := session.Snapshot()
		hitOf := func(id gfx.ID) (gfx.Rect, bool) {
			for _, h := range snap.Hits {
				if h.ID == id {
					return h.Bounds, true
				}
			}
			return gfx.Rect{}, false
		}

		if _, hasHamburger := hitOf(winAppMenuButtonID); hasHamburger {
			t.Fatal("Scheme B must not render Scheme A winAppMenuButtonID")
		}
		usableRight := float32(1280) - trailingControls
		for _, id := range []gfx.ID{
			menuScope.At(menuIndexFile),
			menuScope.At(menuIndexHelp),
			toolbarCommandCenterID,
			toolbarContextModeID,
			toolbarSidebarID,
			toolbarSplitID,
			toolbarWrapID,
			toolbarThemeID,
			toolbarSettingsID,
		} {
			r, ok := hitOf(id)
			if !ok {
				t.Fatalf("expected Scheme B Layer 1 control %v at 1280x800", id)
			}
			if r.Y < 0 || r.Y+r.Height > menuHeight {
				t.Fatalf("Scheme B Layer 1 control %v outside [0, %v): %+v", id, menuHeight, r)
			}
			if r.X+r.Width > usableRight {
				t.Fatalf("Scheme B Layer 1 control %v intrudes into Windows 138px caption buttons: %+v", id, r)
			}
		}

		// Layer 2 [36, 70): pure full-width tab strip with NO right-hand quick-edit icons and NO non-overflow '⌄'.
		tabBarRect, ok := hitOf(tabBarID)
		if !ok || tabBarRect.X != 0 || tabBarRect.Y != menuHeight || tabBarRect.Width != 1280 || tabBarRect.Height != tabHeight {
			t.Fatalf("expected Scheme B pure full-width tabBarID at (0,%v,1280,%v), got %+v", menuHeight, tabHeight, tabBarRect)
		}
		for _, removedID := range []gfx.ID{newID, openID, saveID, undoID, redoID, cutID, copyID, pasteID, searchID, tabPickerBtnID} {
			if r, exists := hitOf(removedID); exists {
				t.Fatalf("Scheme B Layer 2 must be pure tabs without %v, found %+v", removedID, r)
			}
		}
		editorRect, ok := hitOf(editorID)
		if state.topChromeHeight() != 70 || !ok || editorRect.Y != 70 {
			t.Fatalf("expected Scheme B editor at Y=70 (topChromeHeight=%v), got %+v", state.topChromeHeight(), editorRect)
		}

		// Split View in Scheme B spans full Layer 2 width cleanly.
		clickID(t, driver, toolbarSplitID)
		if !state.splitEnabled {
			t.Fatal("clicking Scheme B toolbarSplitID did not enable Split View")
		}
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			t.Fatalf("Scheme B Split View layout problems: %+v", problems)
		}
	})
}

func TestPreferencesViewHeaderLayoutSwitcherAndCommandPaletteE2E(t *testing.T) {
	const trailingControls = 3 * app.WindowControlWidth

	viewports := []struct {
		name string
		w, h int
	}{
		{"1280x800", 1280, 800},
		{"1160x720", 1160, 720},
		{"800x600", 800, 600},
		{"640x400", 640, 400},
	}

	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "settings.json")
	state := newStartupModel(nil, filepath.Join(dir, "session.json"))
	state.preferencesPath = settingsPath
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

	// Open Preferences -> View page and verify search keywords + multi-size layout in zh-CN & en + large UI text + notice banner.
	state.command("Preferences...")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, preferencesViewID)
	if state.preferencesPage != preferencesViewPage {
		t.Fatalf("expected preferencesViewPage, got %d", state.preferencesPage)
	}

	for _, cat := range preferencesCategories() {
		if cat.page == preferencesViewPage {
			for _, q := range []string{"顶栏", "紧凑标签", "极简菜单", "header layout", "compact tabs", "minimal menu"} {
				if !cat.matches(q) {
					t.Fatalf("preferencesViewPage category failed to match search query %q", q)
				}
			}
		}
	}

	for _, lang := range []string{"zh-CN", "en"} {
		state.language = lang
		state.resolveInterfaceLanguage()
		for _, textSize := range []string{"medium", "large"} {
			state.uiTextSize = textSize
			for _, themeCmd := range []string{"Theme: Classic Light", "Theme: Modern Dark"} {
				state.command(themeCmd)
				for _, notice := range []string{"", "Sample notice"} {
					state.preferencesNotice = notice
					for _, vp := range viewports {
						if err := session.Resize(vp.w, vp.h); err != nil {
							t.Fatal(err)
						}
						if err := driver.Pump(); err != nil {
							t.Fatal(err)
						}
						if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
							t.Fatalf("View Preferences (%s/%s/%s/notice=%q/%s) layout problems: %+v", lang, textSize, themeCmd, notice, vp.name, problems)
						}
					}
				}
			}
		}
	}
	state.uiTextSize = "medium"
	state.language = "zh-CN"
	state.resolveInterfaceLanguage()
	state.preferencesNotice = ""
	if err := session.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// Click "极简菜单" (Scheme B) and verify instant switch + TitlebarHeight stability + disk persistence.
	beforeTitlebarH := customTitlebarHeightFor(state, false)
	state.winAppMenuOpen = true
	clickID(t, driver, preferencesHeaderLayoutScope.At(1))
	if state.winHeaderScheme != "B" || state.winAppMenuOpen || state.menuOpen != -1 {
		t.Fatalf("clicking Minimal Menu did not switch cleanly to Scheme B: scheme=%q appMenu=%t menuOpen=%d", state.winHeaderScheme, state.winAppMenuOpen, state.menuOpen)
	}
	if afterTitlebarH := customTitlebarHeightFor(state, false); afterTitlebarH != beforeTitlebarH || afterTitlebarH != menuHeight {
		t.Fatalf("expected TitlebarHeight=%v unchanged across Scheme A/B, got %v -> %v", menuHeight, beforeTitlebarH, afterTitlebarH)
	}
	loaded, err := preferences.Load(settingsPath)
	if err != nil || loaded.HeaderLayout != "minimal" {
		t.Fatalf("expected persisted header_layout=\"minimal\", got %+v (err=%v)", loaded.HeaderLayout, err)
	}

	// Reload into a fresh model to confirm applyPreferences restores Scheme B.
	reloadedModel := newStartupModel(nil, filepath.Join(dir, "session2.json"))
	reloadedModel.applyPreferences(loaded)
	if reloadedModel.winHeaderScheme != "B" {
		t.Fatalf("expected reloaded winHeaderScheme=\"B\", got %q", reloadedModel.winHeaderScheme)
	}

	// Click "紧凑标签" (Scheme A) and verify persistence back to "compact".
	clickID(t, driver, preferencesHeaderLayoutScope.At(0))
	if state.winHeaderScheme != "A" {
		t.Fatalf("clicking Compact Tabs did not switch to Scheme A: %q", state.winHeaderScheme)
	}
	if loaded, err = preferences.Load(settingsPath); err != nil || loaded.HeaderLayout != "compact" {
		t.Fatalf("expected persisted header_layout=\"compact\", got %q (err=%v)", loaded.HeaderLayout, err)
	}

	// Close Preferences and test Command Palette switching to Minimal Menu and back to Compact Tabs.
	clickID(t, driver, preferencesCloseID)
	state.openCommandPalette(shortcuts.CommandPalette, editorID)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("极简菜单"); err != nil {
		t.Fatal(err)
	}
	if len(state.commandPalette.matches) == 0 || state.commandPalette.matches[0].command != headerLayoutMinimalCommand {
		t.Fatalf("Command Palette search for 极简菜单 did not surface %q: %+v", headerLayoutMinimalCommand, state.commandPalette.matches)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if state.winHeaderScheme != "B" {
		t.Fatalf("Command Palette Enter did not switch to Scheme B: %q", state.winHeaderScheme)
	}
	if loaded, err = preferences.Load(settingsPath); err != nil || loaded.HeaderLayout != "minimal" {
		t.Fatalf("Command Palette switch did not persist minimal: %q (%v)", loaded.HeaderLayout, err)
	}

	state.openCommandPalette(shortcuts.CommandPalette, editorID)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("compact tabs"); err != nil {
		t.Fatal(err)
	}
	if len(state.commandPalette.matches) == 0 || state.commandPalette.matches[0].command != headerLayoutCompactCommand {
		t.Fatalf("Command Palette search for 'compact tabs' did not surface %q: %+v", headerLayoutCompactCommand, state.commandPalette.matches)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if state.winHeaderScheme != "A" {
		t.Fatalf("Command Palette Enter did not switch back to Scheme A: %q", state.winHeaderScheme)
	}

	// In macOS native menu bar mode (usesNativeMenuBar() == true), Header Layout row and palette commands are hidden.
	state.nativeMenuBar = true
	state.command("Preferences...")
	state.preferencesPage = preferencesViewPage
	for _, vp := range viewports {
		if err := session.Resize(vp.w, vp.h); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		snap := session.Snapshot()
		if problems := headless.CheckLayout(snap); len(problems) != 0 {
			t.Fatalf("macOS native menu View Preferences %s layout problems: %+v", vp.name, problems)
		}
		for _, h := range snap.Hits {
			if h.ID == preferencesHeaderLayoutScope.At(0) || h.ID == preferencesHeaderLayoutScope.At(1) {
				t.Fatalf("expected Header Layout row hidden in nativeMenuBar mode, found hit %+v", h)
			}
		}
	}
	clickID(t, driver, preferencesCloseID)
	state.openCommandPalette(shortcuts.CommandPalette, editorID)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	for _, entry := range state.commandPalette.commandEntries {
		if entry.command == headerLayoutCompactCommand || entry.command == headerLayoutMinimalCommand {
			t.Fatalf("expected %q omitted from Command Palette in nativeMenuBar mode", entry.command)
		}
	}
}
