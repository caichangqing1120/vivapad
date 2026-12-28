package main

import (
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"vivapad/internal/shortcuts"
)

const (
	menuIndexFile      = 0
	menuIndexEdit      = 1
	menuIndexSearch    = 2
	menuIndexView      = 3
	menuIndexEncoding  = 4
	menuIndexLanguage  = 5
	menuIndexSettings  = 6
	menuIndexTools     = 7
	menuIndexMacro     = 8
	menuIndexRun       = 9
	menuIndexPlugins   = 10
	menuIndexWindow    = 11
	menuIndexHelp      = 12
	menuIndexSelection = 13
	menuIndexHash      = 14
	menuIndexEcosystem = 15
)

const (
	encodingSubmenuCommand  = "Encoding"
	languageSubmenuCommand  = "Language"
	windowSubmenuCommand    = "Window & Tabs"
	settingsSubmenuCommand  = "Settings"
	macroSubmenuCommand     = "Macro"
	runSubmenuCommand       = "Run"
	hashToolsMenu           = "Hash"
	ecosystemSubmenuCommand = "Extensions & Ecosystem"
	readOnlyCurrentCommand  = "Read-Only on Current Document"
	readOnlyAllCommand      = "Read-Only for All Documents"
	clearReadOnlyAllCommand = "Clear Read-Only for All Documents"
	fontLigaturesCommand    = "Font Ligatures"
	smoothWheelCommand      = "Smooth Wheel Scrolling"
)

type menuTarget uint8

const (
	menuTargetInWindow menuTarget = iota
	menuTargetDarwin
)

type menuItemKind uint8

const (
	menuItemAction menuItemKind = iota
	menuItemSeparator
	menuItemSubmenu
)

type menuSpecItem struct {
	Kind     menuItemKind
	Command  string
	Label    string
	Disabled bool
	Checked  bool
	Children []menuSpecItem
	OnSelect func()
}

type menuSpecSection struct {
	MenuIndex int
	Title     string
	Items     []menuSpecItem
}

type menuBarSpec struct {
	AppMenu []menuSpecItem
	Menus   []menuSpecSection
}

var (
	hashAlgorithmCommands = [...]string{"MD5", "SHA-1", "SHA-256", "SHA-512"}
	ecosystemCommands     = [...]string{extensionsCommand, sharePackCommand}
	selectionMenuCommands = [...]string{
		"Select All",
		"Select All In-between {} [] or ()",
		"Multi-select All",
		"Multi-select Next",
		"Undo Latest Multi-Select",
		"Skip Current Multi-Select",
		"Column Editor...",
		"Begin/End Select",
		"Begin/End Select in Column Mode",
		columnModeHelpCommand,
	}
	helpMenuCommands = [...]string{
		aboutHelpCommand,
		debugHelpCommand,
		feedbackHelpCommand,
		onboardingCommand,
		projectPageHelpCommand,
		userGuideHelpCommand,
		commandLineHelpCommand,
		checkUpdatesCommand,
	}
)

// submenuParentMenu returns the owning top-level menu index for an in-window
// submenu view, or -1 for top-level menus.
func submenuParentMenu(index int) int {
	switch index {
	case menuIndexEncoding:
		return menuIndexFile
	case menuIndexLanguage, menuIndexWindow:
		return menuIndexView
	case menuIndexSettings, menuIndexMacro, menuIndexRun, menuIndexHash, menuIndexEcosystem:
		return menuIndexTools
	default:
		return -1
	}
}

// menuBarAnchorIndex maps any submenu view index to the visible top-level menu
// bar slot it should anchor beneath.
func menuBarAnchorIndex(index int) int {
	if parent := submenuParentMenu(index); parent >= 0 {
		return parent
	}
	return index
}

func defaultMenuLabels() [16]string {
	return [16]string{
		menuIndexFile:      "File",
		menuIndexEdit:      "Edit",
		menuIndexSearch:    "Search",
		menuIndexView:      "View",
		menuIndexEncoding:  encodingSubmenuCommand,
		menuIndexLanguage:  languageSubmenuCommand,
		menuIndexSettings:  settingsSubmenuCommand,
		menuIndexTools:     "Tools",
		menuIndexMacro:     macroSubmenuCommand,
		menuIndexRun:       runSubmenuCommand,
		menuIndexPlugins:   "Plugins",
		menuIndexWindow:    "Window",
		menuIndexHelp:      "Help",
		menuIndexSelection: "Selection",
		menuIndexHash:      hashToolsMenu,
		menuIndexEcosystem: ecosystemSubmenuCommand,
	}
}

