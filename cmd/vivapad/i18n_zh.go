package main

import (
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	"golang.org/x/text/language"
)

func (state *model) resolveInterfaceLanguage() {
	state.chineseUI = state.language == "zh-CN"
	if (state.language != "system" && state.language != "") || state.systemLanguages == nil {
		return
	}
	for _, preferred := range state.systemLanguages() {
		base, _ := language.Make(preferred).Base()
		switch base.String() {
		case "zh":
			state.chineseUI = true
			return
		case "en":
			return
		}
	}
}

func (state *model) tr(english, chinese string) string {
	if state.chineseUI {
		return chinese
	}
	return english
}

func (state *model) interfaceSize(base float32) float32 {
	switch state.uiTextSize {
	case "small":
		return base * .9
	case "large":
		return base * 1.18
	default:
		return base
	}
}

func (state *model) interfaceLabel(canvas *gfx.Canvas, value string, bounds gfx.Rect, color gfx.Color, size float32) {
	size = state.interfaceSize(size)
	smallLabel(canvas, canvas.FitLine(value, size, gfx.WeightRegular, bounds.Width), bounds, color, size)
}

var preferenceChinese = map[string]string{
	"Directory search supports RE2 only":                                              "目录搜索仅支持 RE2 语法",
	"Selection replacement is not supported in large files":                           "大文件暂不支持选区内替换",
	`\K is not supported yet; use a lookbehind assertion (?<=...) instead`:            `暂不支持 \K，可改用后顾断言 (?<=...)`,
	"recursion is not supported yet; split into multiple patterns":                    "暂不支持递归，请拆分为多个模式",
	"possessive quantifier is not supported yet; use an atomic group (?>...) instead": "暂不支持占有量词，可改用原子组 (?>...)",
	"Document too large; RE2 only":                                                    "文档过大，仅支持 RE2",
	"this document is too large; only RE2 syntax is supported":                        "文档过大，仅支持 RE2 语法",
	"PCRE syntax is not supported in directory/large-file search; use RE2 syntax":     "目录/大文件搜索不支持 PCRE 语法，请使用 RE2 语法",
	`Templates: $1 \1 ${name} \U \L \E \u \l`:                                         `替换模板：$1 \1 ${name} \U \L \E \u \l`,
	// Top menu bar
	"File": "文件", "Edit": "编辑", "Selection": "选择", "Search": "搜索", "View": "视图", "Encoding": "编码",
	"Language": "语言", "Settings": "设置", "Tools": "工具", "Macro": "宏", "Run": "运行",
	"Plugins": "插件", "Window": "窗口", "Window & Tabs": "窗口与标签", "Help": "帮助", "?": "帮助",
	hashToolsMenu: "哈希计算", ecosystemSubmenuCommand: "扩展与生态",

	// File menu
	"New": "新建", "Open": "打开", "Open...": "打开…", "Save": "保存", "Save As...": "另存为…",
	"Save a Copy As...": "保存副本为…", "Save All": "全部保存", "Close": "关闭",
	"Open as GB18030...": "以 GB18030 打开…", "Open as Windows-1252...": "以 Windows-1252 打开…",
	"Reload from Disk": "从磁盘重新加载", "Recent Files": "最近打开的文件", "Close All": "全部关闭",
	"Close Other Tabs": "关闭其他标签页", "Sessions": "会话", "Rename...": "重命名…",
	"Close Multiple Documents": "批量关闭文档", "Open Folder as Workspace...": "打开文件夹作为工作区…",
	"Open in Default Viewer": "在默认查看器中打开", "Open Containing Folder": "打开所在文件夹",
	"Open as Encoding...": "指定编码打开…", "Move to Recycle Bin": "移至回收站",
	"Print...": "打印…", "Print Now": "立即打印", newWindowCommand: "在新窗口中打开", moveTabNewWindowCommand: "移至独立新窗口", "Exit": "退出",
	administratorWindowCommand: "以管理员身份打开",

	// Edit menu
	"Undo": "撤销", "Redo": "重做", "Cut": "剪切", "Copy": "复制", "Paste": "粘贴",
	"Select All": "全选", "Duplicate Line": "复制当前行", "Delete Line": "删除当前行",
	"Indent Lines": "增加缩进", "Unindent Lines": "减少缩进", "Line Operations": "行操作",
	"Convert Case": "转换大小写", "Blank Operations": "空白字符操作", "Copy to Clipboard": "复制到剪贴板",
	"Delete": "删除", "Begin/End Select": "开始/结束选择", "Read-Only in Notepad++": "只读（编辑器内）",
	"Auto-Completion": "自动补全", "Comment/Uncomment": "注释/取消注释", "Insert": "插入",
	"EOL Conversion": "行尾符转换", "Column Editor...": "列块编辑…",
	"Begin/End Select in Column Mode": "开始/结束列模式选择", columnModeHelpCommand: "列模式帮助",
	"On Selection": "基于选区", "Multi-select All": "全选相同匹配", "Multi-select Next": "选中下一个匹配",
	"Undo Latest Multi-Select": "撤销上次多选", "Skip Current Multi-Select": "跳过当前匹配",
	pasteSpecialCommand: "选择性粘贴", characterPanelCommand: "字符面板",

	// Search menu
	"Find": "查找", "Find...": "查找…", "Find in Files...": "在文件中查找…", filterLinesCommand: "过滤日志行…", "Find Next": "查找下一个",
	"Find Previous": "查找上一个", "Selected Text Search": "搜索选中文本", "Replace...": "替换…",
	"Incremental Search": "增量搜索", "Search Results Window": "搜索结果窗口",
	"Next Search Result": "下一个搜索结果", "Previous Search Result": "上一个搜索结果",
	"Go to Line...": "跳转到行…", "Go to Matching Brace": "跳转到匹配括号",
	"Select All In-between {} [] or ()": "选中括号内全部内容", "Mark...": "标记…",
	"Change History": "修改历史", "Style All Occurrences of Token": "高亮所有相同词元",
	highlightTokenAutoCommand: "多色标记选中词", extractStyledLinesCommand: "提取全部高亮行",
	"Style One Token": "高亮当前词元", "Clear Style": "清除高亮样式",
	"Jump Up": "向上跳转", "Jump Down": "向下跳转", "Copy Styled Text": "复制高亮文本",
	"Bookmark": "书签", "Find characters in range...": "按字符范围查找…",
	"Replace in Files...": "在文件中替换…", "Find All in Current Document": "在当前文档中查找全部",
	"Find All in Open Documents": "在所有打开文档中查找", "Replace All in Open Documents": "在所有打开文档中替换",
	"Clear Marks": "清除标记", "Next Change": "下一处修改", "Previous Change": "上一处修改",
	"Clear Change History": "清除修改历史",
	"Find:":                "查找：", "Replace:": "替换为：", "Next": "下一个", "Previous": "上一个",
	"Find All": "查找全部", "Replace": "替换", "Replace All": "全部替换",
	"Replace Open": "替换已打开文档", "Match case": "区分大小写", "Whole word": "全词匹配",
	"Regular expression": "正则表达式", "Close search": "关闭查找",
	"Find in Files": "在文件中查找", "Replace in Files": "在文件中替换",
	"Find in Files dialog": "在文件中查找", "Directory:": "目录：", "Filter:": "筛选：",
	"Browse...": "浏览…", "Encoding:": "编码：", "In all sub-folders": "包含子文件夹",
	"Unicode (auto)": "Unicode（自动）", "Working...": "处理中…", "Preview": "预览",
	"Cancel": "取消", "Close find results": "关闭查找结果", "Find results": "查找结果",
	"Go to line:": "跳转到行：", "Line number": "行号", "Go": "跳转",
	"Go to line": "跳转到行", "Close go to line": "关闭行号跳转",
	"Incremental find": "增量查找", "Close incremental search": "关闭增量查找",
	"Previous incremental match": "上一个增量匹配", "Next incremental match": "下一个增量匹配",
	"Highlight all": "高亮全部", "Count": "计数",
	"Replace in Files preview": "在文件中替换预览", "Replace Files": "替换文件",
	"Applying changes...": "正在应用修改…",

	// View menu
	"Show Line Numbers": "显示行号", "Word Wrap": "自动换行", "Zoom In": "放大", "Zoom Out": "缩小",
	"Restore Default Zoom": "恢复默认缩放", "Split View": "分屏视图", "Move to Other View": "移至另一视图",
	"Clone to Other View": "克隆到另一视图", "Folder as Workspace": "文件夹工作区", "Show Symbol": "显示符号",
	"Tab": "标签页", "Fold All": "全部折叠", "Unfold All": "全部展开",
	"Fold Current Level": "折叠当前层级", "Unfold Current Level": "展开当前层级",
	"Fold Level": "按层级折叠", "Unfold Level": "按层级展开", "Document Map": "文档缩略图",
	logTimelineCommand: "日志时间轴", copyMarkdownSnippetCommand: "复制为 Markdown 代码片段",
	quickNotesCommand:       "便签…",
	newFromClipboardCommand: "从剪贴板新建并自动解析",
	"Function List":         "函数列表", "Document List": "文档列表",
	outlinePanelCommand: "结构大纲面板", structureOutlineCommand: "结构大纲", smartRedactCommand: "一键脱敏", copyRedactedCommand: "复制脱敏文本", archiveExplorerCommand: "归档包浏览器", markdownPreviewCommand: "Markdown 实时预览",
	markdownPreviewOnlyCommand:       "Markdown 仅预览",
	"Synchronize Vertical Scrolling": "同步垂直滚动", "Synchronize Horizontal Scrolling": "同步水平滚动",
	stickyScrollCommand:  "粘性吸顶上下文",
	fontLigaturesCommand: "编程字体连字",
	smoothWheelCommand:   "滚轮平滑滚动",
	csvTableCommand:      "CSV / TSV 表格视图",
	textDirectionRTL:     "文本方向从右到左", textDirectionLTR: "文本方向从左到右",
	"Summary...": "文档摘要…", "Monitoring (tail -f)": "实时监控 (tail -f)",
	"Focus on Another View": "切换至另一视图", "Hide Lines": "隐藏行", "Always on Top": "窗口置顶",
	"Toggle Full Screen Mode": "切换全屏模式", "Synchronize Zoom Across Views": "同步视图缩放",
	distractionFreeCommand: "专注模式", namedBrowserMenuCommand: "在浏览器中查看",
	postItCommand: "便签模式", compareMenu: "文件对比", compareGitHeadCommand: "与 Git HEAD 对比", projectPanelCommand: "项目面板",
	themeMenuCommand: "界面主题",

	// Encoding & Language menus
	hexViewCommand: "Hex 视图…", "Character sets": "字符集", batchConvertCommand: "批量转换…", nppImportCommand: "从 Notepad++ 导入…", "Normal Text": "纯文本",

	// Settings menu
	"Preferences...": "偏好设置…", "Tab Width: 2": "制表符宽度：2", "Tab Width: 4": "制表符宽度：4",
	"Command Palette": "命令面板", "Quick File Switcher": "快速切换文件",
	"Tab Width: 8": "制表符宽度：8", "Indent: Language Default": "缩进：按语言默认",
	"Indent: Tabs": "缩进：制表符", "Indent: Spaces": "缩进：空格",
	"Auto Indent": "自动缩进", "Pair Brackets": "自动配对括号", "Date Time Format...": "日期时间格式…",
	"Change History: Margin": "修改历史：边栏显示", "Change History: Indicator": "修改历史：指示器显示",
	"Change History: Both": "修改历史：全部显示", "Change History: Off": "修改历史：关闭",
	shortcutMapperCommand: "快捷键管理…", styleConfiguratorCommand: "配色与样式配置…",
	localHistoryCommand: "本地历史记录…", closedDraftsCommand: "最近关闭的草稿…", timeSliceCommand: "按时间窗截取日志…", clipboardRingCommand: "剪贴板历史…", undoLargeBurstCommand: "撤销连续输入段", installCLICommand: "安装 vp 命令行工具",
	snippetsCommand: "代码片段库…", "Shortcuts": "键盘快捷键",

	// Tools, Macro, Run, Window, Help menus
	structuredToolsMenu: "JSON / XML 工具", encodingToolsMenu: "编码与时间戳工具",
	"Record Macro": "录制宏", "Stop Recording": "停止录制", "Playback Macro": "回放宏",
	"Save Current Recorded Macro...": "保存当前录制的宏…", "Run a Macro Multiple Times...": "多次运行宏…",
	"Playback 5 Times": "回放 5 次", "Clear Macro": "清除宏", "Saved Macros": "已保存的宏",
	"Run...": "运行命令…", "Sort By": "排序方式", "Windows...": "窗口列表…", "Recent Window": "最近窗口",
	aboutHelpCommand: "关于 VivaPad", debugHelpCommand: "调试信息…", feedbackHelpCommand: "反馈问题…", onboardingCommand: "快速上手引导…",
	importVSCodeThemeCommand: "导入 VS Code 主题…", nordicMistThemeCommand: "Nordic Mist（北欧浅灰）",
	solarizedThemeCommand: "Solarized Atelier（暖纸）", tokyoTwilightCommand: "Tokyo Twilight（东京暮蓝）",
	catppuccinSlateCommand: "Catppuccin Slate（柔紫暗色）",
	mergeLogsCommand:       "按时间合并多份日志…", exportLogRuleSetCommand: "导出日志过滤规则集…",
	importLogRuleSetCommand: "导入日志过滤规则集…",
	csvStreamStatsCommand:   "CSV 流式列统计 (HLL)", ndjsonTableCommand: "NDJSON 表格视图",
	sharePackCommand: "分享包与配置同步…", installLangPackCommand: "安装 XML 语言包…",
	projectPageHelpCommand: "项目主页", userGuideHelpCommand: "使用指南",
	commandLineHelpCommand: "命令行参数", checkUpdatesCommand: "检查更新…",

	// Preferences & dock panels
	"Privacy": "隐私", "Styles": "样式", "Sync": "同步",
	"General": "通用", "Session": "会话", "Editing": "编辑", "Print": "打印", "Header/Footer": "页眉和页脚", "Print Fonts": "打印字体", "Symbols": "符号", "About & Updates": "关于与更新",
	"Tab width": "制表符宽度", "Indent using": "缩进方式", "Tabs": "制表符", "Spaces": "空格",
	"Classic Light": "经典浅色", "Modern Dark": "现代深色", "Follow System": "跟随系统",
	"Line Numbers": "行号", "Show Space and Tab": "显示空格和制表符", "Show End of Line": "显示行尾符", "Show Indent Guide": "显示缩进参考线",
	"Non-printing style": "不可打印字符样式", "Original": "原样", "Abbreviation": "缩写", "Codepoint": "码位", "Include control / Unicode EOL": "包含控制字符和 Unicode 行尾符",
	"Color options": "颜色选项", "Margins (mm)": "页边距（毫米）", "Header and Footer": "页眉和页脚", "Header": "页眉", "Footer": "页脚", "Left": "左", "Middle": "中", "Right": "右", "Top": "上", "Bottom": "下", "Size": "字号",
	"WYSIWYG": "所见即所得", "Invert": "反色", "Black on white": "黑字白底", "No background": "无背景", "Print line numbers": "打印行号", "Form feed as page break": "将换页符视为分页",
	"Full file path": "完整文件路径", "File name": "文件名", "File directory": "文件所在目录", "Page": "页码", "Short date": "短日期", "Long date": "长日期", "Time": "时间",
	"Documents": "文档", "Files": "文件", "Workspace": "工作区", "Folder": "文件夹", "Functions": "函数", "Funcs": "函数", "Characters": "字符", "Chars": "字符", "Outline": "大纲", "No projects": "没有项目",
	"No search results": "没有搜索结果", "Search canceled": "搜索已取消", "Read-only document": "只读文档", "READ ONLY": "只读", "Lightweight Edit": "轻量编辑", "Lightweight · Read-Only": "轻量编辑 · 只读", "Large File (Read-Only)": "大文件（只读）",
	"Selected loaded large-file window only": "仅选中大文件当前加载窗口（并非整个文件）", "Copied loaded large-file window only": "仅复制大文件当前加载窗口（并非整个文件）",
	"Calculating large-file line end...":                          "正在计算大文件行尾…",
	"Incremental search is unavailable for large files; use Find": "大文件暂不支持增量查找，请使用普通查找",
	"Mark is unavailable for large files; use Find All":           "大文件暂不支持标记，请使用查找全部",
	"Select text in the loaded large-file window first":           "请先在大文件当前加载窗口内选择文本",
	"Selected search cannot span lines in large files":            "大文件选中文本搜索不能跨行",
	"Selection exceeds 1024 characters":                           "选中文本超过 1024 个字符",
	"Mark":                                                        "标记", "Find what": "查找内容", "Bookmark line": "标记所在行", "Purge": "清除旧标记",
	"In selection": "仅在选区", "Wrap around": "循环查找", ". matches newline": "点号匹配换行",
	"Search mode": "搜索模式", "Normal": "普通", "Extended": "扩展", "Mark All": "标记全部",
	"Clear all marks": "清除全部标记", "Copy Marked Text": "复制标记文本",
	"Enter text to mark": "请输入要标记的内容", "Marks cleared": "已清除标记",
	"No marks to copy": "没有可复制的标记", "Marked text copied": "已复制标记文本",
	"Choose one ordinary selection to mark": "请选择单个普通选区进行标记",
	"incomplete extended escape":            "扩展转义不完整", "incomplete hex escape": "十六进制转义不完整",
	"marks are no longer valid": "标记已失效",
	"Searching large file...":   "正在搜索大文件…", "Searching files...": "正在搜索文件…",
	"Preparing replacement preview...": "正在准备替换预览…", "Enter text to find": "请输入查找内容",
	"Text not found": "未找到匹配内容", "Phrase not found": "未找到匹配内容",
	"Showing first 2000 matches in current document":                                     "仅显示当前文档前 2000 条匹配",
	"Showing first 2000 matches in open documents":                                       "仅显示已打开文档前 2000 条匹配",
	"Save or close modified tabs before replacing files":                                 "替换文件前请保存或关闭已修改的标签页",
	"Close tabs opened with another encoding before replacing files":                     "替换文件前请关闭以其他编码打开的标签页",
	"Turn off read-only or monitoring before replacing this file":                        "替换此文件前请关闭只读或实时监控",
	"Save modified tabs and turn off read-only or monitoring before replacing this file": "替换此文件前请保存已修改的标签页，并关闭只读或实时监控",
	"Replacing large file...":                                                            "正在替换大文件…", "Canceling large file replacement...": "正在取消大文件替换…",
	"No changes to replace": "没有需要替换的内容", "File state changed; cancel and try again.": "文件已发生变化，请取消后重试",
	"Replace Open includes a large file; use Replace All in that tab":                "已打开标签中有大文件，请切到该标签使用“全部替换”",
	"Close other paths to this file before replacing it":                             "替换前请关闭通过其他路径打开的同一文件",
	"Finish or cancel large file replacement before closing":                         "请先完成或取消大文件替换，再关闭窗口",
	"File state changed; cancel and try again":                                       "文件已发生变化，请取消后重试",
	"Match extends beyond the visible segment; use Replace All or narrow the search": "匹配内容超出可见区段，请使用“全部替换”或缩小查找范围",
	"Large file changed on disk; reload from disk and try again":                     "大文件已变化，请从磁盘重新加载后再试",
	"Selection stopped at loaded large-file segment":                                 "选区停在大文件当前加载区段边界，未覆盖整行",
	"search pattern is too long":                                                     "查找内容过长",
	"enter text to find":                                                             "请输入查找内容",
	// Tools sub-menus, compare and macro notices
	scratchDiffCommand:         "新建双栏对比草稿",
	"Compare Split Views":      "对比左右分栏",
	"Compare with Saved":       "与已保存文件对比",
	"Compare with Clipboard":   "与剪贴板对比",
	"Next Difference":          "下一处差异",
	"Previous Difference":      "上一处差异",
	"Clear Compare":            "清除对比",
	"Format JSON (2 Spaces)":   "格式化 JSON（2 空格）",
	"Format JSON (4 Spaces)":   "格式化 JSON（4 空格）",
	"Minify JSON":              "压缩 JSON",
	"Sort JSON Keys":           "排序 JSON 键",
	"JSON to YAML":             "JSON 转 YAML",
	"YAML to JSON":             "YAML 转 JSON",
	"Format XML":               "格式化 XML",
	"Align CSV Columns":        "对齐 CSV 列",
	"Deduplicate CSV Rows":     "CSV 行去重",
	formatDocumentCommand:      "格式化文档",
	extractRegexMatchesCommand: "提取正则匹配到新标签",
	extensionsCommand:          "扩展管理…",
	"No changes":               "内容无变化",
	"Normal text file":         "纯文本文件",
	"Format Document is unavailable in large documents": "大文件不支持格式化文档",
	"Format Document requires one continuous selection": "格式化文档不支持多选区或列块选区",
	"Base64 Encode":              "Base64 编码",
	"Base64 Decode":              "Base64 解码",
	"URL Encode":                 "URL 编码",
	"URL Decode":                 "URL 解码",
	"HTML Escape":                "HTML 转义",
	"HTML Unescape":              "HTML 反转义",
	"Decode JWT":                 "解码 JWT",
	"Line Frequency Stats":       "统计行频次",
	"Convert Timestamp":          "转换时间戳",
	"Editor font":                "编辑器等宽字体",
	"System Default":             "系统默认等宽",
	"Auto-detect new tab syntax": "自动识别草稿语法",
	"Follow .editorconfig":       "自动适配 .editorconfig",
	"Rainbow CSV columns":        "CSV 彩虹列高亮",
	"Open two different documents in Split View to compare them": "请在分栏视图中打开两个不同的文档再对比",
	"Save this document before comparing it with disk":           "请先保存此文档，再与磁盘对比",
	"Compare is unavailable for large documents":                 "大文件不支持对比",
	"No active comparison":                                       "当前没有进行中的对比",
	"Comparison cleared":                                         "已清除对比",
	"Macro recording is unavailable for a read-only document":    "只读文档无法录制宏",
	"Recording macro":                                            "正在录制宏",
	"No macro is recording":                                      "当前没有在录制宏",
	"No actions recorded; previous macro kept":                   "未录到任何操作，已保留之前的宏",
	"Stop recording before playback":                             "请先停止录制再回放",
	"Played macro to end of file":                                "宏已回放到文件末尾",
	"Macro cleared":                                              "已清除宏",

	// Submenus & extra UI labels
	enableLargeEditCommand:                   "启用大文件编辑",
	"Validate shortcuts.xml":                 "校验 shortcuts.xml",
	"Read-Only on Current Document":          "当前文档只读",
	"Read-Only for All Documents":            "所有文档设为只读",
	"Clear Read-Only for All Documents":      "取消所有文档只读",
	"Trim Trailing Space":                    "清除行尾空格",
	"Trim Leading Space":                     "清除行首空格",
	"Trim Leading and Trailing Space":        "清除行首与行尾空格",
	"EOL to Space":                           "行尾符转为空格",
	"Trim both and EOL to Space":             "清除首尾空格并将行尾符转为空格",
	"TAB to Space":                           "制表符 (TAB) 转为空格",
	"Space to TAB (All)":                     "所有空格转为制表符 (TAB)",
	"Space to TAB (Leading)":                 "行首空格转为制表符 (TAB)",
	"Toggle Bookmark":                        "切换书签",
	"Next Bookmark":                          "下一个书签",
	"Previous Bookmark":                      "上一个书签",
	"Clear All Bookmarks":                    "清除全部书签",
	"Cut Bookmarked Lines":                   "剪切书签行",
	"Copy Bookmarked Lines":                  "复制书签行",
	"Paste to (Replace) Bookmarked Lines":    "粘贴并替换书签行",
	"Remove Bookmarked Lines":                "删除书签行",
	"Remove Non-Bookmarked Lines":            "删除非书签行",
	"Inverse Bookmarks":                      "反向切换书签",
	"UPPERCASE":                              "全部大写 (UPPERCASE)",
	"lowercase":                              "全部小写 (lowercase)",
	"Proper Case":                            "每个单词首字母大写",
	"Proper Case (blend)":                    "单词首字母大写（保留其余字母）",
	"Sentence case":                          "句首字母大写",
	"Sentence case (blend)":                  "句首字母大写（保留其余字母）",
	"Invert Case":                            "反转大小写",
	"Random Case":                            "随机大小写",
	"Go to Next Change":                      "跳转到下一处修改",
	"Go to Previous Change":                  "跳转到上一处修改",
	"Close All but Active Document":          "关闭除当前外所有文档",
	"Close All but Pinned Documents":         "关闭除固定外所有文档",
	"Close All to the Left":                  "关闭左侧所有标签页",
	"Close All to the Right":                 "关闭右侧所有标签页",
	"Close All Unchanged":                    "关闭所有未修改标签页",
	"Explorer":                               "在文件管理器中打开",
	"cmd":                                    "命令提示符 (cmd)",
	"PowerShell":                             "PowerShell 终端",
	"Copy Current Full File path":            "复制当前完整文件路径",
	"Copy Current Filename":                  "复制当前文件名",
	"Copy Current Dir. Path":                 "复制当前目录路径",
	"Copy All Filenames":                     "复制所有打开文件名",
	"Copy All File Paths":                    "复制所有打开文件路径",
	"Toggle Single Line Comment":             "切换单行注释",
	"Single Line Comment":                    "添加单行注释",
	"Single Line Uncomment":                  "取消单行注释",
	"Block Comment":                          "添加块注释",
	"Block Uncomment":                        "取消块注释",
	"Date Time (short)":                      "日期时间（短格式）",
	"Date Time (long)":                       "日期时间（长格式）",
	"Date Time (customized)":                 "日期时间（自定义格式）",
	"Macintosh (CR)":                         "Macintosh (CR)",
	"Sort Lines Ascending":                   "升序排列行",
	"Sort Lines Descending":                  "降序排列行",
	"Remove Duplicate Lines":                 "删除重复行",
	"Sort Ascending (Ignore Case)":           "升序排列行（忽略大小写）",
	"Sort Descending (Ignore Case)":          "降序排列行（忽略大小写）",
	"Remove Empty Lines":                     "删除空行",
	"Remove Blank Lines":                     "删除空白行",
	"Remove Consecutive Duplicates":          "删除连续重复行",
	"Join Lines":                             "合并行",
	"Reverse Line Order":                     "反转行顺序",
	"Insert Blank Line Above Current":        "在当前行上方插入空行",
	"Insert Blank Line Below Current":        "在当前行下方插入空行",
	"Split Lines":                            "按窗口宽度拆分行",
	"Sort As Integers Ascending":             "按整数升序排列",
	"Sort As Integers Descending":            "按整数降序排列",
	"Sort As Decimals (Comma) Ascending":     "按小数（逗号分隔）升序排列",
	"Sort As Decimals (Comma) Descending":    "按小数（逗号分隔）降序排列",
	"Sort As Decimals (Dot) Ascending":       "按小数（小数点）升序排列",
	"Sort As Decimals (Dot) Descending":      "按小数（小数点）降序排列",
	"Sort By Length Ascending":               "按行长度升序排列",
	"Sort By Length Descending":              "按行长度降序排列",
	"Move Up Current Line":                   "上移当前行",
	"Move Down Current Line":                 "下移当前行",
	"Sort In Locale Order Ascending":         "按本地语言顺序升序排列",
	"Sort In Locale Order Descending":        "按本地语言顺序降序排列",
	"Randomize Line Order":                   "随机打乱行顺序",
	"Select and Find Next":                   "选中并查找下一个",
	"Select and Find Previous":               "选中并查找上一个",
	"Find (Volatile) Next":                   "临时查找下一个",
	"Find (Volatile) Previous":               "临时查找上一个",
	"Load Session...":                        "加载会话…",
	"Save Session...":                        "保存会话…",
	"Show Non-Printing Characters":           "显示不可打印字符",
	"Show Control Characters & Unicode EOL":  "显示控制字符与 Unicode 行尾符",
	"Show All Characters":                    "显示所有字符",
	"Show Wrap Symbol":                       "显示自动换行符号",
	"1st Tab":                                "第 1 个标签页",
	"2nd Tab":                                "第 2 个标签页",
	"3rd Tab":                                "第 3 个标签页",
	"4th Tab":                                "第 4 个标签页",
	"5th Tab":                                "第 5 个标签页",
	"6th Tab":                                "第 6 个标签页",
	"7th Tab":                                "第 7 个标签页",
	"8th Tab":                                "第 8 个标签页",
	"9th Tab":                                "第 9 个标签页",
	"First Tab":                              "第一个标签页",
	"Last Tab":                               "最后一个标签页",
	"Next Tab":                               "下一个标签页",
	"Previous Tab":                           "上一个标签页",
	"Move to Start":                          "移至最前",
	"Move to End":                            "移至最后",
	"Move Tab Forward":                       "向后移动标签页",
	"Move Tab Backward":                      "向前移动标签页",
	"Apply Color 1":                          "应用标签色 1",
	"Apply Color 2":                          "应用标签色 2",
	"Apply Color 3":                          "应用标签色 3",
	"Apply Color 4":                          "应用标签色 4",
	"Apply Color 5":                          "应用标签色 5",
	"Remove Color":                           "清除标签颜色",
	functionCompletionCommand:                "函数补全",
	"Word Completion":                        "单词补全",
	parameterHintCommand:                     "函数参数提示",
	previousHintCommand:                      "上一个参数提示",
	nextHintCommand:                          "下一个参数提示",
	"Path Completion":                        "路径补全",
	"Ignore Case & Whole Word":               "忽略大小写与全词",
	"Match Case Only":                        "仅区分大小写",
	"Match Whole Word Only":                  "仅全词匹配",
	"Match Case & Whole Word":                "区分大小写且全词匹配",
	pasteHTMLCommand:                         "粘贴 HTML 源码",
	pasteRTFCommand:                          "粘贴 RTF 源码",
	"Open File":                              "打开选中路径文件",
	"Redact Selection (Shift: ●)":            "遮蔽选区内容 (按住 Shift 用 ●)",
	webSearchCommand:                         "在互联网搜索",
	webSearchSettingsCommand:                 "切换搜索引擎…",
	"Name A to Z":                            "按名称升序 (A-Z)",
	"Name Z to A":                            "按名称降序 (Z-A)",
	"Path A to Z":                            "按路径升序 (A-Z)",
	"Path Z to A":                            "按路径降序 (Z-A)",
	"Type A to Z":                            "按类型升序 (A-Z)",
	"Type Z to A":                            "按类型降序 (Z-A)",
	"Content Length Ascending":               "按内容长度升序",
	"Content Length Descending":              "按内容长度降序",
	"Modified Time Ascending":                "按修改时间升序",
	"Modified Time Descending":               "按修改时间降序",
	"Generate...":                            "生成摘要…",
	"Generate from files...":                 "从文件生成摘要…",
	"Generate from selection into clipboard": "从选区生成摘要并复制到剪贴板",
	"No recent files":                        "暂无最近打开的文件",
	"Restore Recent Closed File":             "恢复最近关闭的文件",
	"Clear Recent Files":                     "清空最近打开记录",
	"No saved macros":                        "暂无已保存的宏",
	"1st Style":                              "第 1 组标记样式",
	"2nd Style":                              "第 2 组标记样式",
	"3rd Style":                              "第 3 组标记样式",
	"4th Style":                              "第 4 组标记样式",
	"5th Style":                              "第 5 组标记样式",
	"Using 1st Style":                        "使用第 1 组样式高亮",
	"Using 2nd Style":                        "使用第 2 组样式高亮",
	"Using 3rd Style":                        "使用第 3 组样式高亮",
	"Using 4th Style":                        "使用第 4 组样式高亮",
	"Using 5th Style":                        "使用第 5 组样式高亮",
	"Clear 1st Style":                        "清除第 1 组样式",
	"Clear 2nd Style":                        "清除第 2 组样式",
	"Clear 3rd Style":                        "清除第 3 组样式",
	"Clear 4th Style":                        "清除第 4 组样式",
	"Clear 5th Style":                        "清除第 5 组样式",
	"Clear all Styles":                       "清除全部高亮样式",
	"All Styles":                             "全部标记样式",
	"Find Mark Style":                        "查找标记样式",
	"Fold Level 1":                           "折叠第 1 层",
	"Fold Level 2":                           "折叠第 2 层",
	"Fold Level 3":                           "折叠第 3 层",
	"Fold Level 4":                           "折叠第 4 层",
	"Fold Level 5":                           "折叠第 5 层",
	"Fold Level 6":                           "折叠第 6 层",
	"Fold Level 7":                           "折叠第 7 层",
	"Fold Level 8":                           "折叠第 8 层",
	"Unfold Level 1":                         "展开第 1 层",
	"Unfold Level 2":                         "展开第 2 层",
	"Unfold Level 3":                         "展开第 3 层",
	"Unfold Level 4":                         "展开第 4 层",
	"Unfold Level 5":                         "展开第 5 层",
	"Unfold Level 6":                         "展开第 6 层",
	"Unfold Level 7":                         "展开第 7 层",
	"Unfold Level 8":                         "展开第 8 层",
	"Duplicate Lines Up":                     "向上复制当前行",
	"Exit Multi-Selection":                   "退出多选模式",
	"Toggle Macro Recording":                 "开始/停止录制宏",

	// Common status bar notices
	"Finish the open dialog before closing tabs":              "关闭标签页前请先完成当前对话框",
	"No matching tabs to close":                               "没有可关闭的匹配标签页",
	"Bookmark history unavailable; clear bookmarks or reload": "书签历史不可用；请清除书签或重新加载",
	"Save the document before opening it in a browser":        "在浏览器中打开前请先保存文档",
	"No API function catalog for this language":               "当前语言暂无函数参数库",
	"No function parameters at the caret":                     "光标处没有可用函数参数",
	"Select text to convert":                                  "请先选择要转换的文本",
	"Selection unchanged":                                     "所选内容未发生变化",
	"Change history cleared":                                  "已清除修改历史",
	"Change history shown in the margin":                      "修改历史：边栏显示",
	"Change history shown as indicators":                      "修改历史：指示器显示",
	"Change history shown in the margin and as indicators":    "修改历史：全部显示",
	"Change history display off":                              "修改历史：已关闭显示",
	"Column inserted":                                         "已插入列块",
	"No comment for this language":                            "当前语言不支持注释切换",
	"No comment changes":                                      "注释无变化",
	"Inserted date and time":                                  "已插入日期时间",
	"Date time format saved":                                  "日期时间格式已保存",
	"Distraction Free Mode unavailable":                       "专注模式不可用",
	"Save destination is an internal VivaPad data file":       "保存路径属于 VivaPad 内部数据文件，无法覆盖",
	"This file is already open in another tab":                "该文件已在另一个标签页中打开",
	"Settings not saved: storage unavailable":                 "设置未保存：配置目录不可用",
	"Compare: files are identical":                            "对比：两个文件内容完全一致",
	"Editor style saved":                                      "编辑器配色样式已保存",
	"No search results remain":                                "没有剩余查找结果",
	"Folder tree refreshed":                                   "已刷新目录树",
	"Save the document before adding its folder":              "添加所在文件夹前请先保存文档",
	"Finish input method composition before searching":        "搜索前请先完成输入法组合输入",
	"Select a single text range to search":                    "请选择单个文本范围再搜索",
	"Could not open the search in the browser":                "无法在浏览器中打开搜索",
	"Could not save the search engine":                        "无法保存搜索引擎设置",
	"Split Lines requires a single selection":                 "拆分行仅支持单个选区",
	"Split at visual line wraps":                              "已按自动折行位置拆分",
	"No visual line breaks to split":                          "当前没有可拆分的自动折行",
	"Joined selected lines":                                   "已合并所选行",
	"Select two or more lines to join":                        "请选择两行及以上再合并",
	"Reversed line order":                                     "已反转行顺序",
	"Line order unchanged":                                    "行顺序无变化",
	"Inserted blank line above":                               "已在上方插入空行",
	"Inserted blank line below":                               "已在下方插入空行",
	"Sorted lines ascending":                                  "已按升序排列行",
	"Sorted lines descending":                                 "已按降序排列行",
	"Lines already sorted":                                    "行顺序已经有序",
	"Read-only mode changed":                                  "已切换只读状态",
	"File is read-only":                                       "文件现为只读",
	"File is writable":                                        "文件现为可写",
	"Open documents are read-only":                            "所有打开的文档已设为只读",
	"Open documents are editable":                             "所有打开的文档已取消只读",
	"Clear the selection before column paste":                 "列块粘贴前请先取消选区",
	"Selection start set":                                     "已设置选区起点",
	"Selection completed":                                     "选区选择完成",
	"Column selection start set":                              "已设置列选区起点",
	"Column selection completed":                              "列选区选择完成",
	"No foldable regions":                                     "当前文档没有可折叠区域",
	"No fold at caret":                                        "光标所在位置没有可折叠块",
	"Function List result is stale":                           "函数列表结果已过期",
	"Recent files cleared":                                    "已清空最近打开文件记录",
	"Styles cleared":                                          "已清除所有高亮样式",
	"No styled text to copy":                                  "没有可复制的高亮文本",
	"Styled text copied":                                      "已复制高亮文本",
	"No marks in this style":                                  "当前样式没有标记",
	"No marks in this document":                               "当前文档中没有标记",
	"Project removed; files unchanged":                        "已移除工程分组（磁盘文件未改动）",
	"Reference removed; file unchanged":                       "已移除文件引用（磁盘文件未改动）",
	"Private configuration cannot be added to a project":      "私有配置目录不能添加到工程",
	"File is already in this project":                         "该文件已在当前工程中",
	"File reference added":                                    "已添加文件引用",
	"File name unchanged":                                     "文件名未更改",
	"Moved to Recycle Bin":                                    "已移到回收站",
	"Finish the open dialog first":                            "请先完成当前打开的对话框",
	"Close Preferences before exiting":                        "请先关闭偏好设置再退出",
	"Finish or cancel Save Session before closing":            "请先完成或取消保存会话，再关闭窗口",
	"Finish or cancel Column Editor before closing":           "请先完成或取消列块编辑，再关闭窗口",
	"Finish or cancel Run before closing":                     "请先完成或取消运行命令，再关闭窗口",
	"Finish or cancel Rename before closing":                  "请先完成或取消重命名，再关闭窗口",
	"Finish or cancel Move to Recycle Bin before closing":     "请先完成或取消移到回收站，再关闭窗口",
	"Finish or cancel the batch close before exiting":         "请先完成或取消批量关闭标签，再关闭窗口",
	"Finish or cancel Reload from Disk before closing":        "请先完成或取消重新加载，再关闭窗口",
	"Finish or cancel Replace in Files before closing":        "请先完成或取消多文件替换，再关闭窗口",
	"Opened a new VivaPad window":                             "已打开新的 VivaPad 窗口",
	"Completed path":                                          "已完成路径补全",
	"Place the caret within a function name to complete it":   "请将光标放在函数名内再触发补全",
	"No function completion":                                  "没有匹配的函数补全项",
	"Place the caret within a word to complete it":            "请将光标放在单词内再触发补全",
	"No word completion":                                      "没有匹配的单词补全项",
	"Place the caret within a path to complete it":            "请将光标放在文件路径中再触发补全",
	"No path completion":                                      "没有匹配的路径补全项",
	splitHorizontallyCommand:                                  "上下分屏视图",
	textPipelineCommand:                                       "流式文本管道…",
	unescapeJSONCommand:                                       "去转义并格式化 JSON",
	repairDirtyJSONCommand:                                    "容错修复非标 JSON",
}

