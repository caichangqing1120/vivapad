package main

import (
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/syntax"
)

var (
	prefsResizeLeftID       = tree.ID(page, "preferences-resize-left")
	prefsResizeRightID      = tree.ID(page, "preferences-resize-right")
	prefsResizeTopID        = tree.ID(page, "preferences-resize-top")
	prefsResizeBottomID     = tree.ID(page, "preferences-resize-bottom")
	prefsResizeTopLeftID    = tree.ID(page, "preferences-resize-top-left")
	prefsResizeTopRightID   = tree.ID(page, "preferences-resize-top-right")
	prefsResizeBottomLeftID = tree.ID(page, "preferences-resize-bottom-left")
	prefsResizeCornerID     = tree.ID(page, "preferences-resize-corner")
	printSubLayoutID        = tree.ID(page, "preferences-print-layout")
)

func isPrintPreferencesPage(p int) bool {
	return p == preferencesPrintPage || p == preferencesPrintBandsPage || p == preferencesPrintFontPage
}

type settingsSurface struct {
	canvas          gfx.Color
	sidebar         gfx.Color
	sidebarTop      gfx.Color
	sidebarBottom   gfx.Color
	card            gfx.Color
	tile            gfx.Color
	tileHover       gfx.Color
	border          gfx.Color
	divider         gfx.Color
	accent          gfx.Color
	accentHover     gfx.Color
	accentSoft      gfx.Color
	accentBorder    gfx.Color
	navActive       gfx.Color
	navHover        gfx.Color
	navBar          gfx.Color
	navActiveText   gfx.Color
	navIcon         gfx.Color
	navActiveIcon   gfx.Color
	segTrack        gfx.Color
	segTrackBorder  gfx.Color
	segActive       gfx.Color
	segActiveBorder gfx.Color
	segActiveText   gfx.Color
	btnBg           gfx.Color
	btnBorder       gfx.Color
	btnHoverBg      gfx.Color
	btnText         gfx.Color
	primaryBg       gfx.Color
	primaryHoverBg  gfx.Color
	primaryText     gfx.Color
	toggleOn        gfx.Color
	toggleOff       gfx.Color
	brandStops      [2]gfx.Color
	brandText       gfx.Color
	heroStops       [3]gfx.Color
}

