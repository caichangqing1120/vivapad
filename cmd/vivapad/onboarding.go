package main

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/vivaui/viva/gfx"
	"vivapad/internal/globalhotkey"
	"vivapad/internal/shortcuts"
)

const onboardingCommand = "Quick Setup Guide..."

var (
	onboardingCloseID       = tree.ID(page, "onboarding-close")
	onboardingDoneID        = tree.ID(page, "onboarding-done")
	onboardingImportNppID   = tree.ID(page, "onboarding-import-npp")
	onboardingInstallCLIID  = tree.ID(page, "onboarding-install-cli")
	onboardingImportThemeID = tree.ID(page, "onboarding-import-theme")
	onboardingKeymapScope   = tree.Sub(page, tree.Name("onboarding-keymap"))
	onboardingThemeScope    = tree.Sub(page, tree.Name("onboarding-theme"))
)

type onboardingState struct {
	open         bool
	activeKeymap string
	activeTheme  string
}

func (state *model) openOnboardingDialog() {
	state.closeMenusAndPopups()
	km := state.activeKeymapPreset
	if km == "" {
		km = "notepad++"
	}
	th := state.currentThemeDisplayName()
	state.onboarding = onboardingState{open: true, activeKeymap: km, activeTheme: th}
	state.invalidator.Invalidate()
}

func (state *model) closeOnboardingDialog() {
	state.onboarding.open = false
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
	canvas.PushLayer(4)
	defer canvas.PopLayer()
	canvas.Fill(gfx.Rect{Width: size.Width, Height: size.Height}, gfx.RGBA(15, 23, 42, 0.42))

	w := min(float32(680), max(340, size.Width-32))
	h := min(float32(382), max(300, size.Height-32))
	box := gfx.Rect{X: (size.Width - w) / 2, Y: (size.Height - h) / 2, Width: w, Height: h}
	state.paintDialogSurface(canvas, box)

	// Header
	title := state.tr("Welcome to VivaPad · Quick Setup", "欢迎使用 VivaPad · 30 秒快速上手")
	sub := state.tr("The fastest way to open any text — from a quick note to a 10 GB log.", "打开任何文本的最快方式：从一行草稿到 10 GB 日志，零等待、零丢失、零遥测。")
	canvas.Label(canvas.FitLine(title, state.interfaceSize(16), gfx.WeightSemibold, w-76),
		gfx.Rect{X: box.X + 24, Y: box.Y + 18, Width: w - 76, Height: 26},
		gfx.TextStyle{Size: state.interfaceSize(16), Weight: gfx.WeightSemibold, Color: palette.text})
	canvas.Label(canvas.FitLine(sub, state.interfaceSize(11.5), gfx.WeightRegular, w-76),
		gfx.Rect{X: box.X + 24, Y: box.Y + 44, Width: w - 76, Height: 18},
		gfx.TextStyle{Size: state.interfaceSize(11.5), Color: palette.muted})
	if state.paintDialogHeaderClose(canvas, onboardingCloseID, gfx.Rect{X: box.X + w - 46, Y: box.Y + 16, Width: 28, Height: 28}, state.tr("Close", "关闭")) {
		state.closeOnboardingDialog()
		return
	}

	y := box.Y + 76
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
	hkY := box.Y + h - 76
	if hkY > y+36 {
		_, hkEN, hkZH := globalhotkey.PlatformStatus()
		hkNote := state.tr("Global Hotkey (Ctrl+Alt+Space): "+hkEN,
			"全局草稿热键（Ctrl+Alt+Space）："+hkZH)
		canvas.Label(canvas.FitLine(hkNote, 10.5, gfx.WeightRegular, w-48),
			gfx.Rect{X: box.X + 24, Y: hkY, Width: w - 48, Height: 16},
			gfx.TextStyle{Size: 10.5, Color: palette.muted})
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
