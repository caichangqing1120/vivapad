package main

import (
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/preferences"
	"vivapad/internal/sharepack"
)

var (
	preferencesRedactionID        = tree.ID(page, "preferences-redaction")
	preferencesRedactionEnabledID = tree.ID(page, "preferences-redaction-enabled")
	preferencesRedactionRuleScope = tree.Sub(page, tree.Name("preferences-redaction-rules"))
	preferencesStylesID           = tree.ID(page, "preferences-styles")
	preferencesStyleColorScope    = tree.Sub(page, tree.Name("preferences-style-colors"))
	preferencesStyleResetID       = tree.ID(page, "preferences-style-reset")
	preferencesSyncID             = tree.ID(page, "preferences-sync")
	preferencesSyncChooseID       = tree.ID(page, "preferences-sync-choose")
	preferencesSyncResetID        = tree.ID(page, "preferences-sync-reset")
)

var styleZhLabels = [...]string{"背景", "前景", "关键字", "字符串", "注释", "数字", "函数"}

func (state *model) prefStyleField(id gfx.ID) bool {
	if state.preferencesPage != preferencesStylesPage {
		return false
	}
	for index := range state.prefStyleFields {
		if id == preferencesStyleColorScope.At(index) {
			return true
		}
	}
	return false
}

func (state *model) syncPrefStyleFields() {
	theme := state.concreteStyleTheme()
	if state.prefStyleLoaded && state.prefStyleTheme == theme && state.prefStyleFields[0] != nil {
		return
	}
	colors := state.styles.For(theme)
	for index := range state.prefStyleFields {
		state.prefStyleFields[index] = text.NewEditor(colors[index])
	}
	state.prefStyleTheme = theme
	state.prefStyleLoaded = true
}

func (state *model) updatePrefStyleColor(index int, value string) {
	if index < 0 || index >= len(state.prefStyleFields) {
		return
	}
	value = strings.ToUpper(strings.TrimSpace(value))
	if value != "" {
		if _, ok := preferences.ParseStyleColor(value); !ok {
			state.preferencesNotice = state.tr("Use #RRGGBB or leave empty for the default", "请输入 #RRGGBB 格式颜色，或留空以使用默认值")
			return
		}
	}
	theme := state.prefStyleTheme
	colors := state.styles.For(theme)
	colors[index] = value
	*state.styles.ForTheme(theme) = colors
	state.preferencesNotice = ""
	if err := state.savePreferences(); err != nil {
		state.preferencesNotice = state.tr("Could not save preferences", "无法保存设置") + ": " + err.Error()
	}
}

func (state *model) resetPrefStyles() {
	state.syncPrefStyleFields()
	theme := state.prefStyleTheme
	*state.styles.ForTheme(theme) = preferences.StyleColors{}
	for index := range state.prefStyleFields {
		state.prefStyleFields[index] = text.NewEditor("")
	}
	state.preferencesNotice = ""
	if err := state.savePreferences(); err != nil {
		state.preferencesNotice = state.tr("Could not save preferences", "无法保存设置") + ": " + err.Error()
		return
	}
	state.preferencesNotice = state.tr("Default token colors restored", "已恢复默认配色")
}

func (state *model) prefStyleTextInput(id gfx.ID) *app.TextInput {
	if !state.prefStyleField(id) {
		return nil
	}
	state.syncPrefStyleFields()
	for index, editor := range state.prefStyleFields {
		if id != preferencesStyleColorScope.At(index) || editor == nil {
			continue
		}
		return &app.TextInput{State: app.TextStateOf(editor), OnEvent: func(event app.TextEvent) (app.TextState, error) {
			if event.Kind == app.TextCommandEvent && (event.Command == app.TextInsertNewline || event.Command == app.TextInsertLineBreak) {
				return app.TextStateOf(editor), nil
			}
			event.Apply(editor)
			if event.Kind != app.TextSetSelection {
				if _, composing := editor.Composition(); !composing {
					state.updatePrefStyleColor(index, editor.String())
				}
			}
			return app.TextStateOf(editor), nil
		}}
	}
	return nil
}

