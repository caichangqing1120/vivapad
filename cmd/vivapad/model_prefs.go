package main

import (
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/globalhotkey"
	"vivapad/internal/preferences"
	"vivapad/internal/privilegedsave"
)

var editorFontPresets = []string{
	"",
	"SF Mono",
	"JetBrains Mono",
	"Cascadia Code",
	"Consolas",
	"Menlo",
	"Fira Code",
	"DejaVu Sans Mono",
}

func (state *model) editorMonoFace() gfx.MonoFace {
	family := strings.TrimSpace(state.editorFontFamily)
	if family == "" {
		return gfx.MonoSystem
	}
	return gfx.MonoFamily(family)
}

func (state *model) syncGlobalHotkeyDraft() {
	if state.globalHotkeyDraft == nil || state.globalHotkeyDraft.String() != state.globalHotkeyShortcut {
		state.globalHotkeyDraft = text.NewEditor(state.globalHotkeyShortcut)
	}
}

func (state *model) syncGlobalHotkey() {
	if state.globalHotkeyHandle != nil {
		_ = state.globalHotkeyHandle.Close()
		state.globalHotkeyHandle = nil
	}
	if !state.globalHotkeyEnabled {
		state.hotkeyAttempted = false
		state.hotkeyErr = nil
		state.globalHotkeyStatus = state.tr("Global hotkey disabled", "全局热键已关闭")
		return
	}
	supported, hintEN, hintZH := globalhotkey.PlatformStatus()
	if !supported {
		state.hotkeyAttempted = false
		state.hotkeyErr = nil
		state.globalHotkeyStatus = state.tr("Unavailable: ", "不可用：") + state.tr(hintEN, hintZH)
		return
	}
	if state.globalHotkeyAction == nil {
		state.globalHotkeyStatus = state.tr("Hotkey not registered in this session", "当前会话未注册全局热键")
		return
	}
	spec := strings.TrimSpace(state.globalHotkeyShortcut)
	if spec == "" {
		spec = globalhotkey.DefaultShortcut
	}
	if err := state.registerGlobalHotkey(state.globalHotkeyAction); err != nil {
		state.globalHotkeyStatus = state.tr("Hotkey registration failed: ", "全局热键注册失败：") + err.Error()
		state.preferencesNotice = state.globalHotkeyStatus
		return
	}
	state.globalHotkeyStatus = state.tr("Active: ", "已启用：") + spec
}

func (state *model) globalHotkeyField(id gfx.ID) bool {
	return state.preferencesOpen && state.preferencesPage == preferencesGeneralPage && id == globalHotkeyInputID
}

func (state *model) applyGlobalHotkeyDraft() {
	raw := ""
	if state.globalHotkeyDraft != nil {
		raw = strings.TrimSpace(state.globalHotkeyDraft.String())
	}
	spec, err := globalhotkey.Parse(raw)
	if err != nil {
		state.preferencesNotice = state.tr("Invalid hotkey: ", "热键格式无效：") + err.Error()
		state.globalHotkeyStatus = state.preferencesNotice
		return
	}
	state.globalHotkeyShortcut = spec.String()
	state.syncGlobalHotkeyDraft()
	state.saveGeneralPreferences()
	state.syncGlobalHotkey()
	if state.globalHotkeyStatus != "" {
		state.preferencesNotice = state.globalHotkeyStatus
	}
}

func (state *model) persistLayoutSizes() {
	if state.preferencesPath != "" {
		_ = state.savePreferences()
	}
}

func (state *model) syncAdminSaveCacheDraft() {
	state.adminSaveCacheDraft = text.NewEditor(strconv.Itoa(state.adminSaveCacheMinutes))
}

