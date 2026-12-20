package preferences

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"vivapad/internal/datetime"
	"vivapad/internal/globalhotkey"
	"vivapad/internal/printing"
	"vivapad/internal/privatejson"
	"vivapad/internal/websearch"
)

const (
	maxSize = 64 << 10
	version = 13
)

type Theme string

const (
	ClassicLight Theme = "classic-light"
	ModernDark   Theme = "modern-dark"
	Monokai      Theme = "monokai"
	FollowSystem Theme = "follow-system"
)

func (theme Theme) Normalized() Theme {
	switch theme {
	case ModernDark, Monokai, FollowSystem:
		return theme
	default:
		return ClassicLight
	}
}

type State struct {
	Language                 string `json:"language,omitempty"`
	UITextSize               string `json:"ui_text_size,omitempty"`
	HeaderLayout             string `json:"header_layout,omitempty"`
	ShowTabNumbers           bool   `json:"show_tab_numbers,omitempty"`
	RestorePreviousSession   bool   `json:"restore_previous_session"`
	RestoreUnsavedChanges    bool   `json:"restore_unsaved_changes,omitempty"`
	RestoreTemporaryFiles    bool   `json:"restore_temporary_files,omitempty"`
	CloseUnsavedDraftToTrash bool   `json:"close_unsaved_draft_to_trash,omitempty"`
	GlobalHotkeyEnabled      bool   `json:"global_hotkey_enabled"`
	GlobalHotkeyShortcut     string `json:"global_hotkey_shortcut,omitempty"`
	AdminSaveCacheMinutes    int    `json:"admin_save_cache_minutes"`
	AutoCheckUpdates         bool   `json:"auto_check_updates,omitempty"`
	AutoUpdate               bool   `json:"auto_update,omitempty"`
	UpdateChannel            string `json:"update_channel,omitempty"`
	UpdateSource             string `json:"update_source,omitempty"`
	Styles                   Styles `json:"styles,omitzero"`
	Theme                    Theme  `json:"theme,omitempty"`
	CustomTheme              string `json:"custom_theme,omitempty"`
	PreferredLightTheme      string `json:"preferred_light_theme,omitempty"`
	PreferredDarkTheme       string `json:"preferred_dark_theme,omitempty"`
	FontSize                 int    `json:"font_size"`
	SubFontSize              int    `json:"sub_font_size"`
	ZoomSync                 bool   `json:"zoom_sync,omitempty"`
	TabWidth                 int    `json:"tab_width"`
	Wrap                     bool   `json:"wrap"`
	LineNumbers              bool   `json:"line_numbers"`
	AutoIndent               bool   `json:"auto_indent"`
	AutoClose                bool   `json:"auto_close"`
	IndentMode               string `json:"indent_mode"`
	DateTimeFormat           string `json:"date_time_format,omitempty"`
	DateTimeReverseOrder     bool   `json:"date_time_reverse_order,omitempty"`
	ShowWhitespace           bool   `json:"show_whitespace,omitempty"`
	ShowEOL                  bool   `json:"show_eol,omitempty"`
	ShowIndentGuides         bool   `json:"show_indent_guides,omitempty"`
	ShowWrapSymbol           bool   `json:"show_wrap_symbol,omitempty"`
	// ChangeHistoryView selects how the change history is drawn: "margin"
	// (default lane), "indicator" (in-text marks only), "both", or "off".
	ChangeHistoryView     string            `json:"change_history_view,omitempty"`
	ShowNonPrinting       bool              `json:"show_non_printing,omitempty"`
	ShowControls          bool              `json:"show_controls,omitempty"`
	NPCMode               string            `json:"npc_mode,omitempty"`
	NPCIncludeControls    bool              `json:"npc_include_controls,omitempty"`
	EditorFontFamily      string            `json:"editor_font_family,omitempty"`
	RainbowCSV            bool              `json:"rainbow_csv"`
	AutoDetectLanguage    bool              `json:"auto_detect_language"`
	EditorConfigEnabled   bool              `json:"editorconfig_enabled"`
	GroupLargeTypingUndo  bool              `json:"group_large_typing_undo"`
	StickyScrollDisabled  bool              `json:"sticky_scroll_disabled,omitempty"`
	FontLigaturesDisabled bool              `json:"font_ligatures_disabled,omitempty"`
	SmoothScrollDisabled  bool              `json:"smooth_scroll_disabled,omitempty"`
	PrefsWidth            int               `json:"prefs_width,omitempty"`
	PrefsHeight           int               `json:"prefs_height,omitempty"`
	LeftDockWidth         int               `json:"left_dock_width,omitempty"`
	ResultPanelHeight     int               `json:"result_panel_height,omitempty"`
	FindHistory           []string          `json:"find_history,omitempty"`
	ReplaceHistory        []string          `json:"replace_history,omitempty"`
	PipelineHistory       []string          `json:"pipeline_history,omitempty"`
	AutoSaveMode          string            `json:"auto_save_mode,omitempty"`
	AutoSaveDelayMs       int               `json:"auto_save_delay_ms,omitempty"`
	OnboardingDismissed   bool              `json:"onboarding_dismissed,omitempty"`
	KeymapPreset          string            `json:"keymap_preset,omitempty"`
	Print                 printing.Settings `json:"print_settings"`
	WebSearch             websearch.Config  `json:"web_search,omitzero"`
	Redaction             RedactionConfig   `json:"redaction"`
}

