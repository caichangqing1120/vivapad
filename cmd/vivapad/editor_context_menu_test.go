package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
)

func contextMenuHit(driver *app.Driver, label string) (gfx.Hit, bool) {
	for _, hit := range driver.Snapshot().Hits {
		if hit.Role == gfx.RoleMenuItem && hit.Label == label {
			return hit, true
		}
	}
	return gfx.Hit{}, false
}

func rightClickEditor(t *testing.T, driver *app.Driver, id gfx.ID) {
	t.Helper()
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == id {
			if err := driver.ClickButton(hit.Bounds.X+48, hit.Bounds.Y+15, gfx.PointerButtonSecondary); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	t.Fatalf("editor hit %v missing", id)
}

func clickContextMenu(t *testing.T, driver *app.Driver, label string) {
	t.Helper()
	hit, ok := contextMenuHit(driver, label)
	if !ok || hit.Disabled {
		t.Fatalf("context menu item %q missing or disabled", label)
	}
	if err := driver.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
}

func TestEditorRightClickPreservesSelectionAndCopiesUnicode(t *testing.T) {
	state, driver := startDriver(t)
	state.language = "zh-CN"
	state.resolveInterfaceLanguage()
	clickID(t, driver, editorID)
	if err := driver.Type("alpha 中文 gamma"); err != nil {
		t.Fatal(err)
	}
	if err := driver.SelectText(6, 8); err != nil {
		t.Fatal(err)
	}
	doc := state.space.Current()
	before := doc.Editor.Selection()
	driver.SetClipboard("previous")
	rightClickEditor(t, driver, editorID)
	if got := doc.Editor.Selection(); got != before {
		t.Fatalf("right click changed selected text: %v -> %v", before, got)
	}
	copyHit, ok := contextMenuHit(driver, "复制")
	if !ok || copyHit.Disabled {
		t.Fatalf("selected text has no enabled Copy action: %+v", copyHit)
	}
	if hit, ok := contextMenuHit(driver, "查找下一处选中文本"); !ok || hit.Disabled {
		t.Fatalf("selected search is not localized or enabled: %+v", hit)
	}
	clickContextMenu(t, driver, "复制")
	if got := driver.Clipboard(); got != "中文" {
		t.Fatalf("copied %q, want selected Unicode text", got)
	}
	if got := doc.Editor.String(); got != "alpha 中文 gamma" {
		t.Fatalf("Copy modified document: %q", got)
	}
	if _, ok := contextMenuHit(driver, "复制"); ok {
		t.Fatal("context menu remained open after command")
	}
}

func TestEditorRightClickKeepsReadOnlySelectionAndDisablesEdits(t *testing.T) {
	state, driver := startDriver(t)
	clickID(t, driver, editorID)
	if err := driver.Type("alpha beta"); err != nil {
		t.Fatal(err)
	}
	doc := state.space.Current()
	doc.Editor.SetSelection(text.Range{Start: 6, End: 10})
	state.readOnly[doc] = true
	driver.SetClipboard("previous")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	rightClickEditor(t, driver, editorID)
	if got := doc.Editor.Selection(); got != (text.Range{Start: 6, End: 10}) {
		t.Fatalf("right click moved read-only selection: %v", got)
	}
	for _, label := range []string{"Cut", "Paste", "Delete", "Undo"} {
		if hit, ok := contextMenuHit(driver, label); !ok || !hit.Disabled {
			t.Errorf("read-only action %q not disabled: %+v", label, hit)
		}
	}
	clickContextMenu(t, driver, "Copy")
	if driver.Clipboard() != "beta" || doc.Editor.String() != "alpha beta" {
		t.Fatalf("read-only Copy failed or changed text: clipboard=%q text=%q", driver.Clipboard(), doc.Editor.String())
	}
}

func TestEditorRightClickTargetsSelectedSplitPane(t *testing.T) {
	state := newModel()
	left := state.space.Current()
	left.Editor.Insert("left text")
	right := state.space.NewDocument()
	right.Editor.Insert("right text")
	state.splitEnabled = true
	state.paneDocs = [2]*document.Document{left, right}
	state.paneOwner[left], state.paneOwner[right] = 0, 1
	state.activatePane(0)
	right.Editor.SetSelection(text.Range{Start: 0, End: 5})
	driver, err := app.NewDriver(newConfig(state), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	driver.SetClipboard("previous")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	rightClickEditor(t, driver, rightEditorID)
	if state.activePane != 1 || right.Editor.Selection() != (text.Range{Start: 0, End: 5}) {
		t.Fatalf("secondary press did not preserve the right pane: pane=%d selection=%v", state.activePane, right.Editor.Selection())
	}
	clickContextMenu(t, driver, "Copy")
	if driver.Clipboard() != "right" || left.Editor.String() != "left text" {
		t.Fatalf("context Copy used wrong pane: clipboard=%q left=%q", driver.Clipboard(), left.Editor.String())
	}
}

func TestLargeEditorRightClickCopiesWholeDocumentWithoutEditing(t *testing.T) {
	threshold := document.LargeFileThreshold
	document.LargeFileThreshold = 128
	t.Cleanup(func() { document.LargeFileThreshold = threshold })
	path := filepath.Join(t.TempDir(), "large.log")
	if err := os.WriteFile(path, []byte(strings.Repeat("omega beta gamma\n", 800)), 0600); err != nil {
		t.Fatal(err)
	}
	state := newModelWithFiles([]string{path})
	driver, err := app.NewDriver(newConfig(state), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clip := selectionClipboard(t, "previous")
	view := state.largeView(state.space.Current(), 0)
	view.anchor, view.caret = 6, 10
	rightClickEditor(t, driver, editorID)
	if view.anchor != 6 || view.caret != 10 {
		t.Fatalf("right click changed large-file selection: %d:%d", view.anchor, view.caret)
	}
	for _, label := range []string{"Cut", "Paste", "Delete", "Undo"} {
		if hit, ok := contextMenuHit(driver, label); !ok || !hit.Disabled {
			t.Errorf("large-file action %q not disabled: %+v", label, hit)
		}
	}
	clickContextMenu(t, driver, "Copy")
	if *clip != "beta" {
		t.Fatalf("large-file selected Copy = %q, want beta", *clip)
	}
	rightClickEditor(t, driver, editorID)
	clickContextMenu(t, driver, "Select All")
	if !view.selectAll || state.notice != state.largeSelectionNotice(state.space.Current()) {
		t.Fatalf("large-file Select All scope: selection=%d/%d notice=%q", len(view.selectedText()), len(view.value), state.notice)
	}
	rightClickEditor(t, driver, editorID)
	clickContextMenu(t, driver, "Copy")
	finishSelectionCopy(t, state, driver)
	if *clip != strings.Repeat("omega beta gamma\n", 800) || !strings.Contains(state.notice, state.tr("Copied entire document", "已复制整个文档")) {
		t.Fatalf("large-file whole-document Copy scope: clipboard=%d/%d notice=%q", len(*clip), len(view.value), state.notice)
	}
	inputEmptyEditor(t, state.space.Current())
}

func TestEditorRightClickRetainsMultipleAndRectangularSelections(t *testing.T) {
	state, driver := startDriver(t)
	doc := state.space.Current()
	doc.Editor.Insert("cat dog cat\ncat dog cat")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	doc.Editor.SetSelection(text.Range{Start: 18, End: 18})
	state.multiSelections[0] = multiSelectionState{
		doc: doc, value: doc.Editor.String(), active: true,
		ranges: []text.Range{{Start: 0, End: 3}, {Start: 18, End: 18}},
	}
	rightClickEditor(t, driver, editorID)
	if !state.multiSelections[0].active || len(state.multiSelections[0].ranges) != 2 {
		t.Fatal("secondary press discarded multiple selections")
	}
	clickContextMenu(t, driver, "Copy")
	if driver.Clipboard() != "cat\n\n" {
		t.Fatalf("multi-selection Copy = %q, want both ranges with the existing separator", driver.Clipboard())
	}
	doc.Editor.SetSelection(text.Range{Start: 0, End: 3})
	state.multiSelections[0] = multiSelectionState{}
	state.rectangles[0] = rectangleSelection{
		doc: doc, value: doc.Editor.String(), active: true,
		anchor: 0, caret: 15,
	}
	rightClickEditor(t, driver, editorID)
	if !state.rectangles[0].active || state.rectangles[0].anchor != 0 || state.rectangles[0].caret != 15 {
		t.Fatal("secondary press discarded rectangular selection")
	}
	for _, label := range []string{"Find Next for Selection", "Replace...", "Duplicate Line"} {
		if hit, ok := contextMenuHit(driver, label); !ok || !hit.Disabled {
			t.Errorf("rectangle %s would use a linear selection: %+v", label, hit)
		}
	}
	before := doc.Editor.String()
	driver.SetClipboard("replacement")
	for _, label := range []string{"Delete", "Paste"} {
		if hit, ok := contextMenuHit(driver, label); !ok || !hit.Disabled {
			t.Errorf("rectangle %s would erase a linear range: %+v", label, hit)
		} else if err := driver.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
			t.Fatal(err)
		} else if doc.Editor.String() != before {
			t.Fatalf("disabled rectangle %s changed text: %q", label, doc.Editor.String())
		}
	}
	clickContextMenu(t, driver, "Copy")
	if !isClipboardRectangular(t) {
		t.Fatal("context Copy lost rectangular clipboard format")
	}
	rightClickEditor(t, driver, editorID)
	clickContextMenu(t, driver, "Select All")
	if state.rectangles[0].active || doc.Editor.Selection() != (text.Range{Start: 0, End: doc.Editor.RuneCount()}) {
		t.Fatalf("context Select All retained column selection: rectangle=%+v selection=%v", state.rectangles[0], doc.Editor.Selection())
	}
}

func TestEditorContextMenuClosesOnEscapeOrOutsideAndStaysOnScreen(t *testing.T) {
	state, driver := startDriver(t)
	if err := driver.Resize(640, 400); err != nil {
		t.Fatal(err)
	}
	doc := state.space.Current()
	doc.Editor.Insert("alpha beta")
	doc.Editor.SetSelection(text.Range{Start: 0, End: 5})
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	var editor gfx.Rect
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == editorID {
			editor = hit.Bounds
			break
		}
	}
	if editor.Width == 0 || editor.Height == 0 {
		t.Fatal("editor hit missing")
	}
	if err := driver.ClickButton(editor.X+48, editor.Y+editor.Height-45, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	for _, hit := range driver.Snapshot().Hits {
		if hit.Role == gfx.RoleMenuItem && (hit.Bounds.X < 0 || hit.Bounds.Y < 0 || hit.Bounds.X+hit.Bounds.Width > 640 || hit.Bounds.Y+hit.Bounds.Height > 400) {
			t.Fatalf("context menu item outside compact window: %+v", hit)
		}
	}
	if _, ok := contextMenuHit(driver, "Copy"); !ok {
		t.Fatal("context menu did not open near lower window edge")
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if _, ok := contextMenuHit(driver, "Copy"); ok {
		t.Fatal("Escape did not close context menu")
	}
	rightClickEditor(t, driver, editorID)
	if err := driver.Click(4, 150); err != nil {
		t.Fatal(err)
	}
	if _, ok := contextMenuHit(driver, "Copy"); ok {
		t.Fatal("outside click did not close context menu")
	}
	if doc.Editor.Selection() != (text.Range{Start: 0, End: 5}) {
		t.Fatalf("dismiss changed selection: %v", doc.Editor.Selection())
	}
}

func TestEditorContextMenuCutUndoAndPaste(t *testing.T) {
	state, driver := startDriver(t)
	clickID(t, driver, editorID)
	if err := driver.Type("alpha beta"); err != nil {
		t.Fatal(err)
	}
	doc := state.space.Current()
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	rightClickEditor(t, driver, editorID)
	clickContextMenu(t, driver, "Cut")
	if doc.Editor.String() != "alpha " || driver.Clipboard() != "beta" || !doc.CanUndo() {
		t.Fatalf("context Cut: text=%q clipboard=%q undo=%v", doc.Editor.String(), driver.Clipboard(), doc.CanUndo())
	}
	rightClickEditor(t, driver, editorID)
	clickContextMenu(t, driver, "Undo")
	if doc.Editor.String() != "alpha beta" {
		t.Fatalf("context Undo did not restore selected text: %q", doc.Editor.String())
	}
	doc.Editor.SetSelection(text.Range{Start: 6, End: 10})
	driver.SetClipboard("gamma")
	rightClickEditor(t, driver, editorID)
	clickContextMenu(t, driver, "Paste")
	if doc.Editor.String() != "alpha gamma" {
		t.Fatalf("context Paste did not replace selection: %q", doc.Editor.String())
	}
}

func TestEditorContextMenuBlocksBackgroundEditingShortcut(t *testing.T) {
	state, driver := startDriver(t)
	doc := state.space.Current()
	doc.Editor.Insert("alpha beta")
	doc.Editor.SetSelection(text.Range{Start: 0, End: 5})
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	rightClickEditor(t, driver, editorID)
	result := newConfig(state).OnShortcut(gfx.KeyEvent{Key: gfx.KeyUnknown, Text: "d", Modifiers: primary(), Target: editorID})
	if !result.Handled || doc.Editor.String() != "alpha beta" || doc.Editor.Selection() != (text.Range{Start: 0, End: 5}) {
		t.Fatalf("background duplicate ran under context menu: handled=%v text=%q selection=%v", result.Handled, doc.Editor.String(), doc.Editor.Selection())
	}
}

func TestEditorContextMenuBlocksNamedKeyCommands(t *testing.T) {
	state, driver := startDriver(t)
	doc := state.space.Current()
	doc.Editor.Insert("alpha beta alpha")
	doc.Editor.SetSelection(text.Range{Start: 0, End: 5})
	state.query.Insert("alpha")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	rightClickEditor(t, driver, editorID)
	result := newConfig(state).OnKey(gfx.KeyEvent{Key: gfx.KeyF3, Target: editorID})
	if !result.Handled || doc.Editor.Selection() != (text.Range{Start: 0, End: 5}) || !state.editorContext.state.IsOpen() {
		t.Fatalf("F3 changed selection behind context menu: handled=%v selection=%v open=%v", result.Handled, doc.Editor.Selection(), state.editorContext.state.IsOpen())
	}
}

func TestEditorContextMenuFindsNextSelectedText(t *testing.T) {
	state, driver := startDriver(t)
	doc := state.space.Current()
	doc.Editor.Insert("alpha beta alpha")
	doc.Editor.SetSelection(text.Range{Start: 0, End: 5})
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	rightClickEditor(t, driver, editorID)
	clickContextMenu(t, driver, "Find Next for Selection")
	if got := doc.Editor.Selection(); got != (text.Range{Start: 11, End: 16}) || state.query.String() != "alpha" {
		t.Fatalf("selected find: range=%v query=%q", got, state.query.String())
	}
	if _, ok := contextMenuHit(driver, "Find Next for Selection"); ok {
		t.Fatal("find left context menu open")
	}
}

func TestEditorContextMenuReplacePrefillsLiteralSelectionAndFocusesSearch(t *testing.T) {
	state, driver := startDriver(t)
	doc := state.space.Current()
	doc.Editor.Insert("a+b and a+b")
	doc.Editor.SetSelection(text.Range{Start: 0, End: 3})
	state.searchOptions.Regex = true
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	rightClickEditor(t, driver, editorID)
	clickContextMenu(t, driver, "Replace...")
	if !state.searchOpen || state.query.String() != "a+b" || state.searchOptions.Regex || driver.Snapshot().Focused != queryID {
		t.Fatalf("context Replace: open=%v query=%q regex=%v focus=%v", state.searchOpen, state.query.String(), state.searchOptions.Regex, driver.Snapshot().Focused)
	}
	if got := doc.Editor.String(); got != "a+b and a+b" {
		t.Fatalf("opening Replace edited text: %q", got)
	}
}

func TestEditorContextMenuReplaceDoesNotHideMultilineSelectionInSearchField(t *testing.T) {
	state, driver := startDriver(t)
	doc := state.space.Current()
	doc.Editor.Insert("alpha\nbeta\n")
	doc.Editor.SetSelection(text.Range{Start: 0, End: 10})
	state.query = text.NewEditor("prior")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	rightClickEditor(t, driver, editorID)
	clickContextMenu(t, driver, "Replace...")
	if !state.searchOpen || state.query.String() != "" || !strings.Contains(state.notice, "Selection cannot be prefilled") {
		t.Fatalf("multiline Replace hid query: open=%v query=%q notice=%q", state.searchOpen, state.query.String(), state.notice)
	}
}

func TestEditorContextMenuDuplicateLineUsesClickedPane(t *testing.T) {
	state := newModel()
	left := state.space.Current()
	left.Editor.Insert("left")
	right := state.space.NewDocument()
	right.Editor.Insert("right")
	state.splitEnabled = true
	state.paneDocs = [2]*document.Document{left, right}
	state.paneOwner[left], state.paneOwner[right] = 0, 1
	state.activatePane(0)
	driver, err := app.NewDriver(newConfig(state), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	rightClickEditor(t, driver, rightEditorID)
	clickContextMenu(t, driver, "Duplicate Line")
	if state.activePane != 1 || right.Editor.String() != "right\nright" || left.Editor.String() != "left" {
		t.Fatalf("context Duplicate Line used wrong pane: pane=%d right=%q left=%q", state.activePane, right.Editor.String(), left.Editor.String())
	}
}

func TestEditorContextMenuAdditionalActionsRespectReadOnlyLargeAndAdvancedSelections(t *testing.T) {
	state, driver := startDriver(t)
	doc := state.space.Current()
	doc.Editor.Insert("cat cat")
	doc.Editor.SetSelection(text.Range{Start: 0, End: 3})
	state.readOnly[doc] = true
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	rightClickEditor(t, driver, editorID)
	for _, label := range []string{"Replace...", "Duplicate Line"} {
		if hit, ok := contextMenuHit(driver, label); !ok || !hit.Disabled {
			t.Errorf("read-only %q is not disabled: %+v", label, hit)
		}
	}
	if hit, ok := contextMenuHit(driver, "Find Next for Selection"); !ok || hit.Disabled {
		t.Fatalf("read-only selected search unavailable: %+v", hit)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	state.readOnly[doc] = false
	state.multiSelections[0] = multiSelectionState{doc: doc, value: doc.Editor.String(), active: true,
		ranges: []text.Range{{Start: 0, End: 3}, {Start: 4, End: 7}}}
	doc.Editor.SetSelection(text.Range{Start: 4, End: 7})
	rightClickEditor(t, driver, editorID)
	for _, label := range []string{"Find Next for Selection", "Replace...", "Duplicate Line"} {
		if hit, ok := contextMenuHit(driver, label); !ok || !hit.Disabled {
			t.Errorf("multi-selection %q is not disabled: %+v", label, hit)
		}
	}
}

func TestLargeEditorContextMenuSearchAndReplaceAreBounded(t *testing.T) {
	threshold := document.LargeFileThreshold
	document.LargeFileThreshold = 128
	t.Cleanup(func() { document.LargeFileThreshold = threshold })
	path := filepath.Join(t.TempDir(), "large.log")
	if err := os.WriteFile(path, []byte(strings.Repeat("omega beta gamma\n", 800)), 0600); err != nil {
		t.Fatal(err)
	}
	state := newModelWithFiles([]string{path})
	driver, err := app.NewDriver(newConfig(state), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	if err := driver.Resize(1600, 1800); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	view := state.largeView(state.space.Current(), 0)
	view.anchor, view.caret = 6, 10
	state.searchOptions.Regex = true
	rightClickEditor(t, driver, editorID)
	if hit, ok := contextMenuHit(driver, "Find Next for Selection"); !ok || hit.Disabled {
		t.Fatalf("large-file selected search unavailable: %+v", hit)
	}
	if hit, ok := contextMenuHit(driver, "Duplicate Line"); !ok || !hit.Disabled {
		t.Fatalf("large-file Duplicate Line not disabled: %+v", hit)
	}
	clickContextMenu(t, driver, "Replace...")
	if !state.searchOpen || state.query.String() != "beta" || state.searchOptions.Regex || driver.Snapshot().Focused != queryID {
		t.Fatalf("large-file Replace: open=%v query=%q regex=%v focus=%v", state.searchOpen, state.query.String(), state.searchOptions.Regex, driver.Snapshot().Focused)
	}
	if len(view.value) < 1100 {
		t.Fatalf("large-file fixture window too short: %d", len(view.value))
	}
	view.anchor, view.caret = 0, 1100
	rightClickEditor(t, driver, editorID)
	if hit, ok := contextMenuHit(driver, "Find Next for Selection"); !ok || !hit.Disabled {
		t.Fatalf("overlong large-file selected search should be disabled: %+v", hit)
	}
	if hit, ok := contextMenuHit(driver, "Replace..."); !ok || hit.Disabled {
		t.Fatalf("overlong selection blocked manual Replace: %+v", hit)
	}
	clickContextMenu(t, driver, "Replace...")
	if !state.searchOpen || state.query.String() != "" || !strings.Contains(state.notice, "Selection cannot be prefilled") {
		t.Fatalf("overlong selection Replace entry: open=%v query=%q notice=%q", state.searchOpen, state.query.String(), state.notice)
	}
	state.readOnly[state.space.Current()] = true
	rightClickEditor(t, driver, editorID)
	if hit, ok := contextMenuHit(driver, "Replace..."); !ok || !hit.Disabled {
		t.Fatalf("large-file explicit read-only Replace should be disabled: %+v", hit)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	state.readOnly[state.space.Current()] = false
	if err := os.Chmod(path, 0400); err != nil {
		t.Fatal(err)
	}
	rightClickEditor(t, driver, editorID)
	if hit, ok := contextMenuHit(driver, "Replace..."); !ok || !hit.Disabled {
		t.Fatalf("filesystem-read-only large-file Replace should be disabled: %+v", hit)
	}
}