func (state *model) settingsColors() settingsSurface {
	palette := state.palette()
	if state.renderTheme == syntax.ClassicLight {
		// Unified Crisp Studio Light & Electric Indigo (aligned with classicPalette)
		return settingsSurface{
			canvas:          gfx.RGB24(0xf8f9fc),
			sidebar:         gfx.RGB24(0xf1f3f8),
			sidebarTop:      gfx.RGB24(0xf3f5fa),
			sidebarBottom:   gfx.RGB24(0xe8ecf4),
			card:            gfx.RGB24(0xffffff),
			tile:            gfx.RGB24(0xf2f4f9),
			tileHover:       gfx.RGB24(0xe8ecf4),
			border:          gfx.RGB24(0xd8dde8),
			divider:         gfx.RGB24(0xe9edf5),
			accent:          gfx.RGB24(0x4f46e5),
			accentHover:     gfx.RGB24(0x4338ca),
			accentSoft:      gfx.RGB24(0xeef2ff),
			accentBorder:    gfx.RGB24(0xc7d2fe),
			navActive:       gfx.RGB24(0xffffff),
			navHover:        gfx.RGBA(255, 255, 255, 0.65),
			navBar:          gfx.RGB24(0x4f46e5),
			navActiveText:   gfx.RGB24(0x1e1b4b),
			navIcon:         gfx.RGB24(0x64748b),
			navActiveIcon:   gfx.RGB24(0x4f46e5),
			segTrack:        gfx.RGB24(0xe9edf4),
			segTrackBorder:  gfx.RGB24(0xd8dfe9),
			segActive:       gfx.RGB24(0xffffff),
			segActiveBorder: gfx.RGB24(0xcbd3e1),
			segActiveText:   gfx.RGB24(0x1e1b4b),
			btnBg:           gfx.RGB24(0xffffff),
			btnBorder:       gfx.RGB24(0xd2d8e4),
			btnHoverBg:      gfx.RGB24(0xf1f4f9),
			btnText:         gfx.RGB24(0x1f2430),
			primaryBg:       gfx.RGB24(0x4f46e5),
			primaryHoverBg:  gfx.RGB24(0x4338ca),
			primaryText:     gfx.RGB24(0xffffff),
			toggleOn:        gfx.RGB24(0x4f46e5),
			toggleOff:       gfx.RGB24(0xcbd5e1),
			brandStops:      [2]gfx.Color{gfx.RGB24(0x4f46e5), gfx.RGB24(0x7c3aed)},
			brandText:       gfx.RGB24(0xffffff),
			heroStops:       [3]gfx.Color{gfx.RGB24(0x1e1b4b), gfx.RGB24(0x312e81), gfx.RGB24(0x4338ca)},
		}
	}
	if state.renderTheme == syntax.Monokai {
		// Espresso Charcoal & Acid Chartreuse
		return settingsSurface{
			canvas:          gfx.RGB24(0x1f201a),
			sidebar:         gfx.RGB24(0x191a15),
			sidebarTop:      gfx.RGB24(0x1a1b16),
			sidebarBottom:   gfx.RGB24(0x151612),
			card:            gfx.RGB24(0x282923),
			tile:            gfx.RGB24(0x30322a),
			tileHover:       gfx.RGB24(0x3a3c32),
			border:          gfx.RGB24(0x3e4036),
			divider:         gfx.RGB24(0x32342c),
			accent:          gfx.RGB24(0xa6e22e),
			accentHover:     gfx.RGB24(0x95ce24),
			accentSoft:      gfx.RGB24(0x313723),
			accentBorder:    gfx.RGB24(0x566439),
			navActive:       gfx.RGB24(0x31332a),
			navHover:        gfx.RGB24(0x262820),
			navBar:          gfx.RGB24(0xa6e22e),
			navActiveText:   gfx.RGB24(0xf8f8f2),
			navIcon:         gfx.RGB24(0xa6a596),
			navActiveIcon:   gfx.RGB24(0xa6e22e),
			segTrack:        gfx.RGB24(0x191a15),
			segTrackBorder:  gfx.RGB24(0x33352c),
			segActive:       gfx.RGB24(0x35372d),
			segActiveBorder: gfx.RGB24(0x525447),
			segActiveText:   gfx.RGB24(0xf8f8f2),
			btnBg:           gfx.RGB24(0x303229),
			btnBorder:       gfx.RGB24(0x47493d),
			btnHoverBg:      gfx.RGB24(0x3c3e33),
			btnText:         gfx.RGB24(0xf8f8f2),
			primaryBg:       gfx.RGB24(0xa6e22e),
			primaryHoverBg:  gfx.RGB24(0xb7ef42),
			primaryText:     gfx.RGB24(0x181914),
			toggleOn:        gfx.RGB24(0xa6e22e),
			toggleOff:       gfx.RGB24(0x45473d),
			brandStops:      [2]gfx.Color{gfx.RGB24(0xa6e22e), gfx.RGB24(0x66d9ef)},
			brandText:       gfx.RGB24(0x181914),
			heroStops:       [3]gfx.Color{gfx.RGB24(0x22241b), gfx.RGB24(0x2f3422), gfx.RGB24(0x3b4428)},
		}
	}
	// Obsidian Slate & Luminous Periwinkle (Modern Dark)
	_ = palette
	return settingsSurface{
		canvas:          gfx.RGB24(0x13161e),
		sidebar:         gfx.RGB24(0x161a23),
		sidebarTop:      gfx.RGB24(0x181c26),
		sidebarBottom:   gfx.RGB24(0x12151d),
		card:            gfx.RGB24(0x1b202c),
		tile:            gfx.RGB24(0x222838),
		tileHover:       gfx.RGB24(0x2a3144),
		border:          gfx.RGB24(0x2b3346),
		divider:         gfx.RGB24(0x242a3a),
		accent:          gfx.RGB24(0x818cf8),
		accentHover:     gfx.RGB24(0x6366f1),
		accentSoft:      gfx.RGB24(0x232844),
		accentBorder:    gfx.RGB24(0x454f82),
		navActive:       gfx.RGB24(0x23293b),
		navHover:        gfx.RGB24(0x1f2433),
		navBar:          gfx.RGB24(0x818cf8),
		navActiveText:   gfx.RGB24(0xf8fafc),
		navIcon:         gfx.RGB24(0x94a3b8),
		navActiveIcon:   gfx.RGB24(0x818cf8),
		segTrack:        gfx.RGB24(0x12151d),
		segTrackBorder:  gfx.RGB24(0x262d3f),
		segActive:       gfx.RGB24(0x272f44),
		segActiveBorder: gfx.RGB24(0x3e4866),
		segActiveText:   gfx.RGB24(0xf8fafc),
		btnBg:           gfx.RGB24(0x23293a),
		btnBorder:       gfx.RGB24(0x363f57),
		btnHoverBg:      gfx.RGB24(0x2d354a),
		btnText:         gfx.RGB24(0xe2e8f0),
		primaryBg:       gfx.RGB24(0x6366f1),
		primaryHoverBg:  gfx.RGB24(0x4f46e5),
		primaryText:     gfx.RGB24(0xffffff),
		toggleOn:        gfx.RGB24(0x6366f1),
		toggleOff:       gfx.RGB24(0x32394c),
		brandStops:      [2]gfx.Color{gfx.RGB24(0x6366f1), gfx.RGB24(0x8b5cf6)},
		brandText:       gfx.RGB24(0xffffff),
		heroStops:       [3]gfx.Color{gfx.RGB24(0x17153b), gfx.RGB24(0x2e236c), gfx.RGB24(0x433d8b)},
	}
}

func (state *model) ensurePreferencesSearch() {
	if state.preferencesSearch == nil {
		state.preferencesSearch = text.NewEditor("")
	}
}

func (state *model) preferencesSearchField(id gfx.ID) bool {
	return state.preferencesOpen && id == preferencesSearchID
}

func (state *model) closePreferences() {
	state.preferencesOpen, state.printVariableOpen = false, false
	state.resetPreferencesPending = false
	state.prefsResizeMode = 0
	state.preferencesScrollY = 0
	state.preferencesMaxScroll = 0
	state.prefMapper = nil
	if state.preferencesSearch != nil && state.preferencesSearch.String() != "" {
		state.preferencesSearch = text.NewEditor("")
	}
	state.requestEditorCommandFocus()
}

