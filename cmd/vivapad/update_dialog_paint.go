package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/update"
	"vivapad/internal/buildinfo"
	"vivapad/internal/syntax"
	"vivapad/internal/updater"
)

var autoPromptPanelID = tree.ID(page, "auto-update-prompt-panel")

func (state *model) paintUpdatePreferences(canvas *gfx.Canvas, body gfx.Rect) {
	panel, palette := &state.updates, state.palette()
	if panel.buildRows == nil {
		panel.buildRows = diagnosticRows()
	}
	managed := errors.Is(panel.err, update.ErrManagedExternally)
	if body.Height < 400 || body.Width < 480 {
		if managed {
			state.paintManagedUpdatePreferencesCompact(canvas, body)
			return
		}
		state.paintUpdatePreferencesCompact(canvas, body)
		return
	}
	surface := state.settingsColors()

	heroH := float32(150)
	heroRect := gfx.Rect{X: body.X, Y: body.Y, Width: body.Width, Height: heroH}
	canvas.Elevate(heroRect, 14, gfx.ShadowSM)
	canvas.FillGradient(heroRect, 14, 135, []gfx.GradientStop{
		gfx.Stop(0, surface.heroStops[0]),
		gfx.Stop(0.55, surface.heroStops[1]),
		gfx.Stop(1, surface.heroStops[2]),
	})
	canvas.RoundedBorder(heroRect, 14, 1, gfx.RGBA(255, 255, 255, 0.14), gfx.Color{})

	badge := gfx.Rect{X: heroRect.X + 18, Y: heroRect.Y + 20, Width: 44, Height: 44}
	canvas.FillGradient(badge, 12, 135, []gfx.GradientStop{
		gfx.Stop(0, surface.brandStops[0]),
		gfx.Stop(1, surface.brandStops[1]),
	})
	canvas.RoundedBorder(badge, 12, 1, gfx.RGBA(255, 255, 255, 0.32), gfx.Color{})
	canvas.DrawIcon(codeIcon, badge.Inset(gfx.All(10)), surface.brandText)

	copyBase := state.tr("Copy Diagnostics", "复制诊断信息")
	copyLabel := copyBase
	if time.Now().Before(panel.copiedUntil) {
		copyLabel = state.tr("Copied", "已复制")
	}
	copyW := state.settingsButtonWidth(canvas, copyBase)
	copyBounds := gfx.Rect{X: heroRect.X + heroRect.Width - copyW - 18, Y: heroRect.Y + 28, Width: copyW, Height: 29}
	copyBg, copyBorder := gfx.RGBA(255, 255, 255, 0.14), gfx.RGBA(255, 255, 255, 0.28)
	if canvas.Hovered() == copyDiagnosticsID {
		copyBg, copyBorder = gfx.RGBA(255, 255, 255, 0.24), gfx.RGBA(255, 255, 255, 0.48)
	}
	canvas.RoundedBorder(copyBounds, 8, 1, copyBorder, copyBg)
	canvas.LabelCenter(copyLabel, copyBounds, gfx.TextStyle{Size: state.interfaceSize(11), Weight: gfx.WeightMedium, Color: gfx.RGB24(0xffffff)})
	if hitButton(canvas, copyDiagnosticsID, copyBounds, copyLabel) {
		state.copyDiagnosticsToClipboard()
	}

	titleX := badge.X + badge.Width + 14
	titleW := max(40, copyBounds.X-titleX-12)
	titleRect := gfx.Rect{X: titleX, Y: heroRect.Y + 19, Width: min(canvas.TextWidthWeight("VivaPad", state.interfaceSize(19), gfx.WeightSemibold)+6, titleW), Height: 24}
	state.settingsLabel(canvas, "VivaPad", titleRect, gfx.RGB24(0xffffff), 19, gfx.WeightSemibold)
	pillText := shortVersionBadge()
	pillW := max(28, canvas.TextWidthWeight(pillText, 10, gfx.WeightSemibold)+14)
	if titleRect.X+titleRect.Width+6+pillW < copyBounds.X-8 {
		pillRect := gfx.Rect{X: titleRect.X + titleRect.Width + 6, Y: heroRect.Y + 22, Width: pillW, Height: 18}
		canvas.RoundedBorder(pillRect, 9, 1, gfx.RGBA(255, 255, 255, 0.24), gfx.RGBA(255, 255, 255, 0.14))
		canvas.LabelCenter(pillText, pillRect, gfx.TextStyle{Size: 10, Color: gfx.RGB24(0xffffff), Weight: gfx.WeightSemibold})
	}
	tagline := state.tr("Lightweight native cross-platform code & large-file studio", "轻量极速的跨平台原生代码与大文件编辑工作台")
	canvas.Label(canvas.FitLine(tagline, state.interfaceSize(11.5), gfx.WeightRegular, titleW), gfx.Rect{X: titleX, Y: heroRect.Y + 46, Width: titleW, Height: 18}, gfx.TextStyle{Size: state.interfaceSize(11.5), Color: gfx.RGBA(255, 255, 255, 0.78)})

	specStripH := float32(48)
	specStrip := gfx.Rect{X: heroRect.X + 12, Y: heroRect.Y + heroH - specStripH - 10, Width: heroRect.Width - 24, Height: specStripH}
	canvas.RoundedBorder(specStrip, 10, 1, gfx.RGBA(255, 255, 255, 0.14), gfx.RGBA(0, 0, 0, 0.24))

	versionText := "v" + buildinfo.Version
	if buildinfo.Channel != "" && buildinfo.Channel != "stable" {
		versionText += " (" + buildinfo.Channel + ")"
	}
	tiles := [4]struct {
		icon      gfx.Icon
		label     string
		value     string
		hitLabel  string
		hitTarget gfx.ID
	}{
		{infoIcon, state.tr("Version", "版本"), versionText, panel.buildRows[0], updateBuildScope.At(0)},
		{windowIcon, state.tr("Platform", "运行平台"), state.formatPlatformDisplay(), panel.buildRows[1], updateBuildScope.At(1)},
		{codeIcon, state.tr("Build", "构建"), state.formatBuildCommitDisplay(), panel.buildRows[2], updateBuildScope.At(2)},
		{terminalIcon, state.tr("Runtime", "运行时"), runtime.Version(), panel.buildRows[3], updateBuildScope.At(3)},
	}
	colWeights := [4]float32{0.31, 0.24, 0.21, 0.24}
	colX := specStrip.X
	for index, tile := range tiles {
		w := specStrip.Width * colWeights[index]
		tr := gfx.Rect{X: colX, Y: specStrip.Y + 2, Width: w, Height: specStripH - 4}
		colX += w
		if index > 0 {
			canvas.Fill(gfx.Rect{X: tr.X, Y: specStrip.Y + 9, Width: 1, Height: specStripH - 18}, gfx.RGBA(255, 255, 255, 0.14))
		}
		canvas.DrawIcon(tile.icon, gfx.Rect{X: tr.X + 12, Y: tr.Y + 6, Width: 11, Height: 11}, gfx.RGBA(255, 255, 255, 0.65))
		canvas.Label(canvas.FitLine(tile.label, state.interfaceSize(10), gfx.WeightMedium, max(12, tr.Width-32)), gfx.Rect{X: tr.X + 27, Y: tr.Y + 4, Width: max(12, tr.Width-32), Height: 14}, gfx.TextStyle{Size: state.interfaceSize(10), Color: gfx.RGBA(255, 255, 255, 0.68), Weight: gfx.WeightMedium})
		valMaxW := max(20, tr.Width-24)
		valSize := state.interfaceSize(11)
		for valSize > 9.0 && canvas.TextWidthWeight(tile.value, valSize, gfx.WeightSemibold) > valMaxW {
			valSize -= 0.5
		}
		canvas.Label(canvas.FitLine(tile.value, valSize, gfx.WeightSemibold, valMaxW), gfx.Rect{X: tr.X + 12, Y: tr.Y + 21, Width: valMaxW, Height: 18}, gfx.TextStyle{Size: valSize, Color: gfx.RGB24(0xffffff), Weight: gfx.WeightSemibold})
		canvas.HoverHint(page, tr, tile.hitLabel, tile.hitTarget)
		canvas.HitWithOptions(tile.hitTarget, tr, tile.hitLabel, gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})
	}

	downloading := panel.operation != nil && panel.operation.download
	body.Y += heroH + 14
	availH := body.Height - heroH - 14
	bentoH := min(float32(268), availH)
	if downloading || panel.candidate != nil {
		maxBento := float32(296)
		if panel.candidate != nil {
			maxBento = 312
			if len(panel.candidate.SummaryBullets(state.chineseUI, 4)) > 0 || panel.candidate.NotesURL() != "" {
				maxBento = 360
			}
		}
		bentoH = min(maxBento, availH)
	}
	if managed {
		// The guidance card needs room for a wrapped upgrade command beside the
		// controls, so let the bento row grow before the page scrolls.
		bentoH = min(float32(360), availH)
	}
	leftW := float32(int((body.Width - 12) * 0.61))
	rightW := body.Width - leftW - 12

	rowH := float32(38)
	switch {
	case bentoH < 252:
		rowH = 33
	case panel.candidate != nil && bentoH < 312:
		rowH = 35
	case bentoH >= 276 && !downloading && panel.candidate == nil:
		rowH = 40
	}
	updateCard := state.settingsCard(canvas, gfx.Rect{X: body.X, Y: body.Y, Width: leftW, Height: bentoH}, bentoH)
	state.paintUpdateControlsSpacious(canvas, updateCard, rowH)

	if managed {
		// Keep the diagnostics button, toggles and check action above; the
		// externally-managed upgrade guidance takes the adjacent column instead
		// of replacing the whole page.
		state.paintManagedUpdateGuidance(canvas, gfx.Rect{X: body.X + leftW + 12, Y: body.Y, Width: rightW, Height: bentoH})
		return
	}

	linkGap := float32(10)
	linkH := (bentoH - linkGap) / 2
	linkItems := [2]struct {
		id       gfx.ID
		icon     gfx.Icon
		title    string
		subtitle string
		url      string
	}{
		{updateProjectID, codeIcon, state.tr("Project Home", "项目主页"), state.tr("Source code & release notes on GitHub", "在 GitHub 浏览源码与发行说明"), projectPageURL},
		{updateIssuesID, sparklesIcon, state.tr("Issues & Feedback", "问题与建议"), state.tr("Report bugs or request desktop features", "提交缺陷报告或功能改进建议"), projectPageURL + "/issues"},
	}
	for index, item := range linkItems {
		tile := gfx.Rect{X: body.X + leftW + 12, Y: body.Y + float32(index)*(linkH+linkGap), Width: rightW, Height: linkH}
		bg, borderCol := surface.card, surface.border
		if canvas.Hovered() == item.id {
			bg, borderCol = surface.tile, surface.accentBorder
		}
		if canvas.FocusVisible() == item.id {
			borderCol = surface.accent
		}
		if state.renderTheme == syntax.ClassicLight {
			canvas.Elevate(tile, 12, gfx.ShadowXS)
		}
		canvas.RoundedBorder(tile, 12, 1, borderCol, bg)
		badgeBox := gfx.Rect{X: tile.X + 14, Y: tile.Y + 12, Width: 28, Height: 28}
		canvas.Rounded(badgeBox, 8, surface.accentSoft)
		canvas.DrawIcon(item.icon, badgeBox.Inset(gfx.All(7)), surface.accent)
		canvas.DrawIcon(externalIcon, gfx.Rect{X: tile.X + tile.Width - 24, Y: tile.Y + 14, Width: 11, Height: 11}, palette.muted)

		titleTop := tile.Y + 46
		state.settingsLabel(canvas, item.title, gfx.Rect{X: tile.X + 14, Y: titleTop, Width: tile.Width - 28, Height: 18}, palette.text, 12.5, gfx.WeightSemibold)
		subSize := state.interfaceSize(10.5)
		subTop := titleTop + 19
		for lineIdx, line := range canvas.WrapLines(nil, item.subtitle, subSize, gfx.WeightRegular, tile.Width-28, 2) {
			if subTop+float32(lineIdx)*14+13 > tile.Y+tile.Height-5 {
				break
			}
			smallLabel(canvas, line, gfx.Rect{X: tile.X + 14, Y: subTop + float32(lineIdx)*14, Width: tile.Width - 28, Height: 13}, palette.muted, subSize)
		}
		canvas.HitWithOptions(item.id, tile, item.title, gfx.HitOptions{Role: gfx.RoleButton})
		if canvas.Clicked(item.id) {
			state.openUpdateLink(item.url)
		}
	}
}

