package main

import (
	"fmt"
	"strings"

	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/workbench"
)

// Stable canonical workbench command IDs, decoupled from localized menu display strings.
const (
	cmdIDHelpFeedback          = "help.feedback"
	cmdIDHelpOnboarding        = "help.onboarding"
	cmdIDThemeImportVSCode     = "theme.import_vscode"
	cmdIDThemeNordicMist       = "theme.nordic_mist"
	cmdIDThemeSolarizedAtelier = "theme.solarized_atelier"
	cmdIDThemeTokyoTwilight    = "theme.tokyo_twilight"
	cmdIDThemeCatppuccinSlate  = "theme.catppuccin_slate"
	cmdIDKeymapNotepadPP       = "keymap.notepadpp"
	cmdIDKeymapVSCode          = "keymap.vscode"
	cmdIDKeymapSublime         = "keymap.sublime"
	cmdIDKeymapJetBrains       = "keymap.jetbrains"
	cmdIDLogMerge              = "log.merge"
	cmdIDLogRuleSetImport      = "log.ruleset.import"
	cmdIDLogRuleSetExport      = "log.ruleset.export"
	cmdIDCSVStats              = "csv.stats"
	cmdIDNDJSONTable           = "data.ndjson_table"
	cmdIDEcosystemSharePack    = "ecosystem.share_pack"
	cmdIDEcosystemInstallLang  = "ecosystem.install_lang_pack"
)

// documentDecorationKey returns the stable workbench registry key for a
// document's extension decorations. Pointer identity survives Save As, rename,
// and duplicate untitled names, and is cleared when the document is released.
func documentDecorationKey(doc *document.Document) string {
	if doc == nil {
		return ""
	}
	return fmt.Sprintf("doc:%p", doc)
}

type modelCommandContext struct {
	state *model
}

func (state *model) newCommandContext() modelCommandContext {
	return modelCommandContext{state: state}
}

func (c modelCommandContext) ActiveDocument() workbench.DocumentState {
	if c.state == nil || c.state.space == nil {
		return workbench.DocumentState{}
	}
	doc := c.state.space.Current()
	if doc == nil {
		return workbench.DocumentState{}
	}
	return workbench.DocumentState{
		HasDocument:    true,
		Name:           doc.Name,
		Path:           doc.Path,
		Language:       c.state.languageFor(doc),
		ReadOnly:       c.state.isReadOnly(doc),
		LargeFile:      doc.LargeFile() != nil,
		OverlayEditing: doc.OverlayEditing(),
		OverlaySaving:  doc.OverlaySaving(),
		Lightweight:    doc.Lightweight(),
		Dirty:          doc.Dirty(),
	}
}

func (c modelCommandContext) ActiveText() string {
	if c.state == nil || c.state.space == nil {
		return ""
	}
	doc := c.state.space.Current()
	if doc == nil || doc.LargeFile() != nil {
		return ""
	}
	return c.state.cachedDocText(doc)
}

func (c modelCommandContext) ActiveSelection() string {
	if c.state == nil || c.state.space == nil {
		return ""
	}
	doc := c.state.space.Current()
	if doc == nil || doc.LargeFile() != nil {
		return ""
	}
	sel := doc.Editor.Selection()
	if sel.Start == sel.End {
		return ""
	}
	raw := c.state.cachedDocText(doc)
	s, e := doc.Editor.ByteOffset(sel.Start), doc.Editor.ByteOffset(sel.End)
	if s < 0 || e > len(raw) || s >= e {
		return ""
	}
	return raw[s:e]
}

func (c modelCommandContext) ActiveLanguage() string {
	if c.state == nil || c.state.space == nil {
		return ""
	}
	return c.state.languageFor(c.state.space.Current())
}

func (c modelCommandContext) ActiveFilePath() string {
	if c.state == nil || c.state.space == nil {
		return ""
	}
	if doc := c.state.space.Current(); doc != nil {
		return doc.Path
	}
	return ""
}

func (c modelCommandContext) IsReadOnly() bool {
	if c.state == nil || c.state.space == nil {
		return false
	}
	return c.state.isReadOnly(c.state.space.Current())
}

func (c modelCommandContext) IsLargeFile() bool {
	if c.state == nil || c.state.space == nil {
		return false
	}
	doc := c.state.space.Current()
	return doc != nil && doc.LargeFile() != nil
}

