package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"vivapad/internal/syntax"
	"vivapad/internal/themeimport"
)

const (
	importVSCodeThemeCommand = "Import VS Code Theme..."
	nordicMistThemeCommand   = "Theme: Nordic Mist"
	solarizedThemeCommand    = "Theme: Solarized Atelier"
	tokyoTwilightCommand     = "Theme: Tokyo Twilight"
	catppuccinSlateCommand   = "Theme: Catppuccin Slate"
)

func (state *model) customThemesPath() string {
	if state == nil || state.sessionPath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(state.sessionPath), "custom-themes.json")
}

func (state *model) loadSavedCustomThemes() {
	path := state.customThemesPath()
	if path == "" {
		return
	}
	if themes, err := themeimport.LoadCustomThemes(path); err == nil {
		state.customThemes = themes
	}
}

func (state *model) allPortableThemes() []themeimport.Theme {
	out := themeimport.CuratedThemes()
	out = append(out, state.customThemes...)
	return out
}

func (state *model) applyPortableThemeByName(name string) bool {
	for _, th := range state.allPortableThemes() {
		if strings.EqualFold(th.Name, name) {
			cp := th
			state.activeCustomTheme = &cp
			if th.IsDark() {
				state.renderTheme = syntax.ModernDark
			} else {
				state.renderTheme = syntax.ClassicLight
			}
			state.activeCustomPalette = buildPaletteFromPortable(th)
			state.editorStyle = nil
			state.showToast(fmt.Sprintf(state.tr("Theme switched to %s", "已切换主题：%s"), th.Name))
			state.invalidator.Invalidate()
			return true
		}
	}
	return false
}

func (state *model) clearPortableTheme() {
	state.activeCustomTheme = nil
	state.activeCustomPalette = nil
}

func (state *model) importVSCodeThemeFromFile(path string) error {
	th, err := themeimport.ImportFile(path)
	if err != nil {
		return err
	}
	replaced := false
	for i := range state.customThemes {
		if strings.EqualFold(state.customThemes[i].Name, th.Name) {
			state.customThemes[i] = th
			replaced = true
			break
		}
	}
	if !replaced {
		state.customThemes = append(state.customThemes, th)
	}
	if savePath := state.customThemesPath(); savePath != "" {
		_ = themeimport.SaveCustomThemes(savePath, state.customThemes)
	}
	state.applyPortableThemeByName(th.Name)
	return nil
}

func (state *model) requestImportVSCodeTheme() {
	paths, err := state.openFilesNative(app.OpenFileOptions{
		Title:         state.tr("Import VS Code Theme (.json / .jsonc)", "导入 VS Code 主题（.json / .jsonc）"),
		AllowMultiple: false,
	})
	if err != nil || len(paths) == 0 || strings.TrimSpace(paths[0]) == "" {
		return
	}
	if err := state.importVSCodeThemeFromFile(paths[0]); err != nil {
		state.notice = state.tr("Theme import failed: ", "主题导入失败：") + err.Error()
		return
	}
}

func buildPaletteFromPortable(th themeimport.Theme) *themePalette {
	var base themePalette
	if th.IsDark() {
		base = modernPalette
	} else {
		base = classicPalette
	}
	set := func(dst *gfx.Color, hex string) {
		if c, ok := themeimport.ParseHex(hex); ok {
			*dst = c
		}
	}
	set(&base.editorBackground, th.EditorBG)
	set(&base.editorForeground, th.EditorFG)
	set(&base.text, th.EditorFG)
	set(&base.menuBar, th.ChromeBG)
	set(&base.toolbarBar, th.ChromeBG)
	set(&base.statusBar, th.ChromeBG)
	set(&base.dock, th.DockBG)
	set(&base.mapBackground, th.DockBG)
	set(&base.tabs, th.ChromeBG)
	set(&base.tab, th.TabBG)
	set(&base.activeTab, th.ActiveTabBG)
	set(&base.toolbar, th.ActiveTabBG)
	set(&base.popup, th.ActiveTabBG)
	set(&base.inputBackground, th.ActiveTabBG)
	set(&base.border, th.Border)
	set(&base.chromeLine, th.Border)
	set(&base.toolbarSeparator, th.Border)
	set(&base.gutter, th.GutterBG)
	set(&base.gutterForeground, th.GutterFG)
	set(&base.selection, th.SelectionBG)
	set(&base.selectedRow, th.SelectionBG)
	set(&base.accent, th.Accent)
	set(&base.toolbarFocus, th.Accent)
	set(&base.pin, th.Accent)
	set(&base.bookmark, th.Accent)
	set(&base.muted, th.Muted)
	set(&base.hover, th.HoverBG)
	set(&base.toolbarHover, th.HoverBG)
	return &base
}

func (state *model) mergedCustomStyleTokens(base map[gfx.Color]gfx.Color) map[gfx.Color]gfx.Color {
	if state.activeCustomTheme == nil {
		return base
	}
	out := state.activeCustomTheme.TokenColorMap()
	for k, v := range base {
		out[k] = v
	}
	return out
}
