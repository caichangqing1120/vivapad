package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"vivapad/internal/document"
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

func TestTabContextMenuProtectsPinnedTabsAndDisablesWhenAllPinned(t *testing.T) {
	dir := t.TempDir()
	var paths []string
	for _, name := range []string{"p1.txt", "p2.txt", "u1.txt", "u2.txt"} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(name+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}

	state, driver := startDriver(t)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	if !state.openDocumentPaths(paths) {
		t.Fatalf("openDocumentPaths failed: %s", state.notice)
	}
	for i := len(state.space.Documents) - 1; i >= 0; i-- {
		if state.space.Documents[i].Path == "" {
			state.closeTab(i)
		}
	}
	if len(state.space.Documents) != 4 {
		t.Fatalf("open docs = %d, want 4", len(state.space.Documents))
	}
	docP1 := state.space.Documents[0]
	docP2 := state.space.Documents[1]
	docU1 := state.space.Documents[2]
	docU2 := state.space.Documents[3]

	// Pin p1 and p2 -> tab order [p1(pin), p2(pin), u1, u2].
	state.togglePinned(docP1, 0)
	state.togglePinned(docP2, 0)
	if !state.isPinned(docP1) || !state.isPinned(docP2) {
		t.Fatal("expected p1 and p2 to be pinned")
	}

	// 1. Right-click p1(pin) -> Close Tabs to the Right closes u1 & u2, NEVER p2(pin).
	state.openTabContextMenu(gfx.PointerEvent{X: 100, Y: 60}, docP1, -1)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("tab context layout issues: %+v", problems)
	}
	clickID(t, driver, tabContextItems.At(9)) // Close Tabs to the Right
	if len(state.space.Documents) != 2 || state.documentIndex(docP1) < 0 || state.documentIndex(docP2) < 0 {
		t.Fatalf("Close Tabs to the Right closed a pinned tab: remaining=%d", len(state.space.Documents))
	}
	if state.documentIndex(docU1) >= 0 || state.documentIndex(docU2) >= 0 {
		t.Fatal("Close Tabs to the Right did not close unpinned tabs on the right")
	}

	// 2. Right-click p1(pin) when only p2(pin) is to its right -> both Close Others & Close Right disabled.
	state.openTabContextMenu(gfx.PointerEvent{X: 100, Y: 60}, docP1, -1)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	for _, disabledID := range []gfx.ID{tabContextItems.At(2), tabContextItems.At(9)} {
		found := false
		for _, h := range driver.Snapshot().Hits {
			if h.ID == disabledID {
				found = true
				if !h.Disabled {
					t.Fatalf("expected item %v disabled when all other/right tabs are pinned", disabledID)
				}
			}
		}
		if !found {
			t.Fatalf("missing context menu item %v", disabledID)
		}
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}

	// 3. Open two unpinned tabs [p1(pin), p2(pin), u3, u4]; right-click u4 -> Close Other Tabs closes u3, keeps p1 & p2.
	docU3 := state.space.NewDocument()
	docU4 := state.space.NewDocument()
	state.openTabContextMenu(gfx.PointerEvent{X: 200, Y: 60}, docU4, -1)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, tabContextItems.At(2)) // Close Other Tabs
	if len(state.space.Documents) != 3 || state.documentIndex(docP1) < 0 || state.documentIndex(docP2) < 0 || state.documentIndex(docU4) < 0 || state.documentIndex(docU3) >= 0 {
		t.Fatalf("Close Other Tabs did not protect pinned tabs cleanly: docs=%d", len(state.space.Documents))
	}
}

func TestBatchCloseLeftRightAndOthersSkipPinnedTabs(t *testing.T) {
	state := newModel()
	p1 := state.space.Current()
	p2 := state.space.NewDocument()
	u1 := state.space.NewDocument()
	active := state.space.NewDocument()
	u2 := state.space.NewDocument()
	pRight := state.space.NewDocument()
	// Pin p1, p2, and explicitly mark pRight pinned on the right to verify right-side skip too.
	state.pinned[p1] = true
	state.pinned[p2] = true
	state.pinned[pRight] = true

	state.space.Select(state.documentIndex(active))
	state.showInActivePane(active)

	state.command("Close All to the Left")
	if state.documentIndex(p1) < 0 || state.documentIndex(p2) < 0 || state.documentIndex(u1) >= 0 {
		t.Fatalf("Close All to the Left failed to skip pinned tabs: p1=%d p2=%d u1=%d", state.documentIndex(p1), state.documentIndex(p2), state.documentIndex(u1))
	}

	state.command("Close All to the Right")
	if state.documentIndex(pRight) < 0 || state.documentIndex(u2) >= 0 {
		t.Fatalf("Close All to the Right failed to skip pinned tab: pRight=%d u2=%d", state.documentIndex(pRight), state.documentIndex(u2))
	}

	extra := state.space.NewDocument()
	state.space.Select(state.documentIndex(active))
	state.showInActivePane(active)
	state.command("Close Other Tabs")
	if state.documentIndex(p1) < 0 || state.documentIndex(p2) < 0 || state.documentIndex(pRight) < 0 || state.documentIndex(active) < 0 || state.documentIndex(extra) >= 0 {
		t.Fatalf("Close Other Tabs failed to preserve pinned tabs: len=%d", len(state.space.Documents))
	}
}