func (state *model) copyDiagnosticsToClipboard() {
	panel := &state.updates
	if err := app.SetClipboardText("VivaPad\n" + strings.Join(panel.buildRows, "\n")); err != nil {
		state.preferencesNotice = state.tr("Could not copy diagnostics", "无法复制诊断信息")
		return
	}
	state.preferencesNotice = ""
	panel.copiedUntil = time.Now().Add(1500 * time.Millisecond)
	time.AfterFunc(1500*time.Millisecond, state.invalidator.Invalidate)
	state.showToast(state.tr("Diagnostics copied", "已复制诊断信息"))
}

func (state *model) paintUpdatePreferencesCompact(canvas *gfx.Canvas, body gfx.Rect) {
	panel, palette := &state.updates, state.palette()
	cardHeight := max(float32(216), body.Height-42-8)
	build := state.settingsCard(canvas, gfx.Rect{X: body.X, Y: body.Y, Width: (body.Width - 10) * .44}, cardHeight)
	state.settingsLabel(canvas, state.tr("Build Information", "构建信息"), build.row(canvas, 0, 32), palette.text, 13, gfx.WeightSemibold)
	buildY := build.bounds.Y + 34
	buildStyle := gfx.TextStyle{Color: palette.muted, Size: state.interfaceSize(11)}
	for index, value := range panel.buildRows {
		if state.chineseUI {
			value = strings.NewReplacer("Version:", "版本：", "Platform:", "平台：", "Build Commit:", "构建提交：").Replace(value)
		}
		bounds := gfx.Rect{X: build.bounds.X + 12, Y: buildY, Width: build.bounds.Width - 24, Height: 18}
		id := updateBuildScope.At(index)
		if index == 0 {
			lineBounds := bounds
			display := value
			if state.chineseUI {
				display = strings.ReplaceAll(display, "(development)", "（开发版）")
			}
			lines := canvas.WrapLines(nil, display, buildStyle.Size, buildStyle.Weight, bounds.Width, 2)
			for _, line := range lines {
				canvas.Label(line, lineBounds, buildStyle)
				lineBounds.Y += lineBounds.Height
			}
			bounds.Height *= float32(len(lines))
			canvas.HoverHint(page, bounds, value, id)
		} else {
			canvas.LabelEllipsis(value, bounds, buildStyle, id)
		}
		canvas.HitWithOptions(id, bounds, value, gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})
		buildY += bounds.Height
	}
	actionsTop := cardHeight - 36
	copyLabel := state.tr("Copy Diagnostics", "复制诊断信息")
	if time.Now().Before(panel.copiedUntil) {
		copyLabel = state.tr("Copied", "已复制")
	}
	copyBounds := settingsControl(build.row(canvas, actionsTop, cardHeight-actionsTop), state.settingsButtonWidth(canvas, state.tr("Copy Diagnostics", "复制诊断信息")), 26)
	if state.settingsButton(canvas, copyDiagnosticsID, copyBounds, copyLabel, false) {
		state.copyDiagnosticsToClipboard()
	}
	updateBounds := body
	updateBounds.X += build.bounds.Width + 10
	updateBounds.Width -= build.bounds.Width + 10
	state.paintUpdateControls(canvas, state.settingsCard(canvas, updateBounds, cardHeight), actionsTop)
	body.Y += cardHeight + 8
	links := state.settingsCard(canvas, body, 42).row(canvas, 0, 42)
	homeLabel, issuesLabel := state.tr("Project Home", "项目主页"), state.tr("Issues", "问题反馈")
	issues := settingsControl(links, state.settingsButtonWidth(canvas, issuesLabel), 26)
	linkSpace := links
	linkSpace.Width -= issues.Width + 6
	home := settingsControl(linkSpace, state.settingsButtonWidth(canvas, homeLabel), 26)
	state.settingsRowLabel(canvas, state.tr("Project Links", "项目链接"), links, home)
	if state.settingsButton(canvas, updateProjectID, home, homeLabel, false) {
		state.openUpdateLink(projectPageURL)
	}
	if state.settingsButton(canvas, updateIssuesID, issues, issuesLabel, false) {
		state.openUpdateLink(projectPageURL + "/issues")
	}
}

