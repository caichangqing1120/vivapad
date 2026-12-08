package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/regexengine"
)

func searchUIContains(driver *app.Driver, value string) bool {
	for _, label := range driver.Snapshot().Texts {
		if strings.Contains(label.Value, value) {
			return true
		}
	}
	return false
}

func pumpSearchUI(t *testing.T, state *model, driver *app.Driver) {
	t.Helper()
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
}

func TestSearchEngineBadgesAndTemplateHints(t *testing.T) {
	for _, chinese := range []bool{false, true} {
		for _, dark := range []bool{false, true} {
			state, driver := startDriver(t)
			state.chineseUI, state.searchOpen, state.searchOptions.Regex = chinese, true, true
			if dark {
				state.command("Theme: Modern Dark")
			}
			if err := driver.Resize(640, 400); err != nil {
				t.Fatal(err)
			}
			for _, tc := range []struct{ query, badge string }{{"abc", "RE2"}, {`(?<=a)b`, "PCRE"}, {"", ""}} {
				state.query = text.NewEditor(tc.query)
				pumpSearchUI(t, state, driver)
				got := ""
				for _, hit := range driver.Snapshot().Hits {
					if hit.ID == searchEngineBadgeID {
						got = hit.Label
					}
				}
				if got != tc.badge {
					t.Fatalf("query %q: badge = %q, want %q", tc.query, got, tc.badge)
				}
				if !searchUIContains(driver, `$1 \1 ${name} \U \L \E \u \l`) {
					t.Fatal("missing replacement template hint")
				}
				if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
					t.Fatalf("search layout: %+v", problems)
				}
			}
			state.searchOptions.Regex = false
			state.query = text.NewEditor("abc")
			pumpSearchUI(t, state, driver)
			for _, hit := range driver.Snapshot().Hits {
				if hit.ID == searchEngineBadgeID || hit.ID == replacementHintID {
					t.Fatal("regex-only control visible in literal mode")
				}
			}
			driver.Close()
		}
	}
}

func TestUnsupportedSearchGuidanceInBothLanguages(t *testing.T) {
	for _, chinese := range []bool{false, true} {
		for _, tc := range []struct{ query, en, zh string }{
			{`a\K`, "use a lookbehind assertion (?<=...) instead", `暂不支持 \K，可改用后顾断言 (?<=...)`},
			{`(?R)`, "split into multiple patterns", "暂不支持递归，请拆分为多个模式"},
			{`(?1)`, "split into multiple patterns", "暂不支持递归，请拆分为多个模式"},
			{`(?&name)`, "split into multiple patterns", "暂不支持递归，请拆分为多个模式"},
			{`(?P>name)`, "split into multiple patterns", "暂不支持递归，请拆分为多个模式"},
			{`a++`, "use an atomic group (?>...) instead", "暂不支持占有量词，可改用原子组 (?>...)"},
			{`a*+`, "use an atomic group (?>...) instead", "暂不支持占有量词，可改用原子组 (?>...)"},
			{`a?+`, "use an atomic group (?>...) instead", "暂不支持占有量词，可改用原子组 (?>...)"},
			{`a{1,3}+`, "use an atomic group (?>...) instead", "暂不支持占有量词，可改用原子组 (?>...)"},
		} {
			state, driver := startDriver(t)
			state.chineseUI, state.searchOpen, state.searchOptions.Regex = chinese, true, true
			state.command("Theme: Modern Dark")
			state.query = text.NewEditor(tc.query)
			state.space.Current().Editor.Insert("aaa")
			pumpSearchUI(t, state, driver)
			clickID(t, driver, findNextID)
			want := tc.en
			if chinese {
				want = tc.zh
			}
			if !strings.Contains(state.statusMessage(state.notice), want) || !searchUIContains(driver, want) {
				t.Fatalf("%q chinese=%t: notice=%q", tc.query, chinese, state.statusMessage(state.notice))
			}
			if count, err := state.space.Current().ReplaceAllWith(tc.query, "x", state.searchOptions); count != 0 || !errors.Is(err, regexengine.ErrUnsupportedFeature) || state.space.Current().Editor.String() != "aaa" {
				t.Fatalf("unsupported replacement = %d, %v", count, err)
			}
			driver.Close()
		}
	}
}

