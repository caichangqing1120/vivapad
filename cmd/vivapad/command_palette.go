package main

import (
	"context"
	"fmt"
	"io/fs"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"vivapad/internal/crashguard"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/drafttrash"
	"vivapad/internal/foldertree"
	"vivapad/internal/recent"
	"vivapad/internal/searchfiles"
	"vivapad/internal/shortcuts"
	"vivapad/internal/syntax"
)

var (
	palettePanelID   = tree.ID(page, "command-palette")
	paletteInputID   = tree.ID(page, "command-palette-input")
	paletteDismissID = tree.ID(page, "command-palette-dismiss")
	paletteRowScope  = tree.Sub(page, tree.Name("command-palette-rows"))
)

// paletteCuratedOrder surfaces high-frequency daily workflow commands on empty
// Command Palette state ahead of admin/settings commands (still searchable).
var paletteCuratedOrder = map[string]int{
	"Open...":            1,
	"Format Document":    2,
	unescapeJSONCommand:  3,
	"Find...":            4,
	"Find in Files...":   5,
	filterLinesCommand:   6,
	textPipelineCommand:  7,
	"Theme: Modern Dark": 8,
}

var paletteCommands = [...]struct{ command, english, chinese string }{
	{"Preferences...", "Preferences", "偏好设置"},
	{shortcutMapperCommand, "Shortcut Mapper", "快捷键管理"},
	{smartRedactCommand, "Edit: Smart Redact Sensitive Data", "编辑：一键脱敏"},
	{udlManagerCommand, "User Defined Language (UDL) Manager", "用户自定义语言管理"},
	{batchConvertCommand, "Batch Convert Encoding / Line Endings", "批量转换编码与换行符"},
	{compareSplitCommand, "Compare with Other View (Active Tabs)", "对比两个视图的活动标签页"},
	{compareSavedCommand, "Compare with Saved File on Disk", "与磁盘上的已保存文件对比"},
	{compareClipboardCommand, "Compare with Clipboard", "与剪贴板对比"},
	{highlightTokenAutoCommand, "Search: Highlight Selection (Multi-Color)", "搜索：多色标记选中词元"},
	{extractStyledLinesCommand, "Search: Copy Marked Token Lines to New Tab", "搜索：提取全部高亮行到新标签页"},
	{"Format JSON (2 Spaces)", "Format JSON (2 Spaces)", "格式化 JSON（2 个空格）"},
	{"Format JSON (4 Spaces)", "Format JSON (4 Spaces)", "格式化 JSON（4 个空格）"},
	{unescapeJSONCommand, "Tools: Unescape Escaped / Log JSON", "工具：去转义并提取美化日志 JSON"},
	{repairDirtyJSONCommand, "Tools: Repair Dirty / Non-Standard JSON", "工具：容错修复并格式化非标 JSON"},
	{"Format XML", "Format XML", "格式化 XML"},
	{"Align CSV Columns", "Align CSV Columns", "对齐 CSV 列"},
	{"Deduplicate CSV Rows", "Deduplicate CSV Rows", "CSV 行去重"},
	{csvTableCommand, "Tools: CSV / TSV Table View", "工具：CSV / TSV 表格视图"},
	{snippetsCommand, "Tools: Code Snippets & Templates", "工具：打开代码片段与模板库"},
	{formatDocumentCommand, "Format Document", "格式化文档"},
	{"Word Wrap", "Toggle Word Wrap", "切换自动换行"},
	{"Show Line Numbers", "Toggle Line Numbers", "切换行号"},
	{stickyScrollCommand, "View: Toggle Sticky Scroll", "视图：切换粘性吸顶上下文"},
	{fontLigaturesCommand, "Settings: Toggle Font Ligatures", "设置：切换编程字体连字"},
	{smoothWheelCommand, "Settings: Toggle Smooth Wheel Scrolling", "设置：切换滚轮平滑滚动"},
	{localHistoryCommand, "File: Local History", "文件：本地历史记录"},
	{closedDraftsCommand, "File: Closed Scratch Drafts Trash", "文件：最近关闭的未保存草稿箱"},
	{clipboardRingCommand, "Edit: Clipboard History Ring", "编辑：打开内存剪贴板历史环"},
	{undoLargeBurstCommand, "Edit: Undo Typing Burst", "编辑：撤销连续输入段"},
	{installCLICommand, "Settings: Install 'vp' CLI Command", "设置：安装 vp 命令行工具"},
	{"Split View", "Toggle Split View", "切换分屏视图"},
	{splitHorizontallyCommand, "View: Split Horizontally (Top / Bottom)", "视图：切换上下水平分屏"},
	{"Theme: Classic Light", "Switch Theme: Classic Light", "切换主题：经典浅色"},
	{"Theme: Modern Dark", "Switch Theme: Modern Dark", "切换主题：现代深色"},
	{"Theme: Monokai", "Switch Theme: Monokai", "切换主题：Monokai"},
	{"Theme: Follow System", "Switch Theme: Follow System", "切换主题：跟随系统"},
	{headerLayoutCompactCommand, "Compact Tabs (Header Layout)", "顶栏布局：紧凑标签"},
	{headerLayoutMinimalCommand, "Minimal Menu (Header Layout)", "顶栏布局：极简菜单"},
	{checkUpdatesCommand, "Check for Updates", "检查更新"},
	{"Save", "Save", "保存"},
	{"New", "New Document", "新建文档"},
	{quickNotesCommand, "File: Quick Notes", "文件：便签"},
	{newFromClipboardCommand, "New from Clipboard (Auto-Parse)", "从剪贴板新建并自动解析"},
	{"Open...", "Open File", "打开文件"},
	{"Find...", "Find in Document", "在文档中查找"},
	{"Go to Line...", "Go to Line", "跳转到行"},
	{"Playback Macro", "Playback Macro", "回放宏"},
	{shortcuts.QuickSwitcher, "Quick File Switcher", "快速切换文件"},
	{nppImportCommand, "Import from Notepad++", "从 Notepad++ 导入"},
	{hexViewCommand, "Hex View", "Hex 视图"},
	{enableLargeEditCommand, "Enable Large File Editing", "启用大文件编辑"},
	// File & Tab workflow
	{"Save As...", "File: Save As", "文件：另存为"},
	{"Save All", "File: Save All", "文件：全部保存"},
	{administratorWindowCommand, "File: Open as Administrator", "文件：以管理员身份打开"},
	{"Close", "File: Close Tab", "文件：关闭标签页"},
	{"Close Other Tabs", "File: Close Other Tabs", "文件：关闭其他标签页"},
	{tabOverflowPickerCommand, "View: Switch Open Tab", "视图：搜索并切换打开的标签页"},
	{exportMarkdownHTMLCommand, "Markdown: Export to Clean HTML", "Markdown：导出为独立 HTML"},
	{"Reload from Disk", "File: Reload from Disk", "文件：从磁盘重新加载"},
	{"Restore Recent Closed File", "File: Reopen Closed Tab", "文件：恢复最近关闭的文件"},
	{"Open Folder as Workspace...", "File: Open Folder as Workspace", "文件：打开文件夹作为工作区"},
	{"Open Containing Folder", "File: Reveal in Folder", "文件：打开所在文件夹"},
	{newWindowCommand, "File: New Window", "文件：打开新窗口"},
	{moveTabNewWindowCommand, "Window: Move Active Tab to New Window", "窗口：将当前标签页移至独立新窗口"},
	{scratchDiffCommand, "Compare: New Scratch Diff (Dual Paste)", "对比：新建双栏对比草稿（即粘即比）"},
	{"Summary...", "File: Document Summary", "文件：文档统计摘要"},
	// Search, Bookmarks & Compare
	{"Replace...", "Search: Replace in Document", "搜索：在文档中替换"},
	{"Find in Files...", "Search: Find in Files", "搜索：在文件中查找"},
	{filterLinesCommand, "Search: Filter Lines (Log Filter)", "搜索：过滤日志行"},
	{textPipelineCommand, "Tools: Interactive Text Transform Pipeline", "工具：交互式流式文本变换管道"},
	{timeSliceCommand, "Log: Slice by Time Window", "日志：按时间窗截取日志"},
	{"Replace in Files...", "Search: Replace in Files", "搜索：在文件中替换"},
	{"Incremental Search", "Search: Incremental Search", "搜索：增量查找"},
	{"Go to Matching Brace", "Search: Go to Matching Brace", "搜索：跳转到匹配括号"},
	{"Toggle Bookmark", "Bookmark: Toggle Current Line", "书签：切换当前行书签"},
	{"Next Bookmark", "Bookmark: Next Bookmark", "书签：下一个书签"},
	{"Previous Bookmark", "Bookmark: Previous Bookmark", "书签：上一个书签"},
	{"Clear All Bookmarks", "Bookmark: Clear All", "书签：清除所有书签"},
	{compareGitHeadCommand, "Compare: Compare with Git HEAD", "对比：与 Git HEAD 对比"},
	{nextDiffCommand, "Compare: Next Difference", "对比：下一处差异"},
	{previousDiffCommand, "Compare: Previous Difference", "对比：上一处差异"},
	{clearCompareCommand, "Compare: Clear Comparison", "对比：清除对比视图"},
	// Developer Text Tools & Hash
	{"Minify JSON", "JSON: Minify", "JSON：压缩"},
	{"Sort JSON Keys", "JSON: Sort Keys", "JSON：按键名排序"},
	{"JSON to YAML", "Convert: JSON to YAML", "转换：JSON 转 YAML"},
	{"YAML to JSON", "Convert: YAML to JSON", "转换：YAML 转 JSON"},
	{"Base64 Encode", "Encode: Base64 Encode", "编码：Base64 编码"},
	{"Base64 Decode", "Encode: Base64 Decode", "编码：Base64 解码"},
	{"URL Encode", "Encode: URL Encode", "编码：URL 编码"},
	{"URL Decode", "Encode: URL Decode", "编码：URL 解码"},
	{"HTML Escape", "Encode: HTML Escape", "编码：HTML 实体转义"},
	{"HTML Unescape", "Encode: HTML Unescape", "编码：HTML 实体反转义"},
	{"Decode JWT", "Encode: Decode JWT", "编码：解码 JWT"},
	{"Line Frequency Stats", "Lines: Frequency Statistics", "行操作：统计行频次"},
	{extensionsCommand, "Extensions: Manage Extensions", "扩展：管理外部扩展"},
	{timestampCommand, "Convert: Unix Timestamp", "转换：Unix 时间戳互转"},
	{"Generate...", "Hash: Generate Digest (MD5/SHA)", "哈希：生成摘要 (MD5/SHA)"},
	// Editing & Line Operations
	{"UPPERCASE", "Case: Convert to UPPERCASE", "大小写：转为全部大写"},
	{"lowercase", "Case: Convert to lowercase", "大小写：转为全部小写"},
	{"Toggle Single Line Comment", "Edit: Toggle Line Comment", "编辑：切换单行注释"},
	{addCursorAboveCommand, "Selection: Add Cursor Above", "选择：在上方添加光标"},
	{addCursorBelowCommand, "Selection: Add Cursor Below", "选择：在下方添加光标"},
	{addCursorsLineEndsCommand, "Selection: Add Cursors to Line Ends", "选择：在所选行尾添加光标"},
	{"Duplicate Line", "Edit: Duplicate Line", "编辑：复制当前行"},
	{copyMarkdownSnippetCommand, "Edit: Copy as Markdown Snippet", "编辑：复制为 Markdown 代码片段"},
	{"Delete Line", "Edit: Delete Line", "编辑：删除当前行"},
	{"Column Editor...", "Edit: Column Editor", "编辑：列块编辑器"},
	{readOnlyCurrentCommand, "Edit: Toggle Read-Only on Current Document", "编辑：切换当前文档只读"},
	{readOnlyAllCommand, "Edit: Read-Only for All Documents", "编辑：所有文档设为只读"},
	{clearReadOnlyAllCommand, "Edit: Clear Read-Only for All Documents", "编辑：取消所有文档只读"},
	{"Sort Lines Ascending", "Lines: Sort Ascending", "行操作：升序排列行"},
	{"Sort Lines Descending", "Lines: Sort Descending", "行操作：降序排列行"},
	{"Remove Duplicate Lines", "Lines: Remove Duplicate Lines", "行操作：删除重复行"},
	{"Remove Empty Lines", "Lines: Remove Empty Lines", "行操作：删除空行"},
	{"Join Lines", "Lines: Join Selected Lines", "行操作：合并选中行"},
	{"Trim Trailing Space", "Blank: Trim Trailing Space", "空白清理：去除行尾空格"},
	// View, Panels, Encoding & Macro
	{"Folder as Workspace", "View: Toggle Workspace Panel", "视图：切换工作区面板"},
	{"Document List", "View: Toggle Document List", "视图：切换文档列表"},
	{structureOutlineCommand, "View: Toggle Structure Outline", "视图：切换结构大纲"},
	{archiveExplorerCommand, "View: Toggle Archive Explorer", "视图：切换归档包浏览器"},
	{markdownPreviewCommand, "View: Toggle Markdown Preview", "视图：切换 Markdown 实时预览"},
	{markdownPreviewOnlyCommand, "View: Toggle Markdown Preview Only", "视图：切换 Markdown 仅预览"},
	{"Document Map", "View: Toggle Document Map", "视图：切换文档缩略图"},
	{logTimelineCommand, "Log: Toggle Log Timeline", "日志：切换日志时间轴"},
	{projectPanelCommand, "View: Toggle Projects Panel", "视图：切换项目面板"},
	{"Monitoring (tail -f)", "View: Toggle Tail Monitoring", "视图：切换实时日志跟踪"},
	{"Toggle Full Screen Mode", "View: Toggle Full Screen", "视图：切换全屏模式"},
	{distractionFreeCommand, "View: Distraction Free Mode", "视图：切换免打扰专注模式"},
	{"Fold All", "Fold: Fold All Blocks", "折叠：全部折叠"},
	{"Unfold All", "Fold: Unfold All Blocks", "折叠：全部展开"},
	{"Zoom In", "View: Zoom In", "视图：放大字号"},
	{"Zoom Out", "View: Zoom Out", "视图：缩小字号"},
	{"Restore Default Zoom", "View: Reset Zoom", "视图：恢复默认缩放"},
	{"UTF-8", "Encoding: Set UTF-8", "编码：切换为 UTF-8"},
	{"UTF-8 BOM", "Encoding: Set UTF-8 BOM", "编码：切换为 UTF-8 BOM"},
	{"GB18030", "Encoding: Set GB18030", "编码：切换为 GB18030"},
	{"Unix (LF)", "EOL: Convert to Unix (LF)", "换行符：转为 Unix (LF)"},
	{"Windows (CR LF)", "EOL: Convert to Windows (CRLF)", "换行符：转为 Windows (CRLF)"},
	{"Record Macro", "Macro: Start Recording", "宏：开始录制"},
	{"Stop Recording", "Macro: Stop Recording", "宏：停止录制"},
	{feedbackHelpCommand, "Help: Send Feedback & Copy Diagnostics", "帮助：反馈问题与复制诊断信息"},
	{onboardingCommand, "Help: Quick Setup Guide (Keymap & Theme)", "帮助：30 秒快速上手引导（键位与主题）"},
	{importVSCodeThemeCommand, "Theme: Import VS Code Theme (.json)...", "主题：导入 VS Code 主题（.json）…"},
	{nordicMistThemeCommand, "Theme: Nordic Mist (Light)", "主题：Nordic Mist（北欧浅灰）"},
	{solarizedThemeCommand, "Theme: Solarized Atelier (Light)", "主题：Solarized Atelier（暖纸护眼）"},
	{tokyoTwilightCommand, "Theme: Tokyo Twilight (Dark)", "主题：Tokyo Twilight（东京暮蓝）"},
	{catppuccinSlateCommand, "Theme: Catppuccin Slate (Dark)", "主题：Catppuccin Slate（柔紫暗色）"},
	{"Keymap: Notepad++", "Keymap Preset: Notepad++", "键位预设：Notepad++ 默认"},
	{"Keymap: VS Code", "Keymap Preset: VS Code", "键位预设：VS Code"},
	{"Keymap: Sublime Text", "Keymap Preset: Sublime Text", "键位预设：Sublime Text"},
	{"Keymap: JetBrains", "Keymap Preset: JetBrains", "键位预设：JetBrains"},
	{mergeLogsCommand, "Log: Merge Multiple Logs by Timestamp...", "日志：按时间戳合并多份日志…"},
	{exportLogRuleSetCommand, "Log: Export Filter Rule Set (.json)...", "日志：导出过滤规则集（.json）…"},
	{importLogRuleSetCommand, "Log: Import Filter Rule Set (.json)...", "日志：导入过滤规则集（.json）…"},
	{csvStreamStatsCommand, "Data: CSV Column Statistics (Streaming HyperLogLog)", "数据：CSV 流式列统计（含 HLL 近似去重）"},
	{ndjsonTableCommand, "Data: NDJSON / JSON Lines Table View", "数据：NDJSON / JSON Lines 表格视图"},
	{sharePackCommand, "Share: Export / Import Pack & Sync Folder...", "分享：群内分享包（导入/导出）与配置同步…"},
	{installLangPackCommand, "Language: Install Chroma XML Language Pack...", "语言：安装纯 Go Chroma XML 语言包…"},
}

