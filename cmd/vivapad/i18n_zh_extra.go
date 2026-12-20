package main

import (
	"fmt"
	"strings"
)

// preferenceChineseExtra holds localized UI chrome, command names, and
// fixed status notices outside the core preferenceChinese table.
var preferenceChineseExtra = map[string]string{
	copyRedactedCommand: "复制脱敏文本",
	smartRedactCommand:  "一键脱敏",
	// Command palette & menu entries not covered in preferenceChinese.
	udlManagerCommand:          "自定义语言 (UDL)...",
	tabOverflowPickerCommand:   "切换已打开标签...",
	exportMarkdownHTMLCommand:  "导出 Markdown 为 HTML...",
	unescapeJSONCommand:        "去转义并格式化 JSON",
	repairDirtyJSONCommand:     "修复并格式化非标 JSON",
	splitHorizontallyCommand:   "上下分屏视图",
	logTimelineCommand:         "日志时间轴",
	copyMarkdownSnippetCommand: "复制为 Markdown 代码片段",
	newFromClipboardCommand:    "从剪贴板新建并自动解析",
	textPipelineCommand:        "流式文本管道…",
	addCursorAboveCommand:      "在上方添加光标",
	addCursorBelowCommand:      "在下方添加光标",
	addCursorsLineEndsCommand:  "在所选行尾添加光标",
	"Preserve case":            "保留大小写",
	"Exclude:":                 "排除：",
	"Respect .gitignore":       "遵循 .gitignore",

	// Status bar, popup chrome, and view tooltips.
	"INS":                      "插入",
	"Line endings":             "换行符",
	"Encodings":                "编码",
	"Languages":                "语言",
	"Go to Line":               "跳转到行",
	"Change line endings":      "更改换行符",
	"Change encoding":          "更改编码",
	"Change language":          "更改语言",
	"Dismiss status menu":      "关闭状态栏菜单",
	"Previous choices":         "上一页",
	"More choices":             "更多选项",
	"Previous tabs":            "上一页标签",
	"Next tabs":                "下一页标签",
	"Previous view tabs":       "上一页视图标签",
	"Next view tabs":           "下一页视图标签",
	"Previous tab commands":    "上一页标签命令",
	"Next tab commands":        "下一页标签命令",
	"Previous line operations": "上一页行操作",
	"Next line operations":     "下一页行操作",
	"Previous languages":       "上一页语言",
	"Next languages":           "下一页语言",
	"Activate editor view":     "激活编辑视图",
	"Save changes dialog":      "保存更改对话框",
	"Close menu":               "关闭菜单",
	"← Back":                   "← 返回",
	"Back to parent menu":      "返回上一级菜单",
	"Apply Diff Hunk":          "应用此差异块",
	"Enable Editing":           "启用大文件编辑",

	// Exact status bar notices across editor modules.
	"Input method composition is unavailable for this document; using legacy input": "当前文档暂不支持输入法组合输入，已切换为兼容输入",
	"Save the document before opening it in the default viewer":                     "请先保存文档，再在默认查看器中打开",
	"Opened in default viewer":                                      "已在默认查看器中打开",
	"Save the document before opening its folder":                   "请先保存文档，再打开所在目录",
	"Opened containing folder":                                      "已打开所在目录",
	"Read-only open tab cannot be replaced on disk":                 "只读标签页对应的磁盘文件不可替换",
	"Replacing files...":                                            "正在批量替换文件…",
	"No changes to preview":                                         "没有可预览的更改",
	"Search result document is closed":                              "搜索结果对应的文档已关闭",
	"No open-document replacements needed":                          "已打开文档中没有需要替换的内容",
	"Read-only document in replacement plan":                        "待替换范围中包含只读文档",
	"Function List result changed; select it again":                 "函数列表结果已更新，请重新选择",
	"Select a single text range to hash":                            "请选择单一连续文本区域再计算哈希",
	"Select text to hash":                                           "请先选择要计算哈希的文本",
	"Choose a hash algorithm":                                       "请选择哈希算法",
	"Marks cleared: edit history unavailable":                       "已清除标记（编辑历史不可用）",
	"Large File (Overlay Edit)":                                     "大文件（编辑模式）",
	"File state changed; reload from disk and try again":            "文件状态已变化，请从磁盘重新加载后再试",
	"Close dialogs before recording a macro":                        "录制宏前请先关闭打开的对话框",
	"Clear the multi-selection before recording a macro":            "录制宏前请先退出多选状态",
	"Recording limit reached; previous macro kept":                  "宏录制步数已达上限，已保留上一个宏",
	"Recording canceled after changing document":                    "切换文档后已取消宏录制",
	"No blank changes":                                              "空白字符无变化",
	"Multiple stream selections cannot be sorted":                   "多个流式选区不支持排序",
	"Randomized line order":                                         "已随机打乱行顺序",
	"Sorted lines ignoring case":                                    "已按升序排序（忽略大小写）",
	"Sorted lines descending ignoring case":                         "已按降序排序（忽略大小写）",
	"Window close unavailable":                                      "当前无法关闭窗口",
	"Full screen unavailable":                                       "当前无法切换全屏",
	"Always on Top unavailable":                                     "当前无法切换窗口置顶",
	"Bookmarks cleared":                                             "已清除全部书签",
	"Copy destination is an internal VivaPad data file":             "副本目标路径属于 VivaPad 内部数据文件，无法覆盖",
	"Copy destination is already open in a tab":                     "副本目标文件已在当前标签页中打开",
	"Too many monitored documents":                                  "同时监视的文档数量已达上限",
	"Save the document before monitoring it":                        "监视文件变更前请先保存文档",
	"Monitoring stopped: unsaved changes":                           "已停止监视：存在未保存的修改",
	"Monitoring stopped: file missing or renamed":                   "已停止监视：文件已被移除或重命名",
	"Stop recording before saving a macro":                          "保存宏前请先停止录制",
	"No recorded macro to save":                                     "没有可保存的已录制宏",
	"No macro to run":                                               "没有可运行的宏",
	"Session destination is an internal VivaPad data file":          "会话目标路径属于 VivaPad 内部数据文件，无法覆盖",
	"Session destination is already open in a tab":                  "会话目标文件已在当前标签页中打开",
	"Paste failed: clipboard source contains invalid text":          "粘贴失败：剪贴板内容包含无效文本",
	"Printing unavailable":                                          "当前无法打印",
	"Finish column composition before sorting":                      "排序前请先结束列块输入法组合编辑",
	"Nothing to sort":                                               "没有可排序的内容",
	"Column input could not restore preedit":                        "列块编辑未能恢复输入法预编辑内容",
	"Column input must be a single line":                            "列块输入仅支持单行文本",
	"Save the document before reloading from disk":                  "重新加载前请先保存或确认文档已关联磁盘文件",
	"Cannot rename an internal VivaPad data file":                   "无法重命名 VivaPad 内部数据文件",
	"Rename destination is an internal VivaPad data file":           "目标名称属于 VivaPad 内部数据文件，无法使用",
	"Rename destination is already open in another tab":             "目标文件名已在另一个标签页中打开",
	"Rename failed: enter a valid tab name":                         "重命名失败：请输入有效的标签名称",
	"Rename failed: name is already in use":                         "重命名失败：该名称已被占用",
	"No recently closed file":                                       "没有可恢复的最近关闭文件",
	"Open a file before copying its path":                           "请先保存或打开文件，再复制路径",
	"Finish input method composition before searching":              "搜索前请先完成输入法组合输入",
	"Select a single text range to search":                          "请选择单一连续文本区域再进行搜索",
	"Could not open the search in the browser":                      "无法在浏览器中打开搜索页面",
	"Finish the open dialog first":                                  "请先完成或关闭当前对话框",
	"Styles cleared: edit history unavailable":                      "已清除高亮样式（编辑历史不可用）",
	"Choose one ordinary selection to style":                        "请仅保留一个普通选区再应用高亮样式",
	"Select a token to style":                                       "请先选择要高亮的词元",
	"Save the document before moving it to the Recycle Bin":         "移到回收站前请先保存文档关联文件",
	"Cannot move an internal VivaPad data file to the Recycle Bin":  "无法将 VivaPad 内部数据文件移到回收站",
	"Document closed before it could be moved to the Recycle Bin":   "文档在移到回收站前已被关闭",
	"Move to Recycle Bin failed: confirmation expired, start again": "移到回收站失败：确认已超时，请重试",
	"Opened selected path in file manager":                          "已在文件管理器中打开所选路径",
	"Opened selected file in new instance":                          "已在新窗口中打开所选文件",
	"Shared clone order follows its owning view":                    "同步克隆标签的顺序跟随其所属视图",
	"Function completion limited to 2000 suggestions":               "函数补全已限制为前 2000 项",
	"No path completion in first 2000 entries":                      "前 2000 项中未找到匹配的路径",
	"Path completion limited to first 2000 entries":                 "路径补全已限制为扫描前 2000 项",
	"Path already names a file":                                     "当前路径已指向具体文件",
	"Path suggestion is no longer available":                        "路径补全候选项已失效，请重新触发",
	"No changes":                                                    "无变化",
}

