package main

import (
	"errors"

	"vivapad/internal/preferences"
)

func (state *model) applyPreferences(stored preferences.State) {
	state.language, state.uiTextSize = stored.Language, stored.UITextSize
	state.showTabNumbers, state.autoCheckUpdates, state.autoUpdate = stored.ShowTabNumbers, stored.AutoCheckUpdates, stored.AutoUpdate
	state.restorePreviousSession = stored.RestorePreviousSession
	state.restoreUnsavedChanges = stored.RestorePreviousSession && stored.RestoreUnsavedChanges
	state.restoreTemporaryFiles = stored.RestorePreviousSession && stored.RestoreTemporaryFiles
	state.updateChannel = stored.UpdateChannel
	if state.updateChannel == "" {
		state.updateChannel = defaultUpdateChannel()
	}
	state.resolveInterfaceLanguage()
	state.themeChoice = stored.Theme.Normalized()
	state.styles = stored.Styles
	state.fontSize, state.subFontSize, state.zoomSync, state.tabWidth = stored.FontSize, stored.SubFontSize, stored.ZoomSync, stored.TabWidth
	state.wrap, state.showLineNumbers = stored.Wrap, stored.LineNumbers
	state.indentMode, state.autoIndent, state.autoClose = stored.IndentMode, stored.AutoIndent, stored.AutoClose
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
}

func (state *model) savePreferences() error {
	if state.preferencesPath == "" {
		state.notice = "Settings not saved: storage unavailable"
		return errors.New("settings storage unavailable")
	}
	stored := state.currentPreferences()
	if err := preferences.Save(state.preferencesPath, stored); err != nil {
		state.notice = "Settings not saved: " + err.Error()
		return err
	}
	return nil
}

func (state *model) currentPreferences() preferences.State {
	return preferences.State{
		Language: state.language, UITextSize: state.uiTextSize, ShowTabNumbers: state.showTabNumbers,
		RestorePreviousSession: state.restorePreviousSession,
		RestoreUnsavedChanges:  state.restorePreviousSession && state.restoreUnsavedChanges,
		RestoreTemporaryFiles:  state.restorePreviousSession && state.restoreTemporaryFiles,
		AutoCheckUpdates:       state.autoCheckUpdates, AutoUpdate: state.autoUpdate, UpdateChannel: state.updateChannel,
		Styles:   state.styles,
		Theme:    state.themeChoice,
		FontSize: state.fontSize, SubFontSize: state.subFontSize, ZoomSync: state.zoomSync, TabWidth: state.tabWidth,
		Wrap: state.wrap, LineNumbers: state.showLineNumbers,
		IndentMode: state.indentMode, AutoIndent: state.autoIndent, AutoClose: state.autoClose,
		DateTimeFormat: state.dateTimeFormat, DateTimeReverseOrder: state.dateTimeReverse,
		ShowWhitespace: state.showWhitespace, ShowEOL: state.showEOL, ShowIndentGuides: state.showIndentGuides, ShowWrapSymbol: state.showWrapSymbol,
		ShowNonPrinting: state.showNonPrinting, ShowControls: state.showControls,
		NPCMode: state.npcMode, NPCIncludeControls: state.npcIncludeControls,
		ChangeHistoryView: state.changeHistoryView,
		Print:             state.printSettings,
		WebSearch:         state.webSearch,
	}
}