func (state *model) preferencesDialogVerticalLimits(viewportHeight float32) (minH, maxH, topMinY float32) {
	topMinY = 24
	if state != nil && state.customTitlebar && !state.fullscreen {
		topMinY = max(topMinY, customTitlebarHeightFor(state, false)+8)
	}
	if viewportHeight >= 520 {
		maxH = max(0, viewportHeight-2*topMinY)
	} else {
		maxH = max(0, viewportHeight-topMinY-12)
	}
	minH = min(float32(360), maxH)
	return minH, maxH, topMinY
}

func (state *model) preferencesDialogSize(viewport gfx.Size) (float32, float32) {
	maxW := max(0, viewport.Width-32)
	minW := min(float32(560), maxW)
	minH, maxH, _ := state.preferencesDialogVerticalLimits(viewport.Height)
	width := float32(920)
	if state.prefsCustomWidth > 0 {
		width = state.prefsCustomWidth
	}
	height := float32(538)
	if state.prefsCustomHeight > 0 {
		height = state.prefsCustomHeight
	}
	return max(minW, min(width, maxW)), max(minH, min(height, maxH))
}

type preferencesCategory struct {
	id       gfx.ID
	page     int
	icon     gfx.Icon
	group    int
	title    string
	detail   string
	zh       string
	keywords string
}

func preferencesCategories() []preferencesCategory {
	return []preferencesCategory{
		{preferencesGeneralID, preferencesGeneralPage, settingsIcon, 0, "General", "Language, text size, and startup", "语言、文字大小和启动选项", "general language chinese english ui text size tab numbers updates shortcut mapper config reset explorer shell context menu register unregister sync folder directory share pack global hotkey scratchpad 通用 语言 中文 英文 界面 字号 序号 更新 快捷键 配置 重置 资源管理器 右键 菜单 注册 清理 同步 目录 分享 全局热键 草稿"},
		{preferencesSessionID, preferencesSessionPage, historyIcon, 0, "Session", "Restore session, drafts, and admin cache", "恢复上次会话、草稿与提权保存缓存", "session restore unsaved temp draft trash archive undo admin cache duration timeout clear 会话 恢复 未保存 临时 草稿箱 归档 撤销 提权 缓存 时长"},
		{preferencesEditingID, preferencesEditingPage, codeIcon, 0, "Editing", "Tabs, indentation, and brackets", "制表符、缩进和括号", "editing tab width indent spaces tabs auto bracket detect editorconfig rainbow csv 编辑 制表符 缩进 空格 括号 自动检测"},
		{preferencesViewID, preferencesViewPage, eyeIcon, 0, "View", "Appearance and editor display", "主题和编辑器显示", "view theme light dark monokai font wrap line numbers whitespace eol indent guide zoom header layout compact tabs minimal menu toolbar style token colors keyword string comment number function palette 视图 外观 主题 深色 浅色 字体 换行 行号 空白 行尾 缩进 缩放 顶栏 布局 紧凑标签 极简菜单 汉堡 样式 配色 颜色 关键字 字符串 注释 数字 函数"},
		{preferencesSymbolsID, preferencesSymbolsPage, hashIcon, 0, "Symbols", "Non-printing characters", "不可打印字符", "symbols non-printing npc control unicode eol identity abbreviation codepoint 符号 不可打印 控制字符 码位 缩写"},
		{preferencesRedactionID, preferencesRedactionPage, lockIcon, 0, "Privacy", "Local smart redaction (off by default)", "本地智能脱敏（默认关闭）", "redaction redact privacy sensitive secret mask bearer jwt token credential password api key ip email phone local smart 脱敏 隐私 敏感 机密 掩码 令牌 凭据 密码 密钥 邮箱 电话 智能"},
		{preferencesStylesID, preferencesStylesPage, paletteBrushIcon, 0, "Styles", "Token color overrides", "自定义语法高亮颜色", "style styles colors token overrides keyword string comment number function background foreground palette 样式 配色 颜色 覆写 关键字 字符串 注释 数字 函数 背景 前景"},
		{preferencesPrintID, preferencesPrintPage, printIcon, 1, "Print", "Margins & print fonts", "边距与打印字体", "print wysiwyg invert margin mm line numbers form feed header footer left middle right variable path date time font size bold italic typography 打印 颜色 页边距 行号 换页 页眉 页脚 变量 路径 日期 时间 打印字体 字号 粗体 斜体"},
		{preferencesShortcutsID, preferencesShortcutsPage, keyboardIcon, 2, "Shortcuts", "Search and customize keybindings", "搜索、录制与自定义全部快捷键", "shortcuts keybindings hotkey keyboard map bind reset 快捷键 按键 绑定 映射 冲突"},
		{preferencesSyncID, preferencesSyncPage, refreshIcon, 2, "Sync", "Serverless config sync folder", "通过共享文件夹同步设置", "sync config folder directory share pack icloud onedrive git 同步 配置 目录 分享 云盘"},
		{preferencesAboutID, preferencesAboutPage, infoIcon, 2, "About & Updates", "VivaPad build and software updates", "VivaPad 构建信息和软件更新", "about version build commit platform update channel beta auto check download install links github issues 关于 版本 平台 构建 更新 渠道 下载 安装 反馈"},
	}
}