func (state *model) paintRedactionPreferences(canvas *gfx.Canvas, body gfx.Rect, height float32) {
	rows := float32(6)
	height = min(float32(44), max(float32(26), (body.Height-settingsCardGap)/rows))
	card := state.settingsCard(canvas, body, height*rows)
	enabledLabel := state.tr("Enable local smart redaction", "启用本地智能脱敏")
	if state.paintPreferenceToggle(canvas, preferencesRedactionEnabledID, card.row(canvas, 0, height), enabledLabel, enabledLabel, state.redaction.Enabled) {
		state.redaction.Enabled = !state.redaction.Enabled
		state.saveGeneralPreferences()
		state.invalidator.Invalidate()
	}
	rules := []struct {
		label string
		value *bool
	}{
		{state.tr("Bearer tokens & JWT", "Bearer 令牌与 JWT"), &state.redaction.Rules.BearerJWT},
		{state.tr("Credential assignments", "凭据赋值"), &state.redaction.Rules.CredentialAssignments},
		{state.tr("IP addresses", "IP 地址"), &state.redaction.Rules.IP},
		{state.tr("Email addresses", "邮箱地址"), &state.redaction.Rules.Email},
		{state.tr("Phone numbers", "电话号码"), &state.redaction.Rules.Phone},
	}
	for index, rule := range rules {
		id := preferencesRedactionRuleScope.At(index)
		row := card.row(canvas, float32(index+1)*height, height)
		if state.paintPreferenceToggle(canvas, id, row, rule.label, rule.label, *rule.value) {
			*rule.value = !*rule.value
			state.saveGeneralPreferences()
		}
	}
}

func (state *model) paintStylePreferences(canvas *gfx.Canvas, body gfx.Rect, height float32) {
	state.syncPrefStyleFields()
	palette := state.palette()
	surface := state.settingsColors()
	rows := float32(len(styleLabels) + 1)
	height = min(float32(42), max(float32(26), (body.Height-settingsCardGap)/rows))
	card := state.settingsCard(canvas, body, height*rows)
	theme := state.prefStyleTheme
	inputTheme := state.uiTheme()
	inputTheme.Metrics.ControlHeight, inputTheme.Metrics.FontSizeM, inputTheme.Metrics.RadiusControl = min(float32(26), max(float32(20), height-6)), state.interfaceSize(11), 6
	inputTheme.Border, inputTheme.Ring = surface.btnBorder, palette.accent
	inputTheme.Background, inputTheme.Foreground = palette.inputBackground, palette.text
	inputTheme.MutedForeground = palette.muted
	for index, label := range styleLabels {
		row := card.row(canvas, float32(index)*height, height)
		controlW := min(float32(170), max(float32(118), row.Width*0.46))
		control := settingsControl(row, controlW, min(float32(28), max(float32(22), height-4)))
		state.settingsRowLabel(canvas, state.tr(label, styleZhLabels[index]), row, control)
		swatch := gfx.Rect{X: control.X, Y: control.Y + (control.Height-20)/2, Width: 20, Height: 20}
		canvas.RoundedBorder(swatch, 5, 1, surface.border, surface.tile)
		if color, ok := preferences.ParseStyleColor(state.styles.For(theme)[index]); ok {
			canvas.Rounded(swatch.Inset(gfx.All(2)), 3, gfx.RGB24(color))
		}
		inputRect := gfx.Rect{X: swatch.X + 26, Y: control.Y, Width: control.Width - 26, Height: control.Height}
		id := preferencesStyleColorScope.At(index)
		value := state.prefStyleFields[index].String()
		placeholder := state.tr("Default", "默认")
		components.PaintInput(canvas, inputTheme, inputRect, components.InputSnapshot{
			ID: id, Label: state.tr(label, styleZhLabels[index]) + " " + state.tr("color", "颜色"),
			Placeholder: placeholder, Value: value, PlatformEditing: canvas.Focused() == id,
		})
	}
	resetRow := card.row(canvas, float32(len(styleLabels))*height, height)
	resetLabel := state.tr("Reset", "恢复默认")
	resetControl := settingsControl(resetRow, max(float32(76), state.settingsButtonWidth(canvas, resetLabel)), min(float32(26), max(float32(20), height-6)))
	state.settingsRowLabel(canvas, state.tr("Restore default token colors", "恢复默认配色"), resetRow, resetControl)
	if state.settingsButton(canvas, preferencesStyleResetID, resetControl, resetLabel, false) {
		state.resetPrefStyles()
	}
}