func TestTabContextMenuSplitPaneReloadAndCloseOthersKeepTargetPane(t *testing.T) {
	dir := t.TempDir()
	leftPath := filepath.Join(dir, "left.txt")
	rightAPath := filepath.Join(dir, "rightA.txt")
	rightBPath := filepath.Join(dir, "rightB.txt")
	for _, tc := range []struct{ p, body string }{
		{leftPath, "left-v1"},
		{rightAPath, "rightA-v1"},
		{rightBPath, "rightB-v1"},
	} {
		if err := os.WriteFile(tc.p, []byte(tc.body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	state, driver := startDriver(t)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	if !state.openDocumentPaths([]string{leftPath, rightAPath, rightBPath}) {
		t.Fatal(state.notice)
	}
	for i := len(state.space.Documents) - 1; i >= 0; i-- {
		if state.space.Documents[i].Path == "" {
			state.closeTab(i)
		}
	}
	leftDoc := state.space.Documents[0]
	rightADoc := state.space.Documents[1]
	rightBDoc := state.space.Documents[2]
	wantRightBPath := rightBDoc.Path

	state.splitEnabled = true
	state.paneDocs = [2]*document.Document{leftDoc, rightADoc}
	state.paneOwner[leftDoc] = 0
	state.paneOwner[rightADoc] = 1
	state.paneOwner[rightBDoc] = 1
	state.activatePane(0)
	state.space.Select(state.documentIndex(leftDoc))

	// Modify rightB on disk while left pane (pane 0) is active, then right-click rightB in pane 1 -> Reload from Disk.
	if err := os.WriteFile(rightBPath, []byte("rightB-reloaded"), 0o600); err != nil {
		t.Fatal(err)
	}
	state.openTabContextMenu(gfx.PointerEvent{X: 800, Y: 60}, rightBDoc, 1)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, tabContextItems.At(7)) // Reload from Disk

	if state.activePane != 1 {
		t.Fatalf("activePane after reloading right-pane tab = %d, want 1", state.activePane)
	}
	if state.paneDocs[0] != leftDoc || state.paneOwner[leftDoc] != 0 {
		t.Fatalf("left pane tab was hijacked by right-pane reload: paneDocs[0]=%v owner=%d", state.paneDocs[0].Name, state.paneOwner[leftDoc])
	}
	reloadedRightB := state.paneDocs[1]
	if reloadedRightB == nil || reloadedRightB.Path != wantRightBPath || reloadedRightB.Editor.String() != "rightB-reloaded" || state.paneOwner[reloadedRightB] != 1 {
		t.Fatalf("right pane reloaded doc mismatch: doc=%+v owner=%d", reloadedRightB, state.paneOwner[reloadedRightB])
	}

	// Pin leftDoc, reactivate pane 0, then right-click reloadedRightB in pane 1 -> Close Other Tabs.
	state.pinned[leftDoc] = true
	state.activatePane(0)
	state.space.Select(state.documentIndex(leftDoc))
	state.openTabContextMenu(gfx.PointerEvent{X: 800, Y: 60}, reloadedRightB, 1)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, tabContextItems.At(2)) // Close Other Tabs

	if state.activePane != 1 {
		t.Fatalf("activePane after right-pane Close Other Tabs = %d, want 1", state.activePane)
	}
	if state.paneDocs[0] != leftDoc || state.paneDocs[1] != reloadedRightB || state.documentIndex(rightADoc) >= 0 {
		t.Fatalf("split Close Other Tabs state unexpected: pane0=%v pane1=%v rightAIdx=%d", state.paneDocs[0].Name, state.paneDocs[1].Name, state.documentIndex(rightADoc))
	}
}