func (state *model) openUpdateLink(target string) {
	state.preferencesNotice = ""
	if err := app.OpenURL(target); err != nil {
		state.preferencesNotice = state.tr("Could not open the project link", "无法打开项目链接")
	}
}

func (state *model) updateDeltaBadgeText(candidate *updater.Candidate) string {
	if candidate == nil || candidate.PatchFrom() == "" {
		return ""
	}
	if state.updates.prepared != nil && state.updates.prepared.FellBack() {
		return ""
	}
	return fmt.Sprintf(state.tr("Delta %s", "增量 %s"), updateSize(candidate.PatchSize()))
}

func (state *model) resolveUpdateAction() (buttonID gfx.ID, label string, emphasis, managed bool) {
	panel := &state.updates
	managed = errors.Is(panel.err, update.ErrManagedExternally)
	buttonID, label, emphasis = checkUpdateID, state.tr("Check for Updates", "立即检查更新"), true
	switch {
	case panel.operation != nil:
		buttonID, label, emphasis = cancelUpdateID, state.tr("Cancel", "取消"), false
	case panel.prepared != nil && !managed:
		buttonID, label = installUpdateID, state.tr("Install & Restart", "安装并重启")
	case panel.candidate != nil && !managed:
		buttonID, label = downloadUpdateID, state.tr("Download Update", "下载更新")
	}
	return buttonID, label, emphasis, managed
}

func (state *model) dispatchUpdateAction(buttonID gfx.ID) {
	switch buttonID {
	case cancelUpdateID:
		if job := state.updates.operation; job != nil {
			job.canceled = true
			job.cancel()
		}
	case installUpdateID:
		state.requestUpdateInstall()
	case downloadUpdateID:
		state.startUpdate(true)
	case checkUpdateID:
		state.startUpdate(false)
	}
}

func (state *model) paintUpdateToggleRows(canvas *gfx.Canvas, card settingsCard, top, rowH, autoH float32, channelTitle, sourceTitle string, withSubtitle bool) bool {
	channelLabels := []string{state.tr("Stable", "正式版"), "Beta"}
	selectedChannel := 0
	if state.updateChannel == "beta" {
		selectedChannel = 1
	}
	if selected := state.settingsSegments(canvas, card.row(canvas, top, rowH), channelTitle, updateChannelScope, channelLabels, channelLabels, selectedChannel); selected >= 0 {
		state.selectUpdateChannel([]string{"stable", "beta"}[selected])
		return true
	}
	sourceLabels := []string{"GitHub", "CNB"}
	selectedSource := 0
	if state.updateSource == buildinfo.SourceCNB {
		selectedSource = 1
	}
	if selected := state.settingsSegments(canvas, card.row(canvas, top+rowH, rowH), sourceTitle, updateSourceScope, sourceLabels, sourceLabels, selectedSource); selected >= 0 {
		state.selectUpdateSource([]string{buildinfo.SourceGitHub, buildinfo.SourceCNB}[selected])
		return true
	}
	state.generalToggle(canvas, autoCheckUpdatesID, card.row(canvas, top+rowH*2, rowH), state.tr("Check on startup", "启动时检查更新"), &state.autoCheckUpdates)
	toggled := false
	if withSubtitle {
		toggled = state.paintPreferenceToggleWithSubtitle(canvas, updateAutoID, card.row(canvas, top+rowH*3, autoH), state.tr("Automatic updates", "自动更新"),
			state.tr("Check quietly and ask before install", "后台静默检查；安装前确认"), state.autoUpdate)
	} else {
		toggled = state.paintPreferenceToggle(canvas, updateAutoID, card.row(canvas, top+rowH*3, autoH), state.tr("Automatic updates", "自动更新"),
			state.tr("Check after five seconds and hourly; ask before installation", "启动五秒后及每小时检查；安装前确认"), state.autoUpdate)
	}
	if toggled {
		state.autoUpdate = !state.autoUpdate
		state.saveGeneralPreferences()
		if state.autoUpdate {
			state.startAutomaticUpdates(5 * time.Second)
		} else {
			state.stopAutomaticUpdates()
		}
	}
	return false
}

func (state *model) paintUpdateDownloadProgress(canvas *gfx.Canvas, x, y, width float32, trackColor, fillColor gfx.Color) {
	job := state.updates.operation
	if job == nil || !job.download {
		return
	}
	job.mutex.Lock()
	progress := job.progress
	job.mutex.Unlock()
	state.interfaceLabel(canvas, fmt.Sprintf("%s / %s", updateSize(progress.Done), updateSize(progress.Total)), gfx.Rect{X: x, Y: y, Width: width, Height: 16}, state.palette().muted, 10.5)
	bar := gfx.Rect{X: x, Y: y + 18, Width: width, Height: 5}
	canvas.Rounded(bar, 2.5, trackColor)
	if progress.Total > 0 {
		bar.Width *= max(0, min(1, float32(progress.Done)/float32(progress.Total)))
		canvas.Rounded(bar, 2.5, fillColor)
	}
	canvas.HitWithOptions(updateProgressID, gfx.Rect{X: x, Y: y, Width: width, Height: 24}, fmt.Sprintf("%d / %d", progress.Done, progress.Total), gfx.HitOptions{Role: gfx.RoleProgressBar, SkipFocus: true})
}

