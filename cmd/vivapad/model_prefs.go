package main

import (
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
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
	state.preferencesBase = stored
	localPath := state.localStatePath
	if localPath == "" && state.preferencesPath != "" {
		localPath = filepath.Join(filepath.Dir(state.preferencesPath), "local-state.json")
	}
	if localPath != "" {
		if err := preferences.SaveLocal(localPath, stored.Local()); err != nil {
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
		RestorePreviousSession: state.restorePreviousSession,
		RestoreUnsavedChanges:  state.restorePreviousSession && state.restoreUnsavedChanges,
		RestoreTemporaryFiles:  state.restorePreviousSession && state.restoreTemporaryFiles,
		AdminSaveCacheMinutes:  state.adminSaveCacheMinutes,
		AutoCheckUpdates:       state.autoCheckUpdates, AutoUpdate: state.autoUpdate, UpdateChannel: state.updateChannel, UpdateSource: state.updateSource,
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
		AutoSaveMode:          state.autoSave.normalizedMode(),
		AutoSaveDelayMs:       state.autoSave.delayMs,
		OnboardingDismissed:   state.onboarding.tipDismissed,
		KeymapPreset:          state.activeKeymapPreset,
		Print:                 state.printSettings,
		WebSearch:             state.webSearch,
	}
}
