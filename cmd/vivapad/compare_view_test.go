package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
)

func TestCompareOptionsHunkApplyAndClipboard(t *testing.T) {
	state, driver := startDriver(t)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	leftDoc := state.space.Current()
	leftDoc.Editor.Insert("line1\n  ALPHA\nline3\n")
	rightDoc := state.space.NewDocument()
	state.showInActivePane(rightDoc)
	rightDoc.Editor.Insert("line1\nalpha\nmodified\n")

	// Start comparison via tab right-click "Compare with Active Tab".
	leftHitID := tabScope.At(state.tabHitIndex(leftDoc))
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	snap := driver.Snapshot()
	var leftTabRect gfx.Rect
	found := false
	for _, h := range snap.Hits {
		if h.ID == leftHitID {
			leftTabRect = h.Bounds
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("missing hit for left tab %v", leftHitID)
	}
	if err := driver.ClickButton(leftTabRect.X+20, leftTabRect.Y+leftTabRect.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if !state.tabContext.state.IsOpen() {
		t.Fatal("expected tab context menu to open on secondary click")
	}
	clickID(t, driver, tabContextItems.At(0))
	if state.comparison == nil || !state.splitEnabled {
		t.Fatalf("expected active comparison after tab context compare, notice=%q", state.notice)
	}
	if got := len(state.comparison.result.Hunks); got != 1 {
		t.Fatalf("initial hunks = %d, want 1", got)
	}

	// Step to hunk and apply Left -> Right, then Undo.
	clickID(t, driver, compareNextID)
	if state.comparison.current != 0 {
		t.Fatalf("current hunk = %d, want 0", state.comparison.current)
	}
	clickID(t, driver, compareApplyRightID)
	if got := rightDoc.Editor.String(); got != "line1\n  ALPHA\nline3\n" {
		t.Fatalf("after Apply Right = %q", got)
	}
	if !rightDoc.Editor.Undo() {
		t.Fatal("expected single-step Undo after Apply Right")
	}
	if got := rightDoc.Editor.String(); got != "line1\nalpha\nmodified\n" {
		t.Fatalf("after Undo = %q", got)
	}
	state.comparison.forceRefresh = true
	state.comparison.refresh()

	// Test Ignore Whitespace & Ignore Case options isolate only line3 vs modified.
	rightDoc.Editor.SetSelection(text.Range{Start: 0, End: rightDoc.Editor.RuneCount()})
	rightDoc.Editor.Insert("line1\nalpha\nline3\n")
	state.comparison.refresh()
	if len(state.comparison.result.Hunks) != 1 {
		t.Fatalf("expected 1 diff before ignore toggles, got %d", len(state.comparison.result.Hunks))
	}
	clickID(t, driver, compareOptionsID)
	clickID(t, driver, compareSpaceID)
	clickID(t, driver, compareCaseID)
	if len(state.comparison.result.Hunks) != 0 {
		t.Fatalf("expected 0 diffs with Space+Case ignored, got %v", state.comparison.result.Hunks)
	}

	// Layout check in zh-CN while compare bar is visible.
	state.chineseUI = true
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("compare zh-CN layout problems: %+v", problems)
	}

	clickID(t, driver, compareCloseID)
	if state.comparison != nil {
		t.Fatal("expected compareCloseID to exit comparison")
	}

	// Compare with Clipboard.
	origClip := readCompareClipboard
	readCompareClipboard = func() (string, error) {
		return "line1\r\nalpha\r\nclipboard\r\n", nil
	}
	defer func() { readCompareClipboard = origClip }()
	state.command(compareClipboardCommand)
	if state.comparison == nil || !state.comparison.clipboard {
		t.Fatalf("expected active clipboard comparison, notice=%q", state.notice)
	}
	if len(state.comparison.result.Hunks) != 1 {
		t.Fatalf("clipboard compare hunks = %d, want 1", len(state.comparison.result.Hunks))
	}
}

func openCompareFixtureDoc(t *testing.T, state *model, path string) *document.Document {
	t.Helper()
	want := filepath.Base(path)
	for _, doc := range state.space.Documents {
		if doc.Path != "" && filepath.Base(doc.Path) == want {
			return doc
		}
	}
	t.Fatalf("document %q not open", path)
	return nil
}

func writeCompareFixtureFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestCompareSwapAndTargetKeepActivePaneCurrentDoc(t *testing.T) {
	t.Run("swap keeps active document and save undo target", func(t *testing.T) {
		dir := t.TempDir()
		leftPath := filepath.Join(dir, "left.txt")
		rightPath := filepath.Join(dir, "right.txt")
		writeCompareFixtureFile(t, leftPath, "left-base\n")
		writeCompareFixtureFile(t, rightPath, "right-base\n")
		state := newStartupModel([]string{leftPath, rightPath}, filepath.Join(dir, "session.json"))
		left := openCompareFixtureDoc(t, state, leftPath)
		right := openCompareFixtureDoc(t, state, rightPath)
		state.splitEnabled, state.splitHorizontal = true, false
		state.paneDocs = [2]*document.Document{left, right}
		state.paneOwner[left], state.paneOwner[right] = 0, 1
		state.activePane = 1
		state.space.Select(state.documentIndex(right))
		state.command(compareSplitCommand)
		if state.comparison == nil || state.activeComparison() == nil {
			t.Fatalf("compare split did not start: %q", state.notice)
		}

		state.swapComparisonSides(state.comparison)
		if state.comparison.docs != [2]*document.Document{right, left} || state.paneDocs != [2]*document.Document{right, left} {
			t.Fatalf("swap sides mismatch: docs=%v panes=%v", state.comparison.docs, state.paneDocs)
		}
		if state.activePane != 0 || state.space.Current() != right || state.paneDocument(state.activePane) != right {
			t.Fatalf("after swap activePane=%d current=%q pane=%q, want active right doc",
				state.activePane, state.space.Current().Name, state.paneDocument(state.activePane).Name)
		}
		if state.activeComparison() == nil {
			t.Fatal("comparison hidden after swap")
		}

		right.Editor.ClearHistory()
		right.Editor.MoveTo(right.Editor.RuneCount(), false)
		right.Editor.Insert("saved-on-right\n")
		state.command("Save")
		if got, err := os.ReadFile(rightPath); err != nil || string(got) != "right-base\nsaved-on-right\n" {
			t.Fatalf("save wrote wrong document: right=%q err=%v", got, err)
		}
		if got, err := os.ReadFile(leftPath); err != nil || string(got) != "left-base\n" {
			t.Fatalf("save touched inactive document: left=%q err=%v", got, err)
		}
		state.command("Undo")
		if right.Editor.String() != "right-base\n" {
			t.Fatalf("undo did not target active pane document: %q", right.Editor.String())
		}
		if left.Editor.String() != "left-base\n" {
			t.Fatalf("undo changed inactive document: %q", left.Editor.String())
		}
	})

	t.Run("target change keeps left active document", func(t *testing.T) {
		dir := t.TempDir()
		leftPath := filepath.Join(dir, "left.txt")
		rightPath := filepath.Join(dir, "right.txt")
		thirdPath := filepath.Join(dir, "third.txt")
		writeCompareFixtureFile(t, leftPath, "left-base\n")
		writeCompareFixtureFile(t, rightPath, "right-base\n")
		writeCompareFixtureFile(t, thirdPath, "third-base\n")
		state := newStartupModel([]string{leftPath, rightPath, thirdPath}, filepath.Join(dir, "session.json"))
		left := openCompareFixtureDoc(t, state, leftPath)
		right := openCompareFixtureDoc(t, state, rightPath)
		third := openCompareFixtureDoc(t, state, thirdPath)
		state.splitEnabled, state.splitHorizontal = true, false
		state.paneDocs = [2]*document.Document{left, right}
		state.paneOwner[left], state.paneOwner[right] = 0, 1
		state.activePane = 0
		state.space.Select(state.documentIndex(left))
		state.command(compareSplitCommand)

		state.setCompareTarget(state.comparison, third)
		if state.comparison.docs != [2]*document.Document{left, third} || state.paneDocs != [2]*document.Document{left, third} {
			t.Fatalf("target change mismatch: docs=%v panes=%v", state.comparison.docs, state.paneDocs)
		}
		if state.activePane != 0 || state.space.Current() != left || state.paneDocument(state.activePane) != left {
			t.Fatalf("after target change activePane=%d current=%q pane=%q, want active left doc",
				state.activePane, state.space.Current().Name, state.paneDocument(state.activePane).Name)
		}
		if state.activeComparison() == nil {
			t.Fatal("comparison hidden after target change")
		}

		left.Editor.ClearHistory()
		left.Editor.MoveTo(left.Editor.RuneCount(), false)
		left.Editor.Insert("left-change\n")
		state.command("Save")
		if got, err := os.ReadFile(leftPath); err != nil || string(got) != "left-base\nleft-change\n" {
			t.Fatalf("save wrote wrong document: left=%q err=%v", got, err)
		}
		if got, err := os.ReadFile(thirdPath); err != nil || string(got) != "third-base\n" {
			t.Fatalf("save touched comparison target: third=%q err=%v", got, err)
		}
		state.command("Undo")
		if left.Editor.String() != "left-base\n" {
			t.Fatalf("undo did not target active left document: %q", left.Editor.String())
		}
		if third.Editor.String() != "third-base\n" {
			t.Fatalf("undo changed comparison target: %q", third.Editor.String())
		}
	})

	t.Run("target change on active right pane follows new target", func(t *testing.T) {
		dir := t.TempDir()
		leftPath := filepath.Join(dir, "left.txt")
		rightPath := filepath.Join(dir, "right.txt")
		thirdPath := filepath.Join(dir, "third.txt")
		writeCompareFixtureFile(t, leftPath, "left-base\n")
		writeCompareFixtureFile(t, rightPath, "right-base\n")
		writeCompareFixtureFile(t, thirdPath, "third-base\n")
		state := newStartupModel([]string{leftPath, rightPath, thirdPath}, filepath.Join(dir, "session.json"))
		left := openCompareFixtureDoc(t, state, leftPath)
		right := openCompareFixtureDoc(t, state, rightPath)
		third := openCompareFixtureDoc(t, state, thirdPath)
		state.splitEnabled, state.splitHorizontal = true, false
		state.paneDocs = [2]*document.Document{left, right}
		state.paneOwner[left], state.paneOwner[right] = 0, 1
		state.activePane = 1
		state.space.Select(state.documentIndex(right))
		state.command(compareSplitCommand)

		state.setCompareTarget(state.comparison, third)
		if state.activePane != 1 || state.space.Current() != third || state.paneDocument(state.activePane) != third {
			t.Fatalf("after right-pane target change activePane=%d current=%q pane=%q, want target",
				state.activePane, state.space.Current().Name, state.paneDocument(state.activePane).Name)
		}
		if state.activeComparison() == nil {
			t.Fatal("comparison hidden after right-pane target change")
		}
	})
}

func TestComparePreviewSwapPreservesSnapshotAcrossSourcesAndTabCounts(t *testing.T) {
	for _, source := range []string{"saved", "clipboard", "gitHead"} {
		for _, multiTab := range []bool{false, true} {
			name := source + "/single-tab"
			if multiTab {
				name = source + "/multi-tab"
			}
			t.Run(name, func(t *testing.T) {
				dir := t.TempDir()
				livePath := filepath.Join(dir, "live.txt")
				snapshotText := "line1\n" + source + "\n"
				liveText := "line1\nlive\n"
				diskText := liveText
				if source == "saved" {
					diskText = snapshotText
				}
				writeCompareFixtureFile(t, livePath, diskText)
				paths := []string{livePath}
				var other *document.Document
				if multiTab {
					otherPath := filepath.Join(dir, "other.txt")
					writeCompareFixtureFile(t, otherPath, "line1\nother\n")
					paths = append(paths, otherPath)
				}
				state := newStartupModel(paths, filepath.Join(dir, "session.json"))
				live := openCompareFixtureDoc(t, state, livePath)
				if multiTab {
					other = openCompareFixtureDoc(t, state, filepath.Join(dir, "other.txt"))
				}
				state.splitEnabled = false
				state.activePane = 0
				state.space.Select(state.documentIndex(live))
				state.showInActivePane(live)
				if source == "saved" {
					live.Editor.SetSelection(text.Range{Start: 0, End: live.Editor.RuneCount()})
					live.Editor.Insert(liveText)
				}
				switch source {
				case "saved":
					state.command(compareSavedCommand)
				case "clipboard":
					snapshotText = "line1\nclipboard\n"
					origRead := readCompareClipboard
					readCompareClipboard = func() (string, error) {
						return "line1\r\nclipboard\r\n", nil
					}
					t.Cleanup(func() { readCompareClipboard = origRead })
					state.command(compareClipboardCommand)
				case "gitHead":
					origRead := readGitHeadFileCached
					readGitHeadFileCached = func(_ context.Context, _ string) (string, error) {
						return snapshotText, nil
					}
					t.Cleanup(func() { readGitHeadFileCached = origRead })
					state.command(compareGitHeadCommand)
				}
				view := state.comparison
				if view == nil || !view.isPreview() {
					t.Fatalf("preview compare did not start: notice=%q", state.notice)
				}
				switch source {
				case "saved":
					if !view.saved {
						t.Fatal("saved preview flag missing")
					}
				case "clipboard":
					if !view.clipboard {
						t.Fatal("clipboard preview flag missing")
					}
				case "gitHead":
					if !view.gitHead {
						t.Fatal("git HEAD preview flag missing")
					}
				}
				oldSavedPane := view.savedPane
				oldLiveSide := 1 - oldSavedPane
				if view.docs[oldLiveSide] != live || view.docs[oldSavedPane] != nil {
					t.Fatalf("preview baseline docs = %v, want live on %d and snapshot on %d", view.docs, oldLiveSide, oldSavedPane)
				}
				if view.values[oldSavedPane] != snapshotText {
					t.Fatalf("preview snapshot = %q, want %q", view.values[oldSavedPane], snapshotText)
				}

				state.swapComparisonSides(view)
				if !view.isPreview() {
					t.Fatal("preview swap dropped preview mode")
				}
				switch source {
				case "saved":
					if !view.saved || view.clipboard || view.gitHead || view.historyLabel != "" {
						t.Fatalf("saved preview source not preserved: %+v", view)
					}
				case "clipboard":
					if !view.clipboard || view.saved || view.gitHead {
						t.Fatalf("clipboard preview source not preserved: %+v", view)
					}
				case "gitHead":
					if !view.gitHead || view.saved || view.clipboard {
						t.Fatalf("git HEAD preview source not preserved: %+v", view)
					}
				}
				if view.savedPane != 1-oldSavedPane {
					t.Fatalf("savedPane = %d, want %d", view.savedPane, 1-oldSavedPane)
				}
				if view.docs[view.savedPane] != nil || view.docs[1-view.savedPane] != live {
					t.Fatalf("swapped docs = %v, want snapshot on %d and live on %d", view.docs, view.savedPane, 1-view.savedPane)
				}
				if view.values[view.savedPane] != snapshotText {
					t.Fatalf("swapped snapshot = %q, want %q", view.values[view.savedPane], snapshotText)
				}
				if state.activeComparison() != view {
					t.Fatal("preview comparison hidden after swap")
				}
				if state.space.Current() != live || state.paneDocument(state.activePane) != live {
					t.Fatalf("after preview swap activePane=%d current=%q pane=%q, want live doc",
						state.activePane, state.space.Current().Name, state.paneDocument(state.activePane).Name)
				}
				if multiTab && (other == nil || view.docs[1-view.savedPane] == other || state.space.Current() == other) {
					t.Fatal("preview swap replaced live document with another tab")
				}
				if state.compareEditor(view, view.savedPane) != &view.preview {
					t.Fatal("preview snapshot no longer uses read-only preview editor")
				}
				if state.compareEditor(view, 1-view.savedPane) == &view.preview {
					t.Fatal("live side incorrectly uses read-only preview editor")
				}

				// Swapping back restores the original orientation and snapshot.
				state.swapComparisonSides(view)
				if view.savedPane != oldSavedPane || view.docs[oldLiveSide] != live || view.docs[oldSavedPane] != nil {
					t.Fatalf("second swap did not restore orientation: savedPane=%d docs=%v", view.savedPane, view.docs)
				}
				if view.values[oldSavedPane] != snapshotText || state.activeComparison() != view {
					t.Fatal("second swap lost snapshot or hid comparison")
				}
				state.command(clearCompareCommand)
				if state.comparison != nil || state.activePane != 0 || state.space.Current() != live {
					t.Fatalf("clear comparison left inconsistent state: activePane=%d current=%q", state.activePane, state.space.Current().Name)
				}
			})
		}
	}
}

func TestComparePreviewSwapSplitPanesStayAligned(t *testing.T) {
	dir := t.TempDir()
	livePath := filepath.Join(dir, "live.txt")
	otherPath := filepath.Join(dir, "other.txt")
	writeCompareFixtureFile(t, livePath, "line1\nsaved\n")
	writeCompareFixtureFile(t, otherPath, "line1\nother\n")
	state := newStartupModel([]string{livePath, otherPath}, filepath.Join(dir, "session.json"))
	live := openCompareFixtureDoc(t, state, livePath)
	other := openCompareFixtureDoc(t, state, otherPath)
	state.splitEnabled, state.splitHorizontal = true, false
	state.paneDocs = [2]*document.Document{other, live}
	state.paneOwner[other], state.paneOwner[live] = 0, 1
	state.activePane = 1
	state.space.Select(state.documentIndex(live))
	live.Editor.SetSelection(text.Range{Start: 0, End: live.Editor.RuneCount()})
	live.Editor.Insert("line1\nlive\n")
	state.command(compareSavedCommand)
	view := state.comparison
	if view == nil || !view.saved || view.savedPane != 0 || state.activeComparison() != view {
		t.Fatalf("split preview baseline invalid: view=%+v notice=%q", view, state.notice)
	}

	state.swapComparisonSides(view)
	if state.paneDocs != [2]*document.Document{live, other} || state.activePane != 0 {
		t.Fatalf("split preview swap panes = %v activePane=%d, want live left", state.paneDocs, state.activePane)
	}
	if view.savedPane != 1 || view.docs[0] != live || view.docs[1] != nil || view.values[1] != "line1\nsaved\n" {
		t.Fatalf("split preview swap lost snapshot: savedPane=%d docs=%v values=%v", view.savedPane, view.docs, view.values)
	}
	if state.activeComparison() != view || state.space.Current() != live || state.paneDocument(state.activePane) != live {
		t.Fatalf("split preview comparison inconsistent after swap: active=%v current=%q pane=%q",
			state.activeComparison() != nil, state.space.Current().Name, state.paneDocument(state.activePane).Name)
	}
	if state.compareEditor(view, view.savedPane) != &view.preview {
		t.Fatal("split preview snapshot no longer uses read-only preview editor")
	}
}

func TestComparePreviewSwapHeadlessLayoutAndReadOnly(t *testing.T) {
	dir := t.TempDir()
	livePath := filepath.Join(dir, "live.txt")
	otherPath := filepath.Join(dir, "other.txt")
	writeCompareFixtureFile(t, livePath, "line1\nsaved\n")
	writeCompareFixtureFile(t, otherPath, "line1\nother\n")
	state := newStartupModel([]string{livePath, otherPath}, filepath.Join(dir, "session.json"))
	live := openCompareFixtureDoc(t, state, livePath)
	state.space.Select(state.documentIndex(live))
	state.showInActivePane(live)
	live.Editor.SetSelection(text.Range{Start: 0, End: live.Editor.RuneCount()})
	live.Editor.Insert("line1\nlive\n")
	state.command(compareSavedCommand)
	if state.comparison == nil {
		t.Fatalf("saved compare did not start: %q", state.notice)
	}
	_, driver := openHeadlessState(t, state, 720, 800)
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("preview baseline layout: %+v", problems)
	}
	clickID(t, driver, compareOptionsID)
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("preview options layout: %+v", problems)
	}
	clickID(t, driver, compareSwapID)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	view := state.comparison
	if view == nil || !view.saved || view.savedPane != 0 || state.activeComparison() != view {
		t.Fatalf("headless preview swap state invalid: view=%+v active=%v notice=%q", view, state.activeComparison() != nil, state.notice)
	}
	if state.space.Current() != live || state.paneDocument(state.activePane) != live {
		t.Fatalf("headless preview swap lost live doc: activePane=%d current=%q", state.activePane, state.space.Current().Name)
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("preview after swap layout: %+v", problems)
	}
	assertEditorHitReadOnly(t, driver, comparePreviewID, true)
	clickID(t, driver, comparePreviewID)
	if state.activeComparison() == nil {
		t.Fatal("clicking preview pane hid comparison after swap")
	}
}