const maxPaletteMRU = 12

type paletteEntry struct {
	newNote                                 bool
	command, label, alternate, detail, path string
	doc                                     *document.Document
	recentEntry                             *recent.Entry
	draftEntry                              *drafttrash.Entry
	clipboardEntry                          *clipboardRingEntry
	symbol                                  *syntax.Symbol
	line, col                               int
	goToRaw                                 string
	position, score                         int
}

type commandPalette struct {
	mode             string
	input            *text.Editor
	returnFocus      gfx.ID
	requestFocus     bool
	entries, matches []paletteEntry
	commandEntries   []paletteEntry
	symbolEntries    []paletteEntry
	activeDoc        *document.Document
	query            string
	rawQuery         string
	selected, offset int
	visible          int
	needsRefresh     bool
	navigated        bool
	mruRank          map[string]int
	index            <-chan []paletteEntry
	cancel           context.CancelFunc
}

func (state *model) openCommandPalette(mode string, returnFocus gfx.ID) {
	state.closeCommandPalette()
	state.cancelLiveComposition()
	state.closeAllMenus()
	state.statusPopup = statusPopup{}
	state.wordCompletion = nil
	state.focusViewRequested, state.focusViewArmed = false, false
	palette := &commandPalette{
		mode: mode, input: text.NewEditor(""), returnFocus: returnFocus, requestFocus: true, needsRefresh: true,
		activeDoc: state.paneDocument(state.activePane),
	}
	if len(state.paletteMRU) > 0 {
		palette.mruRank = make(map[string]int, len(state.paletteMRU))
		for index, command := range state.paletteMRU {
			palette.mruRank[command] = index + 1
		}
	}
	state.commandPalette = palette
	if mode == quickNotesCommand {
		if err := state.loadQuickNotes(palette); err != nil {
			state.closeCommandPalette()
			state.notice = state.tr("Cannot open notes: ", "无法打开便签：") + err.Error()
		}
		state.invalidator.Invalidate()
		return
	}
	for _, command := range paletteCommands {
		if command.command == markdownPreviewOnlyCommand && !state.canShowMarkdownPreview(palette.activeDoc) {
			continue
		}
		if command.command == enableLargeEditCommand && !state.canEnableOverlay(state.space.Current()) {
			continue
		}
		if command.command == administratorWindowCommand && runtime.GOOS != "windows" {
			continue
		}
		if command.command == smartRedactCommand && !state.redactionEnabled() {
			continue
		}
		if (command.command == headerLayoutCompactCommand || command.command == headerLayoutMinimalCommand) && state.usesNativeMenuBar() {
			continue
		}
		entry := paletteEntry{command: command.command,
			label: state.tr(command.english, command.chinese), alternate: state.tr(command.chinese, command.english)}
		palette.commandEntries = append(palette.commandEntries, entry)
	}
	if mode == shortcuts.CommandPalette {
		palette.entries = palette.commandEntries
	} else {
		if doc := palette.activeDoc; doc != nil && doc.LargeFile() == nil {
			cached := state.symbolsFor(doc)
			for index := range cached.symbols {
				sym := cached.symbols[index]
				palette.symbolEntries = append(palette.symbolEntries, paletteEntry{
					label:  sym.Name,
					detail: fmt.Sprintf("%s · Ln %d", sym.Kind, sym.Line),
					symbol: &cached.symbols[index],
				})
			}
		}
		seen := make(map[string]bool)
		for _, doc := range state.space.Documents {
			detail := doc.Path
			alt := ""
			if doc.Path == "" {
				excerpt := ""
				if doc.LargeFile() == nil && doc.Editor != nil && doc.Editor.RuneCount() > 0 {
					excerpt = drafttrash.DeriveExcerpt(doc.Editor.String(), 96)
				}
				if excerpt == "" {
					excerpt = state.localizedUntitledName(doc)
				}
				if excerpt != "" && excerpt != doc.Name {
					alt = excerpt
					detail = excerpt
				}
			}
			palette.entries = append(palette.entries, paletteEntry{label: doc.Name, alternate: alt, detail: detail, doc: doc})
			if doc.Path != "" {
				seen[doc.Path] = true
			}
		}
		for i := range state.recentEntries {
			entry := state.recentEntries[i]
			if entry.Path == "" || seen[entry.Path] {
				continue
			}
			seen[entry.Path] = true
			detail := state.tr("Recent · ", "最近 · ") + filepath.ToSlash(entry.Path)
			recCopy := entry
			palette.entries = append(palette.entries, paletteEntry{label: filepath.Base(entry.Path), detail: detail, path: entry.Path, recentEntry: &recCopy})
		}
		for _, project := range state.projects.groups {
			for _, path := range project.Files {
				if !seen[path] {
					seen[path] = true
					palette.entries = append(palette.entries, paletteEntry{label: filepath.Base(path), detail: path, path: path})
				}
			}
		}
		// Lazy-load 7-day Closed Drafts Trash and pinned in-memory clipboard only when
		// Quick Switcher opens (never during cold startup).
		for _, entry := range state.ensureDraftTrash().Entries(state.nowTime()) {
			draftCopy := entry
			detail := state.tr("Closed draft · ", "草稿箱 · ") + draftCopy.ClosedAt.Local().Format("01-02 15:04")
			searchContent := draftCopy.Content
			if runes := []rune(searchContent); len(runes) > 2048 {
				searchContent = string(runes[:2048])
			}
			alternate := draftCopy.OrigName + " " + searchContent
			palette.entries = append(palette.entries, paletteEntry{label: draftCopy.Title, alternate: alternate, detail: detail, draftEntry: &draftCopy})
		}
		for index := range state.clipboardRing {
			if !state.clipboardRing[index].pinned {
				continue
			}
			clipCopy := state.clipboardRing[index]
			palette.entries = append(palette.entries, paletteEntry{
				label:          summarizeClipboardPreview(clipCopy.text),
				alternate:      clipCopy.text,
				detail:         state.tr("Pinned clipboard", "置顶剪贴板"),
				clipboardEntry: &clipCopy,
			})
		}
		if len(state.folderRoots) != 0 {
			ctx, cancel := context.WithCancel(context.Background())
			index := make(chan []paletteEntry, 1)
			palette.index, palette.cancel = index, cancel
			roots, wake := slices.Clone(state.folderRoots), state.invalidator.Invalidate
			crashguard.Go(func() {
				indexPaletteWorkspace(ctx, roots, seen, index, wake)
				close(index)
				wake()
			})
		}
	}
	state.invalidator.Invalidate()
}

