package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/searchfiles"
)

func TestLargeIncrementalSearchNeverReportsFalseMiss(t *testing.T) {
	state, _ := largeReplaceFixture(t)
	state.chineseUI = true
	state.command("Incremental Search")
	state.incrementQuery.Insert("alpha")
	state.findIncremental(false, false)
	if state.incrementStatus == "Phrase not found" || !strings.Contains(state.statusMessage(state.notice), "大文件") || !strings.Contains(state.statusMessage(state.notice), "查找") {
		t.Fatalf("existing word was reported missing: status=%q notice=%q", state.incrementStatus, state.statusMessage(state.notice))
	}
}

func TestLargeMarkAllDoesNotReportFalseZero(t *testing.T) {
	state, _ := largeReplaceFixture(t)
	state.chineseUI = true
	state.command("Mark...")
	state.query.Insert("alpha")
	state.markAll()
	if strings.Contains(state.notice, "0 occurrence(s) marked") || !strings.Contains(state.statusMessage(state.notice), "大文件") {
		t.Fatalf("existing word was reported absent: %q", state.statusMessage(state.notice))
	}
}

func TestFindAllOpenStreamsLargeFilesAndDisclosesUnsupportedCrossLinePCRESkips(t *testing.T) {
	state, _ := largeReplaceFixture(t)
	state.chineseUI = true
	state.space.NewDocument().Editor.Insert("unrelated")

	// 1. Literal search streams directly across open LargeFile tabs without skipping!
	state.query.Insert("alpha")
	driver, err := app.NewDriver(newConfig(state), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	state.findAllOpenDocuments()
	waitOpenSearch(t, state)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.fileResults.FilesSkipped != 0 || len(state.fileResults.Matches) == 0 {
		t.Fatalf("expected open LargeFile tab to stream literal matches, got %+v", state.fileResults)
	}

	// 2. Cross-line PCRE lookahead ((?s)...) succeeds on ordinary tabs while cleanly disclosing skipped large files in Chinese.
	state.searchOptions.Regex = true
	state.query = text.NewEditor(`(?s)alpha\nbeta(?=x)`)
	state.findAllOpenDocuments()
	waitOpenSearch(t, state)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.fileResults.FilesSkipped != 1 || len(state.fileResults.Matches) != 0 {
		t.Fatalf("result hid skipped large file on cross-line PCRE: %+v (notice=%q)", state.fileResults, state.notice)
	}
	for _, label := range driver.Snapshot().Labels {
		if strings.Contains(label.Value, "跳过 1 个大文件") {
			if notice := state.statusMessage(state.notice); !strings.Contains(notice, "跳过 1 个大文件") || strings.Contains(notice, "use Find All") {
				t.Fatalf("mixed-language skipped-file status: %q", notice)
			}
			return
		}
	}
	t.Fatalf("result heading omitted skipped large file: %+v", driver.Snapshot().Labels)
}

func TestFindAllOpenLongQueryKeepsSkippedCountVisible(t *testing.T) {
	state, driver := startDriver(t)
	state.chineseUI = true
	state.resultQuery = strings.Repeat("long-pattern-", 20)
	state.resultOpenDocuments = true
	state.resultsOpen = true
	if err := driver.Resize(640, 400); err != nil {
		t.Fatal(err)
	}
	for _, result := range []searchfiles.Result{
		{FilesSkipped: 2},
		{FilesSkipped: 2, Truncated: true, Matches: make([]searchfiles.Match, 2000)},
	} {
		state.replaceFileResults(result)
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, label := range driver.Snapshot().Labels {
			if strings.Contains(label.Value, "跳过 2 个大文件") {
				found = true
			}
		}
		if !found {
			t.Fatalf("long query hid skipped-large-file count when truncated=%t", result.Truncated)
		}
	}
}

func TestChineseMarkDialogLabelsAndStatusAreTranslated(t *testing.T) {
	state, driver := startDriver(t)
	state.chineseUI = true
	state.command("Mark...")
	state.notice = "0 occurrence(s) marked"
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	wants := map[gfx.ID]string{
		markPanelID: "标记", queryID: "查找内容", matchCaseID: "区分大小写", wholeWordID: "全词匹配",
		markBookmarkID: "标记所在行", markPurgeID: "清除旧标记", markInSelectionID: "仅在选区",
		markWrapID: "循环查找", markModeScope.At(0): "普通", markModeScope.At(1): "扩展",
		markModeScope.At(2): "正则表达式", markAllID: "标记全部", markClearID: "清除全部标记",
		markCopyID: "复制标记文本", markCloseID: "关闭",
	}
	for _, hit := range driver.Snapshot().Hits {
		if want, ok := wants[hit.ID]; ok {
			if hit.Label != want {
				t.Errorf("hit %v: got %q, want %q", hit.ID, hit.Label, want)
			}
			delete(wants, hit.ID)
		}
	}
	if len(wants) != 0 {
		t.Fatalf("translated Mark controls missing: %v", wants)
	}
	visible := map[string]bool{"查找内容": false, "搜索模式": false, "标记全部": false, "已标记 0 处": false}
	for _, text := range driver.Snapshot().Texts {
		if _, ok := visible[text.Value]; ok {
			visible[text.Value] = true
		}
	}
	for label, found := range visible {
		if !found {
			t.Errorf("Mark dialog did not paint %q", label)
		}
	}
	state.markMode = "regex"
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == markDotAllID && hit.Label != "点号匹配换行" {
			t.Fatalf("regex-only option kept English AX name: %q", hit.Label)
		}
	}
	if got := state.statusMessage("0 occurrence(s) marked"); got != "已标记 0 处" {
		t.Fatalf("Mark count not localized: %q", got)
	}
	for message, want := range map[string]string{
		"Enter text to mark":                    "请输入要标记的内容",
		"Marks cleared":                         "已清除标记",
		"No marks to copy":                      "没有可复制的标记",
		"Marked text copied":                    "已复制标记文本",
		"Choose one ordinary selection to mark": "请选择单个普通选区进行标记",
		"incomplete extended escape":            "扩展转义不完整",
		"unsupported extended escape \\q":       "不支持的扩展转义 \\q",
	} {
		if got := state.statusMessage(message); got != want {
			t.Errorf("Mark notice %q: got %q, want %q", message, got, want)
		}
	}
}