func defaultMenuCommands(goos string) [16][]string {
	fileCmds := []string{
		"New", "Open...", "Save", "Save As...", "Save a Copy As...", "Save All", "Close",
		"Open as GB18030...", "Open as Windows-1252...", "Reload from Disk", "Recent Files",
		"Close All", "Close Other Tabs", "Sessions", "Rename...", "Close Multiple Documents",
		"Open Folder as Workspace...", "Open in Default Viewer", "Open Containing Folder",
		"Open as Encoding...", "Move to Recycle Bin", "Print...", "Print Now",
		localHistoryCommand, newWindowCommand, moveTabNewWindowCommand, "Exit", encodingSubmenuCommand,
	}
	if goos == "windows" {
		// Insert before Exit while keeping indices 0..25 intact.
		exitIdx := len(fileCmds) - 2
		fileCmds = append(fileCmds[:exitIdx], append([]string{administratorWindowCommand}, fileCmds[exitIdx:]...)...)
	}

	// Append so existing IDs stay stable. fileVisualIndex places it beside Open.
	fileCmds = append(fileCmds, quickNotesCommand)

	// Edit menu is trimmed of Selection/Multi-Select/Column duplicates; pasteSpecialCommand
	// sits at index 15 so indices 16..21 and trailing characterPanelCommand stay stable.
	editCmds := []string{
		"Undo", "Redo", "Cut", "Copy", "Paste", "Select All",
		"Duplicate Line", "Delete Line", "Indent Lines", "Unindent Lines",
		"Line Operations", "Convert Case", "Blank Operations", "Copy to Clipboard",
		"Delete", pasteSpecialCommand, readOnlyCurrentCommand, fileReadOnlyLabel(),
		"Auto-Completion", "Comment/Uncomment", "Insert", "EOL Conversion",
		"On Selection", readOnlyAllCommand, clearReadOnlyAllCommand, characterPanelCommand,
	}

	searchCmds := []string{
		"Find...", "Find in Files...", "Find Next", "Find Previous", "Selected Text Search",
		"Replace...", "Incremental Search", "Search Results Window", "Next Search Result", "Previous Search Result",
		"Go to Line...", "Go to Matching Brace", "Select All In-between {} [] or ()", "Mark...", "Change History",
		"Style All Occurrences of Token", "Style One Token", "Clear Style", "Jump Up", "Jump Down", "Copy Styled Text",
		"Bookmark", "Find characters in range...",
		"Replace in Files...", "Find All in Current Document", "Find All in Open Documents", "Replace All in Open Documents",
		"Clear Marks", "Next Change", "Previous Change", "Clear Change History",
	}

	viewCmds := []string{
		"Show Line Numbers", "Word Wrap", "Zoom In", "Zoom Out", "Restore Default Zoom",
		"Split View", "Move to Other View", "Clone to Other View", "Folder as Workspace",
		"Show Symbol", "Tab", "Fold All", "Unfold All", "Fold Current Level", "Unfold Current Level",
		"Fold Level", "Unfold Level", "Document Map", structureOutlineCommand, "Document List",
		"Synchronize Vertical Scrolling", "Synchronize Horizontal Scrolling",
		markdownPreviewCommand, markdownPreviewOnlyCommand, hexViewCommand, stickyScrollCommand,
		projectPanelCommand, "Monitoring (tail -f)", "Synchronize Zoom Across Views",
		"Focus on Another View", "Hide Lines", textDirectionRTL, textDirectionLTR,
		"Summary...", "Always on Top", "Toggle Full Screen Mode", distractionFreeCommand,
		namedBrowserMenuCommand, postItCommand, splitHorizontallyCommand,
		languageSubmenuCommand, windowSubmenuCommand, archiveExplorerCommand, logTimelineCommand, themeMenuCommand,
	}

	encodingCmds := []string{
		"Unix (LF)", "Windows (CR LF)",
		"UTF-8", "UTF-8 BOM", "UTF-16 LE", "UTF-16 BE", "GB18030", "Windows-1252",
		"Character sets", batchConvertCommand,
	}

	languageCmds := []string{
		"Normal Text", "Go", "JavaScript", "TypeScript", "Python", "JSON", "HTML", "CSS", "Markdown", "SQL",
	}

	settingsCmds := []string{
		"Preferences...",
		"Tab Width: 2", "Tab Width: 4", "Tab Width: 8",
		"Indent: Language Default", "Indent: Tabs", "Indent: Spaces",
		"Auto Indent", "Pair Brackets", "Date Time Format...",
		"Change History: Margin", "Change History: Indicator", "Change History: Both", "Change History: Off",
		shortcutMapperCommand, nppImportCommand, installCLICommand,
		fontLigaturesCommand, smoothWheelCommand,
	}

	// Tools menu consolidates the 4 bare hash algorithms into Hash, groups low-frequency
	// ecosystem tools into Extensions & Ecosystem, and removes the duplicate top-level Preferences.
	toolsCmds := []string{
		formatDocumentCommand, textPipelineCommand, csvTableCommand,
		structuredToolsMenu, encodingToolsMenu, compareMenu, hashToolsMenu,
		filterLinesCommand, timeSliceCommand, mergeLogsCommand,
		snippetsCommand, clipboardRingCommand, closedDraftsCommand, enableLargeEditCommand,
		ecosystemSubmenuCommand, macroSubmenuCommand, runSubmenuCommand, settingsSubmenuCommand,
	}

	macroCmds := []string{
		"Record Macro", "Stop Recording", "Playback Macro",
		"Save Current Recorded Macro...", "Run a Macro Multiple Times...",
		"Playback 5 Times", "Clear Macro", "Saved Macros",
	}

	runCmds := []string{"Run..."}
	windowCmds := []string{"Sort By", "Windows...", "Recent Window"}

	return [16][]string{
		menuIndexFile:      fileCmds,
		menuIndexEdit:      editCmds,
		menuIndexSearch:    searchCmds,
		menuIndexView:      viewCmds,
		menuIndexEncoding:  encodingCmds,
		menuIndexLanguage:  languageCmds,
		menuIndexSettings:  settingsCmds,
		menuIndexTools:     toolsCmds,
		menuIndexMacro:     macroCmds,
		menuIndexRun:       runCmds,
		menuIndexPlugins:   {},
		menuIndexWindow:    windowCmds,
		menuIndexHelp:      append([]string(nil), helpMenuCommands[:]...),
		menuIndexSelection: append([]string(nil), selectionMenuCommands[:]...),
		menuIndexHash:      append([]string(nil), hashAlgorithmCommands[:]...),
		menuIndexEcosystem: append([]string(nil), ecosystemCommands[:]...),
	}
}

