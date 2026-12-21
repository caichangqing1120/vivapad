package main

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"vivapad/internal/shortcuts"
)

const onboardingCommand = "Quick Setup Guide..."

var (
	onboardingPanelID       = tree.ID(page, "onboarding-panel")
	onboardingCloseID       = tree.ID(page, "onboarding-close")
	onboardingDoneID        = tree.ID(page, "onboarding-done")
	onboardingImportNppID   = tree.ID(page, "onboarding-import-npp")
	onboardingInstallCLIID  = tree.ID(page, "onboarding-install-cli")
	onboardingImportThemeID = tree.ID(page, "onboarding-import-theme")
	onboardingTipBarID      = tree.ID(page, "onboarding-tip-bar")
	onboardingTipOpenID     = tree.ID(page, "onboarding-tip-open")
	onboardingTipDismissID  = tree.ID(page, "onboarding-tip-dismiss")
	onboardingKeymapScope   = tree.Sub(page, tree.Name("onboarding-keymap"))
	onboardingThemeScope    = tree.Sub(page, tree.Name("onboarding-theme"))
)

type onboardingState struct {
	open         bool
	activeKeymap string
	activeTheme  string
	tipChecked   bool
	tipEligible  bool
	tipDismissed bool
}

func (state *model) openOnboardingDialog() {
	state.closeMenusAndPopups()
	km := state.activeKeymapPreset
	if km == "" {
		km = "notepad++"
	}
	th := state.currentThemeDisplayName()
	state.onboarding.open = true
	state.onboarding.activeKeymap = km
	state.onboarding.activeTheme = th
	state.onboarding.tipDismissed = true
	if state.preferencesPath != "" {
		_ = state.savePreferences()
	}
	state.invalidator.Invalidate()
}

func (state *model) dismissFirstRunOnboardingTip() {
	state.onboarding.tipDismissed = true
	if state.preferencesPath != "" {
		_ = state.savePreferences()
	}
	state.invalidator.Invalidate()
}

func (state *model) shouldShowFirstRunOnboardingTip() bool {
	if time.Now().Before(state.toast.until) || state.onboarding.open || state.onboarding.tipDismissed || state.distractionFree || state.postIt.active ||
		state.editorCommandFocusBlocked() || state.searchOpen || state.goToOpen || state.incrementOpen ||
		state.resultsOpen || state.crashBanner.visible || len(state.activeBottomDocks()) > 0 {
		return false
	}
	if state.space.IsSoleBlankUntitled() {
		return false
	}
	if !state.onboarding.tipChecked {
		state.onboarding.tipChecked = true
		if state.preferencesPath != "" {
			if _, err := os.Stat(state.preferencesPath); os.IsNotExist(err) {
				state.onboarding.tipEligible = true
			}
		}
	}
	return state.onboarding.tipEligible && !state.onboarding.tipDismissed
}