var paletteSkipDirs = map[string]bool{
	"node_modules": true,
	"target":       true,
	"dist":         true,
	"build":        true,
	"vendor":       true,
	"__pycache__":  true,
	".git":         true,
}

func indexPaletteWorkspace(ctx context.Context, roots []string, seen map[string]bool, index chan<- []paletteEntry, wake func()) {
	const batchSize = 256
	entries := make([]paletteEntry, 0, batchSize)
	publish := func() bool {
		if len(entries) == 0 {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case index <- entries:
			entries = make([]paletteEntry, 0, batchSize)
			wake()
			return true
		}
	}
	for _, root := range roots {
		if ctx.Err() != nil {
			return
		}
		if foldertree.CheckCanonicalPath(root) != nil {
			continue
		}
		var gitLayers []searchfiles.GitignoreLayer
		if rootPats := searchfiles.LoadRootGitignorePatterns(root); len(rootPats) > 0 {
			gitLayers = append(gitLayers, searchfiles.GitignoreLayer{BaseDir: "", Patterns: rootPats})
		}
		_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return fs.SkipAll
			}
			if err != nil {
				return nil
			}
			if path != root {
				name := entry.Name()
				rel, _ := filepath.Rel(root, path)
				relSlash := filepath.ToSlash(rel)
				for len(gitLayers) > 0 {
					top := gitLayers[len(gitLayers)-1].BaseDir
					if top == "" || relSlash == top || strings.HasPrefix(relSlash, top+"/") {
						break
					}
					gitLayers = gitLayers[:len(gitLayers)-1]
				}
				if entry.IsDir() {
					if strings.HasPrefix(name, ".") || paletteSkipDirs[name] || searchfiles.MatchesGitignoreLayers(relSlash, name, gitLayers, true) {
						return fs.SkipDir
					}
					if nested := searchfiles.LoadRootGitignorePatterns(path); len(nested) > 0 {
						gitLayers = append(gitLayers, searchfiles.GitignoreLayer{BaseDir: relSlash, Patterns: nested})
					}
					return nil
				}
				if searchfiles.MatchesGitignoreLayers(relSlash, name, gitLayers, false) {
					return nil
				}
			}
			if !entry.IsDir() && entry.Type().IsRegular() && !seen[path] {
				seen[path] = true
				relative, _ := filepath.Rel(root, path)
				detail := filepath.ToSlash(filepath.Join(filepath.Base(root), relative))
				entries = append(entries, paletteEntry{label: entry.Name(), detail: detail, path: path})
				if len(entries) == batchSize && !publish() {
					return fs.SkipAll
				}
			}
			return nil
		})
		if !publish() {
			return
		}
	}
}