func (c modelCommandContext) ReplaceActiveText(next string) error {
	if c.state == nil || c.state.space == nil {
		return fmt.Errorf("no active document")
	}
	doc := c.state.space.Current()
	if doc == nil {
		return fmt.Errorf("no active document")
	}
	if c.IsLargeFile() {
		return fmt.Errorf("cannot replace whole text on large paged document")
	}
	if c.IsReadOnly() {
		return fmt.Errorf("document is read-only")
	}
	doc.Editor.SetSelection(text.Range{Start: 0, End: doc.Editor.RuneCount()})
	doc.Editor.Insert(next)
	c.state.snapshotRecovery()
	c.Invalidate()
	return nil
}

func (c modelCommandContext) OpenScratchTab(title, content, language string) {
	c.state.openNamedScratchTab(title, content, language)
}

func (c modelCommandContext) ShowToast(msg string)  { c.state.showToast(msg) }
func (c modelCommandContext) ShowNotice(msg string) { c.state.notice = msg }
func (c modelCommandContext) Invalidate()           { c.state.invalidator.Invalidate() }

func (c modelCommandContext) ExecuteCommand(id string) bool {
	key := strings.TrimSpace(id)
	if key == "" || c.state == nil {
		return false
	}
	prevCount := c.state.workbenchHost.dispatchCount
	c.state.command(key)
	if c.state.workbenchHost.dispatchCount > prevCount {
		return c.state.workbenchHost.lastGateStatus.Allowed()
	}
	return true
}

func (state *model) openNamedScratchTab(title, content, language string) {
	doc := state.space.NewDocument()
	if title != "" {
		doc.Name = title
	}
	if content != "" {
		doc.Editor.Insert(content)
		doc.Editor.SetSelection(text.Range{Start: 0, End: 0})
	}
	if language != "" {
		state.languages[doc] = language
		state.configureCode(doc)
	}
	state.paneDocs[state.activePane] = doc
	state.resetPaneOwnership()
	state.invalidator.Invalidate()
}

func (state *model) recordWorkbenchDispatch(id string, status workbench.GateStatus, docState workbench.DocumentState) {
	state.workbenchHost.lastDispatchedID = id
	state.workbenchHost.lastGateStatus = status
	state.workbenchHost.lastDocState = docState
	state.workbenchHost.dispatchCount++
}

func (state *model) executeWorkbenchCommand(key string) workbench.GateStatus {
	reg := state.ensureWorkbench()
	ctx := state.newCommandContext()
	docState := ctx.ActiveDocument()
	resolvedID := key
	if id, ok := reg.ResolveID(key); ok {
		resolvedID = id
	}
	status := reg.ExecuteResult(key, ctx)
	state.recordWorkbenchDispatch(resolvedID, status, docState)
	switch status {
	case workbench.GateLargeFileUnsupported:
		ctx.ShowNotice(document.ErrLargeFileReadOnly.Error())
		ctx.Invalidate()
	case workbench.GateReadOnly:
		ctx.ShowNotice("Read-only document")
		ctx.Invalidate()
	}
	return status
}

