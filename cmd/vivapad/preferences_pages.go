package main

import (
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	"vivapad/internal/fileassociation"
	"vivapad/internal/syntax"
)

var (
	windowsShellRegisterID    = tree.ID(page, "preferences-windows-shell-register")
	windowsShellUnregisterID  = tree.ID(page, "preferences-windows-shell-unregister")
	preferencesFontDecID      = tree.ID(page, "preferences-font-dec")
	preferencesFontIncID      = tree.ID(page, "preferences-font-inc")
	preferencesImportThemeID  = tree.ID(page, "preferences-import-theme")
	preferencesPortableScope  = tree.Sub(page, tree.Name("preferences-portable-themes"))
	preferencesLigaturesID    = tree.ID(page, "preferences-font-ligatures")
	preferencesSmoothWheelID  = tree.ID(page, "preferences-smooth-wheel")
	preferencesStickyScrollID = tree.ID(page, "preferences-sticky-scroll")
	shellIntegrationEnabledFn = func() bool { return runtime.GOOS == "windows" }
	registerWindowsShellFn    = fileassociation.RegisterShell
	unregisterWindowsShellFn  = fileassociation.Unregister
)

func (state *model) registerWindowsShellAction() {
	if err := registerWindowsShellFn(); err != nil {
		msg := state.tr("Could not register Explorer context menu", "无法注册资源管理器右键菜单") + ": " + err.Error()
		state.preferencesNotice, state.notice = msg, msg
		state.showToast(msg)
		return
	}
	msg := state.tr("Registered Explorer context menu (Edit with VivaPad)", "已注册资源管理器右键菜单（使用 VivaPad 编辑）")
	state.preferencesNotice, state.notice = msg, msg
	state.showToast(msg)
}

func (state *model) unregisterWindowsShellAction() {
	if err := unregisterWindowsShellFn(); err != nil {
		msg := state.tr("Could not remove Explorer context menu", "无法清理资源管理器右键菜单") + ": " + err.Error()
		state.preferencesNotice, state.notice = msg, msg
		state.showToast(msg)
		return
	}
	msg := state.tr("Removed Explorer context menu entries", "已清理资源管理器右键菜单项")
	state.preferencesNotice, state.notice = msg, msg
	state.showToast(msg)
}

func (state *model) paintWindowsShellIntegrationRow(canvas *gfx.Canvas, row gfx.Rect) {
	regLabel := state.tr("Register", "注册")
	unregLabel := state.tr("Remove", "清理")
	regW := max(float32(62), state.settingsButtonWidth(canvas, regLabel))
	unregW := max(float32(62), state.settingsButtonWidth(canvas, unregLabel))
	btnH := min(float32(28), max(22, row.Height-8))
	btnY := row.Y + (row.Height-btnH)/2
	gap := float32(6)
	regRect := gfx.Rect{X: row.X + row.Width - regW, Y: btnY, Width: regW, Height: btnH}
	unregRect := gfx.Rect{X: regRect.X - gap - unregW, Y: btnY, Width: unregW, Height: btnH}
	controlArea := gfx.Rect{X: unregRect.X, Y: btnY, Width: regW + gap + unregW, Height: btnH}
	state.settingsRowTitleSubtitle(canvas,
		state.tr("Explorer context menu", "资源管理器右键菜单"),
		state.tr("Register or remove \"Edit with VivaPad\" in Windows Explorer right-click menu", "在 Windows 资源管理器右键菜单中一键注册或清理「使用 VivaPad 编辑」"),
		row, controlArea)
	// Secondary action (Remove) on left, primary action (Register) on right.
	if state.settingsButton(canvas, windowsShellUnregisterID, unregRect, unregLabel, false) {
		state.unregisterWindowsShellAction()
	}
	if state.settingsButton(canvas, windowsShellRegisterID, regRect, regLabel, true) {
		state.registerWindowsShellAction()
	}
}

func (state *model) paintEditingIndentRows(canvas *gfx.Canvas, card settingsCard, top, h float32) {
	widths := []int{2, 4, 8}
	widthLabels := []string{"2", "4", "8"}
	widthHits := []string{"Tab width: 2", "Tab width: 4", "Tab width: 8"}
	if state.chineseUI {
		widthHits = widthLabels
	}
	if index := state.settingsSegments(canvas, card.row(canvas, top, h), state.preferenceText("Tab width"), preferencesTabScope, widthLabels, widthHits, slices.Index(widths, state.tabWidth)); index >= 0 {
		state.command("Tab Width: " + widthLabels[index])
	}
	indentLabels := []string{"Language", "Tabs", "Spaces"}
	indentHits := []string{"Indent: Language", "Indent: Tabs", "Indent: Spaces"}
	if state.chineseUI {
		indentHits = state.settingsTranslations(indentLabels)
	}
	if index := state.settingsSegments(canvas, card.row(canvas, top+h, h), state.preferenceText("Indent using"), preferencesIndentScope,
		state.settingsTranslations(indentLabels), indentHits, slices.Index([]string{"language", "tabs", "spaces"}, state.indentMode)); index >= 0 {
		state.command([]string{"Indent: Language Default", "Indent: Tabs", "Indent: Spaces"}[index])
	}
	state.preferenceToggle(canvas, preferencesAutoIndentID, card.row(canvas, top+h*2, h), "Auto Indent", state.autoIndent, "Auto Indent")
	state.preferenceToggle(canvas, preferencesPairBracketsID, card.row(canvas, top+h*3, h), "Pair Brackets", state.autoClose, "Pair Brackets")
}