type diskState struct {
	Version int `json:"version"`
	State
}

func Default() State {
	return State{
		Language: "system", UITextSize: "medium",
		RestorePreviousSession: true, AdminSaveCacheMinutes: 10,
		GlobalHotkeyEnabled: true, GlobalHotkeyShortcut: globalhotkey.DefaultShortcut,
		Theme: ClassicLight, FontSize: 13, SubFontSize: 13, TabWidth: 4,
		LineNumbers: true, AutoIndent: true, AutoClose: true, IndentMode: "language",
		DateTimeFormat: datetime.DefaultFormat, ShowIndentGuides: true, ShowControls: true,
		NPCMode: "abbreviation", ChangeHistoryView: "margin",
		RainbowCSV: true, AutoDetectLanguage: true, EditorConfigEnabled: true,
		GroupLargeTypingUndo: true,
		Print:                printing.DefaultSettings(),
		Redaction:            DefaultRedaction(),
	}
}

func (state *State) defaultGeneral() {
	if state.Language == "" {
		state.Language = "system"
	}
	if state.UITextSize == "" {
		state.UITextSize = "medium"
	}
}

func (state State) validate() error {
	switch state.UpdateChannel {
	case "", "stable", "beta":
	default:
		return fmt.Errorf("invalid update channel %q", state.UpdateChannel)
	}
	switch state.UpdateSource {
	case "", "github", "cnb":
	default:
		return fmt.Errorf("invalid update source %q", state.UpdateSource)
	}
	switch state.Language {
	case "system", "zh-CN", "en":
	default:
		return fmt.Errorf("invalid interface language %q", state.Language)
	}
	switch state.UITextSize {
	case "small", "medium", "large":
	default:
		return fmt.Errorf("invalid interface text size %q", state.UITextSize)
	}
	switch state.HeaderLayout {
	case "", "compact", "minimal":
	default:
		return fmt.Errorf("invalid header layout %q", state.HeaderLayout)
	}
	if !state.RestorePreviousSession && (state.RestoreUnsavedChanges || state.RestoreTemporaryFiles) {
		return fmt.Errorf("session sub-options require restoring previous session")
	}
	if state.AdminSaveCacheMinutes < 0 || state.AdminSaveCacheMinutes > 1440 {
		return fmt.Errorf("invalid admin save cache timeout %d", state.AdminSaveCacheMinutes)
	}
	for _, theme := range []Theme{ClassicLight, ModernDark, Monokai} {
		if err := state.Styles.For(theme).Validate(); err != nil {
			return err
		}
	}
	if state.FontSize < 9 || state.FontSize > 24 || state.SubFontSize < 9 || state.SubFontSize > 24 || state.TabWidth < 1 || state.TabWidth > 16 {
		return fmt.Errorf("invalid editor size or tab width")
	}
	if state.ZoomSync && state.FontSize != state.SubFontSize {
		return fmt.Errorf("synchronized zoom sizes differ")
	}
	if state.IndentMode != "language" && state.IndentMode != "tabs" && state.IndentMode != "spaces" {
		return fmt.Errorf("invalid indent mode %q", state.IndentMode)
	}
	if state.NPCMode != "identity" && state.NPCMode != "abbreviation" && state.NPCMode != "codepoint" {
		return fmt.Errorf("invalid non-printing representation mode %q", state.NPCMode)
	}
	switch state.ChangeHistoryView {
	case "", "margin", "indicator", "both", "off":
	default:
		return fmt.Errorf("invalid change history view %q", state.ChangeHistoryView)
	}
	if err := datetime.ValidatePattern(state.DateTimeFormat); err != nil {
		return err
	}
	if utf8.RuneCountInString(state.EditorFontFamily) > 128 {
		return fmt.Errorf("editor font family exceeds 128 characters")
	}
	for _, r := range state.EditorFontFamily {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("invalid control character in editor font family")
		}
	}
	for _, themeName := range []string{state.CustomTheme, state.PreferredLightTheme, state.PreferredDarkTheme} {
		if utf8.RuneCountInString(themeName) > 128 {
			return fmt.Errorf("theme name exceeds 128 characters")
		}
		for _, r := range themeName {
			if r < 0x20 || r == 0x7f {
				return fmt.Errorf("invalid control character in theme name")
			}
		}
	}
	for _, dim := range []int{state.PrefsWidth, state.PrefsHeight, state.LeftDockWidth, state.ResultPanelHeight} {
		if dim < 0 || dim > 4000 {
			return fmt.Errorf("invalid remembered layout dimension %d", dim)
		}
	}
	if err := validateSearchHistory("find", state.FindHistory); err != nil {
		return err
	}
	if err := validateSearchHistory("replace", state.ReplaceHistory); err != nil {
		return err
	}
	if err := validateSearchHistory("pipeline", state.PipelineHistory); err != nil {
		return err
	}
	if strings.TrimSpace(state.GlobalHotkeyShortcut) != "" {
		if _, err := globalhotkey.Parse(state.GlobalHotkeyShortcut); err != nil {
			return fmt.Errorf("invalid global hotkey %q: %w", state.GlobalHotkeyShortcut, err)
		}
	}
	switch state.AutoSaveMode {
	case "", "off", "afterDelay", "onFocusChange":
	default:
		return fmt.Errorf("invalid auto-save mode %q", state.AutoSaveMode)
	}
	if state.AutoSaveDelayMs != 0 && (state.AutoSaveDelayMs < 500 || state.AutoSaveDelayMs > 30000) {
		return fmt.Errorf("invalid auto-save delay %d", state.AutoSaveDelayMs)
	}
	switch state.KeymapPreset {
	case "", "notepad++", "vscode", "sublime", "jetbrains":
	default:
		return fmt.Errorf("invalid keymap preset %q", state.KeymapPreset)
	}
	if err := state.Print.Validate(); err != nil {
		return err
	}
	return state.WebSearch.Validate()
}

