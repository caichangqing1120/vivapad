package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/external"
	"vivapad/internal/preferences"
	"vivapad/internal/privilegedsave"
	"vivapad/internal/syntax"
)

const (
	preferencesEditingPage = iota
	preferencesViewPage
	preferencesPrintPage
	preferencesPrintBandsPage
	preferencesPrintFontPage
	preferencesSymbolsPage
	preferencesGeneralPage
	preferencesSessionPage
	preferencesShortcutsPage
	preferencesAboutPage
	preferencesRedactionPage
	preferencesStylesPage
	preferencesSyncPage
)

var (
	preferencesFontFamilyID   = tree.ID(page, "preferences-font-family")
	preferencesAutoDetectID   = tree.ID(page, "preferences-auto-detect-lang")
	preferencesEditorConfigID = tree.ID(page, "preferences-editorconfig")
	preferencesRainbowCSVID   = tree.ID(page, "preferences-rainbow-csv")
	preferencesGeneralID      = tree.ID(page, "preferences-general")
	preferencesSessionID      = tree.ID(page, "preferences-session")
	preferencesShortcutsID    = tree.ID(page, "preferences-shortcuts")
	preferencesAboutID        = tree.ID(page, "preferences-about-updates")
	interfaceLanguageScope    = tree.Sub(page, tree.Name("preferences-interface-language"))
	interfaceSizeScope        = tree.Sub(page, tree.Name("preferences-interface-size"))
	tabNumbersID              = tree.ID(page, "preferences-tab-numbers")
	restorePreviousSessionID  = tree.ID(page, "preferences-restore-previous-session")
	restoreUnsavedChangesID   = tree.ID(page, "preferences-restore-unsaved-changes")
	restoreTemporaryFilesID   = tree.ID(page, "preferences-restore-temporary-files")
	closeUnsavedDraftTrashID  = tree.ID(page, "preferences-close-unsaved-draft-trash")
	globalHotkeyEnabledID     = tree.ID(page, "preferences-global-hotkey-enabled")
	globalHotkeyInputID       = tree.ID(page, "preferences-global-hotkey-input")
	globalHotkeyApplyID       = tree.ID(page, "preferences-global-hotkey-apply")
	adminSaveCacheScope       = tree.Sub(page, tree.Name("preferences-admin-save-cache"))
	adminSaveCacheInputID     = tree.ID(page, "preferences-admin-save-cache-input")
	adminSaveCacheApplyID     = tree.ID(page, "preferences-admin-save-cache-apply")
	clearAdminSessionID       = tree.ID(page, "preferences-clear-admin-session")
	autoCheckUpdatesID        = tree.ID(page, "preferences-auto-check-updates")
	installCLIPrefID          = tree.ID(page, "preferences-install-cli")
	openShortcutMapperPrefID  = tree.ID(page, "preferences-open-shortcut-mapper")
	openConfigFolderID        = tree.ID(page, "preferences-open-config-folder")
	resetPreferencesID        = tree.ID(page, "preferences-reset")
	confirmResetPreferencesID = tree.ID(page, "preferences-confirm-reset")
	cancelResetPreferencesID  = tree.ID(page, "preferences-cancel-reset")
)

func (state *model) numberedTabName(name string, index int) string {
	if state.showTabNumbers && index < 9 {
		return strconv.Itoa(index+1) + "  " + name
	}
	return name
}

func (state *model) selectNumberedTab(index int, target gfx.ID) gfx.EventResult {
	pane := state.activePane
	if target == editorID || target == rightEditorID {
		pane = paneForTarget(target)
	}
	docs := state.space.Documents
	if state.splitEnabled {
		docs = state.paneTabs(pane)
	}
	if index >= len(docs) {
		return gfx.EventResult{Handled: true}
	}
	state.cancelLiveComposition()
	state.activatePane(pane)
	state.space.Select(state.documentIndex(docs[index]))
	state.paneDocs[pane] = docs[index]
	state.closeAllMenus()
	return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}
}

