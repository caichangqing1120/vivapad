package main

import (
	"slices"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestNativeMenuBarHidesInWindowMenuAndShiftsLayout(t *testing.T) {
	state, driver := startDriver(t)
	if state.nativeMenuBar {
		t.Fatal("headless test model should start with nativeMenuBar=false")
	}

	snap := driver.Snapshot()
	foundMenu := false
	var newBtnBefore, editorBefore gfx.Rect
	for _, hit := range snap.Hits {
		switch hit.ID {
		case menuScope.At(0):
			foundMenu = true
		case newID:
			newBtnBefore = hit.Bounds
		case editorID:
			editorBefore = hit.Bounds
		}
	}
	if !foundMenu {
		t.Fatal("expected in-window menu bar hits when nativeMenuBar=false")
	}
	if newBtnBefore.Y < menuHeight || newBtnBefore.Y+newBtnBefore.Height > menuHeight+tabHeight {
		t.Fatalf("expected quick-edit New button in second row [%v, %v), got %+v", menuHeight, menuHeight+tabHeight, newBtnBefore)
	}
	if editorBefore.Y != menuHeight+tabHeight {
		t.Fatalf("expected 2-layer in-window menu editor at Y=%v, got %+v", menuHeight+tabHeight, editorBefore)
	}

	// Simulate active native macOS menu bar and verify in-window menu disappears
	// while tabs merge into the top custom titlebar row [0, tabHeight) and the
	// toolbar moves directly underneath [tabHeight, tabHeight+toolbarHeight).
	state.nativeMenuBar = true
	state.menuOpen = 0
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	snapNative := driver.Snapshot()
	var newBtnAfter, tabBarAfter, editorAfter gfx.Rect
	for _, hit := range snapNative.Hits {
		if hit.ID.Scope() == menuScope {
			t.Fatalf("in-window menu hit %+v must not render when nativeMenuBar=true", hit)
		}
		switch hit.ID {
		case newID:
			newBtnAfter = hit.Bounds
		case tabBarID:
			tabBarAfter = hit.Bounds
		case editorID:
			editorAfter = hit.Bounds
		}
	}
	if state.menuOpen != -1 {
		t.Fatalf("expected menuOpen=-1 when nativeMenuBar=true, got %d", state.menuOpen)
	}
	if tabBarAfter.Height != tabHeight || tabBarAfter.Y != 0 {
		t.Fatalf("expected merged titlebar tab strip at Y=0 height=%v, got %+v", tabHeight, tabBarAfter)
	}
	if newBtnAfter.Height == 0 || newBtnAfter.Y < tabHeight || newBtnAfter.Y+newBtnAfter.Height > tabHeight+toolbarHeight {
		t.Fatalf("expected toolbar below merged tab strip in [%v, %v), got %+v", tabHeight, tabHeight+toolbarHeight, newBtnAfter)
	}
	if editorAfter.Y != toolbarHeight+tabHeight {
		t.Fatalf("expected editor at Y=%v (was %+v), got %+v", toolbarHeight+tabHeight, editorBefore, editorAfter)
	}
}

func TestOpenPrimaryWindowSyncsNativeMenuBeforeAndAfterOpenWindow(t *testing.T) {
	state := newModel()
	var events []string
	var activeMenuCount int
	_, err := state.openPrimaryWindowWith(nil, func() (*app.Window, error) {
		events = append(events, "open")
		// Simulate Viva macOS viva_install_main_menu wiping NSApp.mainMenu to [App, Window].
		activeMenuCount = 2
		return nil, nil
	}, func() {
		events = append(events, "sync")
		activeMenuCount = 9 // [App, 7 VivaPad menus, Window]
	})
	if err != nil {
		t.Fatalf("openPrimaryWindowWith returned error: %v", err)
	}
	want := []string{"sync", "open", "sync"}
	if !slices.Equal(events, want) {
		t.Fatalf("startup sequence = %v, want %v", events, want)
	}
	if activeMenuCount != 9 {
		t.Fatalf("expected native menu bar re-installed after OpenWindow reset, got %d menus", activeMenuCount)
	}
}