func (state *model) paintEditingIntelligenceRows(canvas *gfx.Canvas, card settingsCard, top, h float32) {
	state.generalToggle(canvas, preferencesAutoDetectID, card.row(canvas, top, h), state.preferenceText("Auto-detect new tab syntax"), &state.autoDetectLanguage)
	state.generalToggle(canvas, preferencesEditorConfigID, card.row(canvas, top+h, h), state.preferenceText("Follow .editorconfig"), &state.editorConfigEnabled)
	state.generalToggle(canvas, preferencesRainbowCSVID, card.row(canvas, top+h*2, h), state.preferenceText("Rainbow CSV columns"), &state.rainbowCSV)
	state.generalToggle(canvas, preferencesLargeUndoID, card.row(canvas, top+h*3, h), state.tr("Group contiguous typing undo in large files", "大文件编辑合并连续输入撤销"), &state.groupLargeTypingUndo)
}

func (state *model) paintEditingPreferences(canvas *gfx.Canvas, body gfx.Rect, height float32) {
	if body.Height >= 380 && body.Width >= 460 {
		h1 := min(float32(44), (body.Height-44-settingsCardGap)/8)
		body.Y += state.settingsSectionHeading(canvas, body, state.tr("Indentation & Tabs", "缩进与制表符"))
		card := state.settingsCard(canvas, body, h1*4)
		state.paintEditingIndentRows(canvas, card, 0, h1)

		body.Y += h1*4 + settingsCardGap
		body.Y += state.settingsSectionHeading(canvas, body, state.tr("Language & File Intelligence", "语法检测与智能辅助"))
		card2 := state.settingsCard(canvas, body, h1*4)
		state.paintEditingIntelligenceRows(canvas, card2, 0, h1)
		return
	}
	height = min(height, max(26, (body.Height-8)/8))
	card := state.settingsCard(canvas, body, height*8)
	state.paintEditingIndentRows(canvas, card, 0, height)
	state.paintEditingIntelligenceRows(canvas, card, height*4, height)
}

func (state *model) paintLiveEditorPreview(canvas *gfx.Canvas, bounds gfx.Rect) {
	palette := state.palette()
	surface := state.settingsColors()
	if state.renderTheme == syntax.ClassicLight {
		canvas.Elevate(bounds, 12, gfx.ShadowXS)
	}
	canvas.RoundedBorder(bounds, 12, 1, surface.border, palette.editorBackground)

	headerH := float32(26)
	if bounds.Height < 90 {
		headerH = 23
	}
	canvas.Clip(bounds.Inset(gfx.All(1)))
	canvas.Fill(gfx.Rect{X: bounds.X + 1, Y: bounds.Y + 1, Width: bounds.Width - 2, Height: headerH}, palette.tabs)
	canvas.Fill(gfx.Rect{X: bounds.X + 1, Y: bounds.Y + headerH, Width: bounds.Width - 2, Height: 1}, palette.chromeLine)
	canvas.Unclip()

	// Subtle macOS-style studio dots + active file tab chip
	dotColors := [3]gfx.Color{gfx.RGB24(0xf87171), gfx.RGB24(0xfbbf24), gfx.RGB24(0x34d399)}
	dotY := bounds.Y + (headerH-6)/2
	for i, c := range dotColors {
		canvas.Rounded(gfx.Rect{X: bounds.X + 12 + float32(i)*10, Y: dotY, Width: 6, Height: 6}, 3, c)
	}
	tabH := min(float32(19), headerH-5)
	tabRect := gfx.Rect{X: bounds.X + 48, Y: bounds.Y + (headerH-tabH)/2, Width: 96, Height: tabH}
	canvas.RoundedBorder(tabRect, 5, 1, palette.border, palette.editorBackground)
	canvas.Rounded(gfx.Rect{X: tabRect.X + 8, Y: tabRect.Y + (tabRect.Height-5)/2, Width: 5, Height: 5}, 2.5, surface.accent)
	smallLabel(canvas, "main.go", gfx.Rect{X: tabRect.X + 17, Y: tabRect.Y, Width: 72, Height: tabRect.Height}, palette.text, 10.5)

	activeThemeLabel := state.preferenceText("Classic Light")
	if state.activeCustomTheme != nil {
		activeThemeLabel = state.activeCustomTheme.Name
	} else {
		for _, option := range themeOptions {
			if state.themeChoice.Normalized() == option.choice {
				activeThemeLabel = state.preferenceText(option.label)
				break
			}
		}
	}
	badgeW := canvas.TextWidthWeight(activeThemeLabel, 10, gfx.WeightMedium) + 16
	badgeH := min(float32(17), headerH-6)
	badgeRect := gfx.Rect{X: bounds.X + bounds.Width - badgeW - 10, Y: bounds.Y + (headerH-badgeH)/2, Width: badgeW, Height: badgeH}
	canvas.RoundedBorder(badgeRect, 8.5, 1, surface.accentBorder, surface.accentSoft)
	canvas.LabelCenter(activeThemeLabel, badgeRect, gfx.TextStyle{Size: 10, Color: surface.accent, Weight: gfx.WeightMedium})

	codeAreaH := bounds.Height - headerH - 2
	gutterW := float32(0)
	if state.showLineNumbers {
		gutterW = 36
		canvas.Fill(gfx.Rect{X: bounds.X + 1, Y: bounds.Y + headerH + 1, Width: gutterW - 1, Height: bounds.Height - headerH - 2}, palette.dock)
		canvas.Fill(gfx.Rect{X: bounds.X + gutterW, Y: bounds.Y + headerH + 1, Width: 1, Height: bounds.Height - headerH - 2}, palette.chromeLine)
	}
	codeX := bounds.X + gutterW + 14

	type codeSpan struct {
		text  string
		color gfx.Color
	}
	kwColor, fnColor, strColor, commentColor := surface.accent, palette.accent, palette.diff[1], palette.muted
	wsChar := "    "
	if state.showWhitespace {
		wsChar = "····"
	}
	eolChar := ""
	if state.showEOL {
		eolChar = " ↵"
	}
	previewLines := []struct {
		num   string
		spans []codeSpan
	}{
		{"1", []codeSpan{
			{"func ", kwColor},
			{"renderWorkspace", fnColor},
			{"(theme ", palette.editorForeground},
			{"string", kwColor},
			{") {", palette.muted},
			{eolChar, palette.invisible},
		}},
		{"2", []codeSpan{
			{wsChar, palette.invisible},
			{"engine := ", palette.editorForeground},
			{`"VivaPad Atelier"`, strColor},
			{"  // " + state.tr("crisp native speed", "原生极速渲染"), commentColor},
			{eolChar, palette.invisible},
		}},
		{"3", []codeSpan{
			{wsChar, palette.invisible},
			{"applyTheme", fnColor},
			{"(engine, theme)", palette.editorForeground},
			{eolChar, palette.invisible},
		}},
		{"4", []codeSpan{
			{"}", palette.muted},
			{eolChar, palette.invisible},
		}},
	}
	indentLines := float32(2)
	if codeAreaH < 48 {
		previewLines = previewLines[:2]
		indentLines = 1
	} else if bounds.Height < 88 {
		previewLines = []struct {
			num   string
			spans []codeSpan
		}{
			previewLines[0],
			previewLines[1],
			{"3", previewLines[3].spans},
		}
		indentLines = 1
	}
	lineCount := float32(len(previewLines))
	lineH := min(float32(19), max(float32(14), (codeAreaH-2)/lineCount))
	codeTop := bounds.Y + headerH + 1 + max(1, (codeAreaH-lineCount*lineH)/2)

	canvas.Clip(gfx.Rect{X: bounds.X + 1, Y: bounds.Y + headerH + 1, Width: bounds.Width - 2, Height: max(0, codeAreaH)})
	if state.showIndentGuides {
		guideX := codeX + canvas.TextWidth("    ", 11.5)/2
		canvas.Fill(gfx.Rect{X: guideX, Y: codeTop + lineH, Width: 1, Height: lineH * indentLines}, palette.chromeLine)
	}

	for index, line := range previewLines {
		ly := codeTop + float32(index)*lineH
		if index == 1 {
			canvas.Fill(gfx.Rect{X: bounds.X + gutterW + 1, Y: ly, Width: bounds.Width - gutterW - 2, Height: lineH}, palette.hover)
		}
		if state.showLineNumbers {
			canvas.Label(line.num, gfx.Rect{X: bounds.X + 12, Y: ly, Width: gutterW - 16, Height: lineH}, gfx.TextStyle{Size: 10.5, Color: palette.gutterForeground})
		}
		sx := codeX
		for _, span := range line.spans {
			if span.text == "" {
				continue
			}
			w := canvas.TextWidth(span.text, 11.5)
			if sx+w > bounds.X+bounds.Width-12 {
				break
			}
			canvas.Label(span.text, gfx.Rect{X: sx, Y: ly, Width: w + 4, Height: lineH}, gfx.TextStyle{Size: 11.5, Color: span.color})
			sx += w
		}
	}
	canvas.Unclip()
}