func (category preferencesCategory) matches(query string) bool {
	if query == "" {
		return true
	}
	needle := strings.ToLower(strings.TrimSpace(query))
	if needle == "" {
		return true
	}
	haystack := strings.ToLower(strings.Join([]string{category.title, category.detail, category.zh, category.keywords}, " "))
	for _, token := range strings.Fields(needle) {
		if !strings.Contains(haystack, token) {
			return false
		}
	}
	return true
}

func (state *model) paintPreferencesDialog(canvas *gfx.Canvas, size gfx.Size) {
	palette := state.palette()
	surface := state.settingsColors()
	escape := preferencesCloseID
	if state.resetPreferencesPending {
		escape = cancelResetPreferencesID
	}
	canvas.SetEscapeTarget(escape)
	canvas.PushLayer(3)
	viewport := gfx.Rect{Width: size.Width, Height: size.Height}
	canvas.Fill(viewport, gfx.RGBA(10, 12, 18, 0.36))
	canvas.HitWithOptions(dialogBackdropID, viewport, state.tr("Preferences dialog", "偏好设置对话框"), gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
	canvas.PushLayer(4)

	width, height := state.preferencesDialogSize(size)
	_, _, topMinY := state.preferencesDialogVerticalLimits(size.Height)
	x, y := (size.Width-width)/2, max(min(topMinY, max(0, size.Height-height)), (size.Height-height)/2)
	shell := gfx.Rect{X: x, Y: y, Width: width, Height: height}
	canvas.Elevate(shell, 16, gfx.ShadowLG)
	canvas.RoundedBorder(shell, 16, 1, surface.border, surface.canvas)

	sidebar := min(float32(218), max(float32(186), width*.24))
	if width < 700 {
		sidebar = min(float32(164), width*.268)
	}
	canvas.Clip(gfx.Rect{X: x + 1, Y: y + 1, Width: sidebar - 1, Height: height - 2})
	canvas.FillGradient(shell.Inset(gfx.All(1)), 15, 180, []gfx.GradientStop{
		gfx.Stop(0, surface.sidebarTop),
		gfx.Stop(1, surface.sidebarBottom),
	})
	canvas.Unclip()
	canvas.Fill(gfx.Rect{X: x + sidebar, Y: y + 1, Width: 1, Height: height - 2}, surface.border)

	showSearch := height >= 440 && sidebar >= 164
	if showSearch {
		crestRect := gfx.Rect{X: x + 16, Y: y + 16, Width: 26, Height: 26}
		canvas.FillGradient(crestRect, 7, 135, []gfx.GradientStop{
			gfx.Stop(0, surface.brandStops[0]),
			gfx.Stop(1, surface.brandStops[1]),
		})
		canvas.DrawIcon(codeIcon, crestRect.Inset(gfx.All(6)), surface.brandText)
		headerTextW := sidebar - 64
		showVersion := sidebar >= 205
		if showVersion {
			headerTextW = sidebar - 104
		}
		state.settingsLabel(canvas, "VivaPad", gfx.Rect{X: x + 50, Y: y + 13, Width: headerTextW, Height: 18}, palette.text, 13.5, gfx.WeightSemibold)
		state.interfaceLabel(canvas, state.tr("Preferences", "偏好设置"), gfx.Rect{X: x + 50, Y: y + 32, Width: headerTextW, Height: 14}, palette.muted, 9.5)
		if showVersion {
			verText := shortVersionBadge()
			badgeW := max(28, canvas.TextWidthWeight(verText, 9.5, gfx.WeightSemibold)+12)
			verBadge := gfx.Rect{X: x + sidebar - badgeW - 14, Y: y + 19, Width: badgeW, Height: 17}
			canvas.RoundedBorder(verBadge, 8.5, 1, surface.accentBorder, surface.accentSoft)
			canvas.LabelCenter(verText, verBadge, gfx.TextStyle{Size: 9.5, Color: surface.accent, Weight: gfx.WeightSemibold})
		}
	} else {
		state.settingsLabel(canvas, state.tr("Settings", "设置"), gfx.Rect{X: x + 18, Y: y + 12, Width: sidebar - 32, Height: 26}, palette.text, 15, gfx.WeightSemibold)
	}

	navTop := y + 44
	query := ""
	if showSearch {
		state.ensurePreferencesSearch()
		searchRect := gfx.Rect{X: x + 12, Y: y + 54, Width: sidebar - 24, Height: 30}
		searchBorder, searchBorderW := surface.border, float32(1)
		if canvas.Focused() == preferencesSearchID {
			searchBorder, searchBorderW = surface.accent, 1.5
		}
		canvas.RoundedBorder(searchRect, 8, searchBorderW, searchBorder, surface.card)
		canvas.DrawIcon(searchIcon, gfx.Rect{X: searchRect.X + 9, Y: searchRect.Y + 8, Width: 13, Height: 13}, palette.muted)
		textContent := gfx.Rect{X: searchRect.X + 27, Y: searchRect.Y, Width: max(0, searchRect.Width-35), Height: searchRect.Height}
		inputTheme := state.uiTheme()
		inputTheme.Metrics.ControlHeight, inputTheme.Metrics.FontSizeM, inputTheme.Metrics.RadiusControl = searchRect.Height, state.interfaceSize(11), 8
		inputTheme.Background, inputTheme.Foreground = surface.card, palette.text
		inputTheme.MutedForeground = palette.muted
		components.PaintInputContent(canvas, inputTheme, searchRect, textContent, components.InputSnapshot{
			ID:              preferencesSearchID,
			Label:           state.tr("Search settings", "搜索设置"),
			Placeholder:     state.tr("Search settings", "搜索设置"),
			Value:           canvas.FitLine(state.preferencesSearch.String(), state.interfaceSize(11), gfx.WeightRegular, max(0, textContent.Width-4)),
			PlatformEditing: canvas.Focused() == preferencesSearchID,
		})
		query = state.preferencesSearch.String()
		navTop = y + 96
	} else if state.preferencesSearch != nil {
		query = state.preferencesSearch.String()
	}

	allCategories := preferencesCategories()
	filtered := make([]preferencesCategory, 0, len(allCategories))
	for _, cat := range allCategories {
		if cat.matches(query) {
			filtered = append(filtered, cat)
		}
	}
	if len(filtered) == 0 {
		state.interfaceLabel(canvas, state.tr("No matching settings", "无匹配设置项"), gfx.Rect{X: x + 16, Y: navTop + 8, Width: sidebar - 32, Height: 24}, palette.muted, 11)
	}

	active := allCategories[0]
	for _, cat := range allCategories {
		if cat.page == state.preferencesPage || (cat.page == preferencesPrintPage && isPrintPreferencesPage(state.preferencesPage)) {
			active = cat
			break
		}
	}
	if len(filtered) > 0 {
		foundActive := false
		for _, cat := range filtered {
			if cat.page == state.preferencesPage || (cat.page == preferencesPrintPage && isPrintPreferencesPage(state.preferencesPage)) {
				active = cat
				foundActive = true
				break
			}
		}
		if !foundActive && query != "" {
			active = filtered[0]
			state.preferencesPage = active.page
		}
	}

	showGroupDividers := height >= 440 && strings.TrimSpace(query) == ""
	groupHeadingH := float32(20)
	dividerCount := 0
	if showGroupDividers {
		dividerCount = 3
	}
	navAvail := max(0, y+height-14-navTop-float32(dividerCount)*groupHeadingH)
	count := max(1, len(filtered))
	navHeight := min(float32(29), max(0, (navAvail-float32(count-1)*2)/float32(count)))
	compactNav := height < 440 || sidebar < 185
	iconSize := min(float32(14), max(11, navHeight-10))
	navTextSize := float32(12.5)
	if compactNav {
		iconSize = min(float32(12), iconSize)
		navTextSize = 11.5
	}
	groupTitles := [3]string{
		state.tr("WORKSPACE", "工作台"),
		state.tr("PRINT", "打印排版"),
		state.tr("SYSTEM", "系统与关于"),
	}
	navY := navTop
	prevGroup := -1
	for _, category := range filtered {
		if showGroupDividers && category.group != prevGroup {
			if prevGroup >= 0 {
				navY += 6
			}
			if category.group >= 0 && category.group < len(groupTitles) {
				state.settingsLabel(canvas, groupTitles[category.group], gfx.Rect{X: x + 16, Y: navY, Width: sidebar - 32, Height: 16}, palette.muted, 9.5, gfx.WeightSemibold)
			}
			navY += 18
		}
		prevGroup = category.group
		bounds := gfx.Rect{X: x + 10, Y: navY, Width: sidebar - 20, Height: navHeight}
		navY += navHeight + 2
		selected := state.preferencesPage == category.page
		ink, iconInk, weight := palette.text, surface.navIcon, gfx.WeightRegular
		if selected {
			active = category
			ink, iconInk, weight = surface.navActiveText, surface.navActiveIcon, gfx.WeightSemibold
			if state.renderTheme == syntax.ClassicLight {
				canvas.Elevate(bounds, 8, gfx.ShadowXS)
			}
			canvas.RoundedBorder(bounds, 8, 1, surface.border, surface.navActive)
			barH := min(float32(16), max(8, bounds.Height-10))
			canvas.Rounded(gfx.Rect{X: bounds.X + 2.5, Y: bounds.Y + (bounds.Height-barH)/2, Width: 3, Height: barH}, 1.5, surface.navBar)
		} else if canvas.Hovered() == category.id {
			canvas.Rounded(bounds, 8, surface.navHover)
		}
		if canvas.FocusVisible() == category.id {
			canvas.RoundedBorder(bounds, 8, 1, surface.accent, gfx.Color{})
		}
		iconLeft := float32(12)
		textGap := float32(8)
		rightInset := float32(10)
		if compactNav {
			iconLeft, textGap, rightInset = 7, 6, 4
		}
		iconRect := gfx.Rect{X: bounds.X + iconLeft, Y: bounds.Y + (bounds.Height-iconSize)/2, Width: iconSize, Height: iconSize}
		canvas.DrawIcon(category.icon, iconRect, iconInk)
		label := state.preferenceText(category.title)
		// Keep the compact sidebar readable at 640x400 with the large UI scale.
		// The full title remains available through the hit target and tooltip.
		if compactNav && category.page == preferencesAboutPage {
			label = state.tr("About", "关于")
		}
		labelRect := gfx.Rect{X: iconRect.X + iconRect.Width + textGap, Y: bounds.Y, Width: max(12, bounds.X+bounds.Width-iconRect.X-iconRect.Width-textGap-rightInset), Height: bounds.Height}
		state.settingsLabel(canvas, label, labelRect, ink, navTextSize, weight)
		canvas.HitWithOptions(category.id, bounds, label, gfx.HitOptions{Role: gfx.RoleTab, Selected: selected})
	}
	for _, category := range filtered {
		if canvas.Clicked(category.id) {
			state.preferencesPage, active = category.page, category
			state.resetPreferencesPending, state.printVariableOpen = false, false
			state.preferencesNotice = ""
			state.preferencesScrollY = 0
		}
	}

	// Right reading column with integrated header close action.
	paneX := x + sidebar + 1
	paneW := width - sidebar - 2
	horizPad := float32(18)
	if paneW >= 540 {
		horizPad = 28
	}
	maxColW := float32(660)
	contentWidth := min(maxColW, max(100, paneW-horizPad*2))
	contentX := paneX + (paneW-contentWidth)/2

	compactHeader := height < 440
	headerHeight := float32(72)
	closeSize := float32(30)
	closeBounds := gfx.Rect{X: max(contentX+contentWidth-closeSize, x+width-18-closeSize), Y: y + 16, Width: closeSize, Height: closeSize}
	if compactHeader {
		headerHeight = 52
		closeSize = 26
		closeBounds = gfx.Rect{X: x + width - 12 - closeSize, Y: y + 10, Width: closeSize, Height: closeSize}
	}
	titleWidth := max(40, closeBounds.X-contentX-12)
	if isPrintPreferencesPage(state.preferencesPage) {
		printTabs := [3]struct {
			id      gfx.ID
			page    int
			en, cEn string
			zh, cZh string
			w, cw   float32
		}{
			{printSubLayoutID, preferencesPrintPage, "Layout", "Layout", "布局", "布局", 72, 58},
			{preferencesPrintBandsID, preferencesPrintBandsPage, "Header/Footer", "Bands", "页眉页脚", "页眉页脚", 104, 72},
			{preferencesPrintFontsID, preferencesPrintFontPage, "Fonts", "Fonts", "字体", "字体", 66, 54},
		}
		segH := float32(28)
		segY := y + 17
		if compactHeader {
			segH = 24
			segY = y + 11
		}
		segW := float32(4)
		for _, pt := range printTabs {
			if compactHeader {
				segW += pt.cw
			} else {
				segW += pt.w
			}
		}
		segX := closeBounds.X - 8 - segW
		if segX > contentX+80 {
			titleWidth = segX - contentX - 8
			track := gfx.Rect{X: segX, Y: segY, Width: segW, Height: segH}
			canvas.RoundedBorder(track, 7, 1, surface.segTrackBorder, surface.segTrack)
			tx := track.X + 2
			for _, pt := range printTabs {
				tw := pt.w
				lbl := state.tr(pt.en, pt.zh)
				if compactHeader {
					tw = pt.cw
					lbl = state.tr(pt.cEn, pt.cZh)
				}
				tb := gfx.Rect{X: tx, Y: track.Y + 2, Width: tw, Height: segH - 4}
				tx += tw
				sel := state.preferencesPage == pt.page
				ink, weight := palette.muted, gfx.WeightRegular
				if sel {
					canvas.RoundedBorder(tb, 5, 1, surface.segActiveBorder, surface.segActive)
					ink, weight = surface.segActiveText, gfx.WeightSemibold
				} else if canvas.Hovered() == pt.id {
					ink = palette.text
				}
				canvas.LabelCenter(canvas.FitLine(lbl, 10.5, weight, max(0, tb.Width-4)), tb, gfx.TextStyle{Size: 10.5, Weight: weight, Color: ink})
				canvas.HitWithOptions(pt.id, tb, lbl, gfx.HitOptions{Role: gfx.RoleTab, Selected: sel})
				if canvas.Clicked(pt.id) && !sel {
					state.preferencesPage = pt.page
					state.printVariableOpen = false
					state.preferencesScrollY = 0
				}
			}
		}
	}
	if compactHeader {
		state.settingsLabel(canvas, state.preferenceText(active.title), gfx.Rect{X: contentX, Y: y + 9, Width: titleWidth, Height: 22}, palette.text, 16, gfx.WeightSemibold)
		state.interfaceLabel(canvas, state.tr(active.detail, active.zh), gfx.Rect{X: contentX, Y: y + 30, Width: titleWidth, Height: 17}, palette.muted, 11)
	} else {
		state.settingsLabel(canvas, state.preferenceText(active.title), gfx.Rect{X: contentX, Y: y + 16, Width: titleWidth, Height: 27}, palette.text, 20, gfx.WeightSemibold)
		state.interfaceLabel(canvas, state.tr(active.detail, active.zh), gfx.Rect{X: contentX, Y: y + 45, Width: max(40, closeBounds.X-contentX-12), Height: 18}, palette.muted, 12)
	}
	closeFill, closeBorder, closeInk := surface.tile, surface.border, palette.muted
	if canvas.Hovered() == preferencesCloseID {
		closeFill, closeBorder, closeInk = surface.tileHover, surface.accentBorder, palette.text
	}
	if canvas.FocusVisible() == preferencesCloseID {
		closeBorder = surface.accent
	}
	canvas.RoundedBorder(closeBounds, 8, 1, closeBorder, closeFill)
	canvas.DrawIcon(closeIcon, closeBounds.Inset(gfx.All(8)), closeInk)
	canvas.HoverHint(page, closeBounds, state.tr("Close (Esc)", "关闭 (Esc)"), preferencesCloseID)
	if hitButton(canvas, preferencesCloseID, closeBounds, state.tr("Close", "关闭")) {
		state.closePreferences()
		state.paintPreferencesResizeHandles(canvas, shell)
		canvas.PopLayer()
		canvas.PopLayer()
		return
	}

	bottomPad := float32(16)
	if compactHeader {
		bottomPad = 10
	}
	noticeH := float32(0)
	if strings.TrimSpace(state.preferencesNotice) != "" {
		noticeH = 30
	}
	body := gfx.Rect{X: contentX, Y: y + headerHeight, Width: contentWidth, Height: height - headerHeight - bottomPad - noticeH}
	rowHeight := min(float32(44), max(0, (body.Height-12)/7))
	state.preferencesMaxScroll = 0
	canvas.Clip(body)
	switch state.preferencesPage {
	case preferencesEditingPage:
		state.paintEditingPreferences(canvas, body, rowHeight)
	case preferencesViewPage:
		state.paintViewPreferences(canvas, body, rowHeight)
	case preferencesPrintPage:
		state.paintPrintPreferences(canvas, body, rowHeight)
	case preferencesPrintBandsPage:
		state.paintPrintBandsPreferences(canvas, body, rowHeight)
	case preferencesPrintFontPage:
		state.paintPrintFontPreferences(canvas, body, rowHeight)
	case preferencesSymbolsPage:
		state.paintSymbolPreferences(canvas, body, rowHeight)
	case preferencesGeneralPage:
		state.paintGeneralPreferences(canvas, body, rowHeight)
	case preferencesSessionPage:
		state.paintSessionPreferences(canvas, body, rowHeight)
	case preferencesShortcutsPage:
		state.paintShortcutsPreferences(canvas, body)
	case preferencesAboutPage:
		state.paintUpdatePreferences(canvas, body)
	case preferencesRedactionPage:
		state.paintRedactionPreferences(canvas, body, rowHeight)
	case preferencesStylesPage:
		state.paintStylePreferences(canvas, body, rowHeight)
	case preferencesSyncPage:
		state.paintSyncPreferences(canvas, body, rowHeight)
	}
	canvas.Unclip()

	if noticeH > 0 {
		noticeBox := gfx.Rect{X: contentX, Y: y + height - bottomPad - 24, Width: contentWidth, Height: 24}
		canvas.RoundedBorder(noticeBox, 7, 1, surface.accentBorder, surface.accentSoft)
		state.interfaceLabel(canvas, state.preferencesNotice, noticeBox.Inset(gfx.Insets{Left: 10, Right: 10}), surface.accent, 11)
	}
	state.paintPreferencesResizeHandles(canvas, shell)
	canvas.PopLayer()
	canvas.PopLayer()
}

func (state *model) paintPreferencesResizeHandles(canvas *gfx.Canvas, shell gfx.Rect) {
	palette := state.palette()
	topLeft := gfx.Rect{X: shell.X - 9, Y: shell.Y - 9, Width: 18, Height: 18}
	topRight := gfx.Rect{X: shell.X + shell.Width - 9, Y: shell.Y - 9, Width: 18, Height: 18}
	bottomLeft := gfx.Rect{X: shell.X - 9, Y: shell.Y + shell.Height - 9, Width: 18, Height: 18}
	bottomRight := gfx.Rect{X: shell.X + shell.Width - 9, Y: shell.Y + shell.Height - 9, Width: 18, Height: 18}
	left := gfx.Rect{X: shell.X - 6, Y: shell.Y + 9, Width: 12, Height: max(0, shell.Height-18)}
	right := gfx.Rect{X: shell.X + shell.Width - 6, Y: shell.Y + 9, Width: 12, Height: max(0, shell.Height-18)}
	top := gfx.Rect{X: shell.X + 9, Y: shell.Y - 6, Width: max(0, shell.Width-18), Height: 12}
	bottom := gfx.Rect{X: shell.X + 9, Y: shell.Y + shell.Height - 6, Width: max(0, shell.Width-18), Height: 12}
	gripColor := palette.muted
	if canvas.Hovered() == prefsResizeCornerID || state.prefsResizeMode == 3 {
		gripColor = palette.accent
	}
	for _, pt := range [][2]float32{{6, 6}, {10, 6}, {6, 10}} {
		canvas.Rounded(gfx.Rect{X: shell.X + shell.Width - pt[0], Y: shell.Y + shell.Height - pt[1], Width: 2, Height: 2}, 1, gripColor)
	}
	resizeW := state.tr("Resize preferences width", "调整偏好设置宽度")
	resizeH := state.tr("Resize preferences height", "调整偏好设置高度")
	resizeDiag := state.tr("Resize preferences dialog", "调整偏好设置窗口大小")
	canvas.HitWithOptions(prefsResizeLeftID, left, resizeW, gfx.HitOptions{Role: gfx.RoleSlider, Cursor: gfx.PointerCursorResizeHorizontal, SkipFocus: true})
	canvas.HitWithOptions(prefsResizeRightID, right, resizeW, gfx.HitOptions{Role: gfx.RoleSlider, Cursor: gfx.PointerCursorResizeHorizontal, SkipFocus: true})
	canvas.HitWithOptions(prefsResizeTopID, top, resizeH, gfx.HitOptions{Role: gfx.RoleSlider, Cursor: gfx.PointerCursorResizeVertical, SkipFocus: true})
	canvas.HitWithOptions(prefsResizeBottomID, bottom, resizeH, gfx.HitOptions{Role: gfx.RoleSlider, Cursor: gfx.PointerCursorResizeVertical, SkipFocus: true})
	canvas.HitWithOptions(prefsResizeTopLeftID, topLeft, resizeDiag, gfx.HitOptions{Role: gfx.RoleSlider, Cursor: gfx.PointerCursorResizeNWSE, SkipFocus: true})
	canvas.HitWithOptions(prefsResizeTopRightID, topRight, resizeDiag, gfx.HitOptions{Role: gfx.RoleSlider, Cursor: gfx.PointerCursorResizeNESW, SkipFocus: true})
	canvas.HitWithOptions(prefsResizeBottomLeftID, bottomLeft, resizeDiag, gfx.HitOptions{Role: gfx.RoleSlider, Cursor: gfx.PointerCursorResizeNESW, SkipFocus: true})
	canvas.HitWithOptions(prefsResizeCornerID, bottomRight, resizeDiag, gfx.HitOptions{Role: gfx.RoleSlider, Cursor: gfx.PointerCursorResizeNWSE, SkipFocus: true})
}

type settingsCard struct {
	bounds gfx.Rect
	line   gfx.Color
}

const settingsCardGap = 12

func (state *model) settingsSectionHeading(canvas *gfx.Canvas, bounds gfx.Rect, label string) float32 {
	if label == "" {
		return 0
	}
	palette := state.palette()
	state.settingsLabel(canvas, label, gfx.Rect{X: bounds.X + 2, Y: bounds.Y, Width: bounds.Width - 4, Height: 20}, palette.muted, 11.5, gfx.WeightSemibold)
	return 22
}

func (state *model) settingsCard(canvas *gfx.Canvas, bounds gfx.Rect, height float32) settingsCard {
	bounds.Height = height
	surface := state.settingsColors()
	if state.renderTheme == syntax.ClassicLight {
		canvas.Elevate(bounds, 10, gfx.ShadowXS)
	}
	canvas.RoundedBorder(bounds, 10, 1, surface.border, surface.card)
	return settingsCard{bounds: bounds, line: surface.divider}
}

func (card settingsCard) row(canvas *gfx.Canvas, top, height float32) gfx.Rect {
	pad := float32(16)
	if card.bounds.Width < 400 {
		pad = 12
	}
	row := gfx.Rect{X: card.bounds.X + pad, Y: card.bounds.Y + top, Width: max(20, card.bounds.Width-pad*2), Height: height}
	if top > 0 {
		canvas.Fill(gfx.Rect{X: row.X, Y: row.Y, Width: row.Width, Height: 1}, card.line)
	}
	return row
}

func settingsControl(row gfx.Rect, width, height float32) gfx.Rect {
	width = min(width, row.Width)
	return gfx.Rect{X: row.X + row.Width - width, Y: row.Y + (row.Height-height)/2, Width: width, Height: height}
}

func (state *model) settingsLabel(canvas *gfx.Canvas, label string, bounds gfx.Rect, ink gfx.Color, size, weight float32) {
	size = state.interfaceSize(size)
	canvas.Label(canvas.FitLine(label, size, weight, bounds.Width), bounds, gfx.TextStyle{Color: ink, Size: size, Weight: weight})
}

func (state *model) settingsRowLabel(canvas *gfx.Canvas, label string, row, control gfx.Rect) {
	row.Width = max(20, control.X-row.X-10)
	state.settingsLabel(canvas, label, row, state.palette().text, 13, gfx.WeightMedium)
}

func (state *model) settingsRowTitleSubtitle(canvas *gfx.Canvas, title, subtitle string, row, control gfx.Rect) {
	textWidth := max(20, control.X-row.X-10)
	if subtitle == "" || row.Height < 46 {
		state.settingsLabel(canvas, title, gfx.Rect{X: row.X, Y: row.Y, Width: textWidth, Height: row.Height}, state.palette().text, 13, gfx.WeightMedium)
		return
	}
	palette := state.palette()
	top := row.Y + max(4, (row.Height-34)/2)
	state.settingsLabel(canvas, title, gfx.Rect{X: row.X, Y: top, Width: textWidth, Height: 19}, palette.text, 13, gfx.WeightMedium)
	state.interfaceLabel(canvas, subtitle, gfx.Rect{X: row.X, Y: top + 19, Width: textWidth, Height: 15}, palette.muted, 11)
}