func (state *model) paintUpdateActionButtons(canvas *gfx.Canvas, actions gfx.Rect, btnH float32) {
	buttonID, buttonLabel, emphasis, managed := state.resolveUpdateAction()
	button := settingsControl(actions, state.settingsButtonWidth(canvas, buttonLabel), btnH)
	if state.updates.operation == nil && state.updates.candidate != nil && !managed {
		secondaryLabel := state.tr("Check Again", "重新检查")
		secondaryRow := actions
		secondaryRow.Width -= button.Width + 8
		secondary := settingsControl(secondaryRow, state.settingsButtonWidth(canvas, secondaryLabel), btnH)
		if state.settingsButton(canvas, checkUpdateID, secondary, secondaryLabel, false) {
			state.startUpdate(false)
			return
		}
	}
	if state.settingsButton(canvas, buttonID, button, buttonLabel, emphasis) {
		state.dispatchUpdateAction(buttonID)
	}
}

func (state *model) paintAutomaticUpdatePrompt(canvas *gfx.Canvas, size gfx.Size) {
	panel := &state.updates
	if !panel.downgradePrompt && (!panel.autoPrompt || state.otherDialogOpen() || state.menuOpen >= 0) {
		return
	}
	palette := state.palette()
	surface := state.settingsColors()
	cancelID, continueID := autoLaterID, autoInstallID
	ver := ""
	if panel.candidate != nil && panel.candidate.Version() != "" {
		ver = "v" + strings.TrimPrefix(panel.candidate.Version(), "v")
	}
	title := state.tr("Update ready", "更新已准备就绪")
	if ver != "" {
		title = fmt.Sprintf(state.tr("VivaPad %s is ready", "VivaPad %s 已准备就绪"), ver)
	}
	message := state.tr("Save your open documents before installing and restarting.", "安装并重启前请保存打开的文档。")
	if state.canPreserveUpdateDrafts() {
		message = state.tr("Open tabs and unsaved drafts will be restored after restarting.", "重启后将自动恢复打开的标签页与未保存草稿。")
	}
	continueLabel := state.tr("Install & Restart", "安装并重启")
	var bullets []string
	notesURL, deltaBadge := "", ""
	if panel.downgradePrompt {
		cancelID, continueID = downgradeCancelID, downgradeContinueID
		title = state.tr("Confirm downgrade", "确认降级")
		message = state.tr("This channel has an older version. Installing it may not support newer settings or files.", "此渠道版本较旧，安装后可能不支持较新版本的设置或文件。")
		continueLabel = state.tr("Downgrade & Restart", "降级并重启")
	} else if panel.candidate != nil {
		bullets = panel.candidate.SummaryBullets(state.chineseUI, 4)
		notesURL = panel.candidate.NotesURL()
		deltaBadge = state.updateDeltaBadgeText(panel.candidate)
	}
	cancelLabel := state.tr("Later", "稍后")
	if panel.downgradePrompt {
		cancelLabel = state.tr("Cancel", "取消")
	}
	canvas.SetEscapeTarget(cancelID)
	canvas.PushFocusScope(autoPromptPanelID)
	canvas.TrapFocus(autoPromptPanelID)
	defer canvas.PopFocusScope()
	canvas.PushLayer(5)
	defer canvas.PopLayer()
	canvas.Fill(gfx.Rect{Width: size.Width, Height: size.Height}, gfx.RGBA(0, 0, 0, 0.30))
	canvas.HitWithOptions(dialogBackdropID, gfx.Rect{Width: size.Width, Height: size.Height}, title, gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
	canvas.PushLayer(6)
	defer canvas.PopLayer()

	width := min(float32(476), size.Width-28)
	baseHeight := float32(168)
	if len(bullets) > 0 {
		baseHeight = 190 + float32(len(bullets))*19 + 24
	}
	height := min(baseHeight, max(154, size.Height-28))
	x, y := (size.Width-width)/2, (size.Height-height)/2
	box := gfx.Rect{X: x, Y: y, Width: width, Height: height}
	state.paintDialogSurface(canvas, box)
	canvas.Block(box)
	canvas.HitWithOptions(autoPromptPanelID, box, title, gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})
	if canvas.Clicked(dialogBackdropID) {
		panel.autoPrompt, panel.downgradePrompt = false, false
		return
	}

	closeBtn := gfx.Rect{X: x + width - 40, Y: y + 12, Width: 26, Height: 26}
	if state.paintDialogHeaderClose(canvas, autoHeaderCloseID, closeBtn, cancelLabel) {
		panel.autoPrompt, panel.downgradePrompt = false, false
		return
	}

	titleMaxW := max(60, closeBtn.X-x-24)
	if deltaBadge != "" {
		badgeW := canvas.TextWidth(deltaBadge, state.interfaceSize(10)) + 14
		if titleMaxW-badgeW-8 >= 150 {
			pill := gfx.Rect{X: closeBtn.X - badgeW - 8, Y: y + 15, Width: badgeW, Height: 20}
			canvas.RoundedBorder(pill, 10, 1, surface.accentBorder, surface.accentSoft)
			canvas.LabelCenter(deltaBadge, pill, gfx.TextStyle{Size: state.interfaceSize(10), Weight: gfx.WeightMedium, Color: surface.accent})
			titleMaxW = pill.X - x - 20
		}
	}
	state.settingsLabel(canvas, title, gfx.Rect{X: x + 18, Y: y + 13, Width: titleMaxW, Height: 24}, palette.text, 15, gfx.WeightSemibold)

	curY, footerY := y+44, y+height-42
	if len(bullets) > 0 && footerY-curY >= 78 {
		if notesH := min(float32(24+len(bullets)*19+8), footerY-curY-30); notesH >= 44 {
			notesBox := gfx.Rect{X: x + 18, Y: curY, Width: width - 36, Height: notesH}
			canvas.RoundedBorder(notesBox, 8, 1, surface.border, surface.tile)
			state.settingsLabel(canvas, state.tr("What's New", "本次更新内容"), gfx.Rect{X: notesBox.X + 12, Y: notesBox.Y + 5, Width: notesBox.Width - 24, Height: 16}, palette.muted, 10.5, gfx.WeightSemibold)
			by := notesBox.Y + 23
			for _, item := range bullets {
				if by+17 > notesBox.Y+notesBox.Height-4 {
					break
				}
				canvas.Rounded(gfx.Rect{X: notesBox.X + 12, Y: by + 6, Width: 5, Height: 5}, 2.5, surface.accent)
				lineRect := gfx.Rect{X: notesBox.X + 22, Y: by, Width: notesBox.Width - 32, Height: 18}
				canvas.Label(canvas.FitLine(item, state.interfaceSize(11), gfx.WeightRegular, lineRect.Width), lineRect, gfx.TextStyle{Size: state.interfaceSize(11), Color: palette.text})
				by += 19
			}
			curY = notesBox.Y + notesBox.Height + 8
		}
	}

	for index, line := range canvas.WrapLines(nil, message, state.interfaceSize(11.5), gfx.WeightRegular, width-36, 2) {
		if curY+float32(index)*18+16 > footerY-4 {
			break
		}
		state.interfaceLabel(canvas, line, gfx.Rect{X: x + 18, Y: curY + float32(index)*18, Width: width - 36, Height: 18}, palette.muted, 11.5)
	}

	installW := state.settingsButtonWidth(canvas, continueLabel)
	laterW := state.settingsButtonWidth(canvas, cancelLabel)
	install := gfx.Rect{X: x + width - 18 - installW, Y: footerY, Width: installW, Height: 28}
	later := gfx.Rect{X: install.X - 8 - laterW, Y: footerY, Width: laterW, Height: 28}

	if notesURL != "" && later.X-(x+18) >= 104 {
		linkLabel := state.tr("Release Notes ↗", "完整说明 ↗")
		linkW := min(later.X-(x+18)-8, state.settingsButtonWidth(canvas, linkLabel))
		if state.settingsButton(canvas, autoNotesLinkID, gfx.Rect{X: x + 18, Y: footerY, Width: linkW, Height: 28}, linkLabel, false) {
			state.openUpdateLink(notesURL)
		}
	}
	if state.settingsButton(canvas, cancelID, later, cancelLabel, false) {
		panel.autoPrompt, panel.downgradePrompt = false, false
	}
	if state.settingsButton(canvas, continueID, install, continueLabel, true) {
		panel.autoPrompt, panel.downgradePrompt = false, false
		if continueID == downgradeContinueID {
			panel.downgradeApproved = true
		}
		state.requestUpdateInstall()
	}
}

