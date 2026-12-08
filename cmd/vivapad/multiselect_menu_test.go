package main

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
)

func selectionMenuIndex(t *testing.T, label string) int {
	t.Helper()
	index := slices.Index(menuCommands[menuIndexSelection], label)
	if index < 0 {
		t.Fatalf("Selection menu does not offer %s", label)
	}
	return index
}

func clickSelectionMenuCommand(t *testing.T, driver *app.Driver, label string) {
	t.Helper()
	clickID(t, driver, menuItemScope.At(selectionMenuIndex(t, label)))
}

func TestMultiSelectEditMenusReachAllOptionsAtCompactSize(t *testing.T) {
	state, driver := startDriver(t)
	if err := driver.Resize(640, 400); err != nil {
		t.Fatal(err)
	}
	doc := state.space.Current()
	doc.Editor.Insert("cat cat CAT")
	doc.Editor.SetSelection(text.Range{Start: 0, End: 3})
	clickID(t, driver, menuScope.At(menuIndexSelection))
	for _, label := range []string{"Multi-select All", "Multi-select Next", "Undo Latest Multi-Select", "Skip Current Multi-Select"} {
		index := selectionMenuIndex(t, label)
		found := false
		for _, hit := range driver.Snapshot().Hits {
			if hit.ID == menuItemScope.At(index) {
				found = true
				if hit.Bounds.Y < menuHeight || hit.Bounds.Y+hit.Bounds.Height > 400-statusHeight {
					t.Fatalf("multi-select row %d clipped: %+v", index, hit.Bounds)
				}
			}
		}
		if !found {
			t.Fatalf("multi-select row %q missing", label)
		}
	}
	clickSelectionMenuCommand(t, driver, "Multi-select All")
	for index := range 4 {
		found := false
		for _, hit := range driver.Snapshot().Hits {
			if hit.ID == multiSelectAllScope.At(index) {
				found = true
				if hit.Bounds.Y < menuHeight || hit.Bounds.Y+hit.Bounds.Height > 400-statusHeight {
					t.Fatalf("All option %d clipped: %+v", index, hit.Bounds)
				}
			}
		}
		if !found {
			t.Fatalf("All option %d missing", index)
		}
	}
	clickID(t, driver, multiSelectAllScope.At(2))
	if got := state.multiSelections[0].ranges; len(got) != 3 || state.multiSelectOptions != (document.SearchOptions{WholeWord: true}) {
		t.Fatalf("All whole-word selection = %+v, flags=%+v", got, state.multiSelectOptions)
	}
	clickID(t, driver, menuScope.At(menuIndexSelection))
	clickSelectionMenuCommand(t, driver, "Undo Latest Multi-Select")
	if len(state.multiSelections[0].ranges) != 2 {
		t.Fatalf("Undo latest from Selection menu = %+v", state.multiSelections[0].ranges)
	}
	clickID(t, driver, menuScope.At(menuIndexSelection))
	clickSelectionMenuCommand(t, driver, "Skip Current Multi-Select")
	if got := state.multiSelections[0].ranges; !reflect.DeepEqual(got, []text.Range{{Start: 0, End: 3}, {Start: 8, End: 11}}) {
		t.Fatalf("Skip using previous flags = %+v", got)
	}
	clickID(t, driver, menuScope.At(menuIndexSelection))
	clickSelectionMenuCommand(t, driver, "Multi-select Next")
	clickID(t, driver, multiSelectNextScope.At(0))
	if len(state.multiSelections[0].ranges) != 3 || doc.Editor.String() != "cat cat CAT" {
		t.Fatalf("Next menu selection = %+v, text=%q", state.multiSelections[0].ranges, doc.Editor.String())
	}
}

func TestCaptureMultiSelectWhenRequested(t *testing.T) {
	directory := os.Getenv("VIVAPAD_MULTISELECT_SHOTS")
	if directory == "" {
		t.Skip("set VIVAPAD_MULTISELECT_SHOTS to capture menu and selections")
	}
	state := newModel()
	doc := state.space.Current()
	doc.Editor.Insert("cat CAT cat\ncat")
	doc.Editor.SetSelection(text.Range{Start: 0, End: 3})
	session, err := headless.Open(newConfig(state), nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if err := session.Resize(640, 400); err != nil {
		t.Fatal(err)
	}
	clickID(t, session.Driver(), menuScope.At(menuIndexSelection))
	clickSelectionMenuCommand(t, session.Driver(), "Multi-select All")
	if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
		t.Fatalf("multi-select menu layout: %+v", problems)
	}
	if err := session.Screenshot(filepath.Join(directory, "multiselect-menu-compact.png")); err != nil {
		t.Fatal(err)
	}
	clickID(t, session.Driver(), multiSelectAllScope.At(0))
	if len(state.multiSelections[0].ranges) != 4 {
		t.Fatalf("multi-select result = %+v", state.multiSelections[0].ranges)
	}
	if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
		t.Fatalf("multi-select editor layout: %+v", problems)
	}
	if err := session.Screenshot(filepath.Join(directory, "multiselect-ranges-compact.png")); err != nil {
		t.Fatal(err)
	}
	if err := session.Driver().Type("X"); err != nil || doc.Editor.String() != "X X X\nX" {
		t.Fatalf("multi-caret screenshot edit = %q, %v", doc.Editor.String(), err)
	}
	state.invalidator.Invalidate()
	if err := session.Driver().Pump(); err != nil {
		t.Fatal(err)
	}
	if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
		t.Fatalf("multi-caret layout: %+v", problems)
	}
	if err := session.Screenshot(filepath.Join(directory, "multiselect-carets-compact.png")); err != nil {
		t.Fatal(err)
	}
}

func TestMultiSelectMenuReturnsFocusForImmediateTyping(t *testing.T) {
	state, driver := startDriver(t)
	doc := state.space.Current()
	doc.Editor.Insert("cat cat")
	clickID(t, driver, editorID)
	doc.Editor.SetSelection(text.Range{Start: 0, End: 3})
	clickID(t, driver, menuScope.At(menuIndexSelection))
	clickSelectionMenuCommand(t, driver, "Multi-select All")
	clickID(t, driver, multiSelectAllScope.At(0))
	if err := driver.Type("X"); err != nil || doc.Editor.String() != "X X" {
		t.Fatalf("typing after Multi-select All = %q, %v", doc.Editor.String(), err)
	}
}