func (state *model) paintThemeGallery(canvas *gfx.Canvas, bounds gfx.Rect, labels, hits []string, selected int) {
	palette := state.palette()
	surface := state.settingsColors()
	gap := float32(10)
	cardW := (bounds.Width - gap*float32(len(themeOptions)-1)) / float32(len(themeOptions))
	type thumbColors struct {
		bg, header, gutter, kw, str, comment gfx.Color
	}
	thumbs := [4]thumbColors{
		{gfx.RGB24(0xffffff), gfx.RGB24(0xf4f1eb), gfx.RGB24(0xf8f6f2), gfx.RGB24(0x4f46e5), gfx.RGB24(0x16a34a), gfx.RGB24(0x9ca3af)},
		{gfx.RGB24(0x13161e), gfx.RGB24(0x1b202c), gfx.RGB24(0x181c26), gfx.RGB24(0x818cf8), gfx.RGB24(0x34d399), gfx.RGB24(0x64748b)},
		{gfx.RGB24(0x272822), gfx.RGB24(0x32342b), gfx.RGB24(0x2d2e27), gfx.RGB24(0xf92672), gfx.RGB24(0xa6e22e), gfx.RGB24(0xe6db74)},
		{gfx.RGB24(0xffffff), gfx.RGB24(0xf4f1eb), gfx.RGB24(0xf8f6f2), gfx.RGB24(0x4f46e5), gfx.RGB24(0x16a34a), gfx.RGB24(0x9ca3af)},
	}
	for index := range themeOptions {
		card := gfx.Rect{X: bounds.X + float32(index)*(cardW+gap), Y: bounds.Y, Width: cardW, Height: bounds.Height}
		id := preferencesThemeScope.At(index)
		isSelected := index == selected
		borderCol, bgCol, borderW := surface.border, surface.card, float32(1)
		if isSelected {
			borderCol, bgCol, borderW = surface.accent, surface.accentSoft, 2
		} else if canvas.Hovered() == id {
			borderCol, bgCol = surface.accentBorder, surface.tile
		}
		if canvas.FocusVisible() == id {
			borderCol = surface.accent
		}
		if state.renderTheme == syntax.ClassicLight {
			canvas.Elevate(card, 10, gfx.ShadowXS)
		}
		canvas.RoundedBorder(card, 10, borderW, borderCol, bgCol)

		mini := gfx.Rect{X: card.X + 7, Y: card.Y + 6, Width: card.Width - 14, Height: max(26, card.Height-30)}
		tc := thumbs[index]
		canvas.Clip(mini)
		canvas.Rounded(mini, 6, tc.bg)
		canvas.Fill(gfx.Rect{X: mini.X, Y: mini.Y, Width: mini.Width, Height: 12}, tc.header)
		canvas.Fill(gfx.Rect{X: mini.X, Y: mini.Y + 12, Width: 14, Height: mini.Height - 12}, tc.gutter)
		if index == 3 {
			// Split light/dark preview for Follow System
			halfX := mini.X + mini.Width/2
			canvas.Fill(gfx.Rect{X: halfX, Y: mini.Y, Width: mini.Width / 2, Height: mini.Height}, gfx.RGB24(0x13161e))
			canvas.Fill(gfx.Rect{X: halfX, Y: mini.Y, Width: mini.Width / 2, Height: 12}, gfx.RGB24(0x1b202c))
			canvas.Fill(gfx.Rect{X: halfX, Y: mini.Y, Width: 1, Height: mini.Height}, surface.border)
		}
		for i, c := range [3]gfx.Color{gfx.RGB24(0xf87171), gfx.RGB24(0xfbbf24), gfx.RGB24(0x34d399)} {
			canvas.Rounded(gfx.Rect{X: mini.X + 6 + float32(i)*6, Y: mini.Y + 4.5, Width: 3.5, Height: 3.5}, 1.75, c)
		}
		barX := mini.X + 20
		canvas.Rounded(gfx.Rect{X: barX, Y: mini.Y + 18, Width: min(26, mini.Width*0.24), Height: 4}, 2, tc.kw)
		canvas.Rounded(gfx.Rect{X: barX + 30, Y: mini.Y + 18, Width: min(38, mini.Width*0.32), Height: 4}, 2, tc.str)
		canvas.Rounded(gfx.Rect{X: barX + 8, Y: mini.Y + 26, Width: min(52, mini.Width*0.44), Height: 4}, 2, tc.comment)
		canvas.Rounded(gfx.Rect{X: barX + 8, Y: mini.Y + 34, Width: min(34, mini.Width*0.30), Height: 4}, 2, tc.kw)
		if index == 3 {
			rightBarX := mini.X + mini.Width/2 + 8
			canvas.Rounded(gfx.Rect{X: rightBarX, Y: mini.Y + 18, Width: min(30, mini.Width*0.28), Height: 4}, 2, gfx.RGB24(0x818cf8))
			canvas.Rounded(gfx.Rect{X: rightBarX + 4, Y: mini.Y + 26, Width: min(36, mini.Width*0.32), Height: 4}, 2, gfx.RGB24(0x34d399))
			canvas.Rounded(gfx.Rect{X: rightBarX + 4, Y: mini.Y + 34, Width: min(24, mini.Width*0.24), Height: 4}, 2, gfx.RGB24(0x64748b))
		}
		canvas.Unclip()
		canvas.RoundedBorder(mini, 6, 1, surface.border, gfx.Color{})

		if isSelected {
			checkBadge := gfx.Rect{X: mini.X + mini.Width - 18, Y: mini.Y + 4, Width: 14, Height: 14}
			canvas.Rounded(checkBadge, 7, surface.accent)
			canvas.DrawIcon(checkIcon, checkBadge.Inset(gfx.All(2.5)), surface.primaryText)
		}

		labelColor, weight := palette.text, gfx.WeightMedium
		if isSelected {
			labelColor, weight = surface.accent, gfx.WeightSemibold
		}
		labelRect := gfx.Rect{X: card.X + 4, Y: mini.Y + mini.Height + 3, Width: card.Width - 8, Height: card.Y + card.Height - (mini.Y + mini.Height + 5)}
		sz := state.interfaceSize(11)
		canvas.LabelCenter(canvas.FitLine(labels[index], sz, weight, labelRect.Width), labelRect, gfx.TextStyle{Size: sz, Color: labelColor, Weight: weight})
		canvas.HitWithOptions(id, card, hits[index], gfx.HitOptions{Role: gfx.RoleRadio, Checked: isSelected})
		if index != selected && canvas.Clicked(id) {
			state.command(themeOptions[index].command())
		}
	}
}

