package main

import (
	"cmp"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/shortcuts"
)

const shortcutMapperCommand = "Shortcut Mapper..."

var (
	mapperSearchID       = tree.ID(page, "shortcut-search")
	mapperCaptureID      = tree.ID(page, "shortcut-capture")
	mapperClearID        = tree.ID(page, "shortcut-clear")
	mapperResetID        = tree.ID(page, "shortcut-reset")
	mapperResetAll       = tree.ID(page, "shortcut-reset-all")
	mapperApplyID        = tree.ID(page, "shortcut-apply")
	mapperReplaceID      = tree.ID(page, "shortcut-replace-conflict")
	mapperCloseID        = tree.ID(page, "shortcut-close")
	mapperHeaderCloseID  = tree.ID(page, "shortcut-header-close")
	mapperPrevID         = tree.ID(page, "shortcut-previous")
	mapperNextID         = tree.ID(page, "shortcut-next")
	mapperPanelID        = tree.ID(page, "shortcut-list")
	mapperDialogID       = tree.ID(page, "shortcut-dialog")
	mapperRows           = tree.Sub(page, tree.Name("shortcut-rows"))
	mapperCategories     = tree.Sub(page, tree.Name("shortcut-categories"))
	prefMapperSearchID   = tree.ID(page, "pref-shortcut-search")
	prefMapperCaptureID  = tree.ID(page, "pref-shortcut-capture")
	prefMapperClearID    = tree.ID(page, "pref-shortcut-clear")
	prefMapperResetID    = tree.ID(page, "pref-shortcut-reset")
	prefMapperResetAll   = tree.ID(page, "pref-shortcut-reset-all")
	prefMapperApplyID    = tree.ID(page, "pref-shortcut-apply")
	prefMapperReplaceID  = tree.ID(page, "pref-shortcut-replace-conflict")
	prefMapperPanelID    = tree.ID(page, "pref-shortcut-list")
	prefMapperPrevID     = tree.ID(page, "pref-shortcut-previous")
	prefMapperNextID     = tree.ID(page, "pref-shortcut-next")
	prefMapperRows       = tree.Sub(page, tree.Name("pref-shortcut-rows"))
	prefMapperCategories = tree.Sub(page, tree.Name("pref-shortcut-categories"))
)

type shortcutCategoryFilter struct {
	key string
	en  string
	zh  string
}

var shortcutCategoryFilters = [...]shortcutCategoryFilter{
	{"", "All", "全部"},
	{"File", "File", "文件"},
	{"Edit", "Edit", "编辑"},
	{"Selection", "Selection", "选择"},
	{"Search", "Search", "搜索"},
	{"View", "View", "视图"},
	{"Navigate", "Navigate", "导航"},
	{"Tools", "Tools", "工具"},
}

type shortcutMapper struct {
	search              *text.Editor
	catalog, rows       []shortcuts.Command
	filter, selected    string
	category, activeCat string
	message, warning    string
	conflictID          string
	draft               shortcuts.Chord
	pending, capturing  bool
	failed, focusSearch bool
	offset, visible     int
}

func (state *model) shortcutCatalog() []shortcuts.Command {
	catalog := slices.DeleteFunc(shortcuts.Defaults(), func(cmd shortcuts.Command) bool {
		_, isBridge := submenuBridgeTargets[cmd.ID]
		return isBridge
	})
	seen := make(map[string]bool)
	for _, command := range catalog {
		seen[command.ID] = true
	}
	add := func(id, name string) {
		if id == "" || seen[id] {
			return
		}
		if _, isBridge := submenuBridgeTargets[id]; isBridge {
			return
		}
		catalog = append(catalog, shortcuts.Command{ID: id, Name: name})
		seen[id] = true
	}
	for _, menu := range menuCommands {
		for _, command := range menu {
			add(command, command)
		}
	}
	for _, commands := range [][]string{
		productivityCommands(structuredToolsMenu), productivityCommands(encodingToolsMenu), compareCommands,
		lineCommands[:], caseCommands[:], commentCommands[:], viewTabCommands[:], eolCommands[:],
		bookmarkCommands[:], blankCommands[:], copyPathsCommands[:], symbolCommands[:],
		insertDateCommands[:], sessionCommands[:], closeMultipleCommands[:], readOnlyCommands[:],
		autoCompletionCommands[:], selectedSearchCommands[:], tabColorCommands[:],
	} {
		for _, command := range commands {
			add(command, command)
		}
	}
	for _, language := range languageCommands {
		add(language.Label, language.Label)
	}
	for _, item := range state.namedMacros {
		add("macro:"+item.Name, "Macro: "+item.Name)
	}
	for _, item := range state.namedRuns {
		add("run:"+item.Name, "Run: "+item.Name)
	}
	for index := range catalog {
		if catalog[index].Name == "" {
			catalog[index].Name = catalog[index].ID
		}
	}
	slices.SortFunc(catalog, func(left, right shortcuts.Command) int {
		return cmp.Compare(strings.ToLower(left.Name), strings.ToLower(right.Name))
	})
	return catalog
}

