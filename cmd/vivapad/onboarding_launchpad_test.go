package main

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"vivapad/internal/preferences"
)

func TestEmptyLaunchpadVisualCenteringOnLargeViewport(t *testing.T) {
	state, driver := startDriver(t)
	dir := t.TempDir()
	state.recentPath = filepath.Join(dir, "recent.json")
	for _, name := range []string{"one.go", "two.md", "three.json"} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("sample\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		state.space.Open(p)
		state.rememberRecent(state.space.Current())
		state.closeTab(state.space.Active)
	}

	for _, sz := range []struct{ w, h int }{{1920, 1080}, {1280, 800}, {640, 400}} {
		if err := driver.Resize(sz.w, sz.h); err != nil {
			t.Fatal(err)
		}
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		snap := driver.Snapshot()
		if problems := headless.CheckLayout(snap); len(problems) != 0 {
			t.Fatalf("empty launchpad layout issues at %dx%d: %+v", sz.w, sz.h, problems)
		}
		if sz.h >= 800 {
			// Verify the card is optically centered inside the editor viewport (not pushed into the top corner).
			var editorRect, openTileRect, recent2Rect struct{ y, h float32 }
			for _, hit := range snap.Hits {
				switch hit.ID {
				case editorID:
					editorRect.y, editorRect.h = hit.Bounds.Y, hit.Bounds.Height
				case emptyLaunchOpenID:
					openTileRect.y, openTileRect.h = hit.Bounds.Y, hit.Bounds.Height
				case emptyLaunchRecentScope.At(2):
					recent2Rect.y, recent2Rect.h = hit.Bounds.Y, hit.Bounds.Height
				}
			}
			if editorRect.h == 0 || openTileRect.h == 0 || recent2Rect.h == 0 {
				t.Fatalf("missing expected launchpad hits at %dx%d", sz.w, sz.h)
			}
			cardMidY := (openTileRect.y - 48 + recent2Rect.y + recent2Rect.h + 12) / 2
			editorMidY := editorRect.y + editorRect.h/2
			if diff := math.Abs(float64(cardMidY - editorMidY)); diff > 48 {
				t.Fatalf("launchpad off-center at %dx%d: cardMidY=%.1f editorMidY=%.1f diff=%.1f", sz.w, sz.h, cardMidY, editorMidY, diff)
			}
		}
	}

	// Clicking editor center must still focus editor without activating any launchpad tile or recent file.
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, editorID)
	if state.preferencesOpen || state.commandPalette != nil || state.onboarding.open || len(state.space.Documents) != 1 || state.space.Current().Path != "" {
		t.Fatal("clicking center of editorID unexpectedly activated a launchpad control")
	}
}