// coreCommandSpecs defines declarative behavioral metadata for built-in core
// commands so model_commands.go can query SupportsLargeFile, RequiresWritable,
// MutatesText, CancelsIME, RestoresFocus, and MacroSafe via workbench.Registry.
func coreCommandSpecs() []workbench.CommandSpec {
	return []workbench.CommandSpec{
		// Large-file blocked document/attribute commands (previously hardcoded in model_commands.go).
		{ID: "doc.rename", Label: "Rename...", Category: "File", Source: "core", Flags: workbench.CancelsIME},
		{ID: "doc.readonly.toggle", Label: "Read-Only on Current Document", Category: "Edit", Source: "core", Flags: workbench.CancelsIME | workbench.RestoresFocus},
		{
			ID:       "doc.readonly.file_attr",
			Label:    "Toggle File Read-Only Attribute",
			Aliases:  []string{"Read-Only Attribute in Windows", "File Read-Only Attribute"},
			Category: "File",
			Source:   "core",
			Flags:    workbench.CancelsIME,
		},

		// IME-preserving commands (intentionally omit workbench.CancelsIME).
		{ID: "search.replace_all_open", Label: "Replace All in Open Documents", Category: "Search", Source: "core", Flags: workbench.SupportsLargeFile},
		{ID: "search.next_result", Label: "Next Search Result", Category: "Search", Source: "core", Flags: workbench.SupportsLargeFile},
		{ID: "search.prev_result", Label: "Previous Search Result", Category: "Search", Source: "core", Flags: workbench.SupportsLargeFile},
		{ID: "edit.autocomplete.menu", Label: "Auto-Completion", Category: "Edit", Source: "core", Flags: workbench.SupportsLargeFile},
		{ID: "edit.complete.word", Label: "Word Completion", Category: "Edit", Source: "core", Flags: workbench.MutatesText | workbench.RequiresWritable},
		{ID: "edit.complete.path", Label: "Path Completion", Category: "Edit", Source: "core", Flags: workbench.MutatesText | workbench.RequiresWritable},
		{ID: "edit.complete.function", Label: functionCompletionCommand, Category: "Edit", Source: "core", Flags: workbench.MutatesText | workbench.RequiresWritable},
		{ID: "edit.calltip.show", Label: parameterHintCommand, Category: "Edit", Source: "core", Flags: workbench.SupportsLargeFile | workbench.MacroSafe | workbench.RestoresFocus},
		{ID: "edit.calltip.prev", Label: previousHintCommand, Category: "Edit", Source: "core", Flags: workbench.SupportsLargeFile | workbench.MacroSafe | workbench.RestoresFocus},
		{ID: "edit.calltip.next", Label: nextHintCommand, Category: "Edit", Source: "core", Flags: workbench.SupportsLargeFile | workbench.MacroSafe | workbench.RestoresFocus},
		{ID: "edit.paste_special.menu", Label: pasteSpecialCommand, Category: "Edit", Source: "core", Flags: workbench.SupportsLargeFile | workbench.MacroSafe},
		{ID: "edit.paste_html", Label: pasteHTMLCommand, Category: "Edit", Source: "core", Flags: workbench.MutatesText | workbench.RequiresWritable | workbench.MacroSafe},
		{ID: "edit.paste_rtf", Label: pasteRTFCommand, Category: "Edit", Source: "core", Flags: workbench.MutatesText | workbench.RequiresWritable | workbench.MacroSafe},
		{ID: "search.web", Label: webSearchCommand, Category: "Search", Source: "core", Flags: workbench.SupportsLargeFile | workbench.RestoresFocus},
		{ID: "help.column_mode", Label: columnModeHelpCommand, Category: "Help", Source: "core", Flags: workbench.SupportsLargeFile | workbench.MacroSafe},

		// Core clipboard & large-file-capable input commands.
		{ID: "edit.undo", Label: "Undo", Category: "Edit", Source: "core", Flags: workbench.MutatesText | workbench.RequiresWritable | workbench.CancelsIME | workbench.RestoresFocus | workbench.SupportsLargeFile},
		{ID: "edit.redo", Label: "Redo", Category: "Edit", Source: "core", Flags: workbench.MutatesText | workbench.RequiresWritable | workbench.CancelsIME | workbench.RestoresFocus | workbench.SupportsLargeFile},
		{ID: "edit.undo_large_burst", Label: undoLargeBurstCommand, Category: "Edit", Source: "core", Flags: workbench.MutatesText | workbench.RequiresWritable | workbench.CancelsIME | workbench.SupportsLargeFile},
		{ID: "edit.cut", Label: "Cut", Category: "Edit", Source: "core", Flags: workbench.MutatesText | workbench.RequiresWritable | workbench.CancelsIME | workbench.RestoresFocus | workbench.SupportsLargeFile | workbench.MacroSafe},
		{ID: "edit.copy", Label: "Copy", Category: "Edit", Source: "core", Flags: workbench.CancelsIME | workbench.RestoresFocus | workbench.SupportsLargeFile | workbench.MacroSafe},
		{ID: "edit.paste", Label: "Paste", Category: "Edit", Source: "core", Flags: workbench.MutatesText | workbench.RequiresWritable | workbench.CancelsIME | workbench.RestoresFocus | workbench.SupportsLargeFile | workbench.MacroSafe},
		{ID: "edit.delete", Label: "Delete", Category: "Edit", Source: "core", Flags: workbench.MutatesText | workbench.RequiresWritable | workbench.CancelsIME | workbench.RestoresFocus | workbench.SupportsLargeFile | workbench.MacroSafe},
		{ID: "edit.select_all", Label: "Select All", Category: "Edit", Source: "core", Flags: workbench.CancelsIME | workbench.RestoresFocus | workbench.SupportsLargeFile | workbench.MacroSafe},

		// Core mutating edit/format commands (blocked on LargeFile & read-only).
		{ID: "edit.format_document", Label: formatDocumentCommand, Category: "Edit", Source: "core", Flags: workbench.MutatesText | workbench.RequiresWritable | workbench.CancelsIME | workbench.RestoresFocus},
		{ID: "edit.column_editor", Label: "Column Editor...", Category: "Edit", Source: "core", Flags: workbench.MutatesText | workbench.RequiresWritable | workbench.CancelsIME},
		{ID: "edit.duplicate_line", Label: "Duplicate Line", Category: "Edit", Source: "core", Flags: workbench.MutatesText | workbench.RequiresWritable | workbench.CancelsIME | workbench.RestoresFocus | workbench.MacroSafe},
		{ID: "edit.delete_line", Label: "Delete Line", Category: "Edit", Source: "core", Flags: workbench.MutatesText | workbench.RequiresWritable | workbench.CancelsIME | workbench.RestoresFocus | workbench.MacroSafe},
		{ID: "edit.indent_lines", Label: "Indent Lines", Category: "Edit", Source: "core", Flags: workbench.MutatesText | workbench.RequiresWritable | workbench.CancelsIME | workbench.RestoresFocus | workbench.MacroSafe},
		{ID: "edit.unindent_lines", Label: "Unindent Lines", Category: "Edit", Source: "core", Flags: workbench.MutatesText | workbench.RequiresWritable | workbench.CancelsIME | workbench.RestoresFocus | workbench.MacroSafe},
		{ID: "edit.toggle_comment", Label: "Toggle Single Line Comment", Category: "Edit", Source: "core", Flags: workbench.MutatesText | workbench.RequiresWritable | workbench.CancelsIME | workbench.RestoresFocus | workbench.MacroSafe},

		// Core file & change-history commands.
		{ID: "file.new", Label: "New", Category: "File", Source: "core", Flags: workbench.CancelsIME | workbench.SupportsLargeFile},
		{ID: "file.open", Label: "Open...", Category: "File", Source: "core", Flags: workbench.CancelsIME | workbench.SupportsLargeFile},
		{ID: "file.save", Label: "Save", Category: "File", Source: "core", Flags: workbench.CancelsIME | workbench.SupportsLargeFile},
		{ID: "file.save_as", Label: "Save As...", Category: "File", Source: "core", Flags: workbench.CancelsIME | workbench.SupportsLargeFile},
		{ID: "file.save_all", Label: "Save All", Category: "File", Source: "core", Flags: workbench.CancelsIME | workbench.SupportsLargeFile | workbench.RestoresFocus},
		{ID: "file.close", Label: "Close", Category: "File", Source: "core", Flags: workbench.CancelsIME | workbench.SupportsLargeFile},
		{ID: "file.reload", Label: "Reload from Disk", Category: "File", Source: "core", Flags: workbench.CancelsIME | workbench.SupportsLargeFile},
		{ID: "history.clear", Label: "Clear Change History", Category: "Search", Source: "core", Flags: workbench.CancelsIME | workbench.RestoresFocus | workbench.SupportsLargeFile},
		{ID: "history.next", Label: "Next Change", Category: "Search", Source: "core", Flags: workbench.CancelsIME | workbench.RestoresFocus | workbench.SupportsLargeFile},
		{ID: "history.prev", Label: "Previous Change", Category: "Search", Source: "core", Flags: workbench.CancelsIME | workbench.RestoresFocus | workbench.SupportsLargeFile},
	}
}