func (state *model) paintViewPreferences(canvas *gfx.Canvas, body gfx.Rect, height float32) {
	var labels, hits [len(themeOptions)]string
	selected := -1
	for index, option := range themeOptions {
		labels[index] = state.preferenceText(option.label)
		hits[index] = state.tr(option.command(), labels[index])
		if state.activeCustomTheme == nil && state.themeChoice.Normalized() == option.choice {
			selected = index
		}
	}

	options := [...]struct {
		id      gfx.ID
		label   string
		checked bool
		command string
	}{
		{preferencesLineNumbersID, "Line Numbers", state.showLineNumbers, "Show Line Numbers"},
		{preferencesWrapID, "Word Wrap", state.wrap, "Word Wrap"},
		{preferencesWhitespaceID, "Show Space and Tab", state.showWhitespace, "Show Space and Tab"},
		{preferencesEOLID, "Show End of Line", state.showEOL, "Show End of Line"},
		{preferencesIndentGuideID, "Show Indent Guide", state.showIndentGuides, "Show Indent Guide"},
		{preferencesZoomSyncID, "Synchronize Zoom Across Views", state.zoomSync, "Synchronize Zoom Across Views"},
		{preferencesLigaturesID, fontLigaturesCommand, state.fontLigatures, fontLigaturesCommand},
		{preferencesSmoothWheelID, smoothWheelCommand, state.smoothWheel, smoothWheelCommand},
		{preferencesStickyScrollID, stickyScrollCommand, state.stickyScroll, stickyScrollCommand},
	}

	showHeaderLayout := !state.usesNativeMenuBar()
	headerTitle := state.tr("Header layout", "顶栏布局")
	headerLabels := []string{
		state.tr("Compact Tabs", "紧凑标签"),
		state.tr("Minimal Menu", "极简菜单"),
	}

	halfTextW := (body.Width-1)/2 - 28 - 48
	twoColFits := body.Width >= 560 && body.Height >= 410
	if twoColFits {
		for _, opt := range options {
			if canvas.TextWidthWeight(state.preferenceText(opt.label), state.interfaceSize(12.5), gfx.WeightMedium) > halfTextW {
				twoColFits = false
				break
			}
		}
	}

	if twoColFits {
		portable := state.allPortableThemes()
		surface := state.settingsColors()
		palette := state.palette()
		curY := body.Y - state.preferencesScrollY
		topLimit := body.Y
		botLimit := body.Y + body.Height
		inView := func(y0, h float32) bool {
			return y0+h >= topLimit && y0 <= botLimit
		}
		headRect := gfx.Rect{X: body.X, Y: curY, Width: body.Width, Height: 24}
		if inView(curY, 24) {
			curY += state.settingsSectionHeading(canvas, headRect, state.tr("Appearance Theme", "主题风格"))
		} else {
			curY += 24
		}
		galleryH := float32(70)
		previewH := float32(80)
		gap := float32(7)
		cardRowH := float32(36)
		deckRowH := float32(34)
		if body.Height < 470 {
			galleryH = 60
			previewH = 64
			gap = 5
			cardRowH = 32
			deckRowH = 29
		}
		if inView(curY, galleryH) {
			state.paintThemeGallery(canvas, gfx.Rect{X: body.X, Y: curY, Width: body.Width, Height: galleryH}, labels[:], hits[:], selected)
		}
		curY += galleryH + 5

		// Curated + Imported VS Code theme chips + Import button.
		chipH := float32(24)
		if inView(curY, chipH) {
			cx := body.X
			importLbl := state.tr("+ Import", "+ 导入主题")
			importW := max(float32(66), state.settingsButtonWidth(canvas, importLbl))
			maxChipX := body.X + body.Width - importW - 6
			for idx, th := range portable {
				lbl := th.Name
				cw := canvas.TextWidthWeight(lbl, 10.5, gfx.WeightMedium) + 16
				if cx+cw > maxChipX {
					break
				}
				chip := gfx.Rect{X: cx, Y: curY, Width: cw, Height: chipH}
				cid := preferencesPortableScope.At(idx)
				active := state.activeCustomTheme != nil && strings.EqualFold(state.activeCustomTheme.Name, th.Name)
				bg, fg, border := surface.card, palette.text, surface.border
				if active {
					bg, fg, border = surface.accentSoft, surface.accent, surface.accentBorder
				} else if canvas.Hovered() == cid {
					bg = surface.tile
				}
				canvas.RoundedBorder(chip, 12, 1, border, bg)
				canvas.LabelCenter(lbl, chip, gfx.TextStyle{Size: 10.5, Weight: gfx.WeightMedium, Color: fg})
				canvas.HitWithOptions(cid, chip, lbl, gfx.HitOptions{Role: gfx.RoleRadio, Checked: active})
				if canvas.Clicked(cid) {
					state.applyPortableThemeByName(th.Name)
				}
				cx += cw + 5
			}
			impRect := gfx.Rect{X: body.X + body.Width - importW, Y: curY, Width: importW, Height: chipH}
			if state.settingsButton(canvas, preferencesImportThemeID, impRect, importLbl, false) {
				canvas.AfterPaint(state.requestImportVSCodeTheme)
			}
		}
		curY += chipH + gap

		if inView(curY, previewH) {
			state.paintLiveEditorPreview(canvas, gfx.Rect{X: body.X, Y: curY, Width: body.Width, Height: previewH})
		}
		curY += previewH + gap

		cardRows := float32(1)
		if showHeaderLayout {
			cardRows = 2
		}
		fontCardH := cardRowH * cardRows
		if inView(curY, fontCardH) {
			fontCard := state.settingsCard(canvas, gfx.Rect{X: body.X, Y: curY, Width: body.Width, Height: fontCardH}, fontCardH)
			state.paintEditorFontAndSizeRow(canvas, fontCard.row(canvas, 0, cardRowH))
			if showHeaderLayout {
				state.paintHeaderLayoutRow(canvas, fontCard.row(canvas, cardRowH, cardRowH), headerTitle, headerLabels)
			}
		}
		curY += fontCardH + gap

		if inView(curY, 22) {
			curY += state.settingsSectionHeading(canvas, gfx.Rect{X: body.X, Y: curY, Width: body.Width, Height: 22}, state.tr("Editor Display", "编辑器显示"))
		} else {
			curY += 22
		}
		pairRows := (len(options) + 1) / 2
		deckH := deckRowH * float32(pairRows)
		if inView(curY, deckH) {
			deck := state.settingsCard(canvas, gfx.Rect{X: body.X, Y: curY, Width: body.Width, Height: deckH}, deckH)
			colW := (deck.bounds.Width - 1) / 2
			leftCard := settingsCard{bounds: gfx.Rect{X: deck.bounds.X, Y: deck.bounds.Y, Width: colW, Height: deckH}, line: deck.line}
			rightCard := settingsCard{bounds: gfx.Rect{X: deck.bounds.X + colW + 1, Y: deck.bounds.Y, Width: colW, Height: deckH}, line: deck.line}
			canvas.Fill(gfx.Rect{X: deck.bounds.X + colW, Y: deck.bounds.Y + 10, Width: 1, Height: deckH - 20}, deck.line)
			for rowIdx := range pairRows {
				lIdx := rowIdx * 2
				rIdx := rowIdx*2 + 1
				if lIdx < len(options) {
					lOpt := options[lIdx]
					r := leftCard.row(canvas, float32(rowIdx)*deckRowH, deckRowH)
					if r.Y >= topLimit-2 && r.Y+r.Height <= botLimit+2 {
						state.preferenceToggle(canvas, lOpt.id, r, lOpt.label, lOpt.checked, lOpt.command)
					}
				}
				if rIdx < len(options) {
					rOpt := options[rIdx]
					r := rightCard.row(canvas, float32(rowIdx)*deckRowH, deckRowH)
					if r.Y >= topLimit-2 && r.Y+r.Height <= botLimit+2 {
						state.preferenceToggle(canvas, rOpt.id, r, rOpt.label, rOpt.checked, rOpt.command)
					}
				}
			}
		}
		curY += deckH
		totalH := (curY + state.preferencesScrollY) - body.Y
		state.preferencesMaxScroll = max(0, totalH-body.Height)
		state.preferencesScrollY = min(state.preferencesScrollY, state.preferencesMaxScroll)
		return
	}

	compactOpts := options[:6]
	title := state.tr("Theme", "主题")
	extra := state.settingsSegmentExtra(canvas, body, title, labels[:])
	headerExtra := float32(0)
	appearanceRows := float32(2)
	if showHeaderLayout {
		headerExtra = state.settingsSegmentExtra(canvas, body, headerTitle, headerLabels)
		appearanceRows = 3
	}
	gap := float32(settingsCardGap)
	if body.Height < 340 {
		gap = 8
	}
	totalRows := appearanceRows + float32(len(compactOpts))
	height = min(height, max(0, (body.Height-gap-extra-headerExtra)/totalRows))
	appearance := state.settingsCard(canvas, body, height*appearanceRows+extra+headerExtra)
	row, title := state.settingsSegmentRow(canvas, appearance, height, extra, title)
	if index := state.settingsSegments(canvas, row, title, preferencesThemeScope, labels[:], hits[:], selected); index >= 0 {
		state.command(themeOptions[index].command())
	}
	state.paintEditorFontRow(canvas, appearance.row(canvas, height+extra, height))
	if showHeaderLayout {
		hRow, hTitle := state.settingsSegmentRowAt(canvas, appearance, height*2+extra, height, headerExtra, headerTitle)
		state.paintHeaderLayoutRow(canvas, hRow, hTitle, headerLabels)
	}
	body.Y += appearance.bounds.Height + gap
	card := state.settingsCard(canvas, body, height*float32(len(compactOpts)))
	for index, option := range compactOpts {
		state.preferenceToggle(canvas, option.id, card.row(canvas, float32(index)*height, height), option.label, option.checked, option.command)
	}
}