func TestSearchErrorPreservesLineAndColumn(t *testing.T) {
	for _, chinese := range []bool{false, true} {
		state, driver := startDriver(t)
		state.searchOpen, state.searchOptions.Regex, state.chineseUI = true, true, chinese
		state.query = text.NewEditor("abc\n中\\q")
		state.find(false)
		want := "at line 2, column 2"
		if chinese {
			want = "第 2 行，第 2 列"
		}
		pumpSearchUI(t, state, driver)
		if !strings.Contains(state.statusMessage(state.notice), want) || !searchUIContains(driver, want) {
			t.Fatalf("position missing: %q", state.statusMessage(state.notice))
		}
		driver.Close()
	}
}

func TestSearchBadgeCacheTracksQueryOptionsDocumentAndEdits(t *testing.T) {
	state, _ := startDriver(t)
	state.searchOptions.Regex = true
	state.query = text.NewEditor(`a\K`)
	_, first := state.searchEngineInfo()
	_, second := state.searchEngineInfo()
	if first == nil || first != second {
		t.Fatal("unchanged frame recompiled the invalid query")
	}
	state.space.Current().Editor.Insert("changed")
	_, changed := state.searchEngineInfo()
	if changed == first {
		t.Fatal("document edit did not invalidate cache")
	}
	state.searchOptions.MatchCase = true
	_, changedOptions := state.searchEngineInfo()
	if changedOptions == changed {
		t.Fatal("option change did not invalidate cache")
	}
	state.query = text.NewEditor(`(?=a)`)
	if engine, err := state.searchEngineInfo(); engine != "PCRE" || err != nil {
		t.Fatalf("query change = %q, %v", engine, err)
	}
	state.space.NewDocument()
	if _, err := state.searchEngineInfo(); err != nil || state.searchEngineCache.doc != state.space.Current() {
		t.Fatal("document switch did not invalidate cache")
	}
}

func TestSearchRE2OnlyBadgeInBothLanguages(t *testing.T) {
	old := document.LightweightThreshold
	document.LightweightThreshold = 16
	t.Cleanup(func() { document.LightweightThreshold = old })
	path := filepath.Join(t.TempDir(), "light.txt")
	if err := os.WriteFile(path, []byte(strings.Repeat("a", 32)), 0600); err != nil {
		t.Fatal(err)
	}
	for _, chinese := range []bool{false, true} {
		state, driver := startDriver(t)
		if !state.openDocumentPaths([]string{path}) {
			t.Fatal(state.notice)
		}
		state.searchOpen, state.searchOptions.Regex, state.chineseUI = true, true, chinese
		state.command("Theme: Modern Dark")
		for _, query := range []string{"a", `(?=a)a`} {
			state.query = text.NewEditor(query)
			pumpSearchUI(t, state, driver)
			want := state.preferenceText("Document too large; RE2 only")
			if !searchUIContains(driver, "RE2 Only") || !searchUIContains(driver, want) {
				t.Fatalf("missing RE2 Only badge/hint for %q", query)
			}
		}
		driver.Close()
	}
}

func TestSelectionReplaceUsesOriginalContextAndOneUndo(t *testing.T) {
	state, driver := startDriver(t)
	state.searchOpen, state.searchOptions.Regex = true, true
	doc := state.space.Current()
	doc.Editor.Insert("ab ab ab")
	doc.Editor.SetSelection(text.Range{Start: 3, End: 5})
	state.query = text.NewEditor(`(?<=a)b`)
	state.replacement = text.NewEditor(`\U$0`)
	pumpSearchUI(t, state, driver)
	clickID(t, driver, searchInSelectionID)
	clickID(t, driver, replaceAllID)
	if got := doc.Editor.String(); got != "ab aB ab" {
		t.Fatalf("selected replacement = %q", got)
	}
	clickID(t, driver, undoID)
	if got := doc.Editor.String(); got != "ab ab ab" {
		t.Fatalf("single undo = %q", got)
	}
}

func TestRE2SearchBoundaryMessageTranslation(t *testing.T) {
	for _, chinese := range []bool{false, true} {
		state, driver := startDriver(t)
		state.chineseUI, state.searchOpen = chinese, true
		state.notice = regexengine.ErrRE2OnlySearch.Error()
		pumpSearchUI(t, state, driver)
		want := "PCRE syntax is not supported in directory/large-file search; use RE2 syntax"
		if chinese {
			want = "目录/大文件搜索不支持 PCRE 语法，请使用 RE2 语法"
		}
		if state.statusMessage(state.notice) != want || !searchUIContains(driver, want) {
			t.Fatalf("boundary error = %q", state.statusMessage(state.notice))
		}
		driver.Close()
	}
}

