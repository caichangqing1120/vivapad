package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestExpandedWorkspaceAutoRefreshesCreateRenameAndRemove(t *testing.T) {
	root := t.TempDir()
	state := newModel()
	if err := state.addFolderRoot(root); err != nil {
		t.Fatal(err)
	}
	canonical := state.folderRoots[0]
	state.folderExpanded[canonical] = true
	driver, err := app.NewDriver(newConfig(state), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	if state.folderWatcher == nil || state.folderWatching[canonical] == nil {
		t.Fatal("expanded root was not watched")
	}
	contains := func(path string) bool {
		for _, row := range state.folderRows() {
			if row.path == path {
				return true
			}
		}
		return false
	}
	wait := func(want, absent string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			if (want == "" || contains(want)) && (absent == "" || !contains(absent)) {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("tree did not refresh: want=%q absent=%q rows=%+v", want, absent, state.folderRows())
	}
	first := filepath.Join(canonical, "first.txt")
	if err := os.WriteFile(first, []byte("first"), 0600); err != nil {
		t.Fatal(err)
	}
	wait(first, "")
	renamed := filepath.Join(canonical, "renamed.txt")
	if err := os.Rename(first, renamed); err != nil {
		t.Fatal(err)
	}
	wait(renamed, first)
	if err := os.Remove(renamed); err != nil {
		t.Fatal(err)
	}
	wait("", renamed)
	state.activateFolderRow(folderRow{path: canonical, directory: true})
	if state.folderWatching[canonical] != nil {
		t.Fatal("collapsed root still holds a watch")
	}
	state.command("Folder as Workspace")
	if state.folderWatcher != nil {
		t.Fatal("hidden dock kept native watcher open")
	}
	state.command("Folder as Workspace")
	state.folderExpanded[canonical] = true
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.folderWatcher == nil || state.folderWatching[canonical] == nil {
		t.Fatal("reopened dock did not resume watching")
	}
}

func TestFolderWorkspaceRejectsReleaseAfterWatchedRowIsReplaced(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "z-last.txt"), []byte("target"), 0600); err != nil {
		t.Fatal(err)
	}
	state := newModel()
	draft := state.space.Current()
	draft.Editor.Insert("keep draft")
	if err := state.addFolderRoot(root); err != nil {
		t.Fatal(err)
	}
	canonical := state.folderRoots[0]
	state.folderExpanded[canonical] = true
	driver, err := app.NewDriver(newConfig(state), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	if err := driver.Resize(640, 400); err != nil {
		t.Fatal(err)
	}
	bounds := func(label string) gfx.Rect {
		for _, hit := range driver.Snapshot().Hits {
			if hit.ID.Scope() == folderRowScope && hit.Label == label {
				return hit.Bounds
			}
		}
		return gfx.Rect{}
	}
	pressed := bounds("Open z-last.txt")
	if pressed.Width == 0 || state.folderWatching[canonical] == nil {
		t.Fatal("fixture did not show and watch the pressed row")
	}
	x, y := pressed.X+pressed.Width/2, pressed.Y+pressed.Height/2
	if err := driver.Press(x, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a-first.txt"), []byte("replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for bounds("Open a-first.txt") != pressed && time.Now().Before(deadline) {
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if bounds("Open a-first.txt") != pressed {
		t.Fatal("filesystem notification did not replace the pressed row")
	}
	if err := driver.Release(x, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if state.space.Current() != draft || len(state.space.Documents) != 1 || draft.Editor.String() != "keep draft" || !draft.Dirty() {
		t.Fatalf("stale release opened %q or changed the draft", state.space.Current().Name)
	}
	clickLabeledControl(t, driver, "Open z-last.txt")
	opened := state.space.Current()
	if opened.Path != filepath.Join(canonical, "z-last.txt") || driver.Snapshot().Focused != editorID {
		t.Fatalf("fresh click opened %q with focus %v", opened.Path, driver.Snapshot().Focused)
	}
	if err := driver.Type("X"); err != nil {
		t.Fatal(err)
	}
	if opened.Editor.String() == "target" || draft.Editor.String() != "keep draft" {
		t.Fatal("the first edit after a fresh click did not reach the opened document")
	}
}

func TestFolderWorkspaceKeepsKeyboardFocusAfterWatchedRowMoves(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "z-last.txt"), []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	state, driver := startDriver(t)
	draft := state.space.Current()
	draft.Editor.Insert("keep draft")
	if err := state.addFolderRoot(root); err != nil {
		t.Fatal(err)
	}
	canonical := state.folderRoots[0]
	if err := driver.Resize(640, 400); err != nil {
		t.Fatal(err)
	}
	clickLabeledControl(t, driver, "Toggle folder "+filepath.Base(canonical))
	if err := driver.Key(gfx.KeyDown, 0); err != nil {
		t.Fatal(err)
	}
	last := filepath.Join(canonical, "z-last.txt")
	if state.folderSelected != last || driver.Snapshot().Focused.Scope() != folderRowScope || state.folderWatching[canonical] == nil {
		t.Fatal("fixture did not watch the root and focus the original file")
	}
	rowY := func(label string) (float32, bool) {
		for _, hit := range driver.Snapshot().Hits {
			if hit.ID.Scope() == folderRowScope && hit.Label == label {
				return hit.Bounds.Y, true
			}
		}
		return 0, false
	}
	before, visible := rowY("Open z-last.txt")
	if !visible {
		t.Fatal("focused row is not visible")
	}
	if err := os.WriteFile(filepath.Join(root, "a-first.txt"), []byte("sibling"), 0600); err != nil {
		t.Fatal(err)
	}
	moved := false
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if firstY, ok := rowY("Open a-first.txt"); ok && firstY == before {
			after, stillVisible := rowY("Open z-last.txt")
			moved = stillVisible && after > before
			if moved {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !moved {
		t.Fatal("filesystem notification did not move the focused row")
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if opened := state.space.Current(); opened.Path != last || opened.Editor.String() != "original" || driver.Snapshot().Focused != editorID {
		t.Fatalf("Enter after refresh opened %q with focus %v; want %q and editor focus", opened.Path, driver.Snapshot().Focused, last)
	}
	if draft.Editor.String() != "keep draft" || !draft.Dirty() {
		t.Fatal("opening the focused file changed the draft")
	}
}

func TestFolderWorkspaceRecoversFocusAfterWatchedRefresh(t *testing.T) {
	for _, tc := range []struct {
		name string
		mode string
	}{
		{name: "row moves past viewport", mode: "move"},
		{name: "row is removed", mode: "remove-file"},
		{name: "parent folder is removed", mode: "remove-branch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			child := filepath.Join(root, "src")
			targetDir := child
			if tc.mode == "remove-branch" {
				targetDir = filepath.Join(child, "nested")
			}
			if err := os.MkdirAll(targetDir, 0700); err != nil {
				t.Fatal(err)
			}
			write := func(dir, name string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0600); err != nil {
					t.Fatal(err)
				}
			}
			for i := range 24 {
				write(targetDir, fmt.Sprintf("file-%02d.txt", i))
			}
			write(targetDir, "z-last.txt")
			state, driver := startDriver(t)
			draft := state.space.Current()
			draft.Editor.Insert("keep draft")
			if err := state.addFolderRoot(root); err != nil {
				t.Fatal(err)
			}
			if err := driver.Resize(640, 400); err != nil {
				t.Fatal(err)
			}
			canonical := state.folderRoots[0]
			clickLabeledControl(t, driver, "Toggle folder "+filepath.Base(canonical))
			clickLabeledControl(t, driver, "Toggle folder src")
			if tc.mode == "remove-branch" {
				clickLabeledControl(t, driver, "Toggle folder nested")
			}
			if err := driver.Key(gfx.KeyEnd, 0); err != nil {
				t.Fatal(err)
			}
			focusedLabel := func() string {
				snapshot := driver.Snapshot()
				for _, hit := range snapshot.Hits {
					if hit.ID.Scope() == folderRowScope && hit.ID == snapshot.Focused {
						return hit.Label
					}
				}
				return ""
			}
			beforeOffset := state.folderOffset
			if focusedLabel() != "Open z-last.txt" || beforeOffset == 0 {
				t.Fatalf("fixture did not focus the last visible file: focused=%q offset=%d", focusedLabel(), beforeOffset)
			}
			var wantRows int
			var wantFocus, wantSelected string
			switch tc.mode {
			case "move":
				wantRows = len(state.folderRows()) + 1
				wantFocus = "Open z-last.txt"
				wantSelected = filepath.Join(canonical, "src", "z-last.txt")
				write(targetDir, "a-first.txt")
			case "remove-file":
				wantRows = len(state.folderRows()) - 1
				wantFocus = "Toggle folder src"
				wantSelected = filepath.Join(canonical, "src")
				if err := os.Remove(filepath.Join(targetDir, "z-last.txt")); err != nil {
					t.Fatal(err)
				}
			case "remove-branch":
				wantRows = 1
				wantFocus = "Toggle folder " + filepath.Base(canonical)
				wantSelected = canonical
				if err := os.RemoveAll(child); err != nil {
					t.Fatal(err)
				}
			}
			for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
				if err := driver.Pump(); err != nil {
					t.Fatal(err)
				}
				if len(state.folderRows()) == wantRows {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			if len(state.folderRows()) != wantRows {
				t.Fatalf("filesystem notification did not refresh the folder: rows=%d want=%d", len(state.folderRows()), wantRows)
			}
			if got := focusedLabel(); got != wantFocus || state.folderSelected != wantSelected || state.space.Current() != draft || draft.Editor.String() != "keep draft" {
				t.Fatalf("focus after refresh = %q (selected %q), want %q (%q); active document %q", got, state.folderSelected, wantFocus, wantSelected, state.space.Current().Name)
			}
			switch tc.mode {
			case "move":
				if state.folderOffset <= beforeOffset {
					t.Fatalf("surviving row was not scrolled into view: before=%d after=%d", beforeOffset, state.folderOffset)
				}
				if err := driver.Key(gfx.KeyEnter, 0); err != nil {
					t.Fatal(err)
				}
				if got := state.space.Current().Path; got != wantSelected || driver.Snapshot().Focused != editorID {
					t.Fatalf("Enter opened %q with focus %v; want %q and editor focus", got, driver.Snapshot().Focused, wantSelected)
				}
			case "remove-file":
				if err := driver.Key(gfx.KeyDown, 0); err != nil {
					t.Fatal(err)
				}
				if got := focusedLabel(); got != "Open file-00.txt" {
					t.Fatalf("keyboard navigation after ancestor fallback focused %q; want Open file-00.txt", got)
				}
			}
		})
	}
}

func TestFolderWorkspaceQueuedEnterForRemovedRowRecoversAncestorFocus(t *testing.T) {
	root := t.TempDir()
	child := filepath.Join(root, "src")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"first.txt", "second.txt"} {
		if err := os.WriteFile(filepath.Join(child, name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	state, driver := startDriver(t)
	draft := state.space.Current()
	draft.Editor.Insert("keep draft")
	if err := state.addFolderRoot(root); err != nil {
		t.Fatal(err)
	}
	if err := driver.Resize(640, 400); err != nil {
		t.Fatal(err)
	}
	canonical := state.folderRoots[0]
	canonicalChild := filepath.Join(canonical, "src")
	clickLabeledControl(t, driver, "Toggle folder "+filepath.Base(canonical))
	clickLabeledControl(t, driver, "Toggle folder src")
	if err := driver.Key(gfx.KeyDown, 0); err != nil {
		t.Fatal(err)
	}
	target := driver.Snapshot().Focused
	if target.Scope() != folderRowScope || state.folderSelected != filepath.Join(canonicalChild, "first.txt") {
		t.Fatalf("fixture did not focus first.txt: target=%v selected=%q", target, state.folderSelected)
	}
	if err := os.Remove(filepath.Join(child, "first.txt")); err != nil {
		t.Fatal(err)
	}
	state.refreshFolderTree()
	result := state.folderWorkspaceKey(gfx.KeyEvent{Key: gfx.KeyEnter, Target: target})
	if !result.Handled || !result.Repaint || !result.Focus.IsZero() || len(state.space.Documents) != 1 || state.space.Current() != draft || draft.Editor.String() != "keep draft" {
		t.Fatalf("queued Enter for removed row opened a file: result=%+v active=%q", result, state.space.Current().Name)
	}
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	snapshot := driver.Snapshot()
	var focused string
	for _, hit := range snapshot.Hits {
		if hit.ID.Scope() == folderRowScope && hit.ID == snapshot.Focused {
			focused = hit.Label
		}
	}
	if focused != "Toggle folder src" || state.folderSelected != canonicalChild || state.space.Current() != draft {
		t.Fatalf("repaint after rejected activation focused %q (selected %q); want Toggle folder src (%q)", focused, state.folderSelected, canonicalChild)
	}
}

func TestFolderWorkspaceManualScrollDoesNotSnapBackToFocusedRow(t *testing.T) {
	root := t.TempDir()
	for i := range 30 {
		path := filepath.Join(root, fmt.Sprintf("file-%02d.txt", i))
		if err := os.WriteFile(path, []byte("text"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	state, driver := startDriver(t)
	if err := state.addFolderRoot(root); err != nil {
		t.Fatal(err)
	}
	if err := driver.Resize(640, 400); err != nil {
		t.Fatal(err)
	}
	canonical := state.folderRoots[0]
	clickLabeledControl(t, driver, "Toggle folder "+filepath.Base(canonical))
	if err := driver.Key(gfx.KeyDown, 0); err != nil {
		t.Fatal(err)
	}
	if state.folderSelected != filepath.Join(canonical, "file-00.txt") || state.folderOffset != 0 {
		t.Fatalf("fixture did not focus first file at top: selected=%q offset=%d", state.folderSelected, state.folderOffset)
	}
	for range 5 {
		if err := driver.Scroll(gfx.ScrollEvent{X: 40, Y: 210, DeltaY: 120}); err != nil {
			t.Fatal(err)
		}
	}
	scrolled := state.folderOffset
	if scrolled < 5 {
		t.Fatalf("manual scroll did not advance folder offset: got %d", scrolled)
	}
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.folderOffset != scrolled {
		t.Fatalf("manual scroll snapped back after repaint: got %d want %d", state.folderOffset, scrolled)
	}
	// A watched refresh while the user has scrolled away must not snap back either.
	if err := os.WriteFile(filepath.Join(root, "file-30.txt"), []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if len(state.folderRows()) == 32 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(state.folderRows()) != 32 {
		t.Fatalf("watched refresh did not pick up new file: rows=%d", len(state.folderRows()))
	}
	if state.folderOffset != scrolled {
		t.Fatalf("manual scroll snapped back after watched refresh: got %d want %d", state.folderOffset, scrolled)
	}
}

func TestCollapsedBranchRereadsDiskAndWindowCloseReleasesWatches(t *testing.T) {
	root := t.TempDir()
	child := filepath.Join(root, "child")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	state := newModel()
	if err := state.addFolderRoot(root); err != nil {
		t.Fatal(err)
	}
	canonical := state.folderRoots[0]
	canonicalChild := filepath.Join(canonical, "child")
	state.folderExpanded[canonical], state.folderExpanded[canonicalChild] = true, true
	driver, err := app.NewDriver(newConfig(state), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	if state.folderWatching[canonical] == nil || state.folderWatching[canonicalChild] == nil {
		t.Fatalf("expanded ancestors were not watched: %+v", state.folderWatching)
	}
	state.activateFolderRow(folderRow{path: canonicalChild, directory: true})
	if state.folderWatching[canonicalChild] != nil || state.folderWatching[canonical] == nil {
		t.Fatalf("collapse did not release only its branch: %+v", state.folderWatching)
	}
	newFile := filepath.Join(canonicalChild, "while-collapsed.txt")
	if err := os.WriteFile(newFile, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	state.activateFolderRow(folderRow{path: canonicalChild, directory: true})
	found := false
	for _, row := range state.folderRows() {
		found = found || row.path == newFile
	}
	if !found || state.folderWatching[canonicalChild] == nil {
		t.Fatalf("reopened branch reused stale cache: rows=%+v watches=%+v", state.folderRows(), state.folderWatching)
	}
	driver.Close()
	if state.folderWatcher != nil || len(state.folderWatching) != 0 {
		t.Fatal("window close leaked folder watches")
	}
}

func TestFolderRefreshWorksAfterWatcherFailure(t *testing.T) {
	root := t.TempDir()
	state := newModel()
	if err := state.addFolderRoot(root); err != nil {
		t.Fatal(err)
	}
	canonical := state.folderRoots[0]
	state.folderExpanded[canonical] = true
	state.folderWatchUnavailable = true
	state.folderRows()
	if state.folderWatcher != nil {
		t.Fatal("simulated watcher failure unexpectedly created a watcher")
	}
	file := filepath.Join(canonical, "after-error.txt")
	if err := os.WriteFile(file, []byte("saved"), 0600); err != nil {
		t.Fatal(err)
	}
	state.refreshFolderTree()
	found := false
	for _, row := range state.folderRows() {
		found = found || row.path == file
	}
	if !found || state.folderWatcher == nil || state.folderWatching[canonical] == nil {
		t.Fatalf("manual refresh did not recover: found=%v watcher=%p watched=%+v", found, state.folderWatcher, state.folderWatching)
	}
	state.stopFolderWatching()
}

func TestManualFolderRefreshRebindsReplacedExpandedDirectory(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "root")
	branch := filepath.Join(root, "branch")
	if err := os.MkdirAll(branch, 0700); err != nil {
		t.Fatal(err)
	}
	state := newModel()
	if err := state.addFolderRoot(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(state.stopFolderWatching)
	root = state.folderRoots[0]
	branch = filepath.Join(root, "branch")
	state.folderExpanded[root], state.folderExpanded[branch] = true, true
	state.folderSelected = branch
	doc := state.space.Current()
	state.folderRows()
	old := state.folderWatching[branch]
	if old == nil {
		t.Fatal("expanded branch has no watch")
	}

	if err := os.Rename(branch, filepath.Join(base, "parked")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(branch, 0700); err != nil {
		t.Fatal(err)
	}
	// Refresh before the event loop consumes any notifications from the old watch.
	state.refreshFolderTree()
	state.folderRows()
	current := state.folderWatching[branch]
	if current == nil || os.SameFile(old, current) {
		t.Fatal("manual refresh left the expanded branch without a watch on its replacement")
	}
	if state.folderSelected != branch || !state.folderExpanded[root] || !state.folderExpanded[branch] || state.space.Current() != doc {
		t.Fatal("refresh changed selection, expansion, or the open document")
	}

	file := filepath.Join(branch, "after-refresh.txt")
	if err := os.WriteFile(file, []byte("saved"), 0600); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		state.consumeFolderChanges()
		for _, row := range state.folderRows() {
			if row.path == file {
				return
			}
		}
	}
	t.Fatal("the replacement watch did not refresh the listing after file creation")
}

func TestWorkspaceReopenRefreshesChangesWhileUnwatched(t *testing.T) {
	root := t.TempDir()
	oldPath, newPath := filepath.Join(root, "old.txt"), filepath.Join(root, "new.txt")
	if err := os.WriteFile(oldPath, []byte("saved"), 0600); err != nil {
		t.Fatal(err)
	}
	state := newModel()
	if err := state.addFolderRoot(root); err != nil {
		t.Fatal(err)
	}
	canonical := state.folderRoots[0]
	state.folderExpanded[canonical] = true
	driver, err := app.NewDriver(newConfig(state), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	rows := func() (old, fresh bool) {
		for _, hit := range driver.Snapshot().Hits {
			old = old || hit.Label == "Open old.txt"
			fresh = fresh || hit.Label == "Open new.txt"
		}
		return old, fresh
	}
	if old, fresh := rows(); !old || fresh || state.folderWatching[canonical] == nil {
		t.Fatal("initial expanded tree was not shown and watched")
	}
	clickID(t, driver, folderCloseID)
	if state.folderVisible || state.folderWatcher != nil {
		t.Fatal("closing the dock did not stop watching")
	}
	if err := os.Rename(oldPath, newPath); err != nil {
		t.Fatal(err)
	}
	state.command("Folder as Workspace")
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if old, fresh := rows(); old || !fresh || state.folderWatching[canonical] == nil {
		t.Fatalf("reopened dock used stale rows: old=%v new=%v watched=%v", old, fresh, state.folderWatching[canonical])
	}
}

func TestExpandedWorkspaceWatchesReplacementAtTheSamePath(t *testing.T) {
	base := t.TempDir()
	root, replacement := filepath.Join(base, "root"), filepath.Join(base, "replacement")
	branch := filepath.Join(root, "branch")
	for _, path := range []string{branch, replacement} {
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(replacement, "replacement.txt"), []byte("new folder"), 0600); err != nil {
		t.Fatal(err)
	}
	state := newModel()
	if err := state.addFolderRoot(root); err != nil {
		t.Fatal(err)
	}
	canonical := state.folderRoots[0]
	canonicalBranch := filepath.Join(canonical, "branch")
	state.folderExpanded[canonical], state.folderExpanded[canonicalBranch] = true, true
	driver, err := app.NewDriver(newConfig(state), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	if err := os.Rename(branch, filepath.Join(base, "parked")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, branch); err != nil {
		t.Fatal(err)
	}
	waitForRow := func(name string) {
		t.Helper()
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			for _, hit := range driver.Snapshot().Hits {
				if hit.Label == "Open "+name {
					return
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("expanded replacement did not show %q", name)
	}
	waitForRow("replacement.txt")
	if err := os.WriteFile(filepath.Join(branch, "later.txt"), []byte("another change"), 0600); err != nil {
		t.Fatal(err)
	}
	waitForRow("later.txt")
}

func TestFolderWatchDebounceWindowCoalescesBursts(t *testing.T) {
	start := time.Now()
	deadline := start.Add(folderWatchDebounce)
	if folderRefreshDue(start.Add(10*time.Millisecond), deadline, true, false) {
		t.Fatal("refresh ran before the debounce window elapsed")
	}
	if !folderRefreshDue(deadline, deadline, true, false) {
		t.Fatal("refresh did not run at the debounce deadline")
	}
	if !folderRefreshDue(start.Add(10*time.Millisecond), deadline, true, true) {
		t.Fatal("forced keyboard refresh ignored a pending notification")
	}
	if folderRefreshDue(deadline, deadline, false, true) {
		t.Fatal("forced refresh ran without a pending notification")
	}
}