func (state *model) ensureWorkbench() *workbench.Registry {
	if state.wb != nil {
		return state.wb
	}
	reg := workbench.NewRegistry()
	for _, spec := range coreCommandSpecs() {
		_ = reg.RegisterSpec(spec)
	}

	const (
		dialogFlags  = workbench.CancelsIME | workbench.SupportsLargeFile
		instantFlags = workbench.CancelsIME | workbench.SupportsLargeFile | workbench.RestoresFocus
	)
	hasActiveDoc := func(ctx workbench.CommandContext) bool {
		return ctx == nil || ctx.ActiveDocument().HasDocument
	}
	registerFeature := func(spec workbench.CommandSpec, enabled func(workbench.CommandContext) bool, run func(workbench.CommandContext)) {
		_ = reg.RegisterCommand(workbench.Command{
			ID:       spec.ID,
			Label:    spec.Label,
			Aliases:  spec.Aliases,
			TitleEN:  spec.TitleEN,
			TitleZH:  spec.TitleZH,
			Category: spec.Category,
			Source:   spec.Source,
			Flags:    spec.Flags,
			Enabled:  enabled,
			Run:      run,
		})
	}
	registerThemePreset := func(id, label, en, zh, themeName string) {
		registerFeature(workbench.CommandSpec{
			ID: id, Label: label, TitleEN: en, TitleZH: zh,
			Category: "Theme", Source: "feature:themes", Flags: instantFlags,
		}, nil, func(ctx workbench.CommandContext) {
			if !state.applyPortableThemeByName(themeName) {
				ctx.ShowNotice(state.tr("Theme unavailable: ", "主题不可用：") + themeName)
			}
			ctx.Invalidate()
		})
	}
	registerKeymapPreset := func(id, label, en, zh, presetID string) {
		registerFeature(workbench.CommandSpec{
			ID: id, Label: label, TitleEN: en, TitleZH: zh,
			Category: "Shortcuts", Source: "feature:shortcuts", Flags: instantFlags,
		}, nil, func(ctx workbench.CommandContext) {
			if state.shortcuts == nil {
				ctx.ShowNotice(state.tr("Shortcuts registry unavailable", "快捷键注册表不可用"))
				ctx.Invalidate()
				return
			}
			state.applyKeymapPresetByID(presetID)
			ctx.Invalidate()
		})
	}

	registerFeature(workbench.CommandSpec{
		ID: cmdIDHelpFeedback, Label: feedbackHelpCommand,
		TitleEN: "Send Feedback & Copy Diagnostics", TitleZH: "反馈问题与复制诊断信息",
		Category: "Help", Source: "feature:feedback", Flags: dialogFlags,
	}, nil, func(ctx workbench.CommandContext) {
		state.openFeedbackDialog()
		ctx.Invalidate()
	})
	registerFeature(workbench.CommandSpec{
		ID: cmdIDHelpOnboarding, Label: onboardingCommand,
		TitleEN: "Quick Setup Guide", TitleZH: "30 秒快速上手引导",
		Category: "Help", Source: "feature:onboarding", Flags: dialogFlags,
	}, nil, func(ctx workbench.CommandContext) {
		state.openOnboardingDialog()
		ctx.Invalidate()
	})
	registerFeature(workbench.CommandSpec{
		ID: cmdIDThemeImportVSCode, Label: importVSCodeThemeCommand,
		TitleEN: "Import VS Code Theme...", TitleZH: "导入 VS Code 主题…",
		Category: "Theme", Source: "feature:themes", Flags: dialogFlags,
	}, nil, func(ctx workbench.CommandContext) {
		state.requestImportVSCodeTheme()
		ctx.Invalidate()
	})

	registerThemePreset(cmdIDThemeNordicMist, nordicMistThemeCommand, "Theme: Nordic Mist", "主题：Nordic Mist（北欧浅灰）", "Nordic Mist")
	registerThemePreset(cmdIDThemeSolarizedAtelier, solarizedThemeCommand, "Theme: Solarized Atelier", "主题：Solarized Atelier（暖纸护眼）", "Solarized Atelier")
	registerThemePreset(cmdIDThemeTokyoTwilight, tokyoTwilightCommand, "Theme: Tokyo Twilight", "主题：Tokyo Twilight（东京暮蓝）", "Tokyo Twilight")
	registerThemePreset(cmdIDThemeCatppuccinSlate, catppuccinSlateCommand, "Theme: Catppuccin Slate", "主题：Catppuccin Slate（柔紫暗色）", "Catppuccin Slate")

	registerKeymapPreset(cmdIDKeymapNotepadPP, "Keymap: Notepad++", "Keymap Preset: Notepad++", "键位预设：Notepad++", "notepad++")
	registerKeymapPreset(cmdIDKeymapVSCode, "Keymap: VS Code", "Keymap Preset: VS Code", "键位预设：VS Code", "vscode")
	registerKeymapPreset(cmdIDKeymapSublime, "Keymap: Sublime Text", "Keymap Preset: Sublime Text", "键位预设：Sublime Text", "sublime")
	registerKeymapPreset(cmdIDKeymapJetBrains, "Keymap: JetBrains", "Keymap Preset: JetBrains", "键位预设：JetBrains", "jetbrains")

	registerFeature(workbench.CommandSpec{
		ID: cmdIDLogMerge, Label: mergeLogsCommand,
		TitleEN: "Merge Logs by Time...", TitleZH: "按时间戳合并多份日志…",
		Category: "Log Workbench", Source: "feature:logmerge", Flags: dialogFlags,
	}, nil, func(ctx workbench.CommandContext) {
		state.openLogMergeDialog()
		ctx.Invalidate()
	})
	registerFeature(workbench.CommandSpec{
		ID: cmdIDLogRuleSetImport, Label: importLogRuleSetCommand,
		TitleEN: "Import Log Filter Rule Set...", TitleZH: "导入日志过滤规则集…",
		Category: "Log Workbench", Source: "feature:logfilter", Flags: dialogFlags,
	}, nil, func(ctx workbench.CommandContext) {
		state.requestImportLogRuleSet()
		ctx.Invalidate()
	})
	registerFeature(workbench.CommandSpec{
		ID: cmdIDLogRuleSetExport, Label: exportLogRuleSetCommand,
		TitleEN: "Export Log Filter Rule Set...", TitleZH: "导出日志过滤规则集…",
		Category: "Log Workbench", Source: "feature:logfilter", Flags: dialogFlags,
	}, nil, func(ctx workbench.CommandContext) {
		state.requestExportLogRuleSet()
		ctx.Invalidate()
	})
	registerFeature(workbench.CommandSpec{
		ID: cmdIDCSVStats, Label: csvStreamStatsCommand,
		TitleEN: "CSV Column Stats (Streaming HLL)", TitleZH: "CSV 流式列统计（HyperLogLog）",
		Category: "Structured Data", Source: "feature:csvtable", Flags: dialogFlags,
	}, hasActiveDoc, func(ctx workbench.CommandContext) {
		if !ctx.ActiveDocument().HasDocument {
			ctx.ShowNotice(state.tr("No active document for CSV stats", "当前无活动文档，无法统计 CSV"))
			ctx.Invalidate()
			return
		}
		state.runCSVStreamStats()
		ctx.Invalidate()
	})
	registerFeature(workbench.CommandSpec{
		ID: cmdIDNDJSONTable, Label: ndjsonTableCommand,
		TitleEN: "NDJSON / JSON Lines Table View", TitleZH: "NDJSON / JSON Lines 表格视图",
		Category: "Structured Data", Source: "feature:csvtable", Flags: dialogFlags,
	}, hasActiveDoc, func(ctx workbench.CommandContext) {
		if !ctx.ActiveDocument().HasDocument {
			ctx.ShowNotice(state.tr("No active document for table view", "当前无活动文档，无法打开表格视图"))
			ctx.Invalidate()
			return
		}
		state.toggleCSVTable()
		ctx.Invalidate()
	})
	registerFeature(workbench.CommandSpec{
		ID: cmdIDEcosystemSharePack, Label: sharePackCommand,
		TitleEN: "Share Pack & Config Sync...", TitleZH: "分享包与无服务配置同步…",
		Category: "Ecosystem", Source: "feature:sharepack", Flags: dialogFlags,
	}, nil, func(ctx workbench.CommandContext) {
		state.openSharePackDialog()
		ctx.Invalidate()
	})
	registerFeature(workbench.CommandSpec{
		ID: cmdIDEcosystemInstallLang, Label: installLangPackCommand,
		TitleEN: "Install Language Pack (.xml)...", TitleZH: "安装 Chroma XML 语言包…",
		Category: "Ecosystem", Source: "feature:langpack", Flags: dialogFlags,
	}, nil, func(ctx workbench.CommandContext) {
		if state.langPacksDir() == "" {
			ctx.ShowNotice(state.tr("Language packs folder unavailable", "语言包目录不可用"))
			ctx.Invalidate()
			return
		}
		state.requestInstallLanguagePack()
		ctx.Invalidate()
	})

	state.wb = reg
	return reg
}

// Resume the active quick note, otherwise reuse an empty scratch tab or open one.
func (state *model) activateScratchpadFromHotkey() {
	if state.isQuickNote(state.space.Current()) {
		state.requestEditorCommandFocus()
		state.invalidator.Invalidate()
		return
	}
	for i, doc := range state.space.Documents {
		if doc.Path == "" && doc.LargeFile() == nil && doc.Editor.RuneCount() == 0 {
			state.space.Select(i)
			state.paneDocs[state.activePane] = doc
			state.requestEditorCommandFocus()
			state.invalidator.Invalidate()
			return
		}
	}
	state.command("New")
	state.requestEditorCommandFocus()
	state.invalidator.Invalidate()
}