func (state *model) escapePreferences() {
	if state.resetPreferencesPending {
		state.resetPreferencesPending = false
		return
	}
	if state.preferencesPage == preferencesShortcutsPage && state.prefMapper != nil && state.prefMapper.capturing {
		state.prefMapper.capturing = false
		state.prefMapper.message = ""
		return
	}
	if state.preferencesSearch != nil && state.preferencesSearch.String() != "" {
		state.preferencesSearch = text.NewEditor("")
		state.preferencesScrollY = 0
		return
	}
	state.closePreferences()
}

func (state *model) paintGeneralPreferences(canvas *gfx.Canvas, body gfx.Rect, height float32) {
	palette := state.palette()
	if state.resetPreferencesPending {
		card := state.settingsCard(canvas, body, 64+height)
		message := card.row(canvas, 0, 64)
		title := gfx.Rect{X: message.X, Y: message.Y + 10, Width: message.Width, Height: 24}
		state.settingsLabel(canvas, state.tr("Restore default preferences?", "恢复默认设置？"), title, palette.text, 13, gfx.WeightSemibold)
		title.Y += 24
		state.interfaceLabel(canvas, state.tr("Documents and shortcuts are not changed.", "不会更改文档和快捷键。"), title, palette.muted, 11)
		row := card.row(canvas, 64, height)
		confirmLabel := state.tr("Restore Defaults", "恢复默认设置")
		confirm := settingsControl(row, state.settingsButtonWidth(canvas, confirmLabel), 28)
		row.Width -= confirm.Width + 8
		if state.settingsButton(canvas, confirmResetPreferencesID, confirm, confirmLabel, true) {
			state.resetPreferences()
		}
		if state.settingsButton(canvas, cancelResetPreferencesID, settingsControl(row, 80, 28), state.tr("Cancel", "取消"), false) {
			state.resetPreferencesPending = false
		}
		return
	}
	paintInterfaceRows := func(card settingsCard, h float32) {
		state.interfaceChoices(canvas, card.row(canvas, 0, h), state.tr("Interface language", "界面语言"), interfaceLanguageScope,
			[]string{state.tr("Follow System", "跟随系统"), "简体中文", "English"}, []string{"system", "zh-CN", "en"}, &state.language)
		state.interfaceChoices(canvas, card.row(canvas, h, h), state.tr("Interface text size", "界面文字大小"), interfaceSizeScope,
			[]string{state.tr("Small", "小"), state.tr("Medium", "中"), state.tr("Large", "大")}, []string{"small", "medium", "large"}, &state.uiTextSize)
		state.generalToggle(canvas, tabNumbersID, card.row(canvas, h*2, h), state.tr("Show tab numbers", "显示标签序号"), &state.showTabNumbers)
	}
	if body.Height >= 400 && body.Width >= 480 {
		body.Y += state.settingsSectionHeading(canvas, body, state.tr("Interface & Startup", "界面与启动"))
		showWinShell := shellIntegrationEnabledFn()
		h1, hSub := float32(48), float32(56)
		cardGap := float32(18)
		if showWinShell {
			h1, hSub = 41, 48
			cardGap = 12
		}
		cardH := h1*3 + hSub*3
		if showWinShell {
			cardH = h1*3 + hSub*4
		}
		card := state.settingsCard(canvas, body, cardH)
		paintInterfaceRows(card, h1)
		cliRow := card.row(canvas, h1*3, hSub)
		cliLabel := state.tr("Install vp", "安装 vp")
		cliBtn := settingsControl(cliRow, state.settingsButtonWidth(canvas, cliLabel), 28)
		state.settingsRowTitleSubtitle(canvas,
			state.tr("Terminal CLI companion (vp)", "终端命令行工具 (vp)"),
			state.tr("Auto-install vp and configure PATH to open files, diffs, or piped stdin", "自动安装 vp 并配置 PATH，在终端快速打开文件、对比或读取管道内容"),
			cliRow, cliBtn)
		if state.settingsButton(canvas, installCLIPrefID, cliBtn, cliLabel, false) {
			state.installCLICommandAction()
			state.preferencesNotice = state.notice
		}
		rowY := h1*3 + hSub
		if showWinShell {
			state.paintWindowsShellIntegrationRow(canvas, card.row(canvas, rowY, hSub))
			rowY += hSub
		}
		state.paintGlobalHotkeyPreferenceRows(canvas, card.row(canvas, rowY, hSub), card.row(canvas, rowY+hSub, hSub))
		body.Y += cardH + cardGap
		headingH2 := state.settingsSectionHeading(canvas, body, state.tr("Configuration & Reset", "配置与恢复"))
		body.Y += headingH2

		surface := state.settingsColors()
		tileGap := float32(10)
		tileW := (body.Width - tileGap) / 2
		tileH := min(float32(124), max(96, body.Height-cardH-cardGap-headingH2-28))
		actions := [2]struct {
			id       gfx.ID
			icon     gfx.Icon
			title    string
			subtitle string
			danger   bool
		}{
			{openConfigFolderID, folderIcon, state.tr("Config Folder", "打开配置目录"), state.tr("Local JSON configs", "浏览本地配置文件"), false},
			{resetPreferencesID, historyIcon, state.tr("Reset Defaults", "恢复默认设置"), state.tr("Keep docs & keys", "重置偏好并保留文档"), true},
		}
		for i, act := range actions {
			tile := gfx.Rect{X: body.X + float32(i)*(tileW+tileGap), Y: body.Y, Width: tileW, Height: tileH}
			bg, borderCol := surface.card, surface.border
			if canvas.Hovered() == act.id {
				bg, borderCol = surface.tile, surface.accentBorder
			}
			if canvas.FocusVisible() == act.id {
				borderCol = surface.accent
			}
			if state.renderTheme == syntax.ClassicLight {
				canvas.Elevate(tile, 12, gfx.ShadowXS)
			}
			canvas.RoundedBorder(tile, 12, 1, borderCol, bg)
			badgeBg, iconTint := surface.accentSoft, surface.accent
			if act.danger {
				badgeBg = surface.tile
				iconTint = palette.warning
			}
			badge := gfx.Rect{X: tile.X + 14, Y: tile.Y + 14, Width: 30, Height: 30}
			canvas.Rounded(badge, 8, badgeBg)
			canvas.DrawIcon(act.icon, badge.Inset(gfx.All(7)), iconTint)
			canvas.DrawIcon(externalIcon, gfx.Rect{X: tile.X + tile.Width - 24, Y: tile.Y + 18, Width: 11, Height: 11}, palette.muted)
			state.settingsLabel(canvas, act.title, gfx.Rect{X: tile.X + 14, Y: tile.Y + 52, Width: tile.Width - 28, Height: 20}, palette.text, 13, gfx.WeightSemibold)
			state.interfaceLabel(canvas, act.subtitle, gfx.Rect{X: tile.X + 14, Y: tile.Y + 74, Width: tile.Width - 28, Height: 16}, palette.muted, 10.5)
			if hitButton(canvas, act.id, tile, act.title) {
				switch act.id {
				case openConfigFolderID:
					state.openConfigFolder()
				case resetPreferencesID:
					state.resetPreferencesPending = true
				}
			}
		}
		return
	}
	showWinShell := shellIntegrationEnabledFn()
	totalRows := float32(7)
	if showWinShell {
		totalRows = 8
	}
	height = min(height, max(24, (body.Height-settingsCardGap)/totalRows))
	card := state.settingsCard(canvas, body, height*3)
	paintInterfaceRows(card, height)
	body.Y += height*3 + settingsCardGap
	actionRows := float32(4)
	if showWinShell {
		actionRows = 5
	}
	card = state.settingsCard(canvas, body, height*actionRows)
	rowTop := float32(0)
	if showWinShell {
		state.paintWindowsShellIntegrationRow(canvas, card.row(canvas, rowTop, height))
		rowTop += height
	}
	state.paintGlobalHotkeyPreferenceRows(canvas, card.row(canvas, rowTop, height), card.row(canvas, rowTop+height, height))
	rowTop += height * 2
	if state.settingsAction(canvas, card.row(canvas, rowTop, height), state.tr("Configuration", "配置文件"), openConfigFolderID, state.tr("Open Config Folder", "打开配置目录")) {
		state.openConfigFolder()
	}
	if state.settingsAction(canvas, card.row(canvas, rowTop+height, height), state.tr("Default preferences", "默认设置"), resetPreferencesID, state.tr("Reset Defaults", "恢复默认设置")) {
		state.resetPreferencesPending = true
	}
}