func (state *model) paintSymbolPreferences(canvas *gfx.Canvas, body gfx.Rect, height float32) {
	spacious := body.Height >= 380 && body.Width >= 460
	if spacious {
		height = min(float32(52), height+6)
		headingH := state.settingsSectionHeading(canvas, body, state.tr("Invisible & Control Symbols", "不可打印与控制字符显示"))
		body.Y += headingH
	}
	card := state.settingsCard(canvas, body, height*2)
	labels := state.settingsTranslations([]string{"Original", "Abbreviation", "Codepoint"})
	commands := []string{"Non-Printing Mode: Original", "Non-Printing Mode: Abbreviation", "Non-Printing Mode: Codepoint"}
	hits := commands
	if state.chineseUI {
		hits = labels
	}
	if index := state.settingsSegments(canvas, card.row(canvas, 0, height), state.preferenceText("Non-printing style"), preferencesNPCModeScope,
		labels, hits, slices.Index([]string{"identity", "abbreviation", "codepoint"}, state.npcMode)); index >= 0 {
		state.command(commands[index])
	}
	state.preferenceToggle(canvas, preferencesNPCIncludeID, card.row(canvas, height, height), "Include control / Unicode EOL", state.npcIncludeControls, "Include Control Characters in NPC Mode")
}