func TestComparePreviewSwapTabSwitchKeepsFocusAndSnapshot(t *testing.T) {
	for _, source := range []string{"saved", "clipboard", "gitHead"} {
		t.Run(source, func(t *testing.T) {
			dir := t.TempDir()
			livePath := filepath.Join(dir, "live.txt")
			otherPath := filepath.Join(dir, "other.txt")
			snapshotText := "line1\n" + source + "\n"
			if source == "clipboard" {
				snapshotText = "line1\nclipboard\n"
			}
			diskText := "line1\nlive\n"
			if source == "saved" {
				diskText = snapshotText
			}
			writeCompareFixtureFile(t, livePath, diskText)
			writeCompareFixtureFile(t, otherPath, "line1\nother\n")
			state := newStartupModel([]string{livePath, otherPath}, filepath.Join(dir, "session.json"))
			live := openCompareFixtureDoc(t, state, livePath)
			other := openCompareFixtureDoc(t, state, otherPath)
			state.splitEnabled = false
			state.activePane = 0
			state.space.Select(state.documentIndex(live))
			state.showInActivePane(live)
			if source == "saved" {
				live.Editor.SetSelection(text.Range{Start: 0, End: live.Editor.RuneCount()})
				live.Editor.Insert("line1\nlive\n")
			}
			other.Editor.MoveTo(other.Editor.RuneCount(), false)
			live.Editor.MoveTo(live.Editor.RuneCount(), false)
			switch source {
			case "saved":
				state.command(compareSavedCommand)
			case "clipboard":
				origRead := readCompareClipboard
				readCompareClipboard = func() (string, error) { return "line1\r\nclipboard\r\n", nil }
				t.Cleanup(func() { readCompareClipboard = origRead })
				state.command(compareClipboardCommand)
			case "gitHead":
				origRead := readGitHeadFileCached
				readGitHeadFileCached = func(_ context.Context, _ string) (string, error) { return snapshotText, nil }
				t.Cleanup(func() { readGitHeadFileCached = origRead })
				state.command(compareGitHeadCommand)
			}
			view := state.comparison
			if view == nil || !view.isPreview() || state.activeComparison() != view {
				t.Fatalf("preview compare did not start: view=%v notice=%q", view, state.notice)
			}
			_, driver := openHeadlessState(t, state, 720, 800)
			clickID(t, driver, compareOptionsID)
			clickID(t, driver, compareSwapID)
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			if state.activePane != 1 || view.savedPane != 0 || state.activeComparison() != view {
				t.Fatalf("preview swap state: activePane=%d savedPane=%d active=%v", state.activePane, view.savedPane, state.activeComparison() != nil)
			}
			if view.values[0] != snapshotText || view.docs[1] != live {
				t.Fatalf("preview swap snapshot: values=%q docs=%v", view.values[0], view.docs)
			}

			// Switching to an existing tab must focus the visible editor rather
			// than the hidden right pane of the swapped comparison.
			clickID(t, driver, tabScope.At(state.tabHitIndex(other)))
			if state.space.Current() != other || state.activeComparison() != nil || state.comparison != view {
				t.Fatalf("existing tab switch state: current=%q active=%v comparison=%v", state.space.Current().Name, state.activeComparison() != nil, state.comparison != nil)
			}
			if got := driver.Snapshot().Focused; got != editorID {
				t.Fatalf("existing tab focus = %v, want %v", got, editorID)
			}
			if err := driver.Type("x"); err != nil {
				t.Fatal(err)
			}
			if other.Editor.String() != "line1\nother\nx" || live.Editor.String() != "line1\nlive\n" {
				t.Fatalf("existing tab typing: other=%q live=%q", other.Editor.String(), live.Editor.String())
			}
			if handled, err := driver.ShortcutChord(primary(), 'z'); err != nil || !handled {
				t.Fatalf("undo after tab typing: handled=%v err=%v", handled, err)
			}
			if other.Editor.String() != "line1\nother\n" {
				t.Fatalf("undo did not target existing tab: %q", other.Editor.String())
			}
			requireEditorCommandFocus(t, driver, editorID)

			// New tab after swapping.
			clickID(t, driver, tabNewID)
			created := state.space.Current()
			if created == live || created == other {
				t.Fatalf("new tab did not select a new document: %q", created.Name)
			}
			if state.activeComparison() != nil || state.comparison != view {
				t.Fatalf("new tab comparison state: active=%v comparison=%v", state.activeComparison() != nil, state.comparison != nil)
			}
			if got := driver.Snapshot().Focused; got != editorID {
				t.Fatalf("new tab focus = %v, want %v", got, editorID)
			}
			if err := driver.Type("n"); err != nil {
				t.Fatal(err)
			}
			if created.Editor.String() != "n" || other.Editor.String() != "line1\nother\n" || live.Editor.String() != "line1\nlive\n" {
				t.Fatalf("new tab typing: created=%q other=%q live=%q", created.Editor.String(), other.Editor.String(), live.Editor.String())
			}

			// Returning to the live tab restores the swapped preview comparison
			// and its snapshot.
			clickID(t, driver, tabScope.At(state.tabHitIndex(live)))
			if state.space.Current() != live || state.activeComparison() != view {
				t.Fatalf("return state: current=%q active=%v", state.space.Current().Name, state.activeComparison() != nil)
			}
			if view.savedPane != 0 || view.values[0] != snapshotText || view.docs[0] != nil || view.docs[1] != live {
				t.Fatalf("snapshot after return: savedPane=%d values=%q docs=%v", view.savedPane, view.values[0], view.docs)
			}
			if got := driver.Snapshot().Focused; got != rightEditorID {
				t.Fatalf("return focus = %v, want %v", got, rightEditorID)
			}
			if err := driver.Type("y"); err != nil {
				t.Fatal(err)
			}
			if live.Editor.String() != "line1\nlive\ny" || view.values[0] != snapshotText {
				t.Fatalf("return typing: live=%q snapshot=%q", live.Editor.String(), view.values[0])
			}
			if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
				t.Fatalf("layout after return: %+v", problems)
			}
		})
	}
}