func (state *model) paintUpdateControlsSpacious(canvas *gfx.Canvas, card settingsCard, rowH float32) {
	panel, palette := &state.updates, state.palette()
	surface := state.settingsColors()
	subH := min(float32(50), max(46, rowH+8))
	if card.bounds.Height < 252 {
		subH = max(38, rowH+4)
	}
	if state.paintUpdateToggleRows(canvas, card, 0, rowH, subH, state.tr("Update channel", "更新渠道"), state.tr("Download source", "下载源"), true) {
		return
	}

	toggleH := rowH*3 + subH
	statusArea := card.row(canvas, toggleH, max(44, card.bounds.Height-toggleH))
	status := state.updateStatus()
	if errors.Is(panel.err, update.ErrManagedExternally) {
		// The full command lives in the adjacent guidance card; keep this status
		// line short so both columns stay readable.
		status = state.tr("Managed by your package manager. Use the upgrade command on the right.", "此安装由系统包管理器管理，请使用右侧的升级命令。")
	}
	lineH := max(float32(17), state.interfaceSize(14))
	job := panel.operation
	buttonID, buttonLabel, emphasis, _ := state.resolveUpdateAction()

	if !(job != nil && job.download) && panel.candidate == nil {
		if panel.err != nil {
			actions := gfx.Rect{X: statusArea.X, Y: card.bounds.Y + card.bounds.Height - 34, Width: statusArea.Width, Height: 28}
			headRect := gfx.Rect{X: statusArea.X, Y: statusArea.Y + 6, Width: statusArea.Width, Height: 18}
			state.settingsLabel(canvas, state.tr("Check for updates", "检查更新"), headRect, palette.text, 13, gfx.WeightMedium)
			statusSize := state.interfaceSize(11)
			errLineH := max(float32(16), statusSize+4)
			maxStatusH := max(errLineH, actions.Y-4-(headRect.Y+headRect.Height+2))
			maxLines := 1
			if maxStatusH >= errLineH*2 {
				maxLines = 2
			}
			errStyle := gfx.TextStyle{Color: palette.muted, Size: statusSize}
			lines := canvas.WrapLines(nil, status, errStyle.Size, errStyle.Weight, statusArea.Width, maxLines)
			statusBounds := gfx.Rect{X: statusArea.X, Y: headRect.Y + headRect.Height + 2, Width: statusArea.Width, Height: float32(max(1, len(lines))) * errLineH}
			for index, line := range lines {
				canvas.Label(line, gfx.Rect{X: statusBounds.X, Y: statusBounds.Y + float32(index)*errLineH, Width: statusBounds.Width, Height: errLineH}, errStyle)
			}
			canvas.HoverHint(page, statusBounds, status, updateStatusID)
			canvas.HitWithOptions(updateStatusID, statusBounds, status, gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})
			state.paintUpdateActionButtons(canvas, actions, 28)
			return
		}
		button := settingsControl(statusArea, state.settingsButtonWidth(canvas, buttonLabel), 28)
		textW := max(40, button.X-statusArea.X-12)
		top := statusArea.Y + max(4, (statusArea.Height-34)/2)
		state.settingsLabel(canvas, state.tr("Check for updates", "检查更新"), gfx.Rect{X: statusArea.X, Y: top, Width: textW, Height: 18}, palette.text, 13, gfx.WeightMedium)
		statusBounds := gfx.Rect{X: statusArea.X, Y: top + 18, Width: textW, Height: 16}
		state.interfaceLabel(canvas, status, statusBounds, palette.muted, 11)
		canvas.HoverHint(page, statusBounds, status, updateStatusID)
		canvas.HitWithOptions(updateStatusID, statusBounds, status, gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})
		if state.settingsButton(canvas, buttonID, button, buttonLabel, emphasis) {
			state.dispatchUpdateAction(buttonID)
		}
		return
	}

	style := gfx.TextStyle{Color: palette.text, Size: state.interfaceSize(11.5), Weight: gfx.WeightSemibold}
	actions := gfx.Rect{X: statusArea.X, Y: card.bounds.Y + card.bounds.Height - 34, Width: statusArea.Width, Height: 28}
	deltaText := ""
	if !(job != nil && job.download) && panel.candidate != nil {
		deltaText = state.updateDeltaBadgeText(panel.candidate)
	}
	statusMaxW := statusArea.Width
	inlineBadge := gfx.Rect{}
	if deltaText != "" {
		bw := min(statusArea.Width*0.46, canvas.TextWidth(deltaText, state.interfaceSize(10))+14)
		if canvas.TextWidthWeight(status, style.Size, style.Weight)+bw+10 <= statusArea.Width {
			inlineBadge = gfx.Rect{X: statusArea.X + statusArea.Width - bw, Y: statusArea.Y + 6, Width: bw, Height: 20}
			statusMaxW = inlineBadge.X - statusArea.X - 8
		}
	}
	statusBounds := gfx.Rect{X: statusArea.X, Y: statusArea.Y + 6, Width: max(40, statusMaxW), Height: lineH}
	lines := canvas.WrapLines(nil, status, style.Size, style.Weight, statusBounds.Width, 2)
	statusBounds.Height = float32(max(1, len(lines))) * lineH
	for index, line := range lines {
		canvas.Label(line, gfx.Rect{X: statusBounds.X, Y: statusBounds.Y + float32(index)*lineH, Width: statusBounds.Width, Height: lineH}, style)
	}
	canvas.HoverHint(page, statusBounds, status, updateStatusID)
	canvas.HitWithOptions(updateStatusID, statusBounds, status, gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})
	if inlineBadge.Width > 0 {
		canvas.RoundedBorder(inlineBadge, 10, 1, surface.accentBorder, surface.accentSoft)
		canvas.LabelCenter(deltaText, inlineBadge, gfx.TextStyle{Size: state.interfaceSize(10), Weight: gfx.WeightMedium, Color: surface.accent})
	}

	progressTop := statusBounds.Y + statusBounds.Height + 4
	if job != nil && job.download {
		state.paintUpdateDownloadProgress(canvas, statusArea.X, progressTop, statusArea.Width, surface.border, surface.toggleOn)
	} else if candidate := panel.candidate; candidate != nil {
		if deltaText != "" && inlineBadge.Width == 0 {
			badge := gfx.Rect{X: statusArea.X, Y: progressTop, Width: min(statusArea.Width, canvas.TextWidth(deltaText, state.interfaceSize(10))+14), Height: 20}
			canvas.RoundedBorder(badge, 10, 1, surface.accentBorder, surface.accentSoft)
			canvas.LabelCenter(deltaText, badge, gfx.TextStyle{Size: state.interfaceSize(10), Weight: gfx.WeightMedium, Color: surface.accent})
			progressTop = badge.Y + badge.Height + 6
		}
		bullets := candidate.SummaryBullets(state.chineseUI, 4)
		notesURL := candidate.NotesURL()
		if availNotesH := actions.Y - 6 - progressTop; availNotesH >= 36 && (len(bullets) > 0 || notesURL != "") {
			notesBox := gfx.Rect{X: statusArea.X, Y: progressTop, Width: statusArea.Width, Height: availNotesH}
			canvas.RoundedBorder(notesBox, 8, 1, surface.border, surface.tile)
			headLabel := state.tr("What's New", "更新内容")
			linkRight := notesBox.X + notesBox.Width - 10
			if notesURL != "" && notesBox.Width >= 190 {
				linkText := state.tr("Full Notes ↗", "完整说明 ↗")
				lw := canvas.TextWidthWeight(linkText, state.interfaceSize(10), gfx.WeightMedium) + 10
				linkRect := gfx.Rect{X: linkRight - lw, Y: notesBox.Y + 3, Width: lw, Height: 18}
				if canvas.Hovered() == updateNotesLinkID {
					canvas.Rounded(linkRect, 4, surface.accentSoft)
				}
				canvas.LabelCenter(linkText, linkRect, gfx.TextStyle{Size: state.interfaceSize(10), Weight: gfx.WeightMedium, Color: surface.accent})
				if hitButton(canvas, updateNotesLinkID, linkRect, linkText) {
					state.openUpdateLink(notesURL)
				}
				linkRight = linkRect.X - 6
			}
			state.settingsLabel(canvas, headLabel, gfx.Rect{X: notesBox.X + 10, Y: notesBox.Y + 4, Width: max(40, linkRight-(notesBox.X+10)), Height: 16}, palette.muted, 10, gfx.WeightSemibold)
			bulletTop := notesBox.Y + 21
			if len(bullets) == 0 && notesURL != "" && bulletTop+16 <= notesBox.Y+notesBox.Height-3 {
				fallback := state.tr("Click Full Notes to view changelog details.", "点击右上角“完整说明”查看详细变更列表。")
				smallLabel(canvas, canvas.FitLine(fallback, state.interfaceSize(10.5), gfx.WeightRegular, notesBox.Width-20), gfx.Rect{X: notesBox.X + 10, Y: bulletTop, Width: notesBox.Width - 20, Height: 16}, palette.muted, 10.5)
			} else if len(bullets) > 0 {
				listBody := gfx.Rect{X: notesBox.X, Y: bulletTop, Width: notesBox.Width, Height: max(14, notesBox.Y+notesBox.Height-bulletTop)}
				by := bulletTop
				for _, item := range bullets {
					if by+15 > notesBox.Y+notesBox.Height-3 {
						break
					}
					canvas.Rounded(gfx.Rect{X: notesBox.X + 10, Y: by + 5.5, Width: 4.5, Height: 4.5}, 2.25, surface.accent)
					lineRect := gfx.Rect{X: notesBox.X + 19, Y: by, Width: max(30, notesBox.Width-27), Height: 16}
					canvas.Label(canvas.FitLine(item, state.interfaceSize(10.5), gfx.WeightRegular, lineRect.Width), lineRect, gfx.TextStyle{Size: state.interfaceSize(10.5), Color: palette.text})
					by += 16.5
				}
				canvas.HoverHint(page, listBody, strings.Join(bullets, "\n"), updateNotesID)
				canvas.HitWithOptions(updateNotesID, listBody, headLabel, gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})
			}
		}
	}
	state.paintUpdateActionButtons(canvas, actions, 28)
}