func (state *model) syncConfigFolderDir() string {
	if dir := state.storageLayout().SettingsDir; dir != "" {
		return dir
	}
	if state.sessionPath != "" {
		return filepath.Dir(state.sessionPath)
	}
	return defaultBaseConfigDir()
}

func (state *model) paintSyncPreferences(canvas *gfx.Canvas, body gfx.Rect, height float32) {
	palette := state.palette()
	rows := float32(3)
	height = min(float32(52), max(float32(32), (body.Height-settingsCardGap)/rows))
	card := state.settingsCard(canvas, body, height*rows)
	state.settingsRowTitleSubtitle(canvas,
		state.tr("Config sync folder", "配置同步目录"),
		state.tr("Shared folder for iCloud / OneDrive / Git", "用于 iCloud / OneDrive / Git 的共享配置目录"),
		card.row(canvas, 0, height), gfx.Rect{X: card.bounds.X + card.bounds.Width, Width: 0})
	pathRow := card.row(canvas, height, height)
	activeDir := state.syncConfigFolderDir()
	canvas.Label(fitMiddleMonoPath(activeDir, pathRow.Width-4, state.interfaceSize(10.5)),
		gfx.Rect{X: pathRow.X, Y: pathRow.Y + (pathRow.Height-18)/2, Width: pathRow.Width, Height: 18},
		gfx.TextStyle{Size: state.interfaceSize(10.5), Mono: true, Color: palette.muted})
	buttonRow := card.row(canvas, height*2, height)
	chooseLabel := state.tr("Choose Folder", "选择目录")
	resetLabel := state.tr("Reset", "恢复默认")
	btnH := min(float32(28), max(float32(22), height-8))
	btnY := buttonRow.Y + (buttonRow.Height-btnH)/2
	resetW := max(float32(66), state.settingsButtonWidth(canvas, resetLabel))
	chooseW := max(float32(100), state.settingsButtonWidth(canvas, chooseLabel))
	resetRect := gfx.Rect{X: buttonRow.X + buttonRow.Width - resetW, Y: btnY, Width: resetW, Height: btnH}
	chooseRect := gfx.Rect{X: resetRect.X - 8 - chooseW, Y: btnY, Width: chooseW, Height: btnH}
	state.settingsRowLabel(canvas, state.tr("Sync location", "同步位置"), buttonRow, chooseRect)
	if state.settingsButton(canvas, preferencesSyncChooseID, chooseRect, chooseLabel, false) {
		canvas.AfterPaint(func() {
			if folder, err := state.openDirectoryNative(app.OpenDirectoryOptions{Title: state.tr("Choose Sync Config Folder", "选择配置同步目录")}); err == nil && strings.TrimSpace(folder) != "" {
				if serr := sharepack.SetSyncConfigDir(defaultBaseConfigDir(), folder); serr != nil {
					state.preferencesNotice = serr.Error()
				} else {
					state.preferencesNotice = state.tr("Sync folder saved (takes effect on next restart)", "已设置同步目录，下次重启生效")
					state.showToast(state.preferencesNotice)
				}
				state.invalidator.Invalidate()
			}
		})
	}
	if state.settingsButton(canvas, preferencesSyncResetID, resetRect, resetLabel, false) {
		if serr := sharepack.SetSyncConfigDir(defaultBaseConfigDir(), ""); serr != nil {
			state.preferencesNotice = serr.Error()
		} else {
			state.preferencesNotice = state.tr("Reset to default config folder", "已恢复默认配置目录")
		}
	}
}