func (state *model) openShortcutMapper() {
	state.mapper = state.newShortcutMapper()
	state.menuOverflowOpen = false
	state.wordCompletion, state.calltip = nil, nil
}

func (state *model) newShortcutMapper() *shortcutMapper {
	catalog := state.shortcutCatalog()
	err := state.shortcuts.Register(catalog)
	m := &shortcutMapper{search: text.NewEditor(""), catalog: catalog, focusSearch: true}
	if err != nil {
		m.message, m.failed = err.Error(), true
	}
	return m
}

func (state *model) ensurePrefMapper() *shortcutMapper {
	if state.prefMapper == nil {
		state.prefMapper = state.newShortcutMapper()
	}
	return state.prefMapper
}

var shortcutPlatformOverride string

func shortcutDisplayGOOS() string {
	if shortcutPlatformOverride != "" {
		return shortcutPlatformOverride
	}
	return runtime.GOOS
}

func formatShortcut(binding shortcuts.Chord) string {
	if binding.Empty() {
		return "Unassigned"
	}
	return binding.Format(shortcutDisplayGOOS())
}

func (state *model) formatShortcutLabel(binding shortcuts.Chord) string {
	if binding.Empty() {
		return state.tr("Unassigned", "未绑定")
	}
	return binding.Format(shortcutDisplayGOOS())
}

func (state *model) mapperCommandDisplay(command shortcuts.Command) string {
	if !state.chineseUI {
		return command.Name
	}
	if strings.HasPrefix(command.ID, "macro:") {
		return "宏：" + strings.TrimPrefix(command.Name, "Macro: ")
	}
	if strings.HasPrefix(command.ID, "run:") {
		return "运行：" + strings.TrimPrefix(command.Name, "Run: ")
	}
	return strings.TrimSuffix(state.preferenceText(command.Name), "…")
}

func (state *model) shortcutCategoryKey(id string) string {
	switch {
	case strings.HasPrefix(id, "macro:"):
		return "Macro"
	case strings.HasPrefix(id, "run:") || id == "Run...":
		return "Run"
	}
	menuCats := [...]struct {
		idx int
		key string
	}{
		{menuIndexFile, "File"},
		{menuIndexEdit, "Edit"},
		{menuIndexSearch, "Search"},
		{menuIndexView, "View"},
		{menuIndexEncoding, "Encoding"},
		{menuIndexLanguage, "Language"},
		{menuIndexSettings, "Settings"},
		{menuIndexTools, "Tools"},
		{menuIndexMacro, "Macro"},
		{menuIndexWindow, "Window"},
		{menuIndexHelp, "Help"},
		{menuIndexSelection, "Selection"},
		{menuIndexHash, "Hash"},
		{menuIndexEcosystem, "Extensions & Ecosystem"},
	}
	for _, mc := range menuCats {
		if slices.Contains(menuCommands[mc.idx], id) {
			return mc.key
		}
	}
	for _, lang := range languageCommands {
		if lang.Label == id {
			return "Language"
		}
	}
	switch id {
	case shortcuts.CommandPalette, shortcuts.QuickSwitcher:
		return "Navigate"
	}
	if strings.Contains(id, "Multi-Select") || strings.Contains(id, "Multi-select") {
		return "Selection"
	}
	if strings.Contains(id, "Duplicate Line") || strings.Contains(id, "Move Line") {
		return "Edit"
	}
	switch {
	case slices.Contains(sessionCommands[:], id) || slices.Contains(closeMultipleCommands[:], id):
		return "File"
	case slices.Contains(lineCommands[:], id) || slices.Contains(caseCommands[:], id) || slices.Contains(commentCommands[:], id) ||
		slices.Contains(eolCommands[:], id) || slices.Contains(blankCommands[:], id) || slices.Contains(copyPathsCommands[:], id) ||
		slices.Contains(insertDateCommands[:], id) || slices.Contains(readOnlyCommands[:], id) || slices.Contains(autoCompletionCommands[:], id):
		return "Edit"
	case slices.Contains(bookmarkCommands[:], id) || slices.Contains(selectedSearchCommands[:], id):
		return "Search"
	case slices.Contains(viewTabCommands[:], id) || slices.Contains(symbolCommands[:], id) || slices.Contains(tabColorCommands[:], id) || slices.Contains(compareCommands, id):
		return "View"
	case slices.Contains(productivityCommands(structuredToolsMenu), id) || slices.Contains(productivityCommands(encodingToolsMenu), id):
		return "Tools"
	default:
		return "Global"
	}
}