func (state *model) paintUpdateControls(canvas *gfx.Canvas, card settingsCard, actionsTop float32) {
	panel, palette := &state.updates, state.palette()
	row := func(top, height float32) gfx.Rect {
		return gfx.Rect{X: card.bounds.X + 12, Y: card.bounds.Y + top, Width: card.bounds.Width - 24, Height: height}
	}
	headingH, rowH := float32(28), float32(30)
	switch {
	case card.bounds.Height < 232:
		headingH, rowH = 22, 26
	case card.bounds.Height < 260:
		headingH, rowH = 24, 28
	}
	state.settingsLabel(canvas, state.tr("Software Update", "软件更新"), row(0, headingH), palette.text, 13, gfx.WeightSemibold)
	sourceTitle := state.tr("Source", "下载源")
	if card.bounds.Width >= 260 {
		sourceTitle = state.tr("Download source", "下载源")
	}
	if state.paintUpdateToggleRows(canvas, card, headingH, rowH, rowH, state.tr("Channel", "渠道"), sourceTitle, false) {
		return
	}

	status := state.updateStatus()
	lineH := max(float32(18), state.interfaceSize(15))
	statusTop := headingH + rowH*4 + 4
	statusBounds := row(statusTop, lineH*2)
	style := gfx.TextStyle{Color: palette.text, Size: state.interfaceSize(11)}
	lines := canvas.WrapLines(nil, status, style.Size, style.Weight, statusBounds.Width, 2)
	statusRows := max(1, len(lines))
	statusBounds.Height = float32(statusRows) * lineH
	for index, line := range lines {
		canvas.Label(line, row(statusTop+float32(index)*lineH, lineH), style)
	}
	canvas.HoverHint(page, statusBounds, status, updateStatusID)
	canvas.HitWithOptions(updateStatusID, statusBounds, status, gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})

	progressTop := statusTop + float32(statusRows)*lineH + 2
	if panel.operation != nil && panel.operation.download {
		state.paintUpdateDownloadProgress(canvas, card.bounds.X+12, card.bounds.Y+progressTop, card.bounds.Width-24, palette.border, palette.accent)
	} else if candidate := panel.candidate; candidate != nil {
		curTop := progressTop + 1
		if deltaText := state.updateDeltaBadgeText(candidate); deltaText != "" && curTop+20 <= actionsTop-2 {
			badge := row(curTop, 19)
			badge.Width = min(badge.Width, canvas.TextWidth(deltaText, state.interfaceSize(10))+14)
			canvas.Rounded(badge, 9.5, palette.selectedRow)
			state.interfaceLabel(canvas, deltaText, badge.Inset(gfx.Insets{Left: 7, Right: 7}), palette.accent, 10)
			curTop += 20
		}
		if bullets := candidate.SummaryBullets(state.chineseUI, 1); len(bullets) > 0 && curTop+16 <= actionsTop-2 {
			r := row(curTop, 16)
			canvas.Label(canvas.FitLine("• "+bullets[0], state.interfaceSize(10), gfx.WeightRegular, r.Width), r, gfx.TextStyle{Size: state.interfaceSize(10), Color: palette.muted})
		}
	}
	state.paintUpdateActionButtons(canvas, card.row(canvas, actionsTop, card.bounds.Height-actionsTop), 26)
}