func (state *model) settingsTranslations(labels []string) []string {
	translated := make([]string, len(labels))
	for index, label := range labels {
		translated[index] = state.preferenceText(label)
	}
	return translated
}

func (state *model) settingsSegmentWidths(canvas *gfx.Canvas, labels []string) ([]float32, float32) {
	widths := make([]float32, len(labels))
	width := float32(4)
	for index, label := range labels {
		widths[index] = max(30, canvas.TextWidthWeight(label, state.interfaceSize(11), gfx.WeightMedium)+12)
		width += widths[index]
	}
	return widths, width
}

func (state *model) settingsSegmentSpace(canvas *gfx.Canvas, rowWidth float32, title string) float32 {
	if title == "" {
		return rowWidth
	}
	return rowWidth - canvas.TextWidthWeight(title, state.interfaceSize(13), gfx.WeightMedium) - 10
}

func (state *model) settingsSegmentExtra(canvas *gfx.Canvas, body gfx.Rect, title string, labels []string) float32 {
	_, width := state.settingsSegmentWidths(canvas, labels)
	pad := float32(32)
	if body.Width < 400 {
		pad = 24
	}
	if width > state.settingsSegmentSpace(canvas, body.Width-pad, title) {
		return 24
	}
	return 0
}

func (state *model) settingsSegmentRow(canvas *gfx.Canvas, card settingsCard, height, extra float32, title string) (gfx.Rect, string) {
	return state.settingsSegmentRowAt(canvas, card, 0, height, extra, title)
}