func (state *model) paintFirstRunOnboardingTip(canvas *gfx.Canvas, size gfx.Size) {
	if !state.shouldShowFirstRunOnboardingTip() || size.Width < 360 || size.Height < 220 {
		return
	}
	palette := state.palette()
	surface := state.settingsColors()
	msg := state.tr("New to VivaPad? Pick your keymap & theme in 30s.", "首次使用 VivaPad？30 秒挑选快捷键预设与配色主题。")
	actionLabel := state.tr("Quick Setup", "快速上手")
	dismissLabel := state.tr("Dismiss quick setup tip", "关闭快速上手提示")

	msgSize := state.interfaceSize(11.5)
	btnSize := state.interfaceSize(11)
	actionW := max(72, canvas.TextWidthWeight(actionLabel, btnSize, gfx.WeightMedium)+18)
	const closeW = float32(22)
	const barH = float32(36)
	const padX = float32(12)
	maxBarW := min(float32(520), size.Width-24)
	idealW := padX + 14 + canvas.TextWidth(msg, msgSize) + 12 + actionW + 6 + closeW + padX
	barW := min(maxBarW, max(260, idealW))
	x := max(12, size.Width-barW-14)
	y := max(12, size.Height-statusHeight-barH-10)
	bar := gfx.Rect{X: x, Y: y, Width: barW, Height: barH}

	canvas.PushLayer(3)
	defer canvas.PopLayer()
	canvas.Elevate(bar, 10, gfx.ShadowSM)
	canvas.RoundedBorder(bar, 10, 1, surface.accentBorder, surface.card)
	canvas.HitWithOptions(onboardingTipBarID, bar, msg, gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})

	dot := gfx.Rect{X: bar.X + padX, Y: bar.Y + (barH-8)/2, Width: 8, Height: 8}
	canvas.Rounded(dot, 4, surface.accent)

	closeRect := gfx.Rect{X: bar.X + bar.Width - padX - closeW, Y: bar.Y + (barH-closeW)/2, Width: closeW, Height: closeW}
	actionRect := gfx.Rect{X: closeRect.X - 6 - actionW, Y: bar.Y + (barH-24)/2, Width: actionW, Height: 24}

	textX := dot.X + dot.Width + 8
	textW := max(40, actionRect.X-textX-8)
	canvas.Label(canvas.FitLine(msg, msgSize, gfx.WeightRegular, textW),
		gfx.Rect{X: textX, Y: bar.Y, Width: textW, Height: barH},
		gfx.TextStyle{Size: msgSize, Color: palette.text})

	actionBg := surface.primaryBg
	if canvas.Hovered() == onboardingTipOpenID {
		actionBg = surface.primaryHoverBg
	}
	canvas.Rounded(actionRect, 6, actionBg)
	canvas.LabelCenter(actionLabel, actionRect, gfx.TextStyle{Size: btnSize, Weight: gfx.WeightMedium, Color: surface.primaryText})
	canvas.HitWithOptions(onboardingTipOpenID, actionRect, actionLabel, gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand, SkipFocus: true})

	if canvas.Hovered() == onboardingTipDismissID {
		canvas.Rounded(closeRect, 5, surface.btnHoverBg)
	}
	canvas.DrawIcon(closeIcon, centeredIconBounds(closeRect, 12), palette.muted)
	canvas.HitWithOptions(onboardingTipDismissID, closeRect, dismissLabel, gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand, SkipFocus: true})

	if canvas.Clicked(onboardingTipOpenID) {
		state.openOnboardingDialog()
	} else if canvas.Clicked(onboardingTipDismissID) {
		state.dismissFirstRunOnboardingTip()
	}
}

func (state *model) closeOnboardingDialog() {
	state.onboarding.open = false
	state.onboarding.tipDismissed = true
	if state.preferencesPath != "" {
		_ = state.savePreferences()
	}
	state.invalidator.Invalidate()
}

func (state *model) currentThemeDisplayName() string {
	if state.activeCustomTheme != nil {
		return state.activeCustomTheme.Name
	}
	switch state.renderTheme {
	case 1:
		return "Modern Dark"
	case 2:
		return "Monokai"
	default:
		return "Classic Light"
	}
}

func (state *model) applyKeymapPresetByID(id string) {
	if state.shortcuts == nil {
		return
	}
	applied, cleared, err := state.shortcuts.ApplyPreset(id)
	if err != nil {
		state.notice = err.Error()
		return
	}
	state.activeKeymapPreset = id
	state.onboarding.activeKeymap = id
	if state.preferencesPath != "" {
		_ = state.savePreferences()
	}
	preset, _ := shortcuts.PresetByID(id)
	if len(cleared) > 0 {
		state.showToast(fmt.Sprintf(
			state.tr("Keymap: %s (%d updated, %d conflicts cleared)", "已切换键位预设：%s（更新 %d 项，自动清理 %d 处冲突）"),
			preset.Name, applied, len(cleared),
		))
	} else {
		state.showToast(fmt.Sprintf(state.tr("Keymap switched to %s", "已切换键位预设：%s"), preset.Name))
	}
	state.syncNativeMenuBar()
	state.invalidator.Invalidate()
}