func (state *model) paintGlobalHotkeyPreferenceRows(canvas *gfx.Canvas, toggleRow, shortcutRow gfx.Rect) {
	if state.globalHotkeyDraft == nil {
		state.syncGlobalHotkeyDraft()
	}
	toggleLabel := state.tr("Global scratchpad hotkey", "全局草稿热键")
	if state.paintPreferenceToggle(canvas, globalHotkeyEnabledID, toggleRow, toggleLabel, toggleLabel, state.globalHotkeyEnabled) {
		state.globalHotkeyEnabled = !state.globalHotkeyEnabled
		state.saveGeneralPreferences()
		state.syncGlobalHotkey()
	}
	palette := state.palette()
	surface := state.settingsColors()
	applyLabel := state.tr("Apply", "应用")
	applyW := max(float32(48), state.settingsButtonWidth(canvas, applyLabel))
	btnH := min(float32(28), max(float32(22), shortcutRow.Height-10))
	btnY := shortcutRow.Y + (shortcutRow.Height-btnH)/2
	applyRect := gfx.Rect{X: shortcutRow.X + shortcutRow.Width - applyW, Y: btnY, Width: applyW, Height: btnH}
	inputW := min(float32(150), max(float32(84), shortcutRow.Width*0.3))
	inputRect := gfx.Rect{X: applyRect.X - inputW - 6, Y: btnY, Width: inputW, Height: btnH}
	textW := max(float32(40), inputRect.X-shortcutRow.X-10)
	titleRect := gfx.Rect{X: shortcutRow.X, Y: shortcutRow.Y + max(float32(2), (shortcutRow.Height-34)/2), Width: textW, Height: 18}
	subRect := gfx.Rect{X: shortcutRow.X, Y: titleRect.Y + 17, Width: textW, Height: 15}
	state.settingsLabel(canvas, state.tr("Global hotkey shortcut", "全局热键快捷键"), titleRect, palette.text, state.interfaceSize(11.5), gfx.WeightMedium)
	// Compact preference rows have room for the title and controls only. The
	// status subtitle would extend into the following row at 640x400.
	if shortcutRow.Height < 38 {
		inputTheme := state.uiTheme()
		inputTheme.Metrics.ControlHeight, inputTheme.Metrics.FontSizeM, inputTheme.Metrics.RadiusControl = btnH, state.interfaceSize(11), 6
		inputTheme.Border, inputTheme.Ring = surface.btnBorder, palette.accent
		inputTheme.Background, inputTheme.Foreground = palette.inputBackground, palette.text
		components.PaintInput(canvas, inputTheme, inputRect, components.InputSnapshot{
			ID: globalHotkeyInputID, Label: state.tr("Global hotkey shortcut", "全局热键快捷键"),
			Placeholder: "Ctrl+Alt+Space", Value: state.globalHotkeyDraft.String(),
			PlatformEditing: canvas.Focused() == globalHotkeyInputID,
		})
		if state.settingsButton(canvas, globalHotkeyApplyID, applyRect, applyLabel, false) {
			state.applyGlobalHotkeyDraft()
		}
		return
	}
	hotkeyStatus, hotkeyFailed := state.globalHotkeyRowStatus()
	hotkeyColor := palette.muted
	if hotkeyFailed {
		hotkeyColor = palette.warning
	}
	state.interfaceLabel(canvas, hotkeyStatus, subRect, hotkeyColor, 10)
	inputTheme := state.uiTheme()
	inputTheme.Metrics.ControlHeight, inputTheme.Metrics.FontSizeM, inputTheme.Metrics.RadiusControl = btnH, state.interfaceSize(11), 6
	inputTheme.Border, inputTheme.Ring = surface.btnBorder, palette.accent
	inputTheme.Background, inputTheme.Foreground = palette.inputBackground, palette.text
	components.PaintInput(canvas, inputTheme, inputRect, components.InputSnapshot{
		ID: globalHotkeyInputID, Label: state.tr("Global hotkey shortcut", "全局热键快捷键"),
		Placeholder: "Ctrl+Alt+Space", Value: state.globalHotkeyDraft.String(),
		PlatformEditing: canvas.Focused() == globalHotkeyInputID,
	})
	if state.settingsButton(canvas, globalHotkeyApplyID, applyRect, applyLabel, false) {
		state.applyGlobalHotkeyDraft()
	}
}