func (state *model) settingsSegmentRowAt(canvas *gfx.Canvas, card settingsCard, top, height, extra float32, title string) (gfx.Rect, string) {
	row := card.row(canvas, top, height+extra)
	if extra > 0 {
		label := gfx.Rect{X: row.X, Y: row.Y + 4, Width: row.Width, Height: extra - 4}
		state.settingsLabel(canvas, title, label, state.palette().text, 13, gfx.WeightMedium)
		row.Y += extra
		row.Height -= extra
		return row, ""
	}
	return row, title
}

func (state *model) paintHeaderLayoutRow(canvas *gfx.Canvas, row gfx.Rect, title string, labels []string) {
	selected := 0
	if state.effectiveWinHeaderScheme() == "B" {
		selected = 1
	}
	if index := state.settingsSegments(canvas, row, title, preferencesHeaderLayoutScope, labels, labels, selected); index >= 0 {
		state.setWinHeaderScheme([]string{"A", "B"}[index])
	}
}

func (state *model) settingsSegments(canvas *gfx.Canvas, row gfx.Rect, title string, scope gfx.Scope, labels, hits []string, selected int) int {
	palette := state.palette()
	surface := state.settingsColors()
	size := state.interfaceSize(11)
	widths, width := state.settingsSegmentWidths(canvas, labels)
	trackH := min(float32(28), max(float32(20), row.Height-2))
	track := settingsControl(row, min(width, max(4, state.settingsSegmentSpace(canvas, row.Width, title))), trackH)
	if title != "" {
		state.settingsRowLabel(canvas, title, row, track)
	}
	canvas.RoundedBorder(track, 7, 1, surface.segTrackBorder, surface.segTrack)
	position := track.X + 2
	clicked := -1
	for index, label := range labels {
		itemWidth := widths[index] * (track.Width - 4) / (width - 4)
		item := gfx.Rect{X: position, Y: track.Y + 2, Width: itemWidth, Height: track.Height - 4}
		position += itemWidth
		id := scope.At(index)
		ink, weight := palette.muted, gfx.WeightRegular
		if index == selected {
			ink, weight = surface.segActiveText, gfx.WeightMedium
			canvas.Elevate(item, 6, gfx.ShadowXS)
			canvas.RoundedBorder(item, 6, 1, surface.segActiveBorder, surface.segActive)
		} else if canvas.Hovered() == id {
			canvas.Rounded(item, 6, surface.navHover)
			ink = palette.text
		}
		if canvas.FocusVisible() == id {
			canvas.RoundedBorder(item, 6, 1, palette.accent, gfx.Color{})
		}
		canvas.LabelCenter(canvas.FitLine(label, size, weight, item.Width-6), item, gfx.TextStyle{Color: ink, Size: size, Weight: weight})
		canvas.HitWithOptions(id, item, hits[index], gfx.HitOptions{Role: gfx.RoleRadio, Checked: index == selected})
		if index != selected && canvas.Clicked(id) {
			clicked = index
		}
	}
	return clicked
}

func (state *model) preferenceToggle(canvas *gfx.Canvas, id gfx.ID, row gfx.Rect, label string, checked bool, command string) {
	label = state.preferenceText(label)
	if state.paintPreferenceToggle(canvas, id, row, label, label, checked) {
		state.command(command)
	}
}

func (state *model) paintPreferenceToggle(canvas *gfx.Canvas, id gfx.ID, row gfx.Rect, text, label string, checked bool) bool {
	return state.paintPreferenceToggleState(canvas, id, row, text, label, checked, true)
}

func (state *model) paintEditorFontAndSizeRow(canvas *gfx.Canvas, row gfx.Rect) {
	palette := state.palette()
	btnH := min(float32(26), max(float32(20), row.Height-6))
	btnY := row.Y + (row.Height-btnH)/2
	incRect := gfx.Rect{X: row.X + row.Width - 26, Y: btnY, Width: 26, Height: btnH}
	valRect := gfx.Rect{X: incRect.X - 42, Y: btnY, Width: 40, Height: btnH}
	decRect := gfx.Rect{X: valRect.X - 28, Y: btnY, Width: 26, Height: btnH}

	fontLabel := state.editorFontFamily
	if fontLabel == "" {
		fontLabel = state.preferenceText("System Default")
	}
	fontBtnW := min(max(float32(104), state.settingsButtonWidth(canvas, fontLabel)), max(float32(80), decRect.X-row.X-130))
	fontRect := gfx.Rect{X: decRect.X - 8 - fontBtnW, Y: btnY, Width: fontBtnW, Height: btnH}
	controlArea := gfx.Rect{X: fontRect.X, Y: btnY, Width: incRect.X + incRect.Width - fontRect.X, Height: btnH}
	state.settingsRowLabel(canvas, state.preferenceText("Editor font"), row, controlArea)

	if state.settingsButton(canvas, preferencesFontFamilyID, fontRect, fontLabel, false) {
		cur := slices.Index(editorFontPresets, state.editorFontFamily)
		state.editorFontFamily = editorFontPresets[(cur+1)%len(editorFontPresets)]
		state.saveGeneralPreferences()
	}
	if state.paintDialogButton(canvas, preferencesFontDecID, decRect, "-", false, state.fontSize <= 9) {
		state.fontSize = max(9, state.fontSize-1)
		if state.zoomSync {
			state.subFontSize = state.fontSize
		}
		state.saveGeneralPreferences()
	}
	canvas.LabelCenter(strconv.Itoa(state.fontSize)+"px", valRect, gfx.TextStyle{Size: state.interfaceSize(11.5), Weight: gfx.WeightSemibold, Color: palette.text})
	if state.paintDialogButton(canvas, preferencesFontIncID, incRect, "+", false, state.fontSize >= 24) {
		state.fontSize = min(24, state.fontSize+1)
		if state.zoomSync {
			state.subFontSize = state.fontSize
		}
		state.saveGeneralPreferences()
	}
}