func (state *model) preferenceText(label string) string {
	if state.chineseUI {
		if label == fileReadOnlyLabel() {
			return "系统只读属性"
		}
		if translated := preferenceChinese[label]; translated != "" {
			return translated
		}
		if translated, ok := state.translateExtraPreference(label); ok {
			return translated
		}
	}
	return label
}

func (state *model) preferenceLabel(canvas *gfx.Canvas, label string, bounds gfx.Rect, color gfx.Color, size float32) {
	state.interfaceLabel(canvas, state.preferenceText(label), bounds, color, size)
}

func (state *model) statusMessage(message string) string {
	if state.chineseUI {
		if notice, status, ok := strings.Cut(message, "   |   "); ok {
			return state.statusMessage(notice) + "   |   " + state.statusMessage(status)
		}
		if rest, ok := strings.CutPrefix(message, "Showing first 2000 matches in open documents; "); ok {
			if skipped, ok := strings.CutSuffix(rest, " large files skipped; use Find All in Current Document"); ok {
				return "仅显示已打开文档前 2000 条匹配；跳过 " + skipped + " 个大文件，请在对应标签使用查找全部"
			}
		}
		if matches, rest, ok := strings.Cut(message, " matches in open documents; "); ok {
			if skipped, ok := strings.CutSuffix(rest, " large files skipped; use Find All in Current Document"); ok {
				return "已打开文档找到 " + matches + " 条匹配；跳过 " + skipped + " 个大文件，请在对应标签使用查找全部"
			}
		}
		if count, ok := strings.CutSuffix(message, " occurrence(s) marked"); ok {
			return "已标记 " + count + " 处"
		}
		if escape, ok := strings.CutPrefix(message, "unsupported extended escape "); ok {
			return "不支持的扩展转义 " + escape
		}
		if escape, ok := strings.CutPrefix(message, "unsupported hex escape "); ok {
			return "不支持的十六进制转义 " + escape
		}
		if translated := preferenceChinese[message]; translated != "" {
			return translated
		}
		if strings.HasPrefix(message, "large file was replaced, truncated, or rewritten") {
			if strings.Contains(message, "source change tracking unavailable") {
				return "无法核实大文件源文件状态，已拒绝替换"
			}
			return "大文件源文件已变化，请从磁盘重新加载后再试"
		}
		if detail, ok := strings.CutPrefix(message, "File replaced on disk, but a tab failed to reload: "); ok {
			return "已写入磁盘，但标签页重新加载失败：" + state.statusMessage(detail)
		}
		if translated, ok := state.translateExtraStatusMessage(message); ok {
			return translated
		}
		if path, ok := strings.CutPrefix(message, "Saved "); ok {
			return "已保存 " + path
		}
		if rest, ok := strings.CutPrefix(message, "Recovered "); ok {
			if count, ok := strings.CutSuffix(rest, " unsaved document(s)"); ok {
				return "已恢复 " + count + " 个未保存文档"
			}
		}
		if detail, ok := strings.CutPrefix(message, "error parsing regexp:"); ok {
			detail = strings.TrimSpace(detail)
			position := ""
			if index := strings.LastIndex(detail, " at line "); index >= 0 {
				line, column, found := strings.Cut(detail[index+9:], ", column ")
				lineNumber, lineErr := strconv.Atoi(line)
				columnNumber, columnErr := strconv.Atoi(column)
				if found && lineErr == nil && columnErr == nil && lineNumber > 0 && columnNumber > 0 {
					position = "（第 " + line + " 行，第 " + column + " 列）"
					detail = detail[:index]
				}
			}
			translated := preferenceChinese[detail]
			if translated == "" {
				switch {
				case strings.Contains(detail, "missing closing )"):
					translated = "缺少右括号 )"
				case strings.Contains(detail, "missing closing ]"):
					translated = "缺少右方括号 ]"
				default:
					translated = detail
				}
			}
			return "正则表达式无效：" + translated + position
		}
		if rest, ok := strings.CutPrefix(message, "Replaced "); ok {
			if count, ok := strings.CutSuffix(rest, " occurrence(s) on disk"); ok {
				return "已在磁盘替换 " + count + " 处"
			}
		}
		if rest, ok := strings.CutPrefix(message, "Replaced "); ok {
			if count, ok := strings.CutSuffix(rest, " occurrence(s)"); ok {
				return "已替换 " + count + " 处"
			}
		}
		if count, ok := strings.CutSuffix(message, " matches in current document"); ok {
			return "当前文档找到 " + count + " 条匹配"
		}
		if count, ok := strings.CutSuffix(message, " matches in open documents"); ok {
			return "已打开文档找到 " + count + " 条匹配"
		}
		if prefix, ok := strings.CutSuffix(message, " Reached top, continued"); ok {
			return prefix + " 已到文首，从文末继续"
		}
		if prefix, ok := strings.CutSuffix(message, " Reached end, continued"); ok {
			return prefix + " 已到文末，从文首继续"
		}
		if lang, ok := strings.CutPrefix(message, "No formatter available for "); ok {
			return "暂不支持格式化：" + state.preferenceText(lang)
		}
		if rest, ok := strings.CutPrefix(message, "Closed "); ok {
			if count, ok := strings.CutSuffix(rest, " tab(s)"); ok {
				return "已关闭 " + count + " 个标签页"
			}
		}
		if browser, ok := strings.CutPrefix(message, "Open request sent to "); ok {
			return "已发送打开请求至 " + browser
		}
		if target, ok := strings.CutPrefix(message, "Copied to "); ok {
			return "已复制到 " + target
		}
		if detail, ok := strings.CutPrefix(message, "Settings not saved: "); ok {
			return "设置未保存：" + detail
		}
		if rest, ok := strings.CutPrefix(message, "Compare: "); ok {
			dense := ""
			if prefix, trimmed := strings.CutSuffix(rest, " (dense changes grouped)"); trimmed {
				rest = prefix
				dense = "（密集变更已合并）"
			}
			if count, ok := strings.CutSuffix(rest, " difference blocks"); ok {
				return "对比：共 " + count + " 处差异" + dense
			}
			if ofIdx := strings.Index(rest, " of "); ofIdx >= 0 && strings.HasPrefix(rest, "difference ") {
				cur := rest[len("difference "):ofIdx]
				total := rest[ofIdx+4:]
				return "对比：第 " + cur + " / " + total + " 处差异" + dense
			}
		}
		if detail, ok := strings.CutPrefix(message, "Compare with Saved: "); ok {
			return "与已保存文件对比失败：" + detail
		}
		if detail, ok := strings.CutPrefix(message, "Date time format: "); ok {
			return "日期时间格式：" + detail
		}
		if count, ok := strings.CutPrefix(message, "Played macro "); ok {
			if n, ok := strings.CutSuffix(count, " time(s)"); ok {
				return "已回放宏 " + n + " 次"
			}
		}
		if rest, ok := strings.CutPrefix(message, "Recorded "); ok {
			if n, ok := strings.CutSuffix(rest, " macro steps"); ok {
				return "已录制 " + n + " 步宏操作"
			}
		}
		if count, ok := strings.CutPrefix(message, "Submitted print job ("); ok {
			if n, ok := strings.CutSuffix(count, " pages)"); ok {
				return "已提交打印任务（共 " + n + " 页）"
			}
		}
		if detail, ok := strings.CutPrefix(message, "Distraction Free Mode unavailable: "); ok {
			return "专注模式不可用：" + detail
		}
		if strings.HasPrefix(message, "Large File (Read-Only)") || strings.HasPrefix(message, "Large File (Overlay Edit)") {
			message = strings.Replace(message, "Large File (Read-Only)", "大文件（只读）", 1)
			message = strings.Replace(message, "Large File (Overlay Edit)", "大文件（编辑模式）", 1)
			message = strings.Replace(message, "Lines indexed:", "已索引行数：", 1)
			message = strings.Replace(message, "Index stopped:", "索引已停止：", 1)
			message = strings.Replace(message, "Ln:", "行：", 1)
			message = strings.Replace(message, "Col:", "列：", 1)
			message = strings.Replace(message, "Long line clipped", "长行显示已截断", 1)
			return message
		}
	}
	return state.preferenceText(message)
}