func (state *model) paintSessionPreferences(canvas *gfx.Canvas, body gfx.Rect, height float32) {
	spacious := body.Height >= 380 && body.Width >= 460
	showDelay := spacious || state.autoSave.normalizedMode() == "afterDelay"
	firstRows := float32(5)
	if showDelay {
		firstRows = 6
	}
	if spacious {
		height = min(float32(41), (body.Height-44-settingsCardGap)/(firstRows+3))
		body.Y += state.settingsSectionHeading(canvas, body, state.tr("Workspace & Draft Recovery", "工作区与草稿恢复"))
	} else {
		height = min(height, max(24, (body.Height-settingsCardGap)/(firstRows+3)))
	}
	card := state.settingsCard(canvas, body, height*firstRows)
	parentLabel := state.tr("Restore previous session", "恢复上次会话")
	if state.paintPreferenceToggleState(canvas, restorePreviousSessionID, card.row(canvas, 0, height), parentLabel, parentLabel, state.restorePreviousSession, true) {
		state.restorePreviousSession = !state.restorePreviousSession
		if !state.restorePreviousSession {
			state.restoreUnsavedChanges = false
			state.restoreTemporaryFiles = false
		}
		state.saveGeneralPreferences()
	}
	indent := func(row gfx.Rect) gfx.Rect {
		shift := min(float32(20), max(0, row.Width-80))
		row.X += shift
		row.Width -= shift
		return row
	}
	unsavedLabel := state.tr("Unsaved changes", "未保存的更改")
	if state.paintPreferenceToggleState(canvas, restoreUnsavedChangesID, indent(card.row(canvas, height, height)), unsavedLabel, unsavedLabel, state.restoreUnsavedChanges, state.restorePreviousSession) {
		state.restoreUnsavedChanges = !state.restoreUnsavedChanges
		state.saveGeneralPreferences()
	}
	tempLabel := state.tr("Temporary files", "临时文件")
	if state.paintPreferenceToggleState(canvas, restoreTemporaryFilesID, indent(card.row(canvas, height*2, height)), tempLabel, tempLabel, state.restoreTemporaryFiles, state.restorePreviousSession) {
		state.restoreTemporaryFiles = !state.restoreTemporaryFiles
		state.saveGeneralPreferences()
	}
	draftCloseLabel := state.tr("Close unsaved drafts straight to Draft Trash", "关闭未保存草稿直接移入草稿箱")
	if state.paintPreferenceToggleState(canvas, closeUnsavedDraftTrashID, card.row(canvas, height*3, height), draftCloseLabel, draftCloseLabel, state.closeUnsavedDraftToTrash, true) {
		state.closeUnsavedDraftToTrash = !state.closeUnsavedDraftToTrash
		state.saveGeneralPreferences()
	}
	state.paintAutoSavePreferenceRow(canvas, card.row(canvas, height*4, height))
	if showDelay {
		state.paintAutoSaveDelayRow(canvas, card.row(canvas, height*5, height))
	}
	body.Y += height*firstRows + settingsCardGap
	if spacious {
		body.Y += state.settingsSectionHeading(canvas, body, state.tr("Privileged Save", "提权保存"))
	}
	adminCard := state.settingsCard(canvas, body, height*3)
	cacheValues := []int{0, 5, 10, 15}
	cacheLabels := []string{state.tr("Off", "关闭"), state.tr("5m", "5分"), state.tr("10m", "10分"), state.tr("15m", "15分")}
	selectedCache := slices.Index(cacheValues, state.adminSaveCacheMinutes)
	if index := state.settingsSegments(canvas, adminCard.row(canvas, 0, height), state.tr("Admin save cache", "提权保存缓存"), adminSaveCacheScope, cacheLabels, cacheLabels, selectedCache); index >= 0 {
		state.adminSaveCacheMinutes = cacheValues[index]
		state.syncAdminSaveCacheDraft()
		privilegedsave.SetSessionIdleTimeout(time.Duration(state.adminSaveCacheMinutes) * time.Minute)
		state.saveGeneralPreferences()
	}
	if state.adminSaveCacheDraft == nil {
		state.syncAdminSaveCacheDraft()
	}
	customRow := adminCard.row(canvas, height, height)
	applyLabel := state.tr("Apply", "应用")
	applyBounds := settingsControl(customRow, max(54, state.settingsButtonWidth(canvas, applyLabel)), 28)
	unitText := state.tr("min", "分钟")
	unitW := canvas.TextWidth(unitText, state.interfaceSize(11)) + 8
	unitRect := gfx.Rect{X: applyBounds.X - unitW - 4, Y: customRow.Y, Width: unitW, Height: customRow.Height}
	inputW := min(float32(64), max(42, unitRect.X-customRow.X-88))
	inputRect := gfx.Rect{X: unitRect.X - inputW - 4, Y: customRow.Y + (customRow.Height-28)/2, Width: inputW, Height: 28}
	state.settingsRowLabel(canvas, state.tr("Custom duration", "自定义时长"), customRow, inputRect)
	inputTheme := state.uiTheme()
	surface := state.settingsColors()
	inputTheme.Metrics.ControlHeight, inputTheme.Metrics.FontSizeM, inputTheme.Metrics.RadiusControl = 28, state.interfaceSize(11), 6
	palette := state.palette()
	inputTheme.Border, inputTheme.Ring = surface.btnBorder, palette.accent
	inputTheme.Background, inputTheme.Foreground = palette.inputBackground, palette.text
	components.PaintInput(canvas, inputTheme, inputRect, components.InputSnapshot{
		ID:              adminSaveCacheInputID,
		Label:           state.tr("Custom admin save cache minutes", "自定义提权保存缓存分钟数"),
		Placeholder:     "0-1440",
		Value:           state.adminSaveCacheDraft.String(),
		PlatformEditing: canvas.Focused() == adminSaveCacheInputID,
	})
	state.interfaceLabel(canvas, unitText, unitRect, palette.muted, 11)
	if state.settingsButton(canvas, adminSaveCacheApplyID, applyBounds, applyLabel, false) {
		state.applyAdminSaveCacheDraft()
	}
	if state.settingsAction(canvas, adminCard.row(canvas, height*2, height), state.tr("Admin session", "提权会话"), clearAdminSessionID, state.tr("Clear Session", "立即清除")) {
		privilegedsave.CloseSession()
		state.preferencesNotice = state.tr("Admin save session cleared", "已清除提权保存会话")
	}
}

