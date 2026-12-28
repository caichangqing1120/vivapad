package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestChineseSearchControlsExposeTranslatedLabels(t *testing.T) {
	state, driver := startDriver(t)
	state.chineseUI = true
	clickID(t, driver, searchID)
	wants := map[gfx.ID]string{
		queryID:          "查找：",
		replacementID:    "替换为：",
		findNextID:       "下一个",
		findPreviousID:   "上一个",
		findAllCurrentID: "在当前文档中查找全部",
		findAllOpenID:    "在所有打开文档中查找",
		replaceID:        "替换",
		replaceAllID:     "全部替换",
		replaceOpenID:    "替换已打开文档",
		matchCaseID:      "区分大小写",
		wholeWordID:      "全词匹配",
		regexID:          "正则表达式",
		searchCloseID:    "关闭查找",
	}
	for _, hit := range driver.Snapshot().Hits {
		if want, ok := wants[hit.ID]; ok {
			if hit.Label != want {
				t.Errorf("hit %v = %q, want %q", hit.ID, hit.Label, want)
			}
			delete(wants, hit.ID)
		}
	}
	if len(wants) != 0 {
		t.Fatalf("missing translated search controls: %v", wants)
	}
}

func TestChineseFindResultsHeadingMakesTruncationVisible(t *testing.T) {
	state, driver := startDriver(t)
	state.chineseUI = true
	state.space.Current().Editor.Insert(strings.Repeat("x ", 2001))
	state.query.Insert("x")
	state.findAllCurrent()
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !state.fileResults.Truncated {
		t.Fatal("fixture did not exceed result limit")
	}
	for _, label := range driver.Snapshot().Labels {
		if strings.Contains(label.Value, "查找结果：x") && strings.Contains(label.Value, "仅显示前 2000 条") {
			return
		}
	}
	t.Fatal("result heading did not disclose the cap in Chinese")
}

func TestChineseInvalidRegexNoticeIsReadable(t *testing.T) {
	state, _ := startDriver(t)
	state.chineseUI = true
	state.searchOptions.Regex = true
	state.query.Insert("(")
	state.find(false)
	if message := state.statusMessage(state.notice); !strings.Contains(message, "正则表达式无效") || strings.Contains(message, "error parsing regexp") {
		t.Fatalf("invalid regex notice = %q", message)
	}
	if message := state.statusMessage("Searching large file..."); message != "正在搜索大文件…" {
		t.Fatalf("search progress notice = %q", message)
	}
	if message := state.statusMessage("Text not found   |   Large File (Read-Only)   122.1 MiB   Lines indexed: 1000000 / 1000000   Ln: 5  Col: 1"); !strings.Contains(message, "未找到匹配内容") || !strings.Contains(message, "已索引行数：") {
		t.Fatalf("combined large-file status = %q", message)
	}
	if message := state.statusMessage("Showing first 2000 matches in current document"); message != "仅显示当前文档前 2000 条匹配" {
		t.Fatalf("truncated search notice = %q", message)
	}
}

func TestChineseDirectoryAndIncrementalSearchControls(t *testing.T) {
	state, driver := startDriver(t)
	state.chineseUI = true
	state.command("Find in Files...")
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	wants := map[gfx.ID]string{
		filesSearchID:  "查找全部",
		filesBrowseID:  "浏览…",
		filesCancelID:  "取消",
		filesRootID:    "目录：",
		filesPatternID: "筛选：",
	}
	for _, hit := range driver.Snapshot().Hits {
		if want, ok := wants[hit.ID]; ok {
			if hit.Label != want {
				t.Errorf("directory search hit %v = %q, want %q", hit.ID, hit.Label, want)
			}
			delete(wants, hit.ID)
		}
	}
	if len(wants) != 0 {
		t.Fatalf("missing translated directory controls: %v", wants)
	}
	state.filesDialogOpen = false
	state.openIncrementalSearch(false)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	wants = map[gfx.ID]string{
		incrementQueryID:     "增量查找",
		incrementMatchCaseID: "区分大小写",
		incrementHighlightID: "高亮全部",
		incrementCountID:     "计数",
	}
	for _, hit := range driver.Snapshot().Hits {
		if want, ok := wants[hit.ID]; ok {
			if hit.Label != want {
				t.Errorf("incremental search hit %v = %q, want %q", hit.ID, hit.Label, want)
			}
			delete(wants, hit.ID)
		}
	}
	if len(wants) != 0 {
		t.Fatalf("missing translated incremental controls: %v", wants)
	}
}

func TestChineseLargeReplaceNotices(t *testing.T) {
	state, _ := startDriver(t)
	state.chineseUI = true
	for input, want := range map[string]string{
		"Turn off read-only or monitoring before replacing this file":                        "替换此文件前请关闭只读或实时监控",
		"Save modified tabs and turn off read-only or monitoring before replacing this file": "替换此文件前请保存已修改的标签页，并关闭只读或实时监控",
		"Replacing large file...":                          "正在替换大文件…",
		"Canceling large file replacement...":              "正在取消大文件替换…",
		"No changes to replace":                            "没有需要替换的内容",
		"Replaced 2 occurrence(s) on disk":                 "已在磁盘替换 2 处",
		"File state changed; cancel and try again":         "文件已发生变化，请取消后重试",
		"large file was replaced, truncated, or rewritten": "大文件源文件已变化，请从磁盘重新加载后再试",
		"large file was replaced, truncated, or rewritten: source change tracking unavailable: denied": "无法核实大文件源文件状态，已拒绝替换",
		"Match extends beyond the visible segment; use Replace All or narrow the search":               "匹配内容超出可见区段，请使用“全部替换”或缩小查找范围",
		"search pattern is too long":                                        "查找内容过长",
		"File replaced on disk, but a tab failed to reload: Text not found": "已写入磁盘，但标签页重新加载失败：未找到匹配内容",
		"Large file changed on disk; reload from disk and try again":        "大文件已变化，请从磁盘重新加载后再试",
		"Selection stopped at loaded large-file segment":                    "选区停在大文件当前加载区段边界，未覆盖整行",
	} {
		if got := state.statusMessage(input); got != want {
			t.Errorf("notice %q = %q, want %q", input, got, want)
		}
	}
	state.chineseUI = false
	if got := state.statusMessage("Replacing large file..."); got != "Replacing large file..." {
		t.Fatalf("English notice changed: %q", got)
	}
}