func (state *model) updateStatus() string {
	panel := &state.updates
	if job := panel.operation; job != nil {
		if !job.download {
			return state.tr("Checking…", "正在检查…")
		}
		job.mutex.Lock()
		progress := job.progress
		job.mutex.Unlock()
		if progress.Applying {
			return state.tr("Applying delta patch…", "正在应用增量补丁…")
		}
		return state.tr("Downloading update…", "正在下载更新…")
	}
	switch {
	case errors.Is(panel.err, context.Canceled):
		return state.tr("Update canceled", "已取消更新")
	case errors.Is(panel.err, updater.ErrNotConfigured):
		return state.tr("No signed feed for this build", "此构建未配置签名更新源")
	case updater.AllErrorsIs(panel.err, update.ErrSignature):
		return state.tr("Update signature rejected", "更新签名验证失败")
	case errors.Is(panel.err, update.ErrManagedExternally):
		if command := updater.ManagedUpgradeCommand(panel.err); command != "" {
			return state.tr("Update using this command\n", "请使用以下命令更新\n") + command
		}
		return panel.err.Error()
	case panel.err != nil:
		return state.tr("Update failed: ", "更新失败：") + summarizeUpdateError(panel.err, state.chineseUI)
	case panel.prepared != nil:
		if panel.candidate != nil && panel.candidate.Version() != "" {
			ver := strings.TrimPrefix(panel.candidate.Version(), "v")
			return fmt.Sprintf(state.tr("VivaPad v%s ready to install", "VivaPad v%s 已准备就绪"), ver)
		}
		return state.tr("Ready to install", "已准备就绪")
	case panel.candidate != nil:
		return fmt.Sprintf(state.tr("Version %s is available", "版本 %s 可用"), panel.candidate.Version())
	case panel.checked:
		return state.tr("You’re up to date", "已是最新版本")
	default:
		return state.tr("Not checked yet", "尚未检查更新")
	}
}

func updateSize(size int64) string {
	if size < 1024 {
		return fmt.Sprintf("%d B", size)
	}
	if size < 1<<20 {
		return fmt.Sprintf("%.1f KiB", float64(size)/1024)
	}
	return fmt.Sprintf("%.1f MiB", float64(size)/(1<<20))
}

var (
	reUpdateHTTPStatus = regexp.MustCompile(`(?i)(?:^|:\s+|\bhttp(?:/\d(?:\.\d)?)?\s+|\bstatus(?:\s+code)?\s+)([45]\d{2})(?:\s+[a-z][a-z -]*|$)`)
	reUpdateErrorURL   = regexp.MustCompile(`https?://[^\s"'):]+`)
	reUpdateMethodWrap = regexp.MustCompile(`(?i)\b(?:get|head|post)\s+""\s*:\s*`)
)

func summarizeUpdateError(err error, chinese bool) string {
	if err == nil {
		return ""
	}
	var multi *updater.MultiSourceError
	if errors.As(err, &multi) && len(multi.Attempts) > 0 {
		parts := make([]string, 0, len(multi.Attempts))
		for _, attempt := range multi.Attempts {
			src := strings.TrimSpace(attempt.Source)
			if src == "" {
				src = "source"
			}
			reason := summarizeSingleUpdateError(attempt.Err, chinese)
			if chinese {
				parts = append(parts, fmt.Sprintf("%s（%s）", src, reason))
			} else {
				parts = append(parts, fmt.Sprintf("%s (%s)", src, reason))
			}
		}
		if chinese {
			return strings.Join(parts, "、")
		}
		return strings.Join(parts, ", ")
	}
	return summarizeSingleUpdateError(err, chinese)
}

func summarizeSingleUpdateError(err error, chinese bool) string {
	tr := func(en, zh string) string {
		if chinese {
			return zh
		}
		return en
	}
	if err == nil {
		return tr("unknown error", "未知错误")
	}

	switch {
	case errors.Is(err, context.Canceled):
		return tr("canceled", "已取消")
	case errors.Is(err, update.ErrSignature), errors.Is(err, update.ErrUntrusted):
		return tr("bad signature", "签名无效")
	case errors.Is(err, update.ErrExpired):
		return tr("feed expired", "更新源已过期")
	case errors.Is(err, update.ErrChecksum), errors.Is(err, update.ErrSize):
		return tr("checksum mismatch", "文件校验失败")
	case errors.Is(err, update.ErrNoAsset):
		return tr("no package for platform", "无当前平台安装包")
	case errors.Is(err, update.ErrTooLarge):
		return tr("response too large", "响应体积超限")
	case errors.Is(err, update.ErrInsecureURL):
		return tr("insecure URL", "非 HTTPS 链接")
	case errors.Is(err, update.ErrNotWritable):
		return tr("install path not writable", "安装目录无写入权限")
	case errors.Is(err, update.ErrUnsafeArchive):
		return tr("unsafe archive", "安装包结构不安全")
	case errors.Is(err, update.ErrManifest):
		return tr("invalid manifest", "更新清单无效")
	}

	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		switch {
		case dnsErr.IsTimeout || dnsErr.Timeout():
			return tr("DNS timeout", "DNS 解析超时")
		case dnsErr.IsNotFound:
			return tr("host not found", "域名无法解析")
		default:
			return tr("DNS lookup failed", "DNS 解析失败")
		}
	}

	raw := err.Error()
	lower := strings.ToLower(raw)

	if strings.Contains(lower, "no such host") {
		return tr("host not found", "域名无法解析")
	}
	if strings.Contains(lower, "lookup ") {
		if strings.Contains(lower, "timeout") || strings.Contains(lower, "timed out") || strings.Contains(lower, "deadline exceeded") {
			return tr("DNS timeout", "DNS 解析超时")
		}
		return tr("DNS lookup failed", "DNS 解析失败")
	}

	var (
		unknownAuth x509.UnknownAuthorityError
		certInvalid x509.CertificateInvalidError
		hostErr     x509.HostnameError
		sysRoots    x509.SystemRootsError
		tlsHeader   tls.RecordHeaderError
	)
	if errors.As(err, &unknownAuth) || errors.As(err, &certInvalid) || errors.As(err, &hostErr) || errors.As(err, &sysRoots) || errors.As(err, &tlsHeader) ||
		strings.Contains(lower, "x509:") || strings.Contains(lower, "tls:") || strings.Contains(lower, "certificate") {
		return tr("TLS certificate error", "TLS 证书错误")
	}

	if strings.Contains(lower, "proxyconnect") {
		return tr("proxy connection failed", "代理连接失败")
	}
	if strings.Contains(lower, "connection refused") || strings.Contains(lower, "actively refused") {
		return tr("connection refused", "连接被拒绝")
	}
	if strings.Contains(lower, "network is unreachable") || strings.Contains(lower, "no route to host") || strings.Contains(lower, "unreachable network") {
		return tr("network unreachable", "网络不可达")
	}

	if code := extractUpdateHTTPStatus(raw); code >= 400 && code <= 599 {
		return fmt.Sprintf("HTTP %d", code)
	}

	if errors.Is(err, context.DeadlineExceeded) {
		return tr("timed out", "连接超时")
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return tr("timed out", "连接超时")
	}
	if strings.Contains(lower, "timeout") || strings.Contains(lower, "timed out") || strings.Contains(lower, "deadline exceeded") || strings.Contains(lower, "nothing arrived for") {
		return tr("timed out", "连接超时")
	}

	if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) ||
		strings.Contains(lower, "connection reset") || strings.Contains(lower, "forcibly closed") || strings.Contains(lower, "broken pipe") || strings.Contains(lower, "unexpected eof") {
		return tr("connection reset", "连接中断")
	}
	if errors.Is(err, update.ErrInterrupted) {
		return tr("download interrupted", "下载中断")
	}

	return sanitizeFallbackUpdateError(err, chinese)
}