func validateSearchHistory(kind string, entries []string) error {
	if len(entries) > 20 {
		return fmt.Errorf("%s history exceeds 20 entries", kind)
	}
	for _, entry := range entries {
		if len(entry) > 512 {
			return fmt.Errorf("%s history entry exceeds 512 bytes", kind)
		}
	}
	return nil
}

func Load(path string) (State, error) {
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return State{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return State{}, err
	}
	if info.Size() > maxSize {
		return State{}, fmt.Errorf("settings exceed 64 KiB")
	}
	decoder := json.NewDecoder(io.LimitReader(file, maxSize))
	decoder.DisallowUnknownFields()
	var stored diskState
	if err := decoder.Decode(&stored); err != nil {
		return State{}, err
	}
	var extra json.RawMessage
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return State{}, fmt.Errorf("settings have trailing data")
	}
	if stored.Version < 1 || stored.Version > version {
		return State{}, fmt.Errorf("unsupported settings version %d", stored.Version)
	}
	if stored.Version == 1 {
		stored.State.SubFontSize = stored.State.FontSize
		stored.State.ZoomSync = false
	}
	if stored.Version < 3 {
		stored.State.Print = printing.DefaultSettings()
	}
	if stored.Version < 4 {
		stored.State.ShowIndentGuides = true
	}
	if stored.Version < 5 {
		stored.State.ShowControls = true
	}
	if stored.Version < 6 {
		// Older files had no setting: keep the margin on, as it was before.
		stored.State.ChangeHistoryView = "margin"
	}
	if stored.Version < 10 {
		stored.State.RestorePreviousSession = true
		stored.State.RestoreUnsavedChanges = false
		stored.State.RestoreTemporaryFiles = false
	}
	if stored.Version < 11 {
		stored.State.AdminSaveCacheMinutes = 10
	}
	if stored.Version < 12 {
		stored.State.RainbowCSV = true
		stored.State.AutoDetectLanguage = true
		stored.State.EditorConfigEnabled = true
	}
	if stored.Version < 13 {
		stored.State.CloseUnsavedDraftToTrash = false
		stored.State.GlobalHotkeyEnabled = true
		stored.State.GlobalHotkeyShortcut = globalhotkey.DefaultShortcut
		stored.State.Redaction = DefaultRedaction()
	}
	if stored.State.DateTimeFormat == "" {
		stored.State.DateTimeFormat = datetime.DefaultFormat
	}
	if stored.State.NPCMode == "" {
		stored.State.NPCMode = "abbreviation"
	}
	stored.State.Theme = stored.State.Theme.Normalized()
	stored.State.defaultGeneral()
	if err := stored.State.validate(); err != nil {
		return State{}, err
	}
	return stored.State, nil
}

func Save(path string, state State) error {
	state.Theme = state.Theme.Normalized()
	state.defaultGeneral()
	if err := state.validate(); err != nil {
		return err
	}
	data, err := json.Marshal(diskState{Version: version, State: state})
	if err != nil {
		return err
	}
	directory := filepath.Dir(path)
	if err := os.MkdirAll(directory, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(directory)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("settings directory is not a regular directory")
	}
	if err := os.Chmod(directory, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(directory, ".vivapad-settings-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return privatejson.Replace(file.Name(), path)
}