func (state *model) shortcutCategoryLabel(id string) string {
	switch state.shortcutCategoryKey(id) {
	case "File":
		return state.tr("File", "文件")
	case "Edit":
		return state.tr("Edit", "编辑")
	case "Search":
		return state.tr("Search", "搜索")
	case "View":
		return state.tr("View", "视图")
	case "Encoding":
		return state.tr("Encoding", "编码")
	case "Language":
		return state.tr("Language", "语言")
	case "Settings":
		return state.tr("Settings", "设置")
	case "Tools":
		return state.tr("Tools", "工具")
	case "Macro":
		return state.tr("Macro", "宏")
	case "Run":
		return state.tr("Run", "运行")
	case "Window":
		return state.tr("Window", "窗口")
	case "Help":
		return state.tr("Help", "帮助")
	case "Selection":
		return state.tr("Selection", "选择")
	case "Hash":
		return state.tr("Hash", "哈希")
	case "Extensions & Ecosystem":
		return state.tr("Extensions & Ecosystem", "扩展与生态")
	case "Navigate":
		return state.tr("Navigate", "导航")
	default:
		return state.tr("Global", "全局")
	}
}

func shortcutCategoryRank(catKey string) int {
	switch catKey {
	case "File":
		return 0
	case "Edit":
		return 1
	case "Selection":
		return 2
	case "Search":
		return 3
	case "View":
		return 4
	case "Navigate":
		return 5
	case "Tools":
		return 6
	case "Encoding":
		return 7
	case "Hash":
		return 8
	case "Macro":
		return 9
	case "Run":
		return 10
	case "Window":
		return 11
	case "Settings":
		return 12
	case "Extensions & Ecosystem":
		return 13
	case "Help":
		return 14
	case "Global":
		return 15
	case "Language":
		return 16
	default:
		return 17
	}
}

func (state *model) refreshMapperRows() {
	state.refreshMapperRowsFor(state.mapper)
}

func (state *model) refreshMapperRowsFor(mapper *shortcutMapper) {
	if mapper == nil {
		return
	}
	query := strings.ToLower(strings.TrimSpace(mapper.search.String()))
	if query != mapper.filter || mapper.category != mapper.activeCat {
		mapper.filter, mapper.activeCat, mapper.offset = query, mapper.category, 0
	}
	mapper.rows = mapper.rows[:0]
	for _, command := range mapper.catalog {
		catKey := state.shortcutCategoryKey(command.ID)
		if mapper.category != "" && catKey != mapper.category {
			continue
		}
		binding := state.shortcuts.Binding(command.ID)
		displayName := state.mapperCommandDisplay(command)
		match := query == "" ||
			strings.Contains(strings.ToLower(command.Name), query) ||
			strings.Contains(strings.ToLower(displayName), query) ||
			strings.Contains(strings.ToLower(state.formatShortcutLabel(binding)), query) ||
			strings.Contains(strings.ToLower(formatShortcut(binding)), query) ||
			strings.Contains(strings.ToLower(binding.Format("windows")), query) ||
			(command.Fixed && (strings.Contains("built-in", query) || strings.Contains("内置", query)))
		if !match && binding == command.Default {
			for _, alias := range command.Aliases {
				match = match || strings.Contains(strings.ToLower(alias.Format(runtime.GOOS)), query)
			}
		}
		if match {
			mapper.rows = append(mapper.rows, command)
		}
	}
	prefMode := mapper == state.prefMapper
	slices.SortStableFunc(mapper.rows, func(a, b shortcuts.Command) int {
		aEmpty := state.shortcuts.Binding(a.ID).Empty()
		bEmpty := state.shortcuts.Binding(b.ID).Empty()
		if prefMode && aEmpty != bEmpty {
			if !aEmpty {
				return -1
			}
			return 1
		}
		if c := cmp.Compare(shortcutCategoryRank(state.shortcutCategoryKey(a.ID)), shortcutCategoryRank(state.shortcutCategoryKey(b.ID))); c != 0 {
			return c
		}
		if aEmpty != bEmpty {
			if !aEmpty {
				return -1
			}
			return 1
		}
		return 0
	})
}

func (state *model) closeShortcutMapper() {
	state.mapper = nil
	state.requestNativeChooserFocus()
}

