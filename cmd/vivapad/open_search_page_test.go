package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"vivapad/internal/document"
)

func TestOpenSearchFromFindBar(t *testing.T) {
	state := newModel()
	state.chineseUI = true
	state.language = "zh-CN"
	const query = "运行工作流共用时"
	for i := 0; i < 15; i++ {
		doc := state.space.Current()
		if i > 0 {
			doc = state.space.NewDocument()
		}
		if i < 2 {
			doc.Editor.Insert(strings.Repeat("INFO  "+query+"  120ms\n", []int{1576, 1827}[i]))
		} else {
			doc.Editor.Insert("INFO  未命中\n")
		}
	}
	state.showInActivePane(state.space.Current())
	session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	driver := session.Driver()
	capture := func(name string, w, h int) {
		t.Helper()
		if err := session.Resize(w, h); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if problems := headless.CheckLayout(driver.Snapshot()); len(problems) > 0 {
			t.Fatalf("%s %dx%d: %v", name, w, h, problems)
		}
		if dir := os.Getenv("VIVAPAD_OPEN_SEARCH_SHOTS"); dir != "" {
			if err := session.Screenshot(filepath.Join(dir, fmt.Sprintf("%s-%d.png", name, w))); err != nil {
				t.Fatal(err)
			}
		}
	}
	clickID(t, driver, searchID)
	clickID(t, driver, queryID)
	if err := driver.Type(query); err != nil {
		t.Fatal(err)
	}
	capture("find", 640, 400)
	capture("find", 1280, 800)
	clickID(t, driver, findAllOpenID)
	waitOpenSearch(t, state)
	capture("results", 640, 400)
	capture("results", 1280, 800)
	if !state.resultsOpen || state.searchOpen || state.openResults == nil || state.openResults.total != 3403 ||
		len(state.fileResults.Matches) != 3403 || state.fileResults.FilesSearched != 15 || len(state.openResults.counts) != 2 || state.fileResults.Truncated {
		t.Fatalf("open=%v, matches=%d searched=%d", state.resultsOpen, len(state.fileResults.Matches), state.fileResults.FilesSearched)
	}
	found := false
	for _, label := range driver.Snapshot().Labels {
		if strings.Contains(label.Value, "3403 条匹配，命中 2 个文件，已搜索 15 个") {
			found = true
		}
	}
	if !found {
		t.Fatal("missing search statistics")
	}
	rows := state.buildResultDisplayRows()
	if !rows[0].isHeader || rows[0].groupCount != 1576 || !rows[1577].isHeader || rows[1577].groupCount != 1827 {
		t.Fatal("wrong group sizes")
	}
	clickID(t, driver, resultsGroupHeaderScope.At(0))
	hit, ok := hitByID(driver, state.resultRowID(1576))
	if !ok {
		t.Fatal("collapse did not reveal the second source")
	}
	if err := driver.Scroll(gfx.ScrollEvent{X: hit.Bounds.X + 5, Y: hit.Bounds.Y + 4, DeltaY: 120}); err != nil {
		t.Fatal(err)
	}
	if state.resultOffset == 0 {
		t.Fatal("scroll did not move grouped rows")
	}
	clickID(t, driver, state.resultRowID(1576))
	if state.space.Current() != state.space.Documents[1] {
		t.Fatal("wrong source")
	}
	if err := driver.Key(gfx.KeyEnd, 0); err != nil {
		t.Fatal(err)
	}
	if state.resultSelected != 3402 {
		t.Fatalf("End selected %d", state.resultSelected)
	}
	clickID(t, driver, state.resultRowID(3402))
	if line, _ := state.space.Current().Position(); line != 1827 {
		t.Fatalf("last match line=%d", line)
	}
}