func extractUpdateHTTPStatus(raw string) int {
	matches := reUpdateHTTPStatus.FindStringSubmatch(raw)
	if len(matches) < 2 {
		return 0
	}
	code, err := strconv.Atoi(matches[1])
	if err != nil {
		return 0
	}
	return code
}

func sanitizeFallbackUpdateError(err error, chinese bool) string {
	raw := err.Error()
	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr.Err != nil {
		raw = urlErr.Err.Error()
	}
	cleaned := reUpdateErrorURL.ReplaceAllString(raw, "")
	cleaned = reUpdateMethodWrap.ReplaceAllString(cleaned, "")
	for strings.HasPrefix(strings.ToLower(strings.TrimSpace(cleaned)), "update:") {
		cleaned = strings.TrimSpace(cleaned)
		cleaned = strings.TrimSpace(cleaned[len("update:"):])
	}
	cleaned = strings.Join(strings.Fields(strings.Trim(cleaned, " :;,.()\"'")), " ")
	if cleaned == "" {
		if chinese {
			return "请求失败"
		}
		return "request failed"
	}
	maxRunes := 44
	if chinese {
		maxRunes = 26
	}
	if utf8.RuneCountInString(cleaned) > maxRunes {
		var b strings.Builder
		n := 0
		for _, r := range cleaned {
			if n >= maxRunes-1 {
				break
			}
			b.WriteRune(r)
			n++
		}
		cleaned = strings.TrimSpace(b.String()) + "…"
	}
	return cleaned
}

func (state *model) paintManagedUpdatePreferencesCompact(canvas *gfx.Canvas, body gfx.Rect) {
	panel, palette := &state.updates, state.palette()
	topH := float32(30)
	copyBase := state.tr("Copy Diagnostics", "复制诊断信息")
	copyLabel := copyBase
	if time.Now().Before(panel.copiedUntil) {
		copyLabel = state.tr("Copied", "已复制")
	}
	copyW := state.settingsButtonWidth(canvas, copyBase)
	state.settingsLabel(canvas, state.tr("Build Information", "构建信息"),
		gfx.Rect{X: body.X, Y: body.Y, Width: max(40, body.Width-copyW-8), Height: topH}, palette.text, 13, gfx.WeightSemibold)
	copyBounds := gfx.Rect{X: body.X + body.Width - copyW, Y: body.Y + 2, Width: copyW, Height: 26}
	if state.settingsButton(canvas, copyDiagnosticsID, copyBounds, copyLabel, false) {
		state.copyDiagnosticsToClipboard()
	}

	rowH := float32(26)
	toggleY := body.Y + topH + 6
	available := body.Y + body.Height - toggleY
	if minGuideH := float32(96); available < rowH*4+minGuideH {
		rowH = max(float32(22), (available-minGuideH)/4)
	}
	toggleH := rowH * 4
	card := state.settingsCard(canvas, gfx.Rect{X: body.X, Y: toggleY, Width: body.Width, Height: toggleH}, toggleH)
	if state.paintUpdateToggleRows(canvas, card, 0, rowH, rowH, state.tr("Channel", "渠道"), state.tr("Download source", "下载源"), false) {
		return
	}

	guideY := toggleY + toggleH + 8
	guideH := body.Y + body.Height - guideY
	if guideH < 48 {
		return
	}
	state.paintManagedUpdateGuidance(canvas, gfx.Rect{X: body.X, Y: guideY, Width: body.Width, Height: guideH})
}

// paintManagedUpdateGuidance renders the externally-managed upgrade guidance
// inside a bounded card. Callers keep the diagnostics button and every update
// preference control visible around it.
func (state *model) paintManagedUpdateGuidance(canvas *gfx.Canvas, card gfx.Rect) {
	palette := state.palette()
	surface := state.settingsColors()
	canvas.RoundedBorder(card, 12, 1, surface.border, surface.tile)
	area := card.Inset(gfx.All(14))
	if area.Width < 40 || area.Height < 60 {
		return
	}
	titleSize := state.interfaceSize(12.5)
	titleH := titleSize + 6
	title := state.tr("Externally managed installation", "由外部安装工具管理")
	state.settingsLabel(canvas, canvas.FitLine(title, titleSize, gfx.WeightSemibold, area.Width),
		gfx.Rect{X: area.X, Y: area.Y, Width: area.Width, Height: titleH}, palette.text, titleSize, gfx.WeightSemibold)

	command := updater.ManagedUpgradeCommand(state.updates.err)
	display := command
	if display == "" && state.updates.err != nil {
		display = state.updates.err.Error()
	}
	if strings.TrimSpace(display) == "" {
		return
	}

	btnH := float32(28)
	buttonY := area.Y + area.Height - btnH
	bodyTop := area.Y + titleH
	bodyBottom := buttonY - 8
	bodyH := bodyBottom - bodyTop

	hint := state.tr("Use the original installation method to upgrade. The command below can be copied.",
		"请沿用原安装方式升级。下方命令可直接复制。")
	hintSize := state.interfaceSize(10.5)
	hintLineH := hintSize + 4
	hintLines := canvas.WrapLines(nil, hint, hintSize, gfx.WeightRegular, area.Width, 2)
	hintH := float32(len(hintLines)) * hintLineH

	commandLines := func(size float32) []string {
		lines := make([]string, 0, 4)
		for _, part := range strings.Split(display, "\n") {
			lines = append(lines, canvas.WrapLines(nil, part, size, gfx.WeightRegular, area.Width, 64)...)
		}
		return lines
	}
	// The hint yields entirely when the card cannot also fit the command at the
	// smallest readable size; the title still explains the state.
	minCommandH := float32(len(commandLines(9))) * 13
	if bodyH >= hintH+6+minCommandH {
		for index, line := range hintLines {
			canvas.Label(line, gfx.Rect{X: area.X, Y: bodyTop + float32(index)*hintLineH, Width: area.Width, Height: hintLineH},
				gfx.TextStyle{Size: hintSize, Color: palette.muted})
		}
		bodyTop += hintH + 6
		bodyH = bodyBottom - bodyTop
	}

	// Shrink the command just enough to keep every explicit line visible in the
	// available card height.
	size := state.interfaceSize(10.5)
	var lines []string
	for {
		lines = commandLines(size)
		if float32(len(lines))*(size+4) <= bodyH || size <= 9 {
			break
		}
		size -= 0.5
	}
	lineH := size + 4
	for index, line := range lines {
		y := bodyTop + float32(index)*lineH
		if y+lineH > bodyBottom {
			break
		}
		canvas.Label(line, gfx.Rect{X: area.X, Y: y, Width: area.Width, Height: lineH},
			gfx.TextStyle{Size: size, Color: palette.text})
	}

	if command != "" {
		label := state.tr("Copy Upgrade Command", "复制升级命令")
		bounds := gfx.Rect{X: area.X, Y: buttonY, Width: state.settingsButtonWidth(canvas, label), Height: btnH}
		if state.settingsButton(canvas, copyUpdateCommandID, bounds, label, true) {
			if err := app.SetClipboardText(command); err != nil {
				state.showToast(err.Error())
			} else {
				state.showToast(state.tr("Upgrade command copied", "已复制升级命令"))
			}
		}
	}
}