func (state *model) systemConflictWarning(binding shortcuts.Chord) string {
	sys, ok := shortcuts.SystemConflictFor(runtime.GOOS, binding)
	if !ok {
		return ""
	}
	osName := shortcuts.PlatformDisplayName(runtime.GOOS)
	return state.tr(
		fmt.Sprintf("System shortcut conflict (%s: %s) — OS may intercept it", osName, sys.English),
		fmt.Sprintf("与 %s 系统快捷键冲突（%s），可能被系统优先拦截", osName, sys.Chinese),
	)
}

func (state *model) stageShortcut(binding shortcuts.Chord) {
	state.stageShortcutFor(state.mapper, binding)
}

func (state *model) stageShortcutFor(mapper *shortcutMapper, binding shortcuts.Chord) {
	if mapper == nil {
		return
	}
	mapper.draft, mapper.pending, mapper.capturing = binding, true, false
	mapper.message, mapper.warning, mapper.conflictID, mapper.failed = "", "", "", false
	if err := state.shortcuts.Conflict(mapper.selected, binding); err != nil {
		mapper.failed = true
		var conflict *shortcuts.ConflictError
		if errors.As(err, &conflict) {
			if conflict.CommandID == "" {
				en, zh, ok := shortcuts.ReservedBuiltinConflict(binding)
				if !ok {
					en, zh = conflict.Command, conflict.Command
				}
				mapper.message = state.tr(
					"Reserved built-in shortcut: "+en,
					"内置保留快捷键冲突："+zh,
				)
			} else {
				translated := state.preferenceText(conflict.Command)
				if state.chineseUI && translated != conflict.Command {
					mapper.message = fmt.Sprintf("快捷键已被 %s (%s) 占用", translated, conflict.Command)
				} else {
					mapper.message = state.tr(
						"Shortcut already assigned to "+conflict.Command,
						"快捷键已被 "+conflict.Command+" 占用",
					)
				}
				if !state.shortcuts.IsFixed(conflict.CommandID) {
					mapper.conflictID = conflict.CommandID
				}
			}
		} else {
			mapper.message = err.Error()
		}
		return
	}
	mapper.warning = state.systemConflictWarning(binding)
}

func (state *model) updateShortcut(action gfx.ID) {
	state.updateShortcutFor(state.mapper, action)
}

func (state *model) updateShortcutFor(mapper *shortcutMapper, action gfx.ID) {
	if mapper == nil {
		return
	}
	var err error
	switch action {
	case mapperApplyID, prefMapperApplyID:
		if !mapper.pending || mapper.failed {
			return
		}
		err = state.shortcuts.Set(mapper.selected, mapper.draft)
	case mapperReplaceID, prefMapperReplaceID:
		if !mapper.pending || mapper.conflictID == "" {
			return
		}
		err = state.shortcuts.ReplaceConflict(mapper.selected, mapper.draft)
	case mapperResetID, prefMapperResetID:
		err = state.shortcuts.Reset(mapper.selected)
	case mapperResetAll, prefMapperResetAll:
		err = state.shortcuts.ResetAll()
	}
	mapper.capturing = false
	if err != nil {
		mapper.message, mapper.failed = err.Error(), true
		return
	}
	mapper.conflictID, mapper.failed, mapper.pending = "", false, false
	mapper.warning = state.systemConflictWarning(state.shortcuts.Binding(mapper.selected))
	mapper.message = state.tr("Shortcuts saved", "快捷键已保存")
	state.syncNativeMenuBar()
}

func (state *model) shortcutMapperKey(event gfx.KeyEvent, printable bool) gfx.EventResult {
	return state.shortcutMapperKeyFor(state.mapper, event, printable, false)
}

func (state *model) shortcutMapperKeyFor(mapper *shortcutMapper, event gfx.KeyEvent, printable, embedded bool) gfx.EventResult {
	result := gfx.EventResult{Handled: true, Repaint: true}
	if mapper == nil {
		return result
	}
	if event.Release {
		return result
	}
	if event.Key == gfx.KeyEscape {
		if mapper.capturing {
			mapper.capturing = false
			mapper.message = ""
			return result
		}
		if embedded {
			state.closePreferences()
		} else {
			state.closeShortcutMapper()
		}
		result.Focus = state.commandEditorFocusID()
		return result
	}
	if mapper.capturing {
		if event.Key.IsModifier() || event.Repeat {
			return result
		}
		if binding, ok := eventShortcut(event); ok {
			state.stageShortcutFor(mapper, binding)
		} else {
			mapper.message, mapper.failed = state.tr("Use a function key or a modified key", "请使用功能键（F1-F12）或修饰键组合"), true
		}
		return result
	}
	searchID := mapperSearchID
	if embedded {
		searchID = prefMapperSearchID
	}
	if event.Target == searchID || !printable {
		return gfx.EventResult{}
	}
	return result
}