func TestLargeSelectedFindScansWholeFileLiterally(t *testing.T) {
	state, path := largeReplaceFixture(t)
	literalPath := filepath.Join(filepath.Dir(path), "literal.log")
	if err := os.WriteFile(literalPath, []byte("a.b axb\r\n"+strings.Repeat("axb filler\r\n", 220)+"a.b final\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if !state.openDocumentPaths([]string{literalPath}) {
		t.Fatal(state.notice)
	}
	driver, err := app.NewDriver(newConfig(state), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	doc := state.space.Current()
	view := state.largeView(doc, 0)
	view.anchor, view.caret = 0, 3
	state.query = text.NewEditor("prior")
	options := document.SearchOptions{Regex: true, MatchCase: true, WholeWord: true}
	state.searchOptions = options
	state.command("Select and Find Next")
	if state.query.String() != "a.b" || state.searchOptions != options {
		t.Fatalf("selection search changed stored options: query=%q options=%+v", state.query.String(), state.searchOptions)
	}
	waitMonitorState(t, driver, func() bool {
		line, _, _ := view.position()
		return line == 222 && view.selectedText() == "a.b"
	})
	view.move(1)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	view.anchor, view.caret = 0, 3
	state.query = text.NewEditor("prior")
	state.command("Find (Volatile) Next")
	if state.query.String() != "prior" || state.searchOptions != options {
		t.Fatalf("volatile search changed find bar: query=%q options=%+v", state.query.String(), state.searchOptions)
	}
	waitMonitorState(t, driver, func() bool {
		line, _, _ := view.position()
		return line == 222 && view.selectedText() == "a.b"
	})
}

func TestLargeSelectedFindExpandsCurrentWord(t *testing.T) {
	state, _ := largeReplaceFixture(t)
	driver, err := app.NewDriver(newConfig(state), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	view := state.largeView(state.space.Current(), 0)
	view.anchor, view.caret = 2, 2
	state.command("Select and Find Next")
	if state.query.String() != "alpha" {
		t.Fatalf("current word did not become query: %q", state.query.String())
	}
	waitMonitorState(t, driver, func() bool {
		line, _, _ := view.position()
		return line == 2 && view.selectedText() == "alpha"
	})
}

func TestLargeSelectedFindForwardAfterReverseSelection(t *testing.T) {
	state, _ := largeReplaceFixture(t)
	driver, err := app.NewDriver(newConfig(state), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	view := state.largeView(state.space.Current(), 0)
	view.anchor, view.caret = 5, 0
	state.command("Select and Find Next")
	waitMonitorState(t, driver, func() bool {
		line, _, _ := view.position()
		return line == 2 && view.selectedText() == "alpha"
	})
}

func TestLargeSelectedFindRejectsOverlongCurrentWord(t *testing.T) {
	state, path := largeReplaceFixture(t)
	longPath := filepath.Join(filepath.Dir(path), "long-word.log")
	if err := os.WriteFile(longPath, []byte(strings.Repeat("x", selectedFindLimit+1)+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if !state.openDocumentPaths([]string{longPath}) {
		t.Fatal(state.notice)
	}
	driver, err := app.NewDriver(newConfig(state), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	view := state.largeView(state.space.Current(), 0)
	view.anchor, view.caret = 2, 2
	state.query = text.NewEditor("prior")
	state.command("Select and Find Next")
	if state.largeSearch != nil || state.query.String() != "prior" || !strings.Contains(state.notice, "1024") {
		t.Fatalf("overlong word started partial search: job=%v query=%q notice=%q", state.largeSearch, state.query.String(), state.notice)
	}
	state.chineseUI = true
	if got := state.statusMessage(state.notice); !strings.Contains(got, "1024") || strings.Contains(got, "Selection exceeds") {
		t.Fatalf("overlong selected search notice not localized: %q", got)
	}
}

func TestLargeSelectedFindRejectsMultilineSelectionWithoutFalseMiss(t *testing.T) {
	state, _ := largeReplaceFixture(t)
	driver, err := app.NewDriver(newConfig(state), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	view := state.largeView(state.space.Current(), 0)
	view.anchor, view.caret = 0, strings.IndexByte(view.value, '\n')+2
	state.command("Select and Find Next")
	if state.largeSearch != nil || !strings.Contains(state.notice, "cannot span lines") {
		t.Fatalf("multiline selection reported a false miss: job=%v notice=%q", state.largeSearch, state.notice)
	}
}

func TestTabPaintCancelsPendingLargeEndBeforeSwitchingBack(t *testing.T) {
	state, _ := largeReplaceFixture(t)
	driver, err := app.NewDriver(newConfig(state), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	doc := state.space.Current()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	state.largeEnd = &largeEndJob{doc: doc, pane: 0, cancel: cancel, reply: make(chan largeEndReply, 1)}
	state.space.NewDocument()
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.largeEnd != nil || ctx.Err() != context.Canceled {
		t.Fatalf("tab paint retained pending End: job=%v context=%v", state.largeEnd, ctx.Err())
	}
	state.space.Select(state.documentIndex(doc))
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.largeEnd != nil {
		t.Fatal("switching back revived canceled End")
	}
}