func TestOpenSearchPagesAndStaleEdits(t *testing.T) {
	state := newModel()
	state.command("Theme: Modern Dark")
	session, driver := openHeadlessState(t, state, 1280, 800)
	first := state.space.Current()
	first.Editor.Insert(strings.Repeat("a\n", openPageSize+3))
	second := state.space.NewDocument()
	second.Editor.Insert("a\n")
	state.showInActivePane(second)
	state.query.Insert("a")
	state.findAllOpenDocuments()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.openResults.total != openPageSize+4 || len(state.fileResults.Matches) != openPageSize || state.buildResultDisplayRows()[0].groupCount != openPageSize+3 {
		t.Fatal("incomplete first page or totals")
	}
	for _, width := range []int{640, 1280} {
		if err := session.Resize(width, 600); err != nil {
			t.Fatal(err)
		}
		if issues := headless.CheckLayout(session.Snapshot()); len(issues) != 0 {
			t.Fatalf("paged layout at %d: %v", width, issues)
		}
		if dir := os.Getenv("VIVAPAD_OPEN_SEARCH_SHOTS"); dir != "" {
			if err := session.Screenshot(filepath.Join(dir, fmt.Sprintf("pages-%d.png", width))); err != nil {
				t.Fatal(err)
			}
		}
	}
	// The first page includes a group header, and the short second page
	// must not inherit the scrollbar position or drag from the first.
	bar := scrollbarBounds(t, session, resultsScrollbarID)
	x, bottom := bar.X+bar.Width/2, bar.Y+bar.Height-1
	if err := driver.Press(x, bar.Y+6, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(x, bottom); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(x, bottom, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if state.resultOffset != openPageSize+1-state.resultVisible || !snapshotHasHit(driver.Snapshot(), state.resultRowID(openPageSize-1)) {
		t.Fatal("grouped scrollbar missed the last row of page one")
	}
	clickID(t, driver, resultsNextPageID)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.resultOffset != 0 || state.resultBarDragging || snapshotHasHit(driver.Snapshot(), resultsScrollbarID) {
		t.Fatal("page two retained the previous scrollbar")
	}
	if len(state.fileResults.Matches) != 4 || state.fileResults.Matches[0].Line != openPageSize+1 || state.resultDocuments[3] != second {
		t.Fatal("wrong page boundary")
	}
	clickID(t, driver, resultsPrevPageID)
	state.resultSelected = openPageSize - 1
	if err := driver.Key(gfx.KeyF4, 0); err != nil {
		t.Fatal(err)
	}
	if state.resultSelected != 0 || state.openResults.offset != openPageSize || state.space.Current() != first {
		t.Fatal("F4 did not cross pages")
	}
	if err := driver.Key(gfx.KeyF4, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	if state.resultSelected != openPageSize-1 || state.openResults.offset != 0 {
		t.Fatal("Shift+F4 did not return")
	}
	first.Editor.Insert("edited")
	clickID(t, driver, resultsNextPageID)
	if state.openResults.offset != 0 || state.notice != staleSearchResultNotice {
		t.Fatal("stale page published")
	}
}

func TestOpenSearchLargePages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.txt")
	const count = 9000
	if err := os.WriteFile(path, []byte(strings.Repeat("猫 hello\n", count)), 0600); err != nil {
		t.Fatal(err)
	}
	for _, pattern := range []string{"hello", "he[l]+o", "hello(?=$)", "^猫 hello$"} {
		t.Run(pattern, func(t *testing.T) {
			doc, err := document.OpenLarge(path)
			if err != nil {
				t.Fatal(err)
			}
			defer doc.Close()
			if pattern == "hello" {
				if err := doc.EnableOverlayEdit(); err != nil {
					t.Fatal(err)
				}
				if err := doc.Overlay().Insert(0, []byte("edited\n")); err != nil {
					t.Fatal(err)
				}
			}
			state := newModel()
			state.space.Documents = append(state.space.Documents, doc)
			state.query.Insert(pattern)
			state.searchOptions.Regex = pattern != "hello"
			state.findAllOpenDocuments()
			waitOpenSearch(t, state)
			if state.openResults == nil || state.openResults.total != count || len(state.fileResults.Matches) != openPageSize {
				t.Fatalf("first page: %s", state.notice)
			}
			if pattern == "^猫 hello$" && state.fileResults.Matches[0].Line != 1 {
				t.Fatal("line anchors missed the first line")
			}
			state.changeOpenPage(2*openPageSize, 0)
			waitOpenSearch(t, state)
			rows := state.fileResults.Matches
			shift := 0
			if doc.OverlayEditing() {
				shift = 1
			}
			column := 3
			if pattern == "^猫 hello$" {
				column = 1
			}
			if len(rows) != count-2*openPageSize || rows[0].Line != 2*openPageSize+1+shift || rows[len(rows)-1].Line != count+shift || rows[0].Column != column || !rows[0].LargeMatch || rows[0].LargeOverlay != doc.OverlayEditing() {
				t.Fatalf("last page: %s, len=%d", state.notice, len(rows))
			}
		})
	}
}

func TestOpenSearchNativeMenu(t *testing.T) {
	state := newModel()
	for _, menu := range state.buildUnifiedMenuSpec(menuTargetDarwin).Menus {
		if menu.MenuIndex != menuIndexSearch {
			continue
		}
		for _, item := range menu.Items {
			if item.Command == "Find All in Open Documents" && !item.Disabled {
				return
			}
		}
	}
	t.Fatal("missing native open documents command")
}

func TestOpenSearchCloseAcrossPages(t *testing.T) {
	state, driver := startDriver(t)
	first := state.space.Current()
	first.Editor.Insert(strings.Repeat("hit\n", openPageSize))
	state.space.NewDocument().Editor.Insert("unrelated")
	last := state.space.NewDocument()
	last.Editor.Insert("hit")
	state.showInActivePane(last)
	state.query.Insert("hit")
	state.findAllOpenDocuments()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, resultsNextPageID)
	clickID(t, driver, tabCloseScope.At(state.tabHitIndex(first)))
	clickID(t, driver, discardID)
	if !state.resultsOpen || state.openResults == nil || state.openResults.total != 1 || state.openResults.offset != 0 || len(state.resultDocuments) != 1 || state.resultDocuments[0] != last {
		t.Fatal("closing a full page left stale matches or an empty last page")
	}
	if state.fileResults.FilesSearched != 3 {
		t.Fatalf("original search covered three files, got %d after paging", state.fileResults.FilesSearched)
	}
	clickID(t, driver, state.resultRowID(0))
	if state.space.Current() != last {
		t.Fatal("wrong remaining tab")
	}
}
