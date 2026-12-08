package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

func TestTabContextMenuCompleteActionsAndLayout(t *testing.T) {
	dir := t.TempDir()
	path1 := filepath.Join(dir, "alpha.txt")
	path2 := filepath.Join(dir, "beta.txt")
	path3 := filepath.Join(dir, "gamma.txt")
	for _, tc := range []struct {
		p, body string
	}{
		{path1, "alpha-v1\n"},
		{path2, "beta-v1\n"},
		{path3, "gamma-v1\n"},
	} {
		if err := os.WriteFile(tc.p, []byte(tc.body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	state, driver := startDriver(t)
	if !state.openDocumentPaths([]string{path1, path2, path3}) {
		t.Fatalf("failed to open fixture files: %s", state.notice)
	}
	// Close initial blank tab if still present so we have exactly [alpha, beta, gamma].
	for i := len(state.space.Documents) - 1; i >= 0; i-- {
		if state.space.Documents[i].Path == "" {
			state.closeTab(i)
		}
	}
	if len(state.space.Documents) != 3 {
		t.Fatalf("open docs = %d, want 3", len(state.space.Documents))
	}
	docAlpha := state.space.Documents[0]
	docBeta := state.space.Documents[1]

	revealed := ""
	state.revealPath = func(path string) error {
		revealed = path
		return nil
	}

	// Verify layout at desktop (1280x800) and compact (640x400) in both EN and ZH without overflow.
	for _, chinese := range []bool{false, true} {
		state.chineseUI = chinese
		for _, sz := range []struct{ w, h int }{{1280, 800}, {640, 400}} {
			if err := driver.Resize(sz.w, sz.h); err != nil {
				t.Fatal(err)
			}
			state.openTabContextMenu(gfx.PointerEvent{
				X: float32(sz.w) - 20, Y: float32(sz.h) - 20,
				Target: tabScope.At(state.tabHitIndex(docAlpha)),
			}, docAlpha, -1)
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			snap := driver.Snapshot()
			for idx := 0; idx < 10; idx++ {
				if !snapshotHasHit(snap, tabContextItems.At(idx)) {
					t.Fatalf("zh=%t %dx%d: missing tabContextItems.At(%d)", chinese, sz.w, sz.h, idx)
				}
			}
			if problems := headless.CheckLayout(snap); len(problems) != 0 {
				t.Fatalf("zh=%t %dx%d tab context menu layout issues: %+v", chinese, sz.w, sz.h, problems)
			}
		}
	}

	state.chineseUI = false
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}

	// 1. Copy Full Path
	state.openTabContextMenu(gfx.PointerEvent{X: 120, Y: 60}, docBeta, -1)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, tabContextItems.At(4))
	if got := driver.Clipboard(); got != docBeta.Path {
		t.Fatalf("Copy Full Path clipboard = %q, want %q", got, docBeta.Path)
	}

	// 2. Copy Filename
	state.openTabContextMenu(gfx.PointerEvent{X: 120, Y: 60}, docBeta, -1)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, tabContextItems.At(5))
	if got := driver.Clipboard(); got != "beta.txt" {
		t.Fatalf("Copy Filename clipboard = %q, want %q", got, "beta.txt")
	}

	// 3. Reveal in Folder
	state.openTabContextMenu(gfx.PointerEvent{X: 120, Y: 60}, docBeta, -1)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, tabContextItems.At(6))
	if revealed != docBeta.Path {
		t.Fatalf("Reveal in Folder path = %q, want %q", revealed, docBeta.Path)
	}

	// 4. Reload from Disk
	if err := os.WriteFile(docBeta.Path, []byte("beta-reloaded\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	state.openTabContextMenu(gfx.PointerEvent{X: 120, Y: 60}, docBeta, -1)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, tabContextItems.At(7))
	docBeta = state.space.Current()
	if got := docBeta.Editor.String(); got != "beta-reloaded\n" {
		t.Fatalf("Reload from Disk content = %q, want %q", got, "beta-reloaded\n")
	}

	// 5. Pin / Unpin Tab
	state.openTabContextMenu(gfx.PointerEvent{X: 120, Y: 60}, docBeta, -1)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, tabContextItems.At(8))
	if !state.isPinned(docBeta) {
		t.Fatal("Pin Tab did not pin target doc")
	}
	state.openTabContextMenu(gfx.PointerEvent{X: 120, Y: 60}, docBeta, -1)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, tabContextItems.At(8))
	if state.isPinned(docBeta) {
		t.Fatal("Unpin Tab did not unpin target doc")
	}

	// 6. Close Tabs to the Right (open menu on first tab -> closes the 2 tabs to its right)
	firstDoc := state.space.Documents[0]
	state.openTabContextMenu(gfx.PointerEvent{X: 120, Y: 60}, firstDoc, -1)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, tabContextItems.At(9))
	if len(state.space.Documents) != 1 || state.space.Documents[0] != firstDoc {
		t.Fatalf("Close Tabs to the Right left %d tabs, want 1 (%s)", len(state.space.Documents), firstDoc.Name)
	}

	// 7. Untitled tab disables Copy Full Path / Reveal / Reload while keeping Copy Filename enabled.
	untitled := state.space.NewDocument()
	state.openTabContextMenu(gfx.PointerEvent{X: 120, Y: 60}, untitled, -1)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	snap := driver.Snapshot()
	for _, disabledIdx := range []int{4, 6, 7} {
		for _, h := range snap.Hits {
			if h.ID == tabContextItems.At(disabledIdx) && !h.Disabled {
				t.Fatalf("untitled tab context item %d should be disabled", disabledIdx)
			}
		}
	}
	clickID(t, driver, tabContextItems.At(5))
	if got := driver.Clipboard(); got != untitled.Name {
		t.Fatalf("untitled Copy Filename = %q, want %q", got, untitled.Name)
	}
}