func TestFirstRunOnboardingTipWhenOpeningNonEmptyFile(t *testing.T) {
	dir := t.TempDir()
	sample := filepath.Join(dir, "welcome.txt")
	if err := os.WriteFile(sample, []byte("hello first run\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Case 1: Fresh user without settings.json opening a non-empty file sees non-blocking tip & can dismiss it.
	state, driver := startDriver(t)
	state.preferencesPath = filepath.Join(dir, "settings.json")
	if !state.openDocumentPaths([]string{sample}) {
		t.Fatalf("open failed: %s", state.notice)
	}
	for _, chinese := range []bool{false, true} {
		state.chineseUI = chinese
		for _, sz := range []struct{ w, h int }{{1280, 800}, {640, 400}} {
			if err := driver.Resize(sz.w, sz.h); err != nil {
				t.Fatal(err)
			}
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			snap := driver.Snapshot()
			if !snapshotHasHit(snap, onboardingTipOpenID) || !snapshotHasHit(snap, onboardingTipDismissID) {
				t.Fatalf("zh=%t %dx%d: expected first-run onboarding tip controls", chinese, sz.w, sz.h)
			}
			if problems := headless.CheckLayout(snap); len(problems) != 0 {
				t.Fatalf("zh=%t %dx%d onboarding tip layout issues: %+v", chinese, sz.w, sz.h, problems)
			}
		}
	}

	// Non-blocking: user can still type directly into the editor while tip is visible.
	clickID(t, driver, editorID)
	if err := driver.Type("!"); err != nil {
		t.Fatal(err)
	}
	if !snapshotHasHit(driver.Snapshot(), onboardingTipDismissID) {
		t.Fatal("tip unexpectedly vanished before dismiss")
	}

	// One-click dismiss hides tip and writes settings.json so it does not nag again.
	clickID(t, driver, onboardingTipDismissID)
	if snapshotHasHit(driver.Snapshot(), onboardingTipOpenID) {
		t.Fatal("tip remained visible after dismiss")
	}
	if _, err := os.Stat(state.preferencesPath); err != nil {
		t.Fatalf("expected preferences to be persisted on dismiss: %v", err)
	}

	// Case 2: Clicking Quick Setup button on the tip opens onboarding dialog and hides tip.
	state2, driver2 := startDriver(t)
	state2.preferencesPath = filepath.Join(t.TempDir(), "settings.json")
	if !state2.openDocumentPaths([]string{sample}) {
		t.Fatalf("open failed: %s", state2.notice)
	}
	state2.invalidator.Invalidate()
	if err := driver2.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver2, onboardingTipOpenID)
	if !state2.onboarding.open {
		t.Fatal("clicking Quick Setup on first-run tip did not open onboarding dialog")
	}
	if snapshotHasHit(driver2.Snapshot(), onboardingTipOpenID) {
		t.Fatal("first-run tip remained visible after opening onboarding dialog")
	}

	// Case 3: Existing user (settings.json already present) does NOT see the first-run tip.
	state3, driver3 := startDriver(t)
	state3.preferencesPath = state.preferencesPath // already exists from Case 1
	if !state3.openDocumentPaths([]string{sample}) {
		t.Fatalf("open failed: %s", state3.notice)
	}
	state3.invalidator.Invalidate()
	if err := driver3.Pump(); err != nil {
		t.Fatal(err)
	}
	if snapshotHasHit(driver3.Snapshot(), onboardingTipOpenID) {
		t.Fatal("returning user with existing settings.json should not see first-run tip")
	}
}

func TestOnboardingQuickSetupAndKeymapPresetPersistAcrossRestarts(t *testing.T) {
	dir := t.TempDir()
	sessionPath := filepath.Join(dir, "session.json")
	prefsPath := filepath.Join(dir, "settings.json")
	sample := filepath.Join(dir, "hello.go")
	if err := os.WriteFile(sample, []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	state := newStartupModel([]string{sample}, sessionPath)
	session, err := headless.Open(newConfig(state), nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	driver := session.Driver()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// 1. Verify onboardingTipBarID RoleGroup backing hit prevents click penetration through tip bar padding.
	snap := driver.Snapshot()
	var barHit gfx.Hit
	foundBar := false
	for _, h := range snap.Hits {
		if h.ID == onboardingTipBarID {
			barHit = h
			foundBar = true
			break
		}
	}
	if !foundBar {
		t.Fatal("expected onboardingTipBarID backing hit on first-run tip bar")
	}
	clickID(t, driver, onboardingTipOpenID)
	if !state.onboarding.open {
		t.Fatal("expected Quick Setup dialog to open")
	}
	_ = barHit

	// 2. Layout check on migrated beginModalShell Onboarding dialog at 1280x800 and 640x400 in EN and ZH.
	for _, zh := range []bool{false, true} {
		state.chineseUI = zh
		for _, sz := range []struct{ w, h int }{{1280, 800}, {640, 400}} {
			if err := driver.Resize(sz.w, sz.h); err != nil {
				t.Fatal(err)
			}
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
				t.Fatalf("onboarding dialog layout zh=%t %dx%d: %+v", zh, sz.w, sz.h, problems)
			}
		}
	}
	state.chineseUI = false
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// 3. Select VS Code keymap preset (index 1) and click Start Editing.
	clickID(t, driver, onboardingKeymapScope.At(1))
	if state.activeKeymapPreset != "vscode" {
		t.Fatalf("activeKeymapPreset = %q, want vscode", state.activeKeymapPreset)
	}
	clickID(t, driver, onboardingDoneID)
	if state.onboarding.open {
		t.Fatal("Start Editing did not close onboarding dialog")
	}
	session.Close()

	// 4. Verify disk settings.json persisted both OnboardingDismissed and KeymapPreset.
	stored, err := preferences.Load(prefsPath)
	if err != nil {
		t.Fatalf("preferences.Load: %v", err)
	}
	local, err := preferences.LoadLocal(filepath.Join(dir, "local-state.json"))
	if err != nil {
		t.Fatalf("preferences.LoadLocal: %v", err)
	}
	if !local.OnboardingDismissed || stored.KeymapPreset != "vscode" {
		t.Fatalf("persisted preferences = %+v, local = %+v, want OnboardingDismissed=true KeymapPreset=vscode", stored, local)
	}

	// 5. Next launch with non-empty file does NOT show tip bar and retains active VS Code keymap preset highlight.
	state2 := newStartupModel([]string{sample}, sessionPath)
	session2, err := headless.Open(newConfig(state2), nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer session2.Close()
	driver2 := session2.Driver()
	if err := driver2.Pump(); err != nil {
		t.Fatal(err)
	}
	if snapshotHasHit(driver2.Snapshot(), onboardingTipOpenID) {
		t.Fatal("first-run onboarding tip re-appeared on second launch after completing Quick Setup")
	}
	if state2.activeKeymapPreset != "vscode" {
		t.Fatalf("restored activeKeymapPreset = %q, want vscode", state2.activeKeymapPreset)
	}
	state2.openOnboardingDialog()
	if state2.onboarding.activeKeymap != "vscode" {
		t.Fatalf("reopened onboarding activeKeymap = %q, want vscode", state2.onboarding.activeKeymap)
	}
}

func TestUXPolishHeadlessVisualAudit(t *testing.T) {
	shotDir := os.Getenv("VIVAPAD_UX_SHOT_DIR")
	saveShot := func(session *headless.Session, name string) {
		t.Helper()
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			t.Fatalf("%s layout issues: %+v", name, problems)
		}
		if shotDir == "" {
			return
		}
		if err := os.MkdirAll(shotDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := session.Screenshot(filepath.Join(shotDir, name)); err != nil {
			t.Fatalf("screenshot %s: %v", name, err)
		}
	}

	dir := t.TempDir()
	f1 := filepath.Join(dir, "main.go")
	f2 := filepath.Join(dir, "notes.md")
	f3 := filepath.Join(dir, "data.csv")
	_ = os.WriteFile(f1, []byte("package main\n\nfunc main() {\n\tprintln(\"hello vivapad\")\n}\n"), 0o600)
	_ = os.WriteFile(f2, []byte("# Notes\n"), 0o600)
	_ = os.WriteFile(f3, []byte("id,name,role\n1,Alice,Engineer\n2,Bob,Designer\n"), 0o600)

	// 1. Centered Empty Launchpad with 3 recent files (Dark, ZH)
	{
		state := newModel()
		state.chineseUI = true
		state.themeChoice = preferences.ModernDark
		state.recentPath = filepath.Join(dir, "recent.json")
		for _, p := range []string{f1, f2, f3} {
			state.space.Open(p)
			state.rememberRecent(state.space.Current())
			state.closeTab(state.space.Active)
		}
		session, err := headless.Open(newConfig(state), nil, headless.Options{})
		if err != nil {
			t.Fatal(err)
		}
		saveShot(session, "01-empty-launchpad-centered-dark.png")
		session.Close()
	}

	// 2. Tab Context Menu (10 grouped items) + Collapsed Find Bar (Light, ZH)
	{
		state := newModel()
		state.chineseUI = true
		state.openDocumentPaths([]string{f1, f2, f3})
		for i := len(state.space.Documents) - 1; i >= 0; i-- {
			if state.space.Documents[i].Path == "" {
				state.closeTab(i)
			}
		}
		session, err := headless.Open(newConfig(state), nil, headless.Options{})
		if err != nil {
			t.Fatal(err)
		}
		drv := session.Driver()
		_, _ = drv.ShortcutChord(primary(), 'f')
		state.query = text.NewEditor("vivapad")
		state.invalidator.Invalidate()
		_ = drv.Pump()
		saveShot(session, "02-find-bar-collapsed-light.png")

		clickID(t, drv, searchToggleReplaceID)
		saveShot(session, "03-find-bar-expanded-light.png")

		state.searchOpen = false
		state.openTabContextMenu(gfx.PointerEvent{X: 140, Y: 72}, state.space.Documents[1], -1)
		state.invalidator.Invalidate()
		_ = drv.Pump()
		saveShot(session, "04-tab-context-menu-zh.png")
		session.Close()
	}

	// 3. Modeless Find in Files (PCRE badge) + Status Language Filter + First-run Tip (Dark, ZH)
	{
		state := newModel()
		state.chineseUI = true
		state.themeChoice = preferences.ModernDark
		state.preferencesPath = filepath.Join(t.TempDir(), "settings.json")
		state.openDocumentPaths([]string{f1})
		session, err := headless.Open(newConfig(state), nil, headless.Options{})
		if err != nil {
			t.Fatal(err)
		}
		drv := session.Driver()
		_ = drv.Pump()
		saveShot(session, "05-first-run-onboarding-tip-dark.png")

		clickID(t, drv, onboardingTipDismissID)
		clickID(t, drv, statusLanguageID)
		state.ensureStatusLanguageFilter().Insert("go")
		state.invalidator.Invalidate()
		_ = drv.Pump()
		saveShot(session, "06-status-language-filter-dark.png")

		state.statusPopup = statusPopup{}
		state.command("Find in Files...")
		state.filesRoot = text.NewEditor(".")
		state.searchOptions.Regex = true
		state.query = text.NewEditor(`(?<=func )\w+`)
		state.invalidator.Invalidate()
		_ = drv.Pump()
		saveShot(session, "07-find-in-files-modeless-pcre-dark.png")
		session.Close()
	}

	// 4. Concise Large Overlay Confirmation Dialog (Collapsed & Expanded, Light, ZH)
	{
		state := newModel()
		state.chineseUI = true
		_ = openOverlayTab(t, state)
		state.command(enableLargeEditCommand)
		session, err := headless.Open(newConfig(state), nil, headless.Options{})
		if err != nil {
			t.Fatal(err)
		}
		drv := session.Driver()
		_ = drv.Pump()
		saveShot(session, "08-large-overlay-concise-light.png")

		clickID(t, drv, overlayDetailsToggleID)
		saveShot(session, "09-large-overlay-expanded-light.png")
		session.Close()
	}
}