func (state *model) applyPreferences(stored preferences.State) {
	state.language, state.uiTextSize = stored.Language, stored.UITextSize
	prevScheme := state.winHeaderScheme
	if stored.HeaderLayout == "minimal" {
		state.winHeaderScheme = "B"
	} else {
		state.winHeaderScheme = "A"
	}
	if prevScheme != "" && prevScheme != state.winHeaderScheme {
		state.closeAllMenus()
		state.tabPicker.open = false
	}
	state.showTabNumbers, state.autoCheckUpdates, state.autoUpdate = stored.ShowTabNumbers, stored.AutoCheckUpdates, stored.AutoUpdate
	state.restorePreviousSession = stored.RestorePreviousSession
	state.restoreUnsavedChanges = stored.RestorePreviousSession && stored.RestoreUnsavedChanges
	state.restoreTemporaryFiles = stored.RestorePreviousSession && stored.RestoreTemporaryFiles
	state.closeUnsavedDraftToTrash = stored.CloseUnsavedDraftToTrash
	state.globalHotkeyEnabled = stored.GlobalHotkeyEnabled
	state.globalHotkeyShortcut = stored.GlobalHotkeyShortcut
	if state.globalHotkeyShortcut == "" {
		state.globalHotkeyShortcut = globalhotkey.DefaultShortcut
	}
	state.pipelineHistory = append([]string(nil), stored.PipelineHistory...)
	if state.pipelineUI != nil {
		state.pipelineUI.history = append([]string(nil), stored.PipelineHistory...)
		state.pipelineUI.historyIdx = -1
	}
	state.syncGlobalHotkeyDraft()
	state.adminSaveCacheMinutes = stored.AdminSaveCacheMinutes
	state.syncAdminSaveCacheDraft()
	privilegedsave.SetSessionIdleTimeout(time.Duration(state.adminSaveCacheMinutes) * time.Minute)
	prevChannel := state.updateChannel
	if prevChannel == "" {
		prevChannel = defaultUpdateChannel()
	}
	prevSource := state.updateSource
	if prevSource == "" {
		prevSource = defaultUpdateSource()
	}
	state.updateChannel = stored.UpdateChannel
	if state.updateChannel == "" {
		state.updateChannel = defaultUpdateChannel()
	}
	state.updateSource = stored.UpdateSource
	if state.updateSource == "" {
		state.updateSource = defaultUpdateSource()
	}
	if state.updateChannel != prevChannel || state.updateSource != prevSource {
		state.resetUpdateChannelOrSourceState()
	} else if !state.autoUpdate {
		state.stopAutomaticUpdates()
	}
	state.resolveInterfaceLanguage()
	state.themeChoice = stored.Theme.Normalized()
	state.preferredLightTheme = stored.PreferredLightTheme
	state.preferredDarkTheme = stored.PreferredDarkTheme
	if stored.CustomTheme != "" {
		if !state.applyPortableThemeByNameOpts(stored.CustomTheme, false, false) {
			state.clearPortableTheme()
		}
	} else {
		state.clearPortableTheme()
	}
	state.styles = stored.Styles
	state.prefStyleLoaded = false
	state.redaction = stored.Redaction
	state.fontSize, state.subFontSize, state.zoomSync, state.tabWidth = stored.FontSize, stored.SubFontSize, stored.ZoomSync, stored.TabWidth
	state.wrap, state.showLineNumbers = stored.Wrap, stored.LineNumbers
	state.indentMode, state.autoIndent, state.autoClose = stored.IndentMode, stored.AutoIndent, stored.AutoClose
	state.groupLargeTypingUndo = stored.GroupLargeTypingUndo
	state.dateTimeFormat, state.dateTimeReverse = stored.DateTimeFormat, stored.DateTimeReverseOrder
	state.showWhitespace, state.showEOL, state.showIndentGuides, state.showWrapSymbol = stored.ShowWhitespace, stored.ShowEOL, stored.ShowIndentGuides, stored.ShowWrapSymbol
	state.showNonPrinting, state.showControls, state.representationsReady = stored.ShowNonPrinting, stored.ShowControls, false
	state.npcMode, state.npcIncludeControls = stored.NPCMode, stored.NPCIncludeControls
	state.printSettings = stored.Print
	state.webSearch = stored.WebSearch
	if stored.ChangeHistoryView == "" {
		stored.ChangeHistoryView = "margin"
	}
	state.changeHistoryView = stored.ChangeHistoryView
	state.editorFontFamily = stored.EditorFontFamily
	state.rainbowCSV = stored.RainbowCSV
	state.autoDetectLanguage = stored.AutoDetectLanguage
	state.editorConfigEnabled = stored.EditorConfigEnabled
	state.stickyScroll = !stored.StickyScrollDisabled
	state.fontLigatures = !stored.FontLigaturesDisabled
	state.smoothWheel = !stored.SmoothScrollDisabled
	state.prefsCustomWidth = float32(stored.PrefsWidth)
	state.prefsCustomHeight = float32(stored.PrefsHeight)
	state.leftDockCustomWidth = float32(stored.LeftDockWidth)
	state.resultCustomHeight = float32(stored.ResultPanelHeight)
	state.searchAssist.findHistory = append([]string(nil), stored.FindHistory...)
	state.searchAssist.replaceHistory = append([]string(nil), stored.ReplaceHistory...)
	state.autoSave.mode = stored.AutoSaveMode
	state.autoSave.delayMs = stored.AutoSaveDelayMs
	state.onboarding.tipDismissed = stored.OnboardingDismissed
	state.activeKeymapPreset = stored.KeymapPreset
	state.onboarding.activeKeymap = stored.KeymapPreset
	if stored.MarkdownPreviewRatio >= 0.2 && stored.MarkdownPreviewRatio <= 0.8 {
		state.markdownSplit.ratio = stored.MarkdownPreviewRatio
	}
	switch stored.MarkdownPreviewMode {
	case "split":
		state.markdownPreviewOpen, state.markdownPreviewOnly = true, false
	case "only":
		state.markdownPreviewOpen, state.markdownPreviewOnly = true, true
	case "edit":
		state.markdownPreviewOpen, state.markdownPreviewOnly = false, false
	}
}

func (state *model) markdownPreviewMode() string {
	if !state.markdownPreviewOpen {
		return "edit"
	}
	if state.markdownPreviewOnly {
		return "only"
	}
	return "split"
}