func TestDirectoryPCREErrorReachesDialogInBothLanguages(t *testing.T) {
	for _, chinese := range []bool{false, true} {
		for _, replacing := range []bool{false, true} {
			state, driver := startDriver(t)
			state.chineseUI, state.searchOptions.Regex = chinese, true
			state.command("Theme: Modern Dark")
			state.command("Find in Files...")
			state.filesReplaceMode = replacing
			state.filesRoot = text.NewEditor(".")
			// Line-scoped PCRE displays "PCRE" badge in Find in Files dialog.
			state.query = text.NewEditor(`(?=a)a`)
			if err := driver.Resize(640, 400); err != nil {
				t.Fatal(err)
			}
			pumpSearchUI(t, state, driver)
			if !searchUIContains(driver, "PCRE") {
				t.Fatal("dialog omitted PCRE badge for line-scoped PCRE query")
			}
			// Multiline PCRE displays "RE2 Only" badge and returns ErrRE2OnlySearch.
			state.query = text.NewEditor(`(?s)(?=a)a`)
			pumpSearchUI(t, state, driver)
			if replacing {
				clickID(t, driver, replacePreviewID)
			} else {
				clickID(t, driver, filesSearchID)
			}
			waitMonitorState(t, driver, func() bool { return !state.filesSearching })
			if state.filesMessage != regexengine.ErrRE2OnlySearch.Error() || state.replacePlan != nil || len(state.fileResults.Matches) != 0 {
				t.Fatalf("directory error = %q", state.filesMessage)
			}
			want := state.statusMessage(state.filesMessage)
			found := false
			for _, hit := range driver.Snapshot().Hits {
				if hit.ID == searchErrorHintID && hit.Label == want && hit.Hint == want {
					found = true
				}
			}
			if !found || !searchUIContains(driver, "RE2 Only") {
				t.Fatal("dialog omitted complete PCRE error or RE2 Only badge")
			}
			if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
				t.Fatalf("directory search layout: %+v", problems)
			}
			driver.Close()
		}
	}
}

func TestLargePCREErrorAndSelectionReplacementGuard(t *testing.T) {
	state, path := largeReplaceFixture(t)
	driver, err := app.NewDriver(newConfig(state), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	state.searchOpen, state.searchOptions.Regex = true, true
	// P1-1: single-line PCRE succeeds via parallel chunked SearchLinePCRE.
	state.query = text.NewEditor(`(?=alpha)alpha`)
	pumpSearchUI(t, state, driver)
	clickID(t, driver, findAllCurrentID)
	waitMonitorState(t, driver, func() bool { return state.largeSearch == nil })
	if !strings.Contains(state.notice, "matches") {
		t.Fatalf("expected line-scoped PCRE matches, got notice = %q", state.notice)
	}
	// Multiline PCRE still enforces RE2-only safety guard in large files.
	state.searchOpen = true
	state.query = text.NewEditor(`(?s)(?=alpha)alpha`)
	for _, chinese := range []bool{false, true} {
		state.searchOpen = true
		state.chineseUI = chinese
		pumpSearchUI(t, state, driver)
		clickID(t, driver, findAllCurrentID)
		waitMonitorState(t, driver, func() bool { return state.largeSearch == nil })
		if state.notice != regexengine.ErrRE2OnlySearch.Error() {
			t.Fatalf("large search error = %q", state.notice)
		}
		found := false
		for _, hit := range driver.Snapshot().Hits {
			if hit.ID == searchErrorHintID && hit.Label == state.statusMessage(state.notice) {
				found = true
			}
		}
		if !found {
			t.Fatal("large search error missing from search strip")
		}
	}
	state.query = text.NewEditor("alpha")
	state.replacement = text.NewEditor("changed")
	pumpSearchUI(t, state, driver)
	clickID(t, driver, searchInSelectionID)
	clickID(t, driver, replaceAllID)
	if state.largeReplace != nil || state.notice != "Selection replacement is not supported in large files" {
		t.Fatalf("large selection attempted whole-file replacement: %q", state.notice)
	}
	value, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(value), "changed") {
		t.Fatalf("large file was modified: %v", err)
	}
}