// buildUnifiedMenuSpec constructs the single declarative menu tree used to drive
// both macOS native menus and cross-platform consistency audits.
func (state *model) menuCommandsFor(menu int) []string {
	if menu < 0 || menu >= len(menuCommands) {
		return nil
	}
	base := menuCommands[menu]
	if menu == menuIndexEdit && state != nil && state.redactionEnabled() {
		extra := make([]string, 0, len(base)+1)
		extra = append(extra, base...)
		extra = append(extra, smartRedactCommand)
		return extra
	}
	return base
}

func (state *model) buildUnifiedMenuSpec(target menuTarget) menuBarSpec {
	doc := state.space.Current()

	sep := func() menuSpecItem {
		return menuSpecItem{Kind: menuItemSeparator}
	}
	action := func(cmd, label string, checked bool) menuSpecItem {
		return menuSpecItem{
			Kind:    menuItemAction,
			Command: cmd,
			Label:   label,
			Checked: checked,
		}
	}
	prefItem := func(cmd string) menuSpecItem {
		return action(cmd, state.preferenceText(cmd), state.menuSelected(cmd))
	}
	prefDisabled := func(cmd string, disabled bool) menuSpecItem {
		item := prefItem(cmd)
		item.Disabled = disabled
		return item
	}
	sub := func(cmd, label string, children []menuSpecItem) menuSpecItem {
		return menuSpecItem{
			Kind:     menuItemSubmenu,
			Command:  cmd,
			Label:    label,
			Children: children,
		}
	}
	listSub := func(parent string, cmds []string) menuSpecItem {
		items := make([]menuSpecItem, 0, len(cmds))
		for _, cmd := range cmds {
			items = append(items, prefItem(cmd))
		}
		return sub(parent, state.preferenceText(parent), items)
	}

	// Recent Files submenu
	recentItems := make([]menuSpecItem, 0, len(state.recentEntries)+4)
	for index, entry := range state.recentEntries {
		idx := index
		label := filepath.Base(entry.Path)
		if label == "" || label == "." {
			label = entry.Path
		}
		recentItems = append(recentItems, menuSpecItem{
			Kind:  menuItemAction,
			Label: label,
			OnSelect: func() {
				state.openRecent(idx)
			},
		})
	}
	if len(state.recentEntries) == 0 {
		recentItems = append(recentItems, menuSpecItem{
			Kind:     menuItemAction,
			Label:    state.tr("No recent files", "暂无最近文件"),
			Disabled: true,
		})
	}
	if len(state.closedHistory) > 0 {
		recentItems = append(recentItems, sep(), menuSpecItem{
			Kind:    menuItemAction,
			Command: "Restore Recent Closed File",
			Label:   state.tr("Restore Recent Closed File", "恢复最近关闭的文件"),
			OnSelect: func() {
				state.restoreClosed()
			},
		})
	}
	if state.draftTrashCount() > 0 {
		recentItems = append(recentItems, sep(), prefItem(closedDraftsCommand))
	}
	if len(state.recentEntries) > 0 || len(state.closedHistory) > 0 {
		recentItems = append(recentItems, sep(), menuSpecItem{
			Kind:  menuItemAction,
			Label: state.tr("Clear Recent Files", "清空最近打开列表"),
			OnSelect: func() {
				state.clearRecent()
			},
		})
	}

	// Multi-select submenus (shared across Selection on all platforms)
	multiSelectSub := func(parent string) menuSpecItem {
		items := make([]menuSpecItem, 0, len(multiSelectModes))
		for _, mode := range multiSelectModes {
			cmd := parent + " / " + mode.label
			items = append(items, action(cmd, state.preferenceText(mode.label), false))
		}
		return sub(parent, state.preferenceText(parent), items)
	}

	// Fold Level submenu
	foldItems := []menuSpecItem{
		prefItem("Fold All"),
		prefItem("Unfold All"),
		prefItem("Fold Current Level"),
		prefItem("Unfold Current Level"),
		sep(),
	}
	for level := 1; level <= 4; level++ {
		foldItems = append(foldItems, prefItem("Fold Level "+strconv.Itoa(level)))
	}
	foldItems = append(foldItems, sep())
	for level := 1; level <= 4; level++ {
		foldItems = append(foldItems, prefItem("Unfold Level "+strconv.Itoa(level)))
	}

	// Theme submenu (unified across macOS native menu and in-window menu)
	portableThemes := state.allPortableThemes()
	themeItems := make([]menuSpecItem, 0, len(themeOptions)+len(portableThemes)+3)
	for _, option := range themeOptions {
		checked := state.activeCustomTheme == nil && state.themeChoice.Normalized() == option.choice
		themeItems = append(themeItems, action(option.command(), state.preferenceText(option.label), checked))
	}
	if len(portableThemes) > 0 {
		themeItems = append(themeItems, sep())
		for _, th := range portableThemes {
			name := th.Name
			checked := state.activeCustomTheme != nil && strings.EqualFold(state.activeCustomTheme.Name, name)
			themeItems = append(themeItems, menuSpecItem{
				Kind:    menuItemAction,
				Command: "Theme: " + name,
				Label:   name,
				Checked: checked,
				OnSelect: func() {
					state.applyPortableThemeByName(name)
				},
			})
		}
	}
	themeItems = append(themeItems, sep(), menuSpecItem{
		Kind:    menuItemAction,
		Command: importVSCodeThemeCommand,
		Label:   state.preferenceText(importVSCodeThemeCommand),
		OnSelect: func() {
			state.requestImportVSCodeTheme()
		},
	})

	// Language submenu
	langs := state.availableLanguageCommands()
	langItems := make([]menuSpecItem, 0, len(langs)+2)
	langItems = append(langItems, prefItem(udlManagerCommand), sep())
	for _, lang := range langs {
		langItems = append(langItems, action(lang.Label, state.displayLanguageLabel(lang.Label), state.menuSelected(lang.Label)))
	}

	// Unified Hash submenu (Hash -> MD5/SHA-1/SHA-256/SHA-512 -> Generate...)
	hashAlgoItems := make([]menuSpecItem, 0, len(hashAlgorithmCommands))
	for _, algoName := range hashAlgorithmCommands {
		alg := hashAlgorithmForName(algoName)
		actions := make([]menuSpecItem, 0, len(hashCommands))
		for _, op := range hashCommands {
			opCmd := op
			actions = append(actions, menuSpecItem{
				Kind:    menuItemAction,
				Command: algoName + " / " + opCmd,
				Label:   state.preferenceText(opCmd),
				OnSelect: func() {
					state.hashAlgorithm = alg
					state.command(opCmd)
				},
			})
		}
		hashAlgoItems = append(hashAlgoItems, sub(algoName, algoName, actions))
	}

	// Macro submenu
	macroItems := []menuSpecItem{
		prefItem("Record Macro"),
		prefItem("Stop Recording"),
		prefItem("Playback Macro"),
		prefItem("Playback 5 Times"),
		sep(),
		prefItem("Save Current Recorded Macro..."),
		prefItem("Run a Macro Multiple Times..."),
		prefItem("Clear Macro"),
	}

	// Settings submenu: on macOS Preferences... lives in the Application menu.
	settingsItems := make([]menuSpecItem, 0, 16)
	if target != menuTargetDarwin {
		settingsItems = append(settingsItems, prefItem("Preferences..."))
	}
	settingsItems = append(settingsItems,
		prefItem(shortcutMapperCommand),
		prefItem(udlManagerCommand),
		prefItem(nppImportCommand),
		prefItem(installCLICommand),
		sep(),
		prefItem("Auto Indent"),
		prefItem("Pair Brackets"),
		prefItem(fontLigaturesCommand),
		prefItem(smoothWheelCommand),
		prefItem("Date Time Format..."),
		listSub(state.tr("Tab Width", "制表符宽度"), []string{"Tab Width: 2", "Tab Width: 4", "Tab Width: 8"}),
		listSub(state.tr("Indent Mode", "缩进模式"), []string{"Indent: Language Default", "Indent: Tabs", "Indent: Spaces"}),
		listSub("Change History", []string{
			"Change History: Margin",
			"Change History: Indicator",
			"Change History: Both",
			"Change History: Off",
		}),
	)

	// Encoding submenu
	encodingItems := []menuSpecItem{
		prefItem("Unix (LF)"),
		prefItem("Windows (CR LF)"),
		sep(),
		prefItem("UTF-8"),
		prefItem("UTF-8 BOM"),
		prefItem("UTF-16 LE"),
		prefItem("UTF-16 BE"),
		prefItem("GB18030"),
		prefItem("Windows-1252"),
		sep(),
		prefItem(hexViewCommand),
		prefItem(batchConvertCommand),
	}

	// File menu
	fileItems := []menuSpecItem{
		prefItem("New"),
		prefItem("Open..."),
		prefItem(quickNotesCommand),
		prefItem("Open Folder as Workspace..."),
		sub(recentFilesCommand, state.preferenceText(recentFilesCommand), recentItems),
		sep(),
		prefItem("Save"),
		prefItem("Save As..."),
		prefItem("Save a Copy As..."),
		prefItem("Save All"),
		sep(),
		prefItem("Reload from Disk"),
		prefItem(localHistoryCommand),
		prefItem("Rename..."),
		prefItem("Move to Recycle Bin"),
		sep(),
		prefItem("Close"),
		prefItem("Close Other Tabs"),
		prefItem("Close All"),
		listSub("Close Multiple Documents", closeMultipleCommands[:]),
		sep(),
		listSub("Sessions", sessionCommands[:]),
		action("Explorer", state.preferenceText("Open Containing Folder"), false),
		prefItem("Open in Default Viewer"),
		prefItem(newWindowCommand),
		prefItem(moveTabNewWindowCommand),
		sep(),
		prefItem("Print..."),
		prefItem("Print Now"),
		sep(),
		sub(encodingSubmenuCommand, state.preferenceText(encodingSubmenuCommand), encodingItems),
		sep(),
	}
	if runtime.GOOS == "windows" && target != menuTargetDarwin {
		fileItems = append(fileItems, prefItem(administratorWindowCommand))
	}
	fileItems = append(fileItems, prefItem("Exit"))

	// Edit menu (trimmed of Selection/Multi-select/Column duplicates)
	editItems := []menuSpecItem{
		prefItem("Undo"),
		prefItem("Redo"),
		sep(),
		prefItem("Cut"),
		prefItem("Copy"),
		prefItem("Paste"),
		listSub(pasteSpecialCommand, []string{pasteHTMLCommand, pasteRTFCommand}),
		prefItem(clipboardRingCommand),
		prefItem("Delete"),
		prefItem("Select All"),
		sep(),
		prefItem("Duplicate Line"),
		prefItem("Delete Line"),
		prefItem("Indent Lines"),
		prefItem("Unindent Lines"),
		sep(),
		listSub("Line Operations", lineCommands[:]),
		listSub("Convert Case", caseCommands[:]),
		listSub("Blank Operations", blankCommands[:]),
		listSub("Comment/Uncomment", commentCommands[:]),
		listSub("EOL Conversion", eolCommands[:]),
		listSub("Copy to Clipboard", copyPathsCommands[:]),
		listSub("Auto-Completion", autoCompletionCommands[:]),
		sep(),
		action(readOnlyCurrentCommand, state.preferenceText(readOnlyCurrentCommand), state.isReadOnly(doc)),
		prefItem(readOnlyAllCommand),
		prefItem(clearReadOnlyAllCommand),
		prefItem(fileReadOnlyLabel()),
		sep(),
		prefItem(characterPanelCommand),
	}
	if state.redactionEnabled() {
		editItems = append(editItems, sep(), prefItem(smartRedactCommand))
	}

	// Selection menu (single authoritative home for selection, multi-caret, and column mode)
	selectionItems := []menuSpecItem{
		prefItem("Select All"),
		prefItem("Select All In-between {} [] or ()"),
		sep(),
		multiSelectSub("Multi-select All"),
		multiSelectSub("Multi-select Next"),
		prefItem("Skip Current Multi-Select"),
		prefItem("Undo Latest Multi-Select"),
		sep(),
		prefItem("Column Editor..."),
		prefItem("Begin/End Select"),
		prefItem("Begin/End Select in Column Mode"),
		prefItem(columnModeHelpCommand),
	}

	// Search menu
	searchItems := []menuSpecItem{
		prefItem("Find..."),
		prefItem("Find All in Current Document"),
		prefItem("Find All in Open Documents"),
		prefItem("Replace..."),
		prefItem("Find in Files..."),
		prefItem("Replace in Files..."),
		prefItem(filterLinesCommand),
		prefItem(timeSliceCommand),
		sep(),
		prefItem("Find Next"),
		prefItem("Find Previous"),
		prefItem("Incremental Search"),
		sep(),
		prefItem("Go to Line..."),
		prefItem("Go to Matching Brace"),
		prefItem("Select All In-between {} [] or ()"),
		sep(),
		prefItem("Mark..."),
		prefItem("Clear Marks"),
		listSub("Bookmark", bookmarkCommands[:]),
		sep(),
		prefItem(shortcuts.CommandPalette),
		prefItem(shortcuts.QuickSwitcher),
	}

	// View menu (includes Monitoring (tail -f) on all 3 platforms)
	viewItems := []menuSpecItem{
		prefItem("Split View"),
		prefItem(splitHorizontallyCommand),
		prefItem("Move to Other View"),
		prefItem("Clone to Other View"),
		prefItem("Focus on Another View"),
		sub("Tab", state.preferenceText("Tab"), func() []menuSpecItem {
			items := make([]menuSpecItem, 0, len(viewTabCommands)+len(tabColorCommands)+1)
			for _, cmd := range viewTabCommands {
				items = append(items, prefItem(cmd))
			}
			items = append(items, sep())
			for _, cmd := range tabColorCommands {
				items = append(items, prefItem(cmd))
			}
			return items
		}()),
		sep(),
		prefItem("Word Wrap"),
		prefItem("Show Line Numbers"),
		prefItem(stickyScrollCommand),
		listSub("Show Symbol", symbolCommands[:]),
		sub("Fold", state.tr("Fold", "代码折叠"), foldItems),
		sep(),
		prefItem("Folder as Workspace"),
		prefItem("Document List"),
		prefItem(structureOutlineCommand),
		prefItem(archiveExplorerCommand),
		prefItem("Document Map"),
		prefItem(logTimelineCommand),
		prefItem(markdownPreviewCommand),
		prefDisabled(markdownPreviewOnlyCommand, !state.canShowMarkdownPreview(doc)),
		prefItem(projectPanelCommand),
		sep(),
		prefItem("Monitoring (tail -f)"),
		prefItem("Synchronize Vertical Scrolling"),
		prefItem("Synchronize Horizontal Scrolling"),
		prefItem("Synchronize Zoom Across Views"),
		sep(),
		sub(themeMenuCommand, state.preferenceText(themeMenuCommand), themeItems),
		prefItem("Always on Top"),
		prefItem(distractionFreeCommand),
		prefItem("Toggle Full Screen Mode"),
		prefItem(postItCommand),
		sep(),
		prefItem("Zoom In"),
		prefItem("Zoom Out"),
		prefItem("Restore Default Zoom"),
		sep(),
		sub(languageSubmenuCommand, state.preferenceText(languageSubmenuCommand), langItems),
		sub(windowSubmenuCommand, state.preferenceText(windowSubmenuCommand), []menuSpecItem{
			prefItem("Windows..."),
		}),
		sep(),
		prefItem("Summary..."),
	}

	// Tools menu (unified Hash submenu, Extensions & Ecosystem submenu, Merge Logs, no duplicate Preferences)
	toolsItems := []menuSpecItem{
		prefItem(formatDocumentCommand),
		prefItem(textPipelineCommand),
		prefItem(csvTableCommand),
		listSub(structuredToolsMenu, productivityCommands(structuredToolsMenu)),
		listSub(encodingToolsMenu, productivityCommands(encodingToolsMenu)),
		listSub(compareMenu, productivityCommands(compareMenu)),
		sub(hashToolsMenu, state.preferenceText(hashToolsMenu), hashAlgoItems),
		sep(),
		prefItem(filterLinesCommand),
		prefItem(timeSliceCommand),
		prefItem(mergeLogsCommand),
		sep(),
		prefItem(snippetsCommand),
		prefItem(clipboardRingCommand),
		prefItem(closedDraftsCommand),
		prefDisabled(enableLargeEditCommand, !state.canEnableOverlay(doc)),
		sep(),
		listSub(ecosystemSubmenuCommand, ecosystemCommands[:]),
		sub(macroSubmenuCommand, state.preferenceText(macroSubmenuCommand), macroItems),
		sub(runSubmenuCommand, state.preferenceText(runSubmenuCommand), []menuSpecItem{prefItem("Run...")}),
		sub(settingsSubmenuCommand, state.preferenceText(settingsSubmenuCommand), settingsItems),
	}

	// Help menu (titled "Help" in English, "帮助" in Chinese; never "?")
	helpItems := []menuSpecItem{
		prefItem(checkUpdatesCommand),
		sep(),
		prefItem(userGuideHelpCommand),
		prefItem(commandLineHelpCommand),
		prefItem(debugHelpCommand),
		prefItem(feedbackHelpCommand),
		prefItem(onboardingCommand),
		prefItem(projectPageHelpCommand),
		sep(),
		prefItem(aboutHelpCommand),
	}

	var appMenu []menuSpecItem
	if target == menuTargetDarwin {
		appMenu = []menuSpecItem{
			prefItem("Preferences..."),
		}
	}

	return menuBarSpec{
		AppMenu: appMenu,
		Menus: []menuSpecSection{
			{MenuIndex: menuIndexFile, Title: "File", Items: fileItems},
			{MenuIndex: menuIndexEdit, Title: "Edit", Items: editItems},
			{MenuIndex: menuIndexSelection, Title: "Selection", Items: selectionItems},
			{MenuIndex: menuIndexSearch, Title: "Search", Items: searchItems},
			{MenuIndex: menuIndexView, Title: "View", Items: viewItems},
			{MenuIndex: menuIndexTools, Title: "Tools", Items: toolsItems},
			{MenuIndex: menuIndexHelp, Title: "Help", Items: helpItems},
		},
	}
}