func (state *model) consumePaletteIndex() {
	palette := state.commandPalette
	for palette != nil && palette.index != nil {
		select {
		case entries, ok := <-palette.index:
			if !ok {
				palette.index = nil
				return
			}
			palette.entries = append(palette.entries, entries...)
			palette.needsRefresh = true
		default:
			return
		}
	}
}

func (state *model) closeCommandPalette() {
	if palette := state.commandPalette; palette != nil {
		if palette.cancel != nil {
			palette.cancel()
		}
		state.commandPalette = nil
	}
}

func paletteMatch(query []rune, value string) int {
	score, _ := paletteMatchPositions(query, value)
	return score
}

func paletteMatchPositions(query []rune, value string) (int, []int) {
	if len(query) == 0 {
		return 1, nil
	}
	if value == "" {
		return 0, nil
	}
	lowerRunes := []rune(strings.ToLower(value))
	if len(query) <= len(lowerRunes) {
		bestIdx, bestBoundary := -1, false
		for i := 0; i <= len(lowerRunes)-len(query); i++ {
			if slices.Equal(lowerRunes[i:i+len(query)], query) {
				atBoundary := i == 0 || strings.ContainsRune(" /\\-_.:(", lowerRunes[i-1])
				if bestIdx < 0 || (atBoundary && !bestBoundary) {
					bestIdx, bestBoundary = i, atBoundary
					if atBoundary {
						break
					}
				}
			}
		}
		if bestIdx >= 0 {
			positions := make([]int, len(query))
			for j := range query {
				positions[j] = bestIdx + j
			}
			score := 24 + len(query)*12 + max(0, 8-bestIdx)
			if bestBoundary {
				score += 12
			}
			if bestIdx == 0 {
				score += 8
			}
			return score, positions
		}
	}
	index, last, matched, score := 0, -1, 0, 0
	positions := make([]int, 0, len(query))
	boundary := true
	for _, char := range lowerRunes {
		if char == query[matched] {
			positions = append(positions, index)
			score += 8
			if boundary {
				score += 6
			}
			if last >= 0 {
				score += max(0, 5-(index-last))
			} else {
				score += max(0, 8-index)
			}
			last, matched = index, matched+1
			if matched == len(query) {
				return score, positions
			}
		}
		boundary = strings.ContainsRune(" /\\-_.:(", char)
		index++
	}
	return 0, nil
}

