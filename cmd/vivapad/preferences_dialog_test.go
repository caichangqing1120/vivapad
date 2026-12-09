package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"vivapad/internal/preferences"
	"vivapad/internal/privilegedsave"
)

func TestPreferencesDialogEditsExistingSettingsAndPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.json")
	state := newStartupModel(nil, path)
	driver, err := app.NewDriver(newConfig(state), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	state.space.Current().Editor.Insert("unchanged")
	state.space.Current().Editor.ClearHistory()
	state.command("Split View")
	clickID(t, driver, menuScope.At(6))
	clickID(t, driver, menuItemScope.At(0))
	if !state.preferencesOpen {
		t.Fatal("Settings first command did not open Preferences")
	}
	clickID(t, driver, preferencesTabScope.At(2))
	clickID(t, driver, preferencesIndentScope.At(2))
	clickID(t, driver, preferencesAutoIndentID)
	clickID(t, driver, preferencesPairBracketsID)
	clickID(t, driver, preferencesViewID)
	clickID(t, driver, preferencesLineNumbersID)
	clickID(t, driver, preferencesWrapID)
	clickID(t, driver, preferencesWhitespaceID)
	clickID(t, driver, preferencesEOLID)
	clickID(t, driver, preferencesZoomSyncID)
	if state.tabWidth != 8 || state.indentMode != "spaces" || state.autoIndent || state.autoClose || state.showLineNumbers || !state.wrap || !state.showWhitespace || !state.showEOL || !state.zoomSync {
		t.Fatal("Preferences did not apply existing editor options")
	}
	clickID(t, driver, newID)
	if _, err := driver.ShortcutChord(primary(), 'n'); err != nil {
		t.Fatal(err)
	}
	if len(state.space.Documents) != 1 || state.space.Current().Editor.String() != "unchanged" || state.space.Current().Editor.CanUndo() {
		t.Fatal("Preferences allowed editing behind the modal")
	}
	dropped := filepath.Join(t.TempDir(), "dropped.txt")
	if err := os.WriteFile(dropped, []byte("drop"), 0600); err != nil {
		t.Fatal(err)
	}
	newConfig(state).OnFileDrop(gfx.FileDropEvent{Phase: gfx.FileDropDrop, Paths: []string{dropped}})
	if len(state.space.Documents) != 1 {
		t.Fatal("Preferences allowed a file drop behind the modal")
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil || state.preferencesOpen {
		t.Fatalf("Escape failed to close Preferences: %v", err)
	}
	stored, err := preferences.Load(filepath.Join(filepath.Dir(path), "settings.json"))
	if err != nil || stored.TabWidth != 8 || stored.IndentMode != "spaces" || stored.AutoIndent || stored.AutoClose || stored.LineNumbers || !stored.Wrap || !stored.ShowWhitespace || !stored.ShowEOL || !stored.ZoomSync {
		t.Fatalf("stored Preferences = %+v, %v", stored, err)
	}
	restarted := newStartupModel(nil, path)
	if restarted.tabWidth != 8 || restarted.indentMode != "spaces" || !restarted.zoomSync || !restarted.showEOL {
		t.Fatal("Preferences did not survive restart")
	}
}

func TestPreferencesDialogReportsPrivateStorageFailure(t *testing.T) {
	state, driver := startDriver(t)
	state.preferencesPath = filepath.Join(t.TempDir(), "settings.json")
	if err := os.Mkdir(state.preferencesPath, 0700); err != nil {
		t.Fatal(err)
	}
	state.command("Preferences...")
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, preferencesAutoIndentID)
	if !strings.Contains(state.notice, "Settings not saved") {
		t.Fatalf("failed preference save notice = %q", state.notice)
	}
	state.preferencesPath, state.notice = "", ""
	clickID(t, driver, preferencesAutoIndentID)
	if !strings.Contains(state.notice, "Settings not saved") {
		t.Fatalf("missing preference storage notice = %q", state.notice)
	}
}

