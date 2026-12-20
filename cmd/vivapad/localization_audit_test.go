package main

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/text"
	"vivapad/internal/hashops"
	"vivapad/internal/macro"
)

func TestCompareInlineDiffSpansAndAutoSplit(t *testing.T) {
	leftLine := "  \"a\": \"1\"\n"
	rightLine := "  \"b\": \"2\"\n"
	leftSpans := inlineDiffSpans(leftLine, rightLine)
	wantLeft := []text.Span{{Start: 3, End: 4}, {Start: 8, End: 9}}
	if !slices.Equal(leftSpans, wantLeft) {
		t.Fatalf("left inlineDiffSpans = %+v, want %+v", leftSpans, wantLeft)
	}
	rightSpans := inlineDiffSpans(rightLine, leftLine)
	wantRight := []text.Span{{Start: 3, End: 4}, {Start: 8, End: 9}}
	if !slices.Equal(rightSpans, wantRight) {
		t.Fatalf("right inlineDiffSpans = %+v, want %+v", rightSpans, wantRight)
	}

	// Calling Compare Split Views with >=2 open tabs and !splitEnabled should auto-split cleanly.
	state, driver := startDriver(t)
	first := state.space.Current()
	first.Editor.Insert("{\n  \"k\": \"old\"\n}\n")
	second := state.space.NewDocument()
	second.Editor.Insert("{\n  \"k\": \"new\"\n}\n")
	if state.splitEnabled {
		t.Fatal("expected split view initially disabled")
	}
	state.chineseUI = true
	state.command(compareSplitCommand)
	if !state.splitEnabled || state.comparison == nil {
		t.Fatalf("Compare Split Views did not auto-split: split=%t comparison=%v notice=%q", state.splitEnabled, state.comparison, state.notice)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.paneDocument(0) == state.paneDocument(1) {
		t.Fatal("auto-split placed the same document in both panes")
	}
	if got := state.statusMessage(state.notice); !strings.Contains(got, "对比") || strings.Contains(got, "Compare") {
		t.Fatalf("compare notice was not localized: %q", got)
	}
}

func modalSnapshotStrings(snapshot app.Snapshot) []string {
	seen := make(map[string]struct{})
	var out []string
	add := func(s string) {
		if s == "" {
			return
		}
		if _, ok := seen[s]; !ok {
			seen[s] = struct{}{}
			out = append(out, s)
		}
	}
	for _, txt := range snapshot.Texts {
		if txt.Layer >= 3 {
			add(txt.Value)
		}
	}
	for _, hit := range snapshot.Hits {
		if hit.Layer >= 3 {
			add(hit.Label)
		}
	}
	return out
}

func assertLocalized(t *testing.T, rendered, wantChinese, forbidEnglish []string) {
	t.Helper()
	joined := strings.Join(rendered, "\n")
	for _, want := range wantChinese {
		if !strings.Contains(joined, want) {
			t.Errorf("missing expected Chinese text %q in rendered snapshot:\n%s", want, joined)
		}
	}
	for _, bad := range forbidEnglish {
		for _, item := range rendered {
			if item == bad || strings.Contains(item, bad) {
				t.Errorf("leaked untranslated English %q (inside %q)", bad, item)
			}
		}
	}
}

func TestAllDialogsAndPanelsLocalizedInChinese(t *testing.T) {

	cases := []struct {
		name   string
		open   func(state *model)
		want   []string
		forbid []string
	}{
		{
			name:   "Debug Info",
			open:   func(state *model) { state.command(debugHelpCommand) },
			want:   []string{"调试信息", "构建：", "提交版本：", "不可用", "平台：", "复制", "关闭"},
			forbid: []string{"Debug Info", "Development build", "Revision:", "Unavailable", "Copy", "Close"},
		},
		{
			name:   "About",
			open:   func(state *model) { state.command(aboutHelpCommand) },
			want:   []string{"关于 VivaPad", "构建：", "提交版本：", "平台：", "关闭"},
			forbid: []string{"About VivaPad", "Development build", "Unavailable", "Close"},
		},
		{
			name:   "Summary",
			open:   func(state *model) { state.command("Summary...") },
			want:   []string{"文档摘要", "字符数", "单词数：", "行数：", "确定"},
			forbid: []string{"Summary", "Words:", "Lines:", "Document length:", "OK"},
		},
		{
			name:   "Column Editor",
			open:   func(state *model) { state.command("Column Editor...") },
			want:   []string{"列块 / 多选区编辑器", "要插入的文本", "插入", "取消"},
			forbid: []string{"Column / Multi-Selection Editor", "Text to insert", "Cancel"},
		},
		{
			name:   "Date Time Format",
			open:   func(state *model) { state.openDateTimeDialog() },
			want:   []string{"日期时间格式", "自定义格式", "保存", "取消"},
			forbid: []string{"Date Time Format", "Customized format", "Save", "Cancel"},
		},
		{
			name:   "Find Characters in Range",
			open:   func(state *model) { state.openByteRangeDialog() },
			want:   []string{"查找字符范围", "字节范围", "方向", "循环查找", "关闭"},
			forbid: []string{"Find Characters in Range", "Byte range", "Direction", "Wrap around", "Close"},
		},
		{
			name:   "Hash Tool",
			open:   func(state *model) { state.hashAlgorithm = hashops.MD5; state.openHashDialog(hashFromText) },
			want:   []string{"生成 MD5", "待计算文本", "按行分别计算哈希", "复制", "关闭"},
			forbid: []string{"Generate MD5", "Text to hash", "Hash each line", "Copy", "Close"},
		},
		{
			name:   "Save Macro",
			open:   func(state *model) { state.macroLast = []macro.Step{{}}; state.openSaveMacroDialog() },
			want:   []string{"保存当前录制的宏", "宏名称", "保存宏", "取消"},
			forbid: []string{"Save Current Recorded Macro", "Macro name", "Save macro", "Cancel"},
		},
		{
			name:   "Run Macro",
			open:   func(state *model) { state.macroLast = []macro.Step{{}}; state.openRunMacroDialog() },
			want:   []string{"多次运行宏", "当前录制的宏", "运行宏", "取消"},
			forbid: []string{"Run a Macro Multiple Times", "Current recorded macro", "Run until end of file", "Run macro", "Cancel"},
		},
		{
			name:   "Save Session Options",
			open:   func(state *model) { state.saveSessionOptionsOpen = true },
			want:   []string{"保存会话", "同时保存文件夹工作区", "保存...", "取消"},
			forbid: []string{"Save Session", "Save Folder as Workspace", "Save...", "Cancel"},
		},
		{
			name:   "Run Dialog",
			open:   func(state *model) { state.command("Run...") },
			want:   []string{"运行...", "要运行的程序或命令", "运行", "取消"},
			forbid: []string{"Run...", "Program to Run", "Cancel"},
		},
		{
			name:   "Search Engine",
			open:   func(state *model) { state.command(webSearchSettingsCommand) },
			want:   []string{"搜索引擎", "自定义", "保存", "取消"},
			forbid: []string{"Search Engine", "HTTPS search template", "Cancel"},
		},
		{
			name:   "Windows Dialog",
			open:   func(state *model) { state.command("Windows...") },
			want:   []string{"窗口 - ", "个文档", "激活窗口", "关闭窗口", "确定"},
			forbid: []string{"Windows -", "documents", "Activate", "Close window(s)", "OK"},
		},
		{
			name:   "Style Configurator",
			open:   func(state *model) { state.command(styleConfiguratorCommand) },
			want:   []string{"配色与样式配置", "编辑器字号：", "恢复默认设置", "保存", "取消"},
			forbid: []string{"Style Configurator", "Editor font size:", "Restore Defaults", "Save", "Cancel"},
		},
		{
			name:   "Preferences Session",
			open:   func(state *model) { state.command("Preferences..."); state.preferencesPage = preferencesSessionPage },
			want:   []string{"提权保存缓存", "自定义时长", "应用", "提权会话", "立即清除", "关闭"},
			forbid: []string{"Admin save cache", "Custom duration", "Clear Session", "Close"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			state, driver := startDriver(t)
			state.chineseUI = true
			if err := driver.Resize(1280, 800); err != nil {
				t.Fatal(err)
			}
			tc.open(state)
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			assertLocalized(t, modalSnapshotStrings(driver.Snapshot()), tc.want, tc.forbid)
		})
	}

	// Verify newly added v0.5/v0.6 workbenches & popovers are localized in Simplified Chinese.
	allStrings := func(snap app.Snapshot) []string {
		var out []string
		for _, txt := range snap.Texts {
			if txt.Value != "" {
				out = append(out, txt.Value)
			}
		}
		for _, hit := range snap.Hits {
			if scope := hit.ID.Scope(); scope == tabCloseScope || scope == tabPinScope || hit.ID == editorID || hit.ID == rightEditorID {
				continue
			}
			if hit.Label != "" {
				out = append(out, hit.Label)
			}
		}
		return out
	}

	workbenchCases := []struct {
		name   string
		setup  func(state *model)
		want   []string
		forbid []string
	}{
		{
			name: "Extensions Manager",
			setup: func(state *model) {
				state.command(extensionsCommand)
			},
			want:   []string{"外部扩展管理", "安装示例扩展", "导入…", "最近输出 / 错误日志", "关闭"},
			forbid: []string{"External Extensions", "Install Samples", "Import...", "Last Output / Log", "Close"},
		},
		{
			name: "Local History",
			setup: func(state *model) {
				tmp := t.TempDir()
				state.sessionPath = filepath.Join(tmp, "session.json")
				doc := state.space.Current()
				doc.Path = filepath.Join(tmp, "notes.txt")
				doc.Name = "notes.txt"
				doc.Editor.Insert("hello history")
				state.recordLocalHistory(doc, "save")
				state.command(localHistoryCommand)
			},
			want:   []string{"本地历史记录", "恢复此版本", "与当前版本对比", "关闭"},
			forbid: []string{"Local History", "Restore Version", "Compare with Current", "Close"},
		},
		{
			name: "Code Snippets",
			setup: func(state *model) {
				tmp := t.TempDir()
				state.sessionPath = filepath.Join(tmp, "session.json")
				state.command(snippetsCommand)
			},
			want:   []string{"代码片段与模板库", "插入片段", "新建"},
			forbid: []string{"Code Snippets & Templates", "Insert Snippet", "All languages"},
		},
		{
			name: "Outline Panel",
			setup: func(state *model) {
				state.space.Current().Editor.Insert(`{"key":"value"}`)
				state.command(outlinePanelCommand)
			},
			want:   []string{"结构大纲", "复制路径"},
			forbid: []string{"Copy Path", "Open a JSON or XML document"},
		},
		{
			name: "Markdown Preview",
			setup: func(state *model) {
				doc := state.space.Current()
				doc.Editor.Insert("# Hello\n\nBody\n")
				state.languages[doc] = ".md"
				state.command(markdownPreviewCommand)
			},
			want:   []string{"Markdown 实时预览"},
			forbid: []string{"Empty Markdown document"},
		},
		{
			name: "Smart Pill & Selection Decode",
			setup: func(state *model) {
				doc := state.space.Current()
				doc.Editor.Insert(`{"a":1,"b":2,"c":"long enough minified payload for smart pill localization check","d":[1,2,3,4],"color":"#315ca7"}`)
				raw := doc.Editor.String()
				at := strings.Index(raw, "#315ca7")
				doc.Editor.SetSelection(text.Range{Start: at, End: at + 7})
			},
			want:   []string{"检测到压缩 JSON", "格式化", "颜色预览", "复制", "替换"},
			forbid: []string{"Minified JSON", "To YAML", "Replace"},
		},
		{
			name: "Compare Bar Controls",
			setup: func(state *model) {
				d1 := state.space.Current()
				d1.Editor.Insert("left\n")
				d2 := state.space.NewDocument()
				d2.Editor.Insert("right\n")
				state.command(compareSplitCommand)
				if state.comparison != nil {
					state.comparison.optionsOpen = true
				}
			},
			want:   []string{"空白", "大小写", "换行", "上一处", "下一处", "退出"},
			forbid: []string{"Space", "Case", "EOL", "Exit"},
		},
	}

	for _, tc := range workbenchCases {
		t.Run(tc.name, func(t *testing.T) {
			state, driver := startDriver(t)
			state.chineseUI = true
			if err := driver.Resize(1280, 800); err != nil {
				t.Fatal(err)
			}
			tc.setup(state)
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			assertLocalized(t, allStrings(driver.Snapshot()), tc.want, tc.forbid)
		})
	}
}

func containsHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func TestChineseLocalizationAuditCompleteness(t *testing.T) {
	zh := &model{chineseUI: true}
	en := &model{chineseUI: false}

	// 1. All menu bar titles (except "?") and extra command-palette / menu entries must translate to Chinese.
	for _, title := range menuLabels {
		if title == "?" {
			continue
		}
		if got := zh.preferenceText(title); !containsHan(got) {
			t.Errorf("menu label %q -> %q has no Chinese translation", title, got)
		}
	}
	for _, cmd := range []string{
		udlManagerCommand,
		tabOverflowPickerCommand,
		exportMarkdownHTMLCommand,
		"Fold Level 1", "Fold Level 8",
		"Unfold Level 1", "Unfold Level 8",
		"Line endings", "Encodings", "Languages",
		"Go to Line", "Change line endings", "Change encoding", "Change language",
		"Normal text file", "INS", "READ ONLY", "Lightweight Edit", "Lightweight · Read-Only",
		"Previous tabs", "Next tabs", "Previous view tabs", "Next view tabs",
		"Save changes dialog", "Activate editor view", "Close menu", "Apply Diff Hunk",
	} {
		got := zh.preferenceText(cmd)
		if !containsHan(got) {
			t.Errorf("command/label %q -> %q missing Chinese translation", cmd, got)
		}
		if gotEn := en.preferenceText(cmd); gotEn != cmd {
			t.Errorf("English mode mutated %q -> %q", cmd, gotEn)
		}
	}

	// 2. Live status bar in Simplified Chinese mode must not leak "Normal text file" or "READ ONLY".
	state, driver := startDriver(t)
	state.chineseUI = true
	state.readOnly[state.space.Current()] = true
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	snap := driver.Snapshot()
	var texts []string
	for _, txt := range snap.Texts {
		texts = append(texts, txt.Value)
	}
	assertLocalized(t, texts, []string{"纯文本", "只读", "行：1 列：1"}, []string{"Normal text file", "READ ONLY", "Ln: 1  Col: 1"})
	driver.Close()

	// 2b. Programming language names that collide with action words ("Go", "PowerShell") must stay unmangled.
	if got := zh.displayLanguageLabel("Go"); got != "Go" {
		t.Errorf("displayLanguageLabel(Go) = %q, want Go", got)
	}
	if got := zh.displayLanguageLabel("PowerShell"); got != "PowerShell" {
		t.Errorf("displayLanguageLabel(PowerShell) = %q, want PowerShell", got)
	}
	if got := zh.displayLanguageLabel("Normal text file"); got != "纯文本" {
		t.Errorf("displayLanguageLabel(Normal text file) = %q, want 纯文本", got)
	}

	// 3. Exact & dynamic notice templates must translate in Chinese mode while staying raw English in English mode.
	noticeCases := []struct {
		raw       string
		wantSub   string
		forbidSub string
	}{
		{"Recording macro (4 steps)", "正在录制宏（4 步）", "Recording macro"},
		{"Large File (Read-Only)   Lines indexed: 100   Ln: 1   Col: 1   Index stopped: EOF", "索引已停止：", "Index stopped:"},
		{"Opened /tmp/demo.txt", "已打开 /tmp/demo.txt", "Opened "},
		{"Cannot open /tmp/missing.txt", "无法打开 /tmp/missing.txt", "Cannot open"},
		{"Renamed to notes.md", "已重命名为 notes.md", "Renamed to"},
		{"Renamed tab to notes.md", "已重命名标签为 notes.md", "Renamed tab to"},
		{"Moved to Recycle Bin old.txt", "已移到回收站 old.txt", "Moved to Recycle Bin"},
		{"Restored closed.txt", "已恢复 closed.txt", "Restored "},
		{"Launched python3", "已启动 python3", "Launched "},
		{"Saved Run command Build", "已保存运行命令 Build", "Saved Run command"},
		{"Completed helloWorld", "已补全 helloWorld", "Completed "},
		{"Folder unavailable: permission denied", "文件夹不可用：permission denied", "Folder unavailable:"},
		{"Rename failed: permission denied", "重命名失败：permission denied", "Rename failed:"},
		{"Move to Recycle Bin failed: denied", "移到回收站失败：denied", "Move to Recycle Bin failed:"},
		{"Replaced 12 matches in 3 files", "已在 3 个文件中替换 12 处", "matches in"},
		{"Preview: 5 matches in 2 files", "预览：将在 2 个文件中替换 5 处", "Preview:"},
		{"7 matches in 2 files (1 skipped)", "在 2 个文件中找到 7 条匹配（跳过 1 个）", "skipped)"},
		{"Replaced 9 occurrence(s)", "已替换 9 处", "occurrence(s)"},
		{"3 occurrence(s) styled", "已高亮 3 处", "styled"},
		{"4 duplicate line(s) removed", "已删除 4 个重复行", "duplicate line(s)"},
		{"Enter a line from 1 to 500", "请输入 1 到 500 之间的行号", "Enter a line"},
		{"Batch close canceled after 2 tab(s)", "已取消批量关闭（此前已关闭 2 个标签页）", "Batch close"},
		{"Monitoring stopped: file missing or renamed", "已停止监视：文件已被移除或重命名", "Monitoring stopped"},
		{"Fold state skipped: corrupt json", "跳过折叠状态恢复：corrupt json", "Fold state skipped:"},
		{"Fold state skipped for changed file: main.go", "文件内容已变更，跳过折叠状态恢复：main.go", "Fold state skipped"},
		{"SHA-256 copied", "已复制 SHA-256 哈希值", "copied"},
		{"Save the document before opening it in the default viewer", "请先保存文档，再在默认查看器中打开", "Save the document"},
		{"No recently closed file", "没有可恢复的最近关闭文件", "No recently closed file"},
		{"Function completion limited to 2000 suggestions", "函数补全已限制为前 2000 项", "suggestions"},
	}
	for _, tc := range noticeCases {
		gotZh := zh.statusMessage(tc.raw)
		if !containsHan(gotZh) || !strings.Contains(gotZh, tc.wantSub) || strings.Contains(gotZh, tc.forbidSub) {
			t.Errorf("zh.statusMessage(%q) = %q, want substring %q without %q", tc.raw, gotZh, tc.wantSub, tc.forbidSub)
		}
		if gotEn := en.statusMessage(tc.raw); gotEn != tc.raw {
			t.Errorf("en.statusMessage(%q) = %q, want untouched English", tc.raw, gotEn)
		}
	}
}