func (state *model) displayLanguageLabel(label string) string {
	if state.chineseUI && (label == "Normal Text" || label == "Normal text file") {
		return "纯文本"
	}
	return label
}

func (state *model) translateExtraPreference(label string) (string, bool) {
	if translated := preferenceChineseExtra[label]; translated != "" {
		return translated, true
	}
	if level, ok := strings.CutPrefix(label, "Fold Level "); ok && level != "" {
		return "折叠第 " + level + " 层", true
	}
	if level, ok := strings.CutPrefix(label, "Unfold Level "); ok && level != "" {
		return "展开第 " + level + " 层", true
	}
	if name, ok := strings.CutPrefix(label, "Close "); ok && name != "" {
		return "关闭 " + name, true
	}
	return "", false
}

func (state *model) translateExtraStatusMessage(message string) (string, bool) {
	if message == "" {
		return "", false
	}
	if translated := preferenceChineseExtra[message]; translated != "" {
		return translated, true
	}

	// Recording macro indicator & canceled reason.
	if rest, ok := strings.CutPrefix(message, "Recording macro ("); ok {
		if n, ok := strings.CutSuffix(rest, " steps)"); ok {
			return "正在录制宏（" + n + " 步）", true
		}
	}
	if action, ok := strings.CutPrefix(message, "Recording canceled: unsupported "); ok {
		return "已取消宏录制：暂不支持录制 " + state.preferenceText(action), true
	}

	// File search, multi-file replace, preview, and open-tab match summaries.
	if base, suffix, ok := strings.Cut(message, "; tab reload failed: "); ok {
		left, _ := state.translateExtraStatusMessage(base)
		if left == "" {
			left = base
		}
		return left + "；重新加载标签失败：" + suffix, true
	}
	if base, rest, ok := strings.Cut(message, "; "); ok {
		if skipped, ok := strings.CutSuffix(rest, " large files skipped; use Find All in Current Document"); ok {
			left, _ := state.translateExtraStatusMessage(base)
			if left == "" {
				left = state.statusMessage(base)
			}
			return left + "；跳过 " + skipped + " 个大文件，请在对应标签使用查找全部", true
		}
	}
	if prefix, ok := strings.CutSuffix(message, "; monitoring stopped"); ok {
		left, _ := state.translateExtraStatusMessage(prefix)
		if left == "" {
			left = state.statusMessage(prefix)
		}
		return left + "；已停止监视", true
	}
	if rest, ok := strings.CutPrefix(message, "Replaced "); ok {
		if matches, files, ok := strings.Cut(rest, " matches in "); ok {
			if filesCount, ok := strings.CutSuffix(files, " files"); ok {
				return fmt.Sprintf("已在 %s 个文件中替换 %s 处", filesCount, matches), true
			}
		}
	}
	if rest, ok := strings.CutPrefix(message, "Preview: "); ok {
		if matches, files, ok := strings.Cut(rest, " matches in "); ok {
			if filesCount, ok := strings.CutSuffix(files, " files"); ok {
				return fmt.Sprintf("预览：将在 %s 个文件中替换 %s 处", filesCount, matches), true
			}
		}
	}
	if matches, rest, ok := strings.Cut(message, " matches in "); ok {
		if searched, rest2, ok := strings.Cut(rest, " files ("); ok {
			if skipped, ok := strings.CutSuffix(rest2, " skipped)"); ok {
				return fmt.Sprintf("在 %s 个文件中找到 %s 条匹配（跳过 %s 个）", searched, matches, skipped), true
			}
		}
	}
	if rest, ok := strings.CutPrefix(message, "Unsaved: "); ok {
		if matches, tabs, ok := strings.Cut(rest, " matches replaced in "); ok {
			if tabCount, ok := strings.CutSuffix(tabs, " open tabs"); ok {
				return fmt.Sprintf("未保存更改：已在 %s 个已打开标签中替换 %s 处", tabCount, matches), true
			}
		}
	}
	if count, ok := strings.CutSuffix(message, " matches remain from a truncated search"); ok {
		return "结果已截断，剩余 " + count + " 条匹配", true
	}
	if count, ok := strings.CutSuffix(message, " matches remain in open documents"); ok {
		return "已打开文档中剩余 " + count + " 条匹配", true
	}

	// Style marks & line cleanup counters.
	if count, ok := strings.CutSuffix(message, " occurrence(s) styled"); ok {
		return "已高亮 " + count + " 处", true
	}
	if count, ok := strings.CutSuffix(message, " duplicate line(s) removed"); ok {
		return "已删除 " + count + " 个重复行", true
	}
	if count, ok := strings.CutSuffix(message, " empty line(s) removed"); ok {
		return "已删除 " + count + " 个空行", true
	}
	if count, ok := strings.CutSuffix(message, " blank line(s) removed"); ok {
		return "已删除 " + count + " 个空白行", true
	}
	if count, ok := strings.CutSuffix(message, " consecutive duplicate line(s) removed"); ok {
		return "已删除 " + count + " 个连续重复行", true
	}
	if count, ok := strings.CutPrefix(message, "Batch close canceled after "); ok {
		if n, ok := strings.CutSuffix(count, " tab(s)"); ok {
			return "已取消批量关闭（此前已关闭 " + n + " 个标签页）", true
		}
	}

	// Go-to-line prompts & large-file indexing.
	if limit, ok := strings.CutPrefix(message, "Enter a line from 1 to "); ok {
		return "请输入 1 到 " + limit + " 之间的行号", true
	}
	if line, ok := strings.CutPrefix(message, "Indexing to line "); ok {
		line = strings.TrimSuffix(line, "...")
		return "正在索引至第 " + line + " 行…", true
	}

	// External folder / viewer / recycle bin / session / run / rename / completion templates.
	if label, ok := strings.CutSuffix(message, " is unavailable on this platform"); ok {
		return state.preferenceText(label) + "在当前平台不可用", true
	}
	if rest, ok := strings.CutPrefix(message, "Opened "); ok {
		if label, ok := strings.CutSuffix(rest, " in containing folder"); ok {
			return "已在" + state.preferenceText(label) + "中定位文件", true
		}
	}
	if rest, ok := strings.CutPrefix(message, "Loaded "); ok {
		if files, folders, ok := strings.Cut(rest, " session file(s), "); ok {
			if folderCount, ok := strings.CutSuffix(folders, " folder(s)"); ok {
				return fmt.Sprintf("已加载会话：%s 个文件，%s 个文件夹", files, folderCount), true
			}
		}
	}
	if recentErr, closedErr, ok := strings.Cut(message, "; closed history: "); ok {
		left, _ := state.translateExtraStatusMessage(recentErr)
		if left == "" {
			left = recentErr
		}
		return left + "；已关闭记录：" + closedErr, true
	}
	if detail, ok := strings.CutPrefix(message, "Reload failed: "); ok {
		return "重新加载失败：" + detail, true
	}
	if name, ok := strings.CutPrefix(message, "Monitoring stopped for "); ok {
		return "已停止监视 " + name, true
	}
	if name, ok := strings.CutPrefix(message, "Monitoring "); ok {
		if detail, ok := strings.CutPrefix(name, "stopped: "); ok {
			return "已停止监视：" + detail, true
		}
		if detail, ok := strings.CutPrefix(name, "unavailable: "); ok {
			return "文件监视不可用：" + detail, true
		}
		if detail, ok := strings.CutPrefix(name, "read failed: "); ok {
			return "监视读取失败：" + detail, true
		}
		return "正在监视 " + name, true
	}
	if name, ok := strings.CutPrefix(message, "Save changes before monitoring "); ok {
		return "监视 " + name + " 前请先保存修改", true
	}
	if name, ok := strings.CutSuffix(message, " copied"); ok {
		return "已复制 " + name + " 哈希值", true
	}

	// Prefix table covering all remaining `<Prefix><detail/path>` notices.
	prefixTable := []struct {
		prefix string
		zh     string
	}{
		{"Function parameters: ", "函数参数提示："},
		{"Change history view: ", "修改历史视图："},
		{"Copy failed: ", "复制失败："},
		{"Cut failed: ", "剪切失败："},
		{"Paste failed: ", "粘贴失败："},
		{"File watch: ", "文件监视："},
		{"Default viewer: ", "默认查看器："},
		{"Containing folder: ", "打开所在目录失败："},
		{"Folder unavailable: ", "文件夹不可用："},
		{"Folder updates unavailable: ", "文件夹监听不可用："},
		{"Cannot open recent ", "无法打开最近文件 "},
		{"Cannot open ", "无法打开 "},
		{"Cannot restore ", "无法恢复 "},
		{"Fold state skipped for changed file: ", "文件内容已变更，跳过折叠状态恢复："},
		{"Fold state skipped: ", "跳过折叠状态恢复："},
		{"Hash copy failed: ", "复制哈希失败："},
		{"Large file read failed: ", "读取大文件失败："},
		{"Macro not saved: ", "宏未保存："},
		{"Macro not cleared: ", "宏未清除："},
		{"Window sort failed: ", "标签排序失败："},
		{"Multi-selection edit failed: ", "多选编辑失败："},
		{"Multi-selection paste failed: ", "多选粘贴失败："},
		{"File attribute change failed: ", "文件属性修改失败："},
		{"Full screen unavailable: ", "全屏不可用："},
		{"Always on Top unavailable: ", "窗口置顶不可用："},
		{"User languages not restored: ", "未恢复自定义语言："},
		{"Projects not restored: ", "未恢复工作区项目："},
		{"Closed files unavailable: ", "最近关闭记录不可用："},
		{"Recent files unavailable: ", "最近文件记录不可用："},
		{"Macro unavailable: ", "宏数据不可用："},
		{"Named macros unavailable: ", "已命名宏不可用："},
		{"Run commands unavailable: ", "运行命令记录不可用："},
		{"Shortcuts not restored: ", "未恢复快捷键配置："},
		{"Settings not restored: ", "未恢复偏好设置："},
		{"Session not restored: ", "未恢复会话："},
		{"Session file unavailable: ", "会话文件不可用："},
		{"Session not loaded: ", "加载会话失败："},
		{"Session not saved: ", "会话未保存："},
		{"Session not cleared: ", "会话未清除："},
		{"Session drafts not cleared: ", "未保存草稿未清除："},
		{"Session drafts backup failed: ", "未保存草稿备份失败："},
		{"Session drafts not saved: ", "未保存草稿未保存："},
		{"Session drafts not restored: ", "未恢复未保存草稿："},
		{"Recovery unavailable: ", "崩溃恢复不可用："},
		{"Recovery not cleared: ", "恢复记录未清除："},
		{"Recovery failed: ", "恢复失败："},
		{"Saved macro ", "已保存宏 "},
		{"Saved session ", "已保存会话 "},
		{"Saved Run command ", "已保存运行命令 "},
		{"New window: ", "新建窗口失败："},
		{"Printing unavailable: ", "无法打印："},
		{"Printing failed: ", "打印失败："},
		{"Print settings not saved: ", "打印设置未保存："},
		{"Projects not saved: ", "工作区项目未保存："},
		{"Recent files not saved: ", "最近文件记录未保存："},
		{"Recent files not cleared: ", "最近文件记录未清空："},
		{"Closed-file history not saved: ", "最近关闭记录未保存："},
		{"Closed-file history not updated: ", "最近关闭记录未更新："},
		{"Closed-file history not cleared: ", "最近关闭记录未清空："},
		{"Redact failed: ", "脱敏失败："},
		{"Rename failed: ", "重命名失败："},
		{"Renamed tab to ", "已重命名标签为 "},
		{"Renamed to ", "已重命名为 "},
		{"Restored file, but closed-file history was not saved: ", "已恢复文件，但最近关闭记录未保存："},
		{"Restored ", "已恢复 "},
		{"Launched ", "已启动 "},
		{"Run failed: ", "运行失败："},
		{"Open selected path: ", "打开所选路径："},
		{"Move to Recycle Bin failed: ", "移到回收站失败："},
		{"Move to Recycle Bin: ", "移到回收站："},
		{"Moved to Recycle Bin ", "已移到回收站 "},
		{"File moved to the Recycle Bin, but the tab could not close: ", "文件已移到回收站，但标签页未能关闭："},
		{"File moved, but recent history was not saved: ", "文件已移到回收站，但最近文件记录未保存："},
		{"File moved, but closed history was not saved: ", "文件已移到回收站，但最近关闭记录未保存："},
		{"Monitoring stopped for ", "已停止监视 "},
		{"Monitoring stopped: ", "已停止监视："},
		{"Monitoring updated ", "已同步最新内容："},
		{"Monitoring unavailable: ", "无法开启监视："},
		{"Monitoring read failed: ", "监视读取失败："},
		{"Monitoring ", "正在实时监视 "},
		{"Save changes before monitoring ", "开启监视前请先保存修改："},
		{"Function completion: ", "函数补全："},
		{"Path completion: ", "路径补全："},
		{"Completed ", "已补全 "},
		{"Opened ", "已打开 "},
	}
	for _, entry := range prefixTable {
		if rest, ok := strings.CutPrefix(message, entry.prefix); ok {
			return entry.zh + rest, true
		}
	}
	return "", false
}