func (state *model) paintEditorFontRow(canvas *gfx.Canvas, row gfx.Rect) {
	fontLabel := state.editorFontFamily
	if fontLabel == "" {
		fontLabel = state.preferenceText("System Default")
	}
	if state.settingsAction(canvas, row, state.preferenceText("Editor font"), preferencesFontFamilyID, fontLabel) {
		cur := slices.Index(editorFontPresets, state.editorFontFamily)
		state.editorFontFamily = editorFontPresets[(cur+1)%len(editorFontPresets)]
		state.saveGeneralPreferences()
	}
}

func (state *model) paintToggleTrackAndThumb(canvas *gfx.Canvas, id gfx.ID, row gfx.Rect, checked, enabled bool) gfx.Rect {
	surface := state.settingsColors()
	if enabled && canvas.Hovered() == id {
		canvas.Rounded(row.Inset(gfx.Insets{Top: 3, Bottom: 3}), 6, surface.navHover)
	}
	track := settingsControl(row, 38, 21)
	fill := surface.toggleOff
	if !enabled {
		fill = surface.segTrack
	} else if checked {
		fill = surface.toggleOn
	}
	canvas.Rounded(track, 10.5, fill)
	thumb := gfx.Rect{X: track.X + 3, Y: track.Y + 3, Width: 15, Height: 15}
	if checked {
		thumb.X = track.X + track.Width - 18
	}
	if enabled {
		canvas.Elevate(thumb, 7.5, gfx.ShadowXS)
		canvas.Rounded(thumb, 7.5, gfx.RGB24(0xffffff))
	} else {
		canvas.Rounded(thumb, 7.5, surface.border)
	}
	if enabled && canvas.FocusVisible() == id {
		canvas.RoundedBorder(gfx.Rect{X: track.X - 2, Y: track.Y - 2, Width: track.Width + 4, Height: track.Height + 4}, 12.5, 1, surface.accent, gfx.Color{})
	}
	return track
}

func (state *model) paintPreferenceToggleState(canvas *gfx.Canvas, id gfx.ID, row gfx.Rect, text, label string, checked, enabled bool) bool {
	track := state.paintToggleTrackAndThumb(canvas, id, row, checked, enabled)
	labelRect := row
	labelRect.Width = max(20, track.X-row.X-10)
	ink := state.palette().text
	if !enabled {
		ink = state.palette().muted
	}
	state.settingsLabel(canvas, text, labelRect, ink, 13, gfx.WeightMedium)
	canvas.HitWithOptions(id, row, label, gfx.HitOptions{Role: gfx.RoleCheckbox, Checked: checked, Disabled: !enabled})
	return enabled && canvas.Clicked(id)
}

func (state *model) paintPreferenceToggleWithSubtitle(canvas *gfx.Canvas, id gfx.ID, row gfx.Rect, title, subtitle string, checked bool) bool {
	track := state.paintToggleTrackAndThumb(canvas, id, row, checked, true)
	state.settingsRowTitleSubtitle(canvas, title, subtitle, row, track)
	canvas.HitWithOptions(id, row, title, gfx.HitOptions{Role: gfx.RoleCheckbox, Checked: checked})
	return canvas.Clicked(id)
}

func (state *model) paintPreferenceChoice(canvas *gfx.Canvas, id gfx.ID, bounds gfx.Rect, text, label string, checked bool) bool {
	palette := state.palette()
	background := palette.popup
	if checked || canvas.Hovered() == id {
		background = palette.hover
	}
	canvas.Border(bounds, 1, palette.border, background)
	color := palette.text
	if checked {
		color = palette.accent
	}
	size := state.interfaceSize(11)
	canvas.LabelCenter(canvas.FitLine(text, size, gfx.WeightRegular, bounds.Width-6), bounds, gfx.TextStyle{Size: size, Color: color})
	canvas.HitWithOptions(id, bounds, label, gfx.HitOptions{Role: gfx.RoleRadio, Checked: checked})
	return canvas.Clicked(id) && !checked
}

func (state *model) paintPreferenceCheckbox(canvas *gfx.Canvas, id gfx.ID, bounds gfx.Rect, label string, checked bool) bool {
	palette := state.palette()
	if canvas.Hovered() == id {
		canvas.Fill(bounds, palette.hover)
	}
	box := gfx.Rect{X: bounds.X + 1, Y: bounds.Y + 5, Width: 17, Height: 17}
	canvas.Border(box, 1, palette.border, palette.popup)
	if checked {
		canvas.DrawIcon(checkIcon, box.Inset(gfx.All(2)), palette.accent)
	}
	state.interfaceLabel(canvas, label, gfx.Rect{X: bounds.X + 27, Y: bounds.Y, Width: bounds.Width - 29, Height: bounds.Height}, palette.text, 11)
	canvas.HitWithOptions(id, bounds, label, gfx.HitOptions{Role: gfx.RoleCheckbox, Checked: checked})
	return canvas.Clicked(id)
}