func (state *model) adminSaveCacheField(id gfx.ID) bool {
	return state.preferencesPage == preferencesSessionPage && id == adminSaveCacheInputID
}

func (state *model) applyAdminSaveCacheDraft() {
	raw := ""
	if state.adminSaveCacheDraft != nil {
		raw = strings.TrimSpace(state.adminSaveCacheDraft.String())
	}
	minutes, err := strconv.Atoi(raw)
	if err != nil || minutes < 0 || minutes > 1440 {
		state.preferencesNotice = state.tr("Enter minutes from 0 to 1440", "请输入 0 到 1440 之间的分钟数")
		return
	}
	state.adminSaveCacheMinutes = minutes
	state.syncAdminSaveCacheDraft()
	privilegedsave.SetSessionIdleTimeout(time.Duration(minutes) * time.Minute)
	state.saveGeneralPreferences()
	if state.preferencesNotice == "" {
		if minutes == 0 {
			state.preferencesNotice = state.tr("Admin save cache disabled", "已关闭提权保存缓存")
		} else {
			state.preferencesNotice = fmt.Sprintf(state.tr("Admin save cache set to %d min", "提权保存缓存已设为 %d 分钟"), minutes)
		}
	}
}

func (state *model) interfaceChoices(canvas *gfx.Canvas, row gfx.Rect, title string, scope gfx.Scope, labels, values []string, current *string) {
	if index := state.settingsSegments(canvas, row, title, scope, labels, labels, slices.Index(values, *current)); index >= 0 {
		*current = values[index]
		state.resolveInterfaceLanguage()
		state.syncNativeMenuBar()
		state.saveGeneralPreferences()
	}
}