func (palette *commandPalette) refresh(tr func(english, chinese string) string) {
	rawInput := strings.TrimSpace(palette.input.String())
	query := strings.ToLower(strings.Join(strings.Fields(rawInput), ""))
	if palette.mode == shortcuts.QuickSwitcher {
		query = strings.ReplaceAll(query, `\`, "/")
	}
	if !palette.needsRefresh && query == palette.query && rawInput == palette.rawQuery {
		return
	}
	if query != palette.query || rawInput != palette.rawQuery {
		palette.offset, palette.navigated = 0, false
	}
	selectedPosition := -1
	if palette.navigated && palette.selected < len(palette.matches) {
		selectedPosition = palette.matches[palette.selected].position
	}
	palette.query, palette.rawQuery, palette.needsRefresh = query, rawInput, false
	palette.matches = palette.matches[:0]

	if palette.mode == shortcuts.QuickSwitcher && strings.HasPrefix(rawInput, ":") {
		spec := strings.TrimSpace(rawInput[1:])
		lineNum, colNum, ok := parseLineColInput(spec)
		if ok {
			var label string
			switch {
			case lineNum == -1:
				label = tr("Go to End of Document", "跳转到文档末尾")
			case colNum > 1:
				label = fmt.Sprintf(tr("Go to Line %d, Column %d", "跳转到第 %d 行，第 %d 列"), lineNum, colNum)
			default:
				label = fmt.Sprintf(tr("Go to Line %d", "跳转到第 %d 行"), lineNum)
			}
			palette.matches = append(palette.matches, paletteEntry{
				label: label, detail: tr("Current document", "当前文档"),
				line: lineNum, col: colNum, goToRaw: spec, position: 0, score: 100,
			})
		}
		palette.selected = 0
		return
	}
	sourceEntries := palette.entries
	matchNeedle := []rune(query)
	commandFilter := palette.mode == shortcuts.CommandPalette
	unifiedQuick := false
	if palette.mode == shortcuts.QuickSwitcher && strings.HasPrefix(rawInput, ">") {
		sourceEntries = palette.commandEntries
		commandFilter = true
		sub := strings.ToLower(strings.Join(strings.Fields(rawInput[1:]), ""))
		matchNeedle = []rune(sub)
	} else if palette.mode == shortcuts.QuickSwitcher && strings.HasPrefix(rawInput, "@") {
		sourceEntries = palette.symbolEntries
		sub := strings.ToLower(strings.Join(strings.Fields(rawInput[1:]), ""))
		matchNeedle = []rune(sub)
	} else if palette.mode == shortcuts.QuickSwitcher {
		unifiedQuick = true
	}
	for index, entry := range sourceEntries {
		if entry.command == notesTrayCommand && rawInput != "" {
			continue
		}
		entry.position = index
		entry.score = max(paletteMatch(matchNeedle, entry.label), paletteMatch(matchNeedle, entry.alternate))
		if len(matchNeedle) > 0 && entry.detail != "" {
			entry.score = max(entry.score, paletteMatch(matchNeedle, filepath.ToSlash(entry.detail))-5)
		}
		if entry.score > 0 {
			palette.matches = append(palette.matches, entry)
		}
	}
	if unifiedQuick {
		basePos := len(sourceEntries)
		if len(matchNeedle) == 0 {
			// Empty Quick Switcher: Open Tabs -> Recent Files -> top Curated Commands.
			topCmds := make([]paletteEntry, 0, len(palette.commandEntries))
			for idx, cmdEntry := range palette.commandEntries {
				if palette.mruRank[cmdEntry.command] > 0 || paletteCuratedOrder[cmdEntry.command] > 0 {
					cmdEntry.position = basePos + idx
					cmdEntry.score = 1
					topCmds = append(topCmds, cmdEntry)
				}
			}
			slices.SortFunc(topCmds, func(first, second paletteEntry) int {
				fr, sr := palette.mruRank[first.command], palette.mruRank[second.command]
				if fr != sr {
					if fr == 0 {
						return 1
					}
					if sr == 0 {
						return -1
					}
					return fr - sr
				}
				fc, sc := paletteCuratedOrder[first.command], paletteCuratedOrder[second.command]
				if fc != sc {
					if fc == 0 {
						return 1
					}
					if sc == 0 {
						return -1
					}
					return fc - sc
				}
				return first.position - second.position
			})
			if len(topCmds) > 6 {
				topCmds = topCmds[:6]
			}
			palette.matches = append(palette.matches, topCmds...)
		} else {
			// Non-empty prefix-less Quick Switcher matches files AND commands together.
			for idx, cmdEntry := range palette.commandEntries {
				score := max(paletteMatch(matchNeedle, cmdEntry.label), paletteMatch(matchNeedle, cmdEntry.alternate))
				if score > 0 {
					cmdEntry.position = basePos + idx
					// Slight tie-breaker preference for files when scores are identical.
					cmdEntry.score = max(1, score-2)
					palette.matches = append(palette.matches, cmdEntry)
				}
			}
		}
	}
	if len(matchNeedle) > 0 {
		slices.SortFunc(palette.matches, func(first, second paletteEntry) int {
			if first.score != second.score {
				return second.score - first.score
			}
			return first.position - second.position
		})
	} else if commandFilter {
		slices.SortFunc(palette.matches, func(first, second paletteEntry) int {
			firstRank, secondRank := palette.mruRank[first.command], palette.mruRank[second.command]
			if firstRank != secondRank {
				if firstRank == 0 {
					return 1
				}
				if secondRank == 0 {
					return -1
				}
				return firstRank - secondRank
			}
			firstCur, secondCur := paletteCuratedOrder[first.command], paletteCuratedOrder[second.command]
			if firstCur != secondCur {
				if firstCur == 0 {
					return 1
				}
				if secondCur == 0 {
					return -1
				}
				return firstCur - secondCur
			}
			return first.position - second.position
		})
	}
	if palette.mode == quickNotesCommand {
		palette.addNewNoteChoice(tr)
	}
	palette.selected = 0
	if selectedPosition >= 0 {
		for index, entry := range palette.matches {
			if entry.position == selectedPosition {
				palette.selected = index
				break
			}
		}
	}
}

func (state *model) paletteKey(event gfx.KeyEvent) gfx.EventResult {
	result := gfx.EventResult{Handled: true, Repaint: true}
	if event.Modifiers != 0 {
		return gfx.EventResult{}
	}
	if event.Release {
		switch event.Key {
		case gfx.KeyEscape, gfx.KeyUp, gfx.KeyDown, gfx.KeyEnter:
			return gfx.EventResult{Handled: true}
		}
		return gfx.EventResult{}
	}
	palette := state.commandPalette
	palette.refresh(state.tr)
	switch event.Key {
	case gfx.KeyEscape:
		ret := palette.returnFocus
		state.closeCommandPalette()
		state.pendingMenuFocus = ret
		result.Focus = ret
	case gfx.KeyUp, gfx.KeyDown:
		if count := len(palette.matches); count > 0 {
			step := 1
			if event.Key == gfx.KeyUp {
				step = -1
			}
			palette.selected = (palette.selected + step + count) % count
			palette.navigated = true
		}
	case gfx.KeyEnter:
		if len(palette.matches) != 0 {
			result.Focus = state.executePaletteEntry(palette.matches[palette.selected])
		}
	default:
		return gfx.EventResult{}
	}
	return result
}

func (state *model) recordPaletteMRU(command string) {
	if command == "" {
		return
	}
	state.paletteMRU = slices.DeleteFunc(state.paletteMRU, func(existing string) bool { return existing == command })
	state.paletteMRU = append([]string{command}, state.paletteMRU...)
	if len(state.paletteMRU) > maxPaletteMRU {
		state.paletteMRU = state.paletteMRU[:maxPaletteMRU]
	}
}

func (state *model) executePaletteEntry(entry paletteEntry) gfx.ID {
	activeDoc := state.paneDocument(state.activePane)
	if palette := state.commandPalette; palette != nil && palette.activeDoc != nil {
		activeDoc = palette.activeDoc
	}
	state.closeCommandPalette()
	switch {
	case entry.newNote:
		state.createQuickNote(entry.label)
	case entry.command == notesTrayCommand:
		state.hideNotesToTray()
	case entry.line != 0 || entry.goToRaw != "":
		raw := entry.goToRaw
		if raw == "" {
			raw = strconv.Itoa(entry.line)
		}
		state.goToField = text.NewEditor(raw)
		state.goToLine()
	case entry.symbol != nil && activeDoc != nil:
		state.goToFunction(activeDoc, *entry.symbol)
	case entry.doc != nil:
		if index := state.documentIndex(entry.doc); index >= 0 {
			state.space.Select(index)
			state.activateOpenedDocument(entry.doc)
		}
	case entry.draftEntry != nil:
		state.restoreDraftFromTrashEntry(*entry.draftEntry)
	case entry.clipboardEntry != nil:
		state.openClipboardEntryInNewTab(entry.clipboardEntry.text)
	case entry.recentEntry != nil:
		if err := foldertree.CheckCanonicalPath(entry.recentEntry.Path); err != nil {
			state.notice = err.Error()
		} else {
			rec := *entry.recentEntry
			started := time.Now()
			if err := state.openIntoWorkspace(func() error {
				return state.openPathOrCompressed(rec.Path, func(target string) error {
					return state.space.OpenRecorded(target, rec.Encoding)
				})
			}); err != nil {
				state.notice = "Cannot open recent " + filepath.Base(rec.Path) + ": " + err.Error()
			} else {
				state.announceLargeFileOpen(state.space.Current(), time.Since(started))
				state.activateOpenedDocument(state.space.Current())
				state.rememberRecent(state.space.Current())
				if state.nativeMenuBar {
					state.syncNativeMenuBar()
				}
			}
		}
	case entry.path != "":
		if err := foldertree.CheckCanonicalPath(entry.path); err != nil {
			state.notice = err.Error()
		} else {
			state.openDocumentPaths([]string{entry.path})
		}
	case entry.command == shortcuts.QuickSwitcher:
		state.recordPaletteMRU(entry.command)
		state.openCommandPalette(entry.command, state.commandEditorFocusID())
		return gfx.ID{}
	default:
		state.recordPaletteMRU(entry.command)
		state.command(entry.command)
		switch entry.command {
		case "Find...":
			return queryID
		case "Go to Line...":
			return goToFieldID
		}
	}
	if state.editorCommandFocusBlocked() {
		return gfx.ID{}
	}
	return state.commandEditorFocusID()
}

func (state *model) paintCommandPalette(canvas *gfx.Canvas, size gfx.Size) {
	palette := state.commandPalette
	if palette == nil || size.Width < 70 || size.Height < 145 {
		return
	}
	state.consumePaletteIndex()
	palette.refresh(state.tr)
	colors := state.palette()
	surface := state.settingsColors()
	const rowHeight = 30
	footerHeight := float32(0)
	if size.Height >= 220 {
		footerHeight = 24
	}
	width := min(float32(540), size.Width-32)
	topMinY := max(float32(12), state.customTitlebarTopClearance(canvas, 8))
	palette.visible = min(8, max(1, int((size.Height-max(128, topMinY+96)-footerHeight)/rowHeight)))
	if palette.selected < palette.offset {
		palette.offset = palette.selected
	} else if palette.selected >= palette.offset+palette.visible {
		palette.offset = palette.selected - palette.visible + 1
	}
	palette.offset = min(palette.offset, max(0, len(palette.matches)-palette.visible))
	if palette.mode == quickNotesCommand {
		palette.visible = min(palette.visible, max(1, len(palette.matches)))
	}
	height := float32(82+rowHeight*palette.visible) + footerHeight
	x, y := (size.Width-width)/2, min(float32(96), max(topMinY, (size.Height-height)/3))
	viewport := gfx.Rect{Width: size.Width, Height: size.Height}
	panel := gfx.Rect{X: x, Y: y, Width: width, Height: height}
	title, placeholder := state.tr("Command Palette", "命令面板"), state.tr("Search commands…", "搜索命令…")
	if palette.mode == shortcuts.QuickSwitcher {
		title = state.tr("Command Center", "快速跳转与命令")
		placeholder = state.tr("Search files or commands, :line:col, @symbol, >cmd…", "搜索文件或命令，或输入 :行:列 / @符号 / >命令…")
	}
	if palette.mode == quickNotesCommand {
		title = state.tr("Quick Notes · Auto-saved locally", "便签 · 自动保存到本机")
		placeholder = state.tr("Type a name to create a note or find one…", "输入名称新建或查找便签…")
	}
	canvas.PushFocusScope(palettePanelID)
	canvas.TrapFocus(palettePanelID)
	canvas.PushLayer(5)
	canvas.Fill(viewport, gfx.RGBA(0, 0, 0, .22))
	canvas.HitWithOptions(paletteDismissID, viewport, title, gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})
	canvas.PushLayer(6)
	canvas.Elevate(panel, 12, gfx.ShadowLG)
	canvas.RoundedBorder(panel, 12, 1, surface.border, surface.card)
	canvas.Block(panel)
	canvas.HitWithOptions(palettePanelID, panel, title, gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})
	state.interfaceLabel(canvas, title, gfx.Rect{X: x + 14, Y: y + 7, Width: width - 28, Height: 23}, colors.muted, 12)
	theme := state.uiTheme()
	theme.Metrics.RadiusControl, theme.Metrics.FontSizeM = 6, 13
	components.PaintInput(canvas, theme, gfx.Rect{X: x + 12, Y: y + 34, Width: width - 24, Height: 34}, components.InputSnapshot{
		ID: paletteInputID, Label: placeholder, Placeholder: placeholder, Value: palette.input.String(), NavigationKeys: true,
		PlatformEditing: canvas.Focused() == paletteInputID,
	})
	if palette.requestFocus {
		canvas.RequestFocusOnce(paletteInputID)
		palette.requestFocus = false
	}
	chosen := -1
	highlightQuery := palette.query
	if palette.mode == shortcuts.QuickSwitcher && (strings.HasPrefix(palette.rawQuery, ">") || strings.HasPrefix(palette.rawQuery, "@")) {
		highlightQuery = strings.ToLower(strings.Join(strings.Fields(palette.rawQuery[1:]), ""))
	} else if palette.mode == shortcuts.QuickSwitcher && strings.HasPrefix(palette.rawQuery, ":") {
		highlightQuery = ""
	}
	needle := []rune(highlightQuery)
	for index := palette.offset; index < min(len(palette.matches), palette.offset+palette.visible); index++ {
		entry := palette.matches[index]
		row := gfx.Rect{X: x + 8, Y: y + 74 + float32(index-palette.offset)*rowHeight, Width: width - 16, Height: rowHeight}
		id := paletteRowScope.At(entry.position)
		if index == palette.selected {
			canvas.Rounded(row, 6, surface.navActive)
			canvas.Rounded(gfx.Rect{X: row.X + 2, Y: row.Y + 7, Width: 2, Height: row.Height - 14}, 1, colors.accent)
		} else if canvas.Hovered() == id {
			canvas.Rounded(row, 6, surface.navHover)
		}
		label := gfx.Rect{X: row.X + 12, Y: row.Y, Width: row.Width - 24, Height: row.Height}
		if entry.command != "" {
			if binding := state.shortcuts.Binding(entry.command); !binding.Empty() && label.Width >= 150 {
				badge := formatShortcut(binding)
				badgeWidth := canvas.TextWidth(badge, 11) + 12
				badgeBounds := gfx.Rect{X: label.X + label.Width - badgeWidth, Y: row.Y + 5, Width: badgeWidth, Height: 20}
				canvas.RoundedBorder(badgeBounds, 4, 1, colors.chromeLine, colors.popup)
				smallLabel(canvas, badge, gfx.Rect{X: badgeBounds.X + 6, Y: badgeBounds.Y, Width: badgeWidth - 10, Height: 20}, colors.muted, 11)
				label.Width -= badgeWidth + 12
			}
		} else if entry.detail != "" && label.Width >= 195 {
			detailWidth := label.Width * .46
			state.interfaceLabel(canvas, filepath.ToSlash(entry.detail), gfx.Rect{X: label.X + label.Width - detailWidth, Y: label.Y, Width: detailWidth, Height: label.Height}, colors.muted, 11)
			label.Width -= detailWidth + 12
		}
		state.paintPaletteHighlightedLabel(canvas, entry.label, needle, label, colors.text, colors.accent)
		canvas.HitWithOptions(id, row, entry.label, gfx.HitOptions{Role: gfx.RoleOption, Hint: entry.detail, Selected: index == palette.selected, SkipFocus: true})
		if canvas.Clicked(id) {
			chosen = index
		}
	}
	if len(palette.matches) == 0 {
		message := state.tr("No matches", "没有匹配项")
		if palette.mode == quickNotesCommand {
			message = state.tr("Use a valid note name without path separators", "请输入有效的便签名称，不能包含路径分隔符")
		}
		if palette.index != nil {
			message = state.tr("Scanning workspace…", "正在扫描工作区…")
		}
		state.interfaceLabel(canvas, message, gfx.Rect{X: x + 18, Y: y + 78, Width: width - 36, Height: 30}, colors.muted, 12)
	}
	if footerHeight > 0 {
		footer := gfx.Rect{X: x + 1, Y: y + height - footerHeight, Width: width - 2, Height: footerHeight}
		canvas.Fill(gfx.Rect{X: x + 12, Y: footer.Y, Width: width - 24, Height: 1}, colors.chromeLine)
		hint := state.tr("↑↓ Navigate  ·  ↵ Run  ·  Esc Close", "↑↓ 选择  ·  ↵ 执行  ·  Esc 关闭")
		countText := fmt.Sprintf(state.tr("%d items", "%d 项"), len(palette.matches))
		if palette.mode == quickNotesCommand {
			hint = state.tr("Type a name to create or find a note  ·  ↵ Open", "输入名称新建或查找便签  ·  ↵ 打开")
			countText = state.tr("Esc Close", "Esc 关闭")
		}
		countWidth := canvas.TextWidth(countText, state.interfaceSize(11)) + 4
		smallLabel(canvas, hint, gfx.Rect{X: x + 14, Y: footer.Y + 1, Width: max(0, width-28-countWidth-8), Height: footerHeight - 1}, colors.muted, state.interfaceSize(11))
		smallLabel(canvas, countText, gfx.Rect{X: x + width - 14 - countWidth, Y: footer.Y + 1, Width: countWidth, Height: footerHeight - 1}, colors.muted, state.interfaceSize(11))
	}
	canvas.PopLayer()
	canvas.PopLayer()
	canvas.PopFocusScope()
	if chosen >= 0 {
		entry := palette.matches[chosen]
		canvas.AfterPaint(func() {
			if focus := state.executePaletteEntry(entry); !focus.IsZero() {
				canvas.RequestFocusOnce(focus)
			}
			state.invalidator.Invalidate()
		})
	} else if canvas.Clicked(paletteDismissID) {
		state.closeCommandPalette()
		canvas.RequestFocusOnce(palette.returnFocus)
		state.invalidator.Invalidate()
	}
}

func (state *model) paintPaletteHighlightedLabel(canvas *gfx.Canvas, value string, needle []rune, bounds gfx.Rect, textColor, accentColor gfx.Color) {
	if len(needle) == 0 || bounds.Width <= 0 {
		state.interfaceLabel(canvas, value, bounds, textColor, 13)
		return
	}
	fontSize := state.interfaceSize(13)
	fitted := canvas.FitLine(value, fontSize, gfx.WeightRegular, bounds.Width)
	score, positions := paletteMatchPositions(needle, fitted)
	if score == 0 || len(positions) == 0 {
		state.interfaceLabel(canvas, value, bounds, textColor, 13)
		return
	}
	runes := []rune(fitted)
	highlighted := make([]bool, len(runes))
	for _, pos := range positions {
		if pos >= 0 && pos < len(runes) {
			highlighted[pos] = true
		}
	}
	canvas.Clip(bounds)
	x := bounds.X
	for start := 0; start < len(runes); {
		active := highlighted[start]
		end := start + 1
		for end < len(runes) && highlighted[end] == active {
			end++
		}
		segment := string(runes[start:end])
		style := gfx.TextStyle{Size: fontSize, Color: textColor, Weight: gfx.WeightRegular}
		if active {
			style.Color = accentColor
			style.Weight = gfx.WeightSemibold
		}
		segWidth := canvas.TextWidthStyle(segment, style)
		canvas.Label(segment, gfx.Rect{X: x, Y: bounds.Y, Width: max(segWidth+2, bounds.X+bounds.Width-x), Height: bounds.Height}, style)
		x += segWidth
		start = end
	}
	canvas.Unclip()
}