func TestPreferencesDialogCompactModalAndCloseGuard(t *testing.T) {
	state, driver := startDriver(t)
	if err := driver.Resize(640, 400); err != nil {
		t.Fatal(err)
	}
	state.command("Preferences...")
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	for _, id := range []gfx.ID{preferencesEditingID, preferencesViewID, preferencesTabScope.At(0), preferencesCloseID} {
		found := false
		for _, hit := range driver.Snapshot().Hits {
			if hit.ID == id {
				found = true
				if hit.Bounds.X < 0 || hit.Bounds.Y < 0 || hit.Bounds.X+hit.Bounds.Width > 640 || hit.Bounds.Y+hit.Bounds.Height > 400-statusHeight {
					t.Fatalf("Preferences control outside compact window: %+v", hit.Bounds)
				}
			}
		}
		if !found {
			t.Fatalf("Preferences control %v missing", id)
		}
	}
	closed := false
	newConfig(state).OnCloseRequest(func() { closed = true })
	if closed || !state.preferencesOpen {
		t.Fatal("window close bypassed Preferences")
	}
	clickID(t, driver, preferencesCloseID)
	if state.preferencesOpen {
		t.Fatal("Preferences Close button did not dismiss the dialog")
	}
}

func TestPreferencesDialogCompactChoicesAndLocalizedNavigation(t *testing.T) {
	state, driver := startDriver(t)
	state.chineseUI, state.uiTextSize = true, "large"
	state.command("Preferences...")
	if err := driver.Resize(640, 400); err != nil {
		t.Fatal(err)
	}
	wants := map[gfx.ID]struct {
		label string
		role  gfx.Role
	}{
		preferencesGeneralID:      {"通用", gfx.RoleTab},
		preferencesTabScope.At(0): {"2", gfx.RoleRadio},
		preferencesAutoIndentID:   {"自动缩进", gfx.RoleCheckbox},
	}
	for _, hit := range driver.Snapshot().Hits {
		if want, ok := wants[hit.ID]; ok {
			if hit.Label != want.label || hit.Role != want.role {
				t.Errorf("hit %v = %q/%v, want %q/%v", hit.ID, hit.Label, hit.Role, want.label, want.role)
			}
			if hit.Role == gfx.RoleRadio && hit.Bounds.Width > 60 {
				t.Errorf("numeric choice should not stretch across the row: %+v", hit.Bounds)
			}
			delete(wants, hit.ID)
		}
	}
	if len(wants) > 0 {
		t.Fatalf("missing hits: %v", wants)
	}
}

func TestPreferencesDialogLayoutAcrossThemesAndLanguages(t *testing.T) {
	for _, theme := range []preferences.Theme{preferences.ClassicLight, preferences.ModernDark, preferences.Monokai} {
		for _, language := range []string{"en", "zh-CN"} {
			t.Run(fmt.Sprintf("%s/%s", theme, language), func(t *testing.T) {
				state, driver := startDriver(t)
				state.themeChoice, state.language, state.uiTextSize = theme, language, "large"
				state.resolveInterfaceLanguage()
				state.command("Preferences...")
				for _, size := range [][2]int{{640, 400}, {1280, 800}} {
					if err := driver.Resize(size[0], size[1]); err != nil {
						t.Fatal(err)
					}
					for _, id := range []gfx.ID{preferencesGeneralID, preferencesSessionID, preferencesEditingID, preferencesViewID, preferencesSymbolsID, preferencesPrintID, preferencesPrintBandsID, preferencesPrintFontsID, preferencesShortcutsID, preferencesAboutID} {
						clickID(t, driver, id)
						checkPreferencesLayout(t, driver, state.preferencesPage)
						if id == preferencesPrintBandsID {
							clickID(t, driver, printVariableButtonID)
							checkPreferencesLayout(t, driver, state.preferencesPage)
							clickID(t, driver, printVariableScope.At(0))
						}
					}
				}
			})
		}
	}
}