func (state *model) generalToggle(canvas *gfx.Canvas, id gfx.ID, row gfx.Rect, label string, current *bool) {
	if state.paintPreferenceToggle(canvas, id, row, label, label, *current) {
		*current = !*current
		state.saveGeneralPreferences()
	}
}

func (state *model) generalToggleRow(canvas *gfx.Canvas, id gfx.ID, row gfx.Rect, label string, current *bool) bool {
	if state.paintPreferenceToggle(canvas, id, row, label, label, *current) {
		*current = !*current
		state.saveGeneralPreferences()
		return true
	}
	return false
}

func (state *model) saveGeneralPreferences() {
	state.preferencesNotice = ""
	if err := state.savePreferences(); err != nil {
		state.preferencesNotice = state.tr("Could not save preferences", "无法保存设置") + ": " + err.Error()
	}
}

func (state *model) resetPreferences() {
	state.resetPreferencesPending = false
	defaults := preferences.Default()
	if state.preferencesPath == "" {
		state.preferencesNotice = state.tr("Settings storage is unavailable", "设置目录不可用")
		return
	}
	if err := preferences.Save(state.preferencesPath, defaults); err != nil {
		state.preferencesNotice = state.tr("Could not reset preferences", "无法恢复默认设置") + ": " + err.Error()
		return
	}
	state.preferencesBase = defaults
	var localErr error
	if state.localStatePath != "" {
		localErr = preferences.SaveLocal(state.localStatePath, preferences.LocalState{})
	}
	state.applyPreferences(defaults)
	state.closeAllMenus()
	state.tabPicker.open = false
	state.syncNativeMenuBar()
	state.resetUpdateChannelOrSourceState()
	state.openPrintPreferenceFields()
	state.syncGlobalHotkey()
	state.preferencesNotice = state.tr("Default preferences restored", "已恢复默认设置")
	if localErr != nil {
		state.preferencesNotice += "; " + state.tr("local state not reset", "本机状态未重置") + ": " + localErr.Error()
	}
}

