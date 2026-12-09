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
	foundAppMenu := false
	var newBtnA, tabBarA, editorA gfx.Rect
	for _, hit := range snap.Hits {
		switch hit.ID {
		case winAppMenuButtonID:
			foundAppMenu = true
		case tabBarID:
			tabBarA = hit.Bounds
		case newID:
			newBtnA = hit.Bounds
		case editorID:
			editorA = hit.Bounds
		}
	}
	if !foundAppMenu {
		t.Fatal("expected Scheme A winAppMenuButtonID when nativeMenuBar=false")
	}
	if tabBarA.Y != 0 || tabBarA.Height != menuHeight {
		t.Fatalf("expected Scheme A titlebar tab strip at Y=0 H=%v, got %+v", menuHeight, tabBarA)
	}
	if newBtnA.Y < menuHeight || newBtnA.Y+newBtnA.Height > menuHeight+toolbarHeight {
		t.Fatalf("expected Scheme A toolbar New button in second row [%v, %v), got %+v", menuHeight, menuHeight+toolbarHeight, newBtnA)
	}
	if editorA.Y != menuHeight+toolbarHeight {
		t.Fatalf("expected Scheme A editor at Y=%v, got %+v", menuHeight+toolbarHeight, editorA)
	}

	// Verify Scheme B (in-window horizontal menu bar + pure Layer 2 tab bar, Y=70).
	state.winHeaderScheme = "B"
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	snapB := driver.Snapshot()
	foundMenu := false
	var editorBefore gfx.Rect
	for _, hit := range snapB.Hits {
		switch hit.ID {
		case menuScope.At(0):
			foundMenu = true
		case editorID:
			editorBefore = hit.Bounds
		}
	}
	if !foundMenu {
		t.Fatal("expected Scheme B in-window menu bar hits when nativeMenuBar=false")
	}
	if editorBefore.Y != menuHeight+tabHeight {
		t.Fatalf("expected Scheme B 2-layer editor at Y=%v, got %+v", menuHeight+tabHeight, editorBefore)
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
		if hit.ID.Scope() == menuScope || hit.ID == winAppMenuButtonID {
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