func checkPreferencesLayout(t *testing.T, driver *app.Driver, pageIndex int) {
	t.Helper()
	snapshot := driver.Snapshot()
	if problems := headless.CheckLayout(snapshot); len(problems) != 0 {
		t.Errorf("page %d at %dx%d: %+v", pageIndex, snapshot.Width, snapshot.Height, problems)
	}
	if pageIndex == preferencesAboutPage {
		platform := strings.TrimPrefix(diagnosticRows()[1], "Platform: ")
		found := false
		for _, hit := range snapshot.Hits {
			if hit.ID == updateBuildScope.At(1) {
				found = strings.Contains(hit.Label, platform)
				break
			}
		}
		if !found {
			t.Errorf("page %d at %dx%d: full platform diagnostics are unavailable", pageIndex, snapshot.Width, snapshot.Height)
		}
	}
	for _, text := range snapshot.Texts {
		if text.Layer < 4 || !strings.HasSuffix(text.Value, "…") {
			continue
		}
		if pageIndex == preferencesAboutPage && (strings.HasPrefix(text.Value, "Build Commit:") || strings.HasPrefix(text.Value, "构建提交：") || strings.HasPrefix(text.Value, "Platform:") || strings.HasPrefix(text.Value, "平台：") || strings.HasPrefix(text.Value, "Viva:")) {
			continue
		}
		t.Errorf("page %d at %dx%d: truncated label %q", pageIndex, snapshot.Width, snapshot.Height, text.Value)
	}
}