func (state *model) persistMarkdownPreview() {
	if state.preferencesPath != "" {
		_ = state.savePreferences()
	}
}

func (state *model) savePreferences() error {
	if state.preferencesPath == "" {
		state.notice = "Settings not saved: storage unavailable"
		return errors.New("settings storage unavailable")
	}
	stored := state.currentPreferences()
	// Merge only this window's dirty fields into the latest settings on disk so
	// other windows keep their own changes and unknown fields.
	if err := preferences.SaveMerged(state.preferencesPath, state.preferencesBase, stored); err != nil {
		state.notice = "Settings not saved: " + err.Error()
		return err
	}
	previousLocal := state.preferencesBase.Local()
	state.preferencesBase = stored
	localPath := state.localStatePath
	if localPath == "" && state.preferencesPath != "" {
		localPath = filepath.Join(filepath.Dir(state.preferencesPath), "local-state.json")
	}
	if localPath != "" {
		if err := preferences.SaveLocalMerged(localPath, previousLocal, stored.Local()); err != nil {
			state.preferencesBase.SetLocal(previousLocal)
			state.notice = "Local window state not saved: " + err.Error()
			return err
		}
	}
	return nil
}

func (state *model) currentPreferences() preferences.State {
	headerLayout := "compact"
	if state.effectiveWinHeaderScheme() == "B" {
		headerLayout = "minimal"
	}
	customThemeName := ""
	if state.activeCustomTheme != nil {
		customThemeName = state.activeCustomTheme.Name
	}
	return preferences.State{
		Language: state.language, UITextSize: state.uiTextSize, HeaderLayout: headerLayout, ShowTabNumbers: state.showTabNumbers,
		RestorePreviousSession:   state.restorePreviousSession,
		RestoreUnsavedChanges:    state.restorePreviousSession && state.restoreUnsavedChanges,
		RestoreTemporaryFiles:    state.restorePreviousSession && state.restoreTemporaryFiles,
		CloseUnsavedDraftToTrash: state.closeUnsavedDraftToTrash,
		GlobalHotkeyEnabled:      state.globalHotkeyEnabled,
		GlobalHotkeyShortcut:     state.globalHotkeyShortcut,
		AdminSaveCacheMinutes:    state.adminSaveCacheMinutes,
		AutoCheckUpdates:         state.autoCheckUpdates, AutoUpdate: state.autoUpdate, UpdateChannel: state.updateChannel, UpdateSource: state.updateSource,
		Styles:              state.styles,
		Theme:               state.themeChoice,
		CustomTheme:         customThemeName,
		PreferredLightTheme: state.preferredLightTheme,
		PreferredDarkTheme:  state.preferredDarkTheme,
		FontSize:            state.fontSize, SubFontSize: state.subFontSize, ZoomSync: state.zoomSync, TabWidth: state.tabWidth,
		Wrap: state.wrap, LineNumbers: state.showLineNumbers,
		IndentMode: state.indentMode, AutoIndent: state.autoIndent, AutoClose: state.autoClose,
		GroupLargeTypingUndo: state.groupLargeTypingUndo,
		DateTimeFormat:       state.dateTimeFormat, DateTimeReverseOrder: state.dateTimeReverse,
		ShowWhitespace: state.showWhitespace, ShowEOL: state.showEOL, ShowIndentGuides: state.showIndentGuides, ShowWrapSymbol: state.showWrapSymbol,
		ShowNonPrinting: state.showNonPrinting, ShowControls: state.showControls,
		NPCMode: state.npcMode, NPCIncludeControls: state.npcIncludeControls,
		ChangeHistoryView:     state.changeHistoryView,
		EditorFontFamily:      state.editorFontFamily,
		RainbowCSV:            state.rainbowCSV,
		AutoDetectLanguage:    state.autoDetectLanguage,
		EditorConfigEnabled:   state.editorConfigEnabled,
		StickyScrollDisabled:  !state.stickyScroll,
		FontLigaturesDisabled: !state.fontLigatures,
		SmoothScrollDisabled:  !state.smoothWheel,
		PrefsWidth:            int(state.prefsCustomWidth),
		PrefsHeight:           int(state.prefsCustomHeight),
		LeftDockWidth:         int(state.leftDockCustomWidth),
		ResultPanelHeight:     int(state.resultCustomHeight),
		FindHistory:           append([]string(nil), state.searchAssist.findHistory...),
		ReplaceHistory:        append([]string(nil), state.searchAssist.replaceHistory...),
		PipelineHistory:       append([]string(nil), state.pipelineHistory...),
		AutoSaveMode:          state.autoSave.normalizedMode(),
		AutoSaveDelayMs:       state.autoSave.delayMs,
		OnboardingDismissed:   state.onboarding.tipDismissed,
		KeymapPreset:          state.activeKeymapPreset,
		MarkdownPreviewMode:   state.markdownPreviewMode(),
		MarkdownPreviewRatio:  state.markdownSplit.ratio,
		Print:                 state.printSettings,
		WebSearch:             state.webSearch,
		Redaction:             state.redaction,
	}
}