func (state *model) openConfigFolder() {
	if state.preferencesPath == "" {
		state.preferencesNotice = state.tr("Settings storage is unavailable", "设置目录不可用")
		return
	}
	path := state.storageLayout().SettingsDir
	if path == "" {
		path = filepath.Dir(state.preferencesPath)
	}
	err := os.MkdirAll(path, 0700)
	if err == nil {
		err = external.OpenFolder(path)
	}
	state.preferencesNotice = ""
	if err != nil {
		state.preferencesNotice = state.tr("Could not open configuration folder", "无法打开配置目录") + ": " + err.Error()
	}
}

func (state *model) settingsButton(canvas *gfx.Canvas, id gfx.ID, bounds gfx.Rect, label string, emphasis bool) bool {
	return state.settingsButtonWithLabel(canvas, id, bounds, label, label, emphasis)
}

func (state *model) settingsButtonWidth(canvas *gfx.Canvas, label string) float32 {
	return max(28, canvas.TextWidthWeight(label, state.interfaceSize(11), gfx.WeightMedium)+20)
}

func (state *model) settingsAction(canvas *gfx.Canvas, row gfx.Rect, title string, id gfx.ID, label string) bool {
	btnH := min(float32(26), max(float32(20), row.Height-2))
	control := settingsControl(row, state.settingsButtonWidth(canvas, label), btnH)
	state.settingsRowLabel(canvas, title, row, control)
	return state.settingsButton(canvas, id, control, label, false)
}

func (state *model) settingsButtonWithLabel(canvas *gfx.Canvas, id gfx.ID, bounds gfx.Rect, text, label string, emphasis bool) bool {
	surface := state.settingsColors()
	border, background, ink := surface.btnBorder, surface.btnBg, surface.btnText
	if emphasis {
		border, background, ink = surface.primaryBg, surface.primaryBg, surface.primaryText
	}
	if canvas.Hovered() == id || canvas.FocusVisible() == id {
		if emphasis {
			background = surface.primaryHoverBg
			border = surface.accentBorder
		} else {
			background = surface.btnHoverBg
			border = surface.accentBorder
		}
	}
	canvas.RoundedBorder(bounds, 8, 1, border, background)
	size := state.interfaceSize(11)
	canvas.LabelCenter(canvas.FitLine(text, size, gfx.WeightMedium, bounds.Width-10), bounds, gfx.TextStyle{Size: size, Color: ink, Weight: gfx.WeightMedium})
	return hitButton(canvas, id, bounds, label)
}