func TestCapturePreferencesDialogWhenRequested(t *testing.T) {
	output := os.Getenv("VIVAPAD_PREFERENCES_SHOTS")
	if output == "" {
		t.Skip("set VIVAPAD_PREFERENCES_SHOTS to capture Preferences")
	}
	state := newModel()
	state.command("Preferences...")
	session, err := headless.Open(newConfig(state), nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	for _, size := range []struct {
		name          string
		width, height int
	}{{"desktop", 1280, 800}, {"compact", 640, 400}} {
		if err := session.Resize(size.width, size.height); err != nil {
			t.Fatal(err)
		}
		if size.name == "compact" {
			clickID(t, session.Driver(), preferencesViewID)
		}
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			t.Fatalf("%s Preferences layout: %+v", size.name, problems)
		}
		if err := session.Screenshot(filepath.Join(output, "preferences-"+size.name+".png")); err != nil {
			t.Fatal(err)
		}
	}
	state.preferencesOpen = false
	state.invalidator.Invalidate()
	if err := session.Driver().Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, session.Driver(), menuScope.At(6))
	if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
		t.Fatalf("Settings menu layout: %+v", problems)
	}
	if err := session.Screenshot(filepath.Join(output, "preferences-menu-compact.png")); err != nil {
		t.Fatal(err)
	}

	// Also capture redesigned Chinese desktop Views for visual review.
	state.chineseUI = true
	if err := session.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	state.command("Preferences...")
	for _, shot := range []struct {
		file  string
		nav   gfx.ID
		theme preferences.Theme
	}{
		{"preferences-general-light.png", preferencesGeneralID, preferences.ClassicLight},
		{"preferences-view-light.png", preferencesViewID, preferences.ClassicLight},
		{"preferences-view-dark.png", preferencesViewID, preferences.ModernDark},
		{"preferences-view-monokai.png", preferencesViewID, preferences.Monokai},
		{"preferences-shortcuts-light.png", preferencesShortcutsID, preferences.ClassicLight},
		{"preferences-shortcuts-dark.png", preferencesShortcutsID, preferences.ModernDark},
		{"preferences-about-light.png", preferencesAboutID, preferences.ClassicLight},
		{"preferences-about-dark.png", preferencesAboutID, preferences.ModernDark},
	} {
		state.themeChoice = shot.theme
		state.invalidator.Invalidate()
		if err := session.Driver().Pump(); err != nil {
			t.Fatal(err)
		}
		clickID(t, session.Driver(), shot.nav)
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			t.Fatalf("%s layout problems: %+v", shot.file, problems)
		}
		if err := session.Screenshot(filepath.Join(output, shot.file)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPreferencesDialogDragResize(t *testing.T) {
	state, driver := startDriver(t)
	vp := gfx.Size{Width: 1280, Height: 860}
	if err := driver.Resize(int(vp.Width), int(vp.Height)); err != nil {
		t.Fatal(err)
	}
	state.chineseUI = true
	state.command("Preferences...")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	beforeW, beforeH := state.preferencesDialogSize(vp)
	var corner gfx.Rect
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == prefsResizeCornerID {
			corner = hit.Bounds
			break
		}
	}
	if corner.Width == 0 {
		t.Fatal("missing prefsResizeCornerID hit")
	}
	cx, cy := corner.X+corner.Width/2, corner.Y+corner.Height/2
	if err := driver.Press(cx, cy, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(cx+90, cy+70); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(cx+90, cy+70, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	afterW, afterH := state.preferencesDialogSize(vp)
	if afterW <= beforeW+80 || afterH <= beforeH+60 {
		t.Fatalf("corner drag did not expand dialog: before=(%v,%v) after=(%v,%v)", beforeW, beforeH, afterW, afterH)
	}
	clickID(t, driver, preferencesAboutID)
	checkPreferencesLayout(t, driver, preferencesAboutPage)

	var right gfx.Rect
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == prefsResizeRightID {
			right = hit.Bounds
			break
		}
	}
	if right.Width == 0 {
		t.Fatal("missing prefsResizeRightID hit")
	}
	rx, ry := right.X+right.Width/2, right.Y+right.Height/2
	if err := driver.Press(rx, ry, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(rx-40, ry); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(rx-40, ry, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	narrowW, _ := state.preferencesDialogSize(vp)
	if narrowW >= afterW {
		t.Fatalf("right edge drag did not shrink width: before=%v after=%v", afterW, narrowW)
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("resized About layout problems: %+v", problems)
	}

	// Verify all remaining 3 corners (top-left, top-right, bottom-left) and left/top/bottom edges.
	cornerCases := []struct {
		name             string
		id               gfx.ID
		dx, dy           float32
		wantWGT, wantHGT bool
	}{
		{"top-left expand", prefsResizeTopLeftID, -35, -35, true, true},
		{"top-right shrink-w expand-h", prefsResizeTopRightID, -25, -25, false, true},
		{"bottom-left shrink-w shrink-h", prefsResizeBottomLeftID, 30, -30, false, false},
		{"left edge expand", prefsResizeLeftID, -30, 0, true, false},
		{"top edge expand", prefsResizeTopID, 0, -25, false, true},
		{"bottom edge shrink", prefsResizeBottomID, 0, -20, false, false},
	}
	for _, tc := range cornerCases {
		t.Run(tc.name, func(t *testing.T) {
			w0, h0 := state.preferencesDialogSize(vp)
			var target gfx.Rect
			for _, hit := range driver.Snapshot().Hits {
				if hit.ID == tc.id {
					target = hit.Bounds
					break
				}
			}
			if target.Width == 0 {
				t.Fatalf("missing handle %v", tc.id)
			}
			hx, hy := target.X+target.Width/2, target.Y+target.Height/2
			if err := driver.Press(hx, hy, gfx.PointerButtonPrimary); err != nil {
				t.Fatal(err)
			}
			if err := driver.Move(hx+tc.dx, hy+tc.dy); err != nil {
				t.Fatal(err)
			}
			if err := driver.Release(hx+tc.dx, hy+tc.dy, gfx.PointerButtonPrimary); err != nil {
				t.Fatal(err)
			}
			w1, h1 := state.preferencesDialogSize(vp)
			if tc.dx != 0 && (w1 == w0 || (w1 > w0) != tc.wantWGT) {
				t.Fatalf("%s width change wrong: w0=%v w1=%v", tc.name, w0, w1)
			}
			if tc.dy != 0 && (h1 == h0 || (h1 > h0) != tc.wantHGT) {
				t.Fatalf("%s height change wrong: h0=%v h1=%v", tc.name, h0, h1)
			}
			if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
				t.Fatalf("%s layout problems: %+v", tc.name, problems)
			}
		})
	}

	// Ensure maximum clamped Preferences dialog keeps top resize handles clear of 36px custom titlebar WindowControls.
	state.prefsCustomWidth, state.prefsCustomHeight = 9999, 9999
	for _, checkSize := range [][2]int{{1280, 800}, {1160, 720}, {640, 400}} {
		if err := driver.Resize(checkSize[0], checkSize[1]); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		for _, id := range []gfx.ID{prefsResizeTopLeftID, prefsResizeTopRightID, prefsResizeTopID} {
			var bounds gfx.Rect
			for _, hit := range driver.Snapshot().Hits {
				if hit.ID == id {
					bounds = hit.Bounds
					break
				}
			}
			if bounds.Width == 0 || bounds.Y+bounds.Height/2 < menuHeight+4 {
				t.Fatalf("at %dx%d handle %v center Y=%v overlaps %vpx titlebar controls", checkSize[0], checkSize[1], id, bounds.Y+bounds.Height/2, menuHeight)
			}
		}
	}
}

func TestPreferencesCustomAdminSaveCacheDuration(t *testing.T) {
	origTimeout := privilegedsave.SessionIdleTimeout()
	t.Cleanup(func() {
		privilegedsave.SetSessionIdleTimeout(origTimeout)
	})

	path := filepath.Join(t.TempDir(), "session.json")
	state := newStartupModel(nil, path)
	state.chineseUI = true
	driver, err := app.NewDriver(newConfig(state), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()

	state.command("Preferences...")
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, preferencesSessionID)
	clickID(t, driver, adminSaveCacheInputID)
	if _, err := driver.ShortcutChord(primary(), 'a'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("45"); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, adminSaveCacheApplyID)
	if state.adminSaveCacheMinutes != 45 || privilegedsave.SessionIdleTimeout() != 45*time.Minute {
		t.Fatalf("custom cache minutes = %d timeout = %v", state.adminSaveCacheMinutes, privilegedsave.SessionIdleTimeout())
	}
	stored, err := preferences.Load(state.preferencesPath)
	if err != nil || stored.AdminSaveCacheMinutes != 45 {
		t.Fatalf("persisted admin cache = %+v, err=%v", stored.AdminSaveCacheMinutes, err)
	}

	// Test invalid inputs are rejected and previous value preserved.
	for _, bad := range []string{"2000", "abc"} {
		clickID(t, driver, adminSaveCacheInputID)
		if _, err := driver.ShortcutChord(primary(), 'a'); err != nil {
			t.Fatal(err)
		}
		if err := driver.Type(bad); err != nil {
			t.Fatal(err)
		}
		clickID(t, driver, adminSaveCacheApplyID)
		if state.adminSaveCacheMinutes != 45 || !strings.Contains(state.preferencesNotice, "1440") {
			t.Fatalf("invalid input %q accepted or bad notice: mins=%d notice=%q", bad, state.adminSaveCacheMinutes, state.preferencesNotice)
		}
	}

	// Test KeyEnter submits custom minutes.
	clickID(t, driver, adminSaveCacheInputID)
	if _, err := driver.ShortcutChord(primary(), 'a'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("120"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if state.adminSaveCacheMinutes != 120 || privilegedsave.SessionIdleTimeout() != 120*time.Minute {
		t.Fatalf("enter custom cache = %d timeout = %v", state.adminSaveCacheMinutes, privilegedsave.SessionIdleTimeout())
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("session layout problems: %+v", problems)
	}
}

func TestPreferencesEmbeddedShortcutsAndStartupUpdateLocation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.json")
	state := newStartupModel(nil, path)
	driver, err := app.NewDriver(newConfig(state), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	state.chineseUI = true
	state.command("Preferences...")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// General page should have Install vp button and NOT Check on startup toggle.
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == autoCheckUpdatesID {
			t.Fatal("autoCheckUpdatesID should be in About & Updates, not General")
		}
	}

	// Switch to About & Updates -> verify autoCheckUpdatesID works here.
	clickID(t, driver, preferencesAboutID)
	clickID(t, driver, autoCheckUpdatesID)
	if !state.autoCheckUpdates {
		t.Fatal("autoCheckUpdates did not toggle inside About & Updates")
	}

	// Switch to Shortcuts -> search, capture, and apply a custom shortcut cleanly.
	clickID(t, driver, preferencesShortcutsID)
	state.ensurePrefMapper().search.Insert("About VivaPad")
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if len(state.prefMapper.rows) == 0 {
		t.Fatal("embedded shortcut search returned no rows")
	}
	clickID(t, driver, prefMapperRows.At(0))
	clickID(t, driver, prefMapperCaptureID)
	if err := driver.Key(gfx.KeyF9, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	if !state.prefMapper.pending || state.prefMapper.failed {
		t.Fatalf("captured shortcut failed: %+v", state.prefMapper)
	}
	clickID(t, driver, prefMapperApplyID)
	if got := state.shortcuts.Binding(state.prefMapper.selected).Format("darwin"); got == "" {
		t.Fatal("applied embedded shortcut did not persist")
	}
	clickID(t, driver, preferencesCloseID)
	if state.prefMapper != nil {
		t.Fatal("closing Preferences did not clear prefMapper")
	}
}