func (state *model) paintOnboardingDialog(canvas *gfx.Canvas, size gfx.Size) {
	if !state.onboarding.open {
		return
	}
	palette := state.palette()
	surface := state.settingsColors()
	w := min(float32(680), max(340, size.Width-32))
	h := min(float32(382), max(300, size.Height-32))
	title := state.tr("Welcome to VivaPad · Quick Setup", "欢迎使用 VivaPad · 30 秒快速上手")
	sub := state.tr("The fastest way to open any text — from a quick note to a 10 GB log.", "打开任何文本的最快方式：从一行草稿到 10 GB 日志，零等待、零丢失、零遥测。")
	box, closeShell, closed := state.beginModalShell(canvas, size, modalShellSpec{
		PanelID:       onboardingPanelID,
		EscapeID:      onboardingCloseID,
		HeaderCloseID: onboardingCloseID,
		BackdropLabel: state.tr("Quick Setup", "快速上手"),
		Title:         title,
		Subtitle:      sub,
		Width:         w,
		Height:        h,
		BaseLayer:     4,
		BackdropColor: gfx.RGBA(15, 23, 42, 0.42),
		TrapFocus:     true,
		OnClose:       state.closeOnboardingDialog,
	})
	if closed {
		return
	}
	defer closeShell()
	w, h = box.Width, box.Height

	y := box.Y + 68
	if h < 360 {
		y = box.Y + 58
	}
	// 1. Keymap Preset Picker
	canvas.Label(state.tr("1. Keymap Preset", "1. 选择快捷键预设"),
		gfx.Rect{X: box.X + 24, Y: y, Width: w - 48, Height: 20},
		gfx.TextStyle{Size: 12, Weight: gfx.WeightSemibold, Color: palette.text})
	y += 24
	presets := shortcuts.Presets()
	cols := 4
	if w < 520 {
		cols = 2
	}
	gap := float32(8)
	cardW := (w - 48 - gap*float32(cols-1)) / float32(cols)
	cardH := float32(50)
	for i, p := range presets {
		col := i % cols
		row := i / cols
		r := gfx.Rect{X: box.X + 24 + float32(col)*(cardW+gap), Y: y + float32(row)*(cardH+gap), Width: cardW, Height: cardH}
		id := onboardingKeymapScope.At(i)
		selected := state.onboarding.activeKeymap == p.ID
		bg := surface.tile
		border := surface.border
		if selected {
			bg = palette.selectedRow
			border = palette.accent
		} else if canvas.Hovered() == id {
			bg = surface.tileHover
		}
		canvas.RoundedBorder(r, 8, 1.2, border, bg)
		canvas.Label(p.Name, gfx.Rect{X: r.X + 10, Y: r.Y + 8, Width: r.Width - 20, Height: 16},
			gfx.TextStyle{Size: 12, Weight: gfx.WeightSemibold, Color: palette.text})
		desc := p.DescriptionEN
		if state.chineseUI {
			desc = p.DescriptionZH
		}
		if runtime.GOOS == "darwin" {
			desc = strings.ReplaceAll(desc, "Primary+", "⌘")
		} else {
			desc = strings.ReplaceAll(desc, "Primary+", "Ctrl+")
		}
		canvas.Label(canvas.FitLine(desc, 10, gfx.WeightRegular, r.Width-20),
			gfx.Rect{X: r.X + 10, Y: r.Y + 26, Width: r.Width - 20, Height: 16},
			gfx.TextStyle{Size: 10, Color: palette.muted})
		if hitButton(canvas, id, r, p.Name) {
			state.applyKeymapPresetByID(p.ID)
		}
	}
	y += float32((len(presets)+cols-1)/cols)*(cardH+gap) + 10

	// 2. Theme Gallery (3 core + 4 curated)
	canvas.Label(state.tr("2. Color Theme", "2. 选择配色主题（支持导入 VS Code 主题）"),
		gfx.Rect{X: box.X + 24, Y: y, Width: w - 180, Height: 20},
		gfx.TextStyle{Size: 12, Weight: gfx.WeightSemibold, Color: palette.text})
	if w >= 480 {
		if state.paintDialogButton(canvas, onboardingImportThemeID, gfx.Rect{X: box.X + w - 168, Y: y - 4, Width: 144, Height: 24},
			state.tr("Import VS Code…", "导入 VS Code 主题…"), false, false) {
			canvas.AfterPaint(func() {
				state.requestImportVSCodeTheme()
				state.onboarding.activeTheme = state.currentThemeDisplayName()
			})
		}
	}
	y += 26
	themeItems := []struct {
		name, cmd string
		bg, ac    gfx.Color
	}{
		{"Classic Light", "Theme: Classic Light", gfx.RGB24(0xffffff), gfx.RGB24(0x4f46e5)},
		{"Modern Dark", "Theme: Modern Dark", gfx.RGB24(0x1e1f22), gfx.RGB24(0x818cf8)},
		{"Monokai", "Theme: Monokai", gfx.RGB24(0x272822), gfx.RGB24(0xa6e22e)},
		{"Nordic Mist", nordicMistThemeCommand, gfx.RGB24(0xf7f9fc), gfx.RGB24(0x3b6ea5)},
		{"Solarized Atelier", solarizedThemeCommand, gfx.RGB24(0xfbf6ec), gfx.RGB24(0x268bd2)},
		{"Tokyo Twilight", tokyoTwilightCommand, gfx.RGB24(0x1a1b26), gfx.RGB24(0x7aa2f7)},
		{"Catppuccin Slate", catppuccinSlateCommand, gfx.RGB24(0x1e1e2e), gfx.RGB24(0x89b4fa)},
	}
	tCols := 4
	if w < 520 {
		tCols = 2
	}
	tw := (w - 48 - gap*float32(tCols-1)) / float32(tCols)
	th := float32(34)
	for i, item := range themeItems {
		col := i % tCols
		row := i / tCols
		if y+float32(row+1)*(th+gap) > box.Y+h-78 {
			break
		}
		r := gfx.Rect{X: box.X + 24 + float32(col)*(tw+gap), Y: y + float32(row)*(th+gap), Width: tw, Height: th}
		id := onboardingThemeScope.At(i)
		selected := state.currentThemeDisplayName() == item.name
		bg := surface.tile
		border := surface.border
		if selected {
			bg = palette.selectedRow
			border = palette.accent
		} else if canvas.Hovered() == id {
			bg = surface.tileHover
		}
		canvas.RoundedBorder(r, 8, 1.2, border, bg)
		sw := gfx.Rect{X: r.X + 8, Y: r.Y + 9, Width: 16, Height: 16}
		canvas.RoundedBorder(sw, 4, 1, surface.border, item.bg)
		canvas.Rounded(gfx.Rect{X: sw.X + 4, Y: sw.Y + 4, Width: 8, Height: 8}, 2, item.ac)
		canvas.Label(canvas.FitLine(item.name, 11, gfx.WeightMedium, r.Width-34),
			gfx.Rect{X: r.X + 30, Y: r.Y, Width: r.Width - 34, Height: r.Height},
			gfx.TextStyle{Size: 11, Weight: gfx.WeightMedium, Color: palette.text})
		if hitButton(canvas, id, r, item.name) {
			state.command(item.cmd)
			state.onboarding.activeTheme = state.currentThemeDisplayName()
		}
	}

	// 3. Migration & CLI Quick Actions + Global Hotkey Status
	hkNote, hkFailed := state.globalHotkeyStatusText()
	hkSize := float32(10.5)
	hkLineH := hkSize + 3
	hkLines := canvas.WrapLines(nil, hkNote, hkSize, gfx.WeightRegular, w-48, 2)
	hkY := box.Y + h - 54 - float32(len(hkLines))*hkLineH
	if hkY > y+36 {
		hkColor := palette.muted
		if hkFailed {
			hkColor = palette.warning
		}
		for index, line := range hkLines {
			canvas.Label(line, gfx.Rect{X: box.X + 24, Y: hkY + float32(index)*hkLineH, Width: w - 48, Height: hkLineH},
				gfx.TextStyle{Size: hkSize, Color: hkColor})
		}
	}
	footerY := box.Y + h - 46
	if state.paintDialogButton(canvas, onboardingImportNppID, gfx.Rect{X: box.X + 24, Y: footerY, Width: min(168, (w-160)/2), Height: 30},
		state.tr("Import Notepad++…", "导入 Notepad++ 配置…"), false, false) {
		state.closeOnboardingDialog()
		state.command(nppImportCommand)
		return
	}
	if state.paintDialogButton(canvas, onboardingInstallCLIID, gfx.Rect{X: box.X + 24 + min(168, (w-160)/2) + 8, Y: footerY, Width: min(136, (w-160)/2), Height: 30},
		state.tr("Install vp CLI", "一键安装 vp 命令"), false, false) {
		state.closeOnboardingDialog()
		state.command(installCLICommand)
		return
	}
	if state.paintDialogButton(canvas, onboardingDoneID, gfx.Rect{X: box.X + w - 120, Y: footerY, Width: 96, Height: 30},
		state.tr("Start Editing", "开始使用"), true, false) {
		state.closeOnboardingDialog()
	}
}
