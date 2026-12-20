package main

import (
	"fmt"
	"path/filepath"

	"github.com/vivaui/viva/gfx"
	"vivapad/internal/shortcuts"
	"vivapad/internal/syntax"
)

func truncateMiddlePath(canvas *gfx.Canvas, value string, fontSize, maxW float32) string {
	if maxW <= 0 || value == "" {
		return ""
	}
	if canvas.TextWidth(value, fontSize) <= maxW {
		return value
	}
	runes := []rune(value)
	if len(runes) <= 6 {
		return canvas.FitLine(value, fontSize, gfx.WeightRegular, maxW)
	}
	ellipsisW := canvas.TextWidth("…", fontSize)
	if ellipsisW >= maxW {
		return "…"
	}
	// Prefer preserving the trailing directory name (e.g. "/…/cmd/vivapad").
	tailLen := min(len(runes)-2, max(6, len(runes)/2))
	headLen := min(len(runes)-tailLen-1, max(3, len(runes)/3))
	for headLen+tailLen > 2 {
		candidate := string(runes[:headLen]) + "…" + string(runes[len(runes)-tailLen:])
		if canvas.TextWidth(candidate, fontSize) <= maxW {
			return candidate
		}
		if headLen > 3 && headLen >= tailLen/2 {
			headLen--
		} else if tailLen > 4 {
			tailLen--
		} else {
			headLen--
		}
	}
	return canvas.FitLine(value, fontSize, gfx.WeightRegular, maxW)
}

var (
	emptyLaunchOpenID        = tree.ID(page, "empty-launch-open")
	emptyLaunchSwitcherID    = tree.ID(page, "empty-launch-switcher")
	emptyLaunchPaletteID     = tree.ID(page, "empty-launch-palette")
	emptyLaunchPrefsID       = tree.ID(page, "empty-launch-prefs")
	emptyLaunchQuickSetupID  = tree.ID(page, "empty-launch-quick-setup")
	emptyLaunchScratchDiffID = tree.ID(page, "empty-launch-scratch-diff")
	emptyLaunchClipboardID   = tree.ID(page, "empty-launch-clipboard")
	emptyLaunchRecentScope   = tree.Sub(page, tree.Name("empty-launch-recent"))
)

func (state *model) paintEmptyEditorWatermark(canvas *gfx.Canvas, bounds gfx.Rect) {
	if bounds.Width < 460 || bounds.Height < 250 {
		return
	}
	palette := state.palette()
	surface := state.settingsColors()
	muted := palette.muted
	muted.Alpha = 0.72
	keyFill := surface.segTrack
	borderColor := surface.border

	type launchItem struct {
		id      gfx.ID
		icon    gfx.Icon
		english string
		chinese string
		command string
		run     func()
	}
	items := [...]launchItem{
		{emptyLaunchOpenID, openIcon, "Open File", "打开文件", "Open...", state.openFiles},
		{emptyLaunchSwitcherID, searchIcon, "Quick Switch", "快速切换", shortcuts.QuickSwitcher, func() { state.openCommandPalette(shortcuts.QuickSwitcher, editorID) }},
		{emptyLaunchPaletteID, sparklesIcon, "Command Palette", "命令面板", shortcuts.CommandPalette, func() { state.openCommandPalette(shortcuts.CommandPalette, editorID) }},
		{emptyLaunchPrefsID, settingsIcon, "Preferences", "偏好设置", "Preferences...", func() { state.command("Preferences...") }},
		{emptyLaunchClipboardID, fileIcon, "New from Clipboard", "从剪贴板新建", newFromClipboardCommand, func() { state.newFromClipboardAutoParse() }},
	}

	// Place card above vertical midpoint when recent files are visible so center clicks on editorID
	// (e.g. in automated UI tests and quick cursor focus) never hit recent-file or action rows.
	recentCount := 0
	if bounds.Height >= 520 && len(state.recentEntries) > 0 {
		recentCount = min(3, len(state.recentEntries))
	}
	const tileH, tileGap, recentRowH, padX, padY = float32(40), float32(10), float32(24), float32(14), float32(12)
	headerH := float32(28)
	panelWidth := min(float32(540), bounds.Width-40)
	recentH := float32(0)
	if recentCount > 0 {
		recentH = 26 + float32(recentCount)*recentRowH
	}
	gridRows := float32((len(items) + 1) / 2)
	gridH := tileH*gridRows + tileGap*(gridRows-1)
	panelHeight := padY*2 + headerH + 8 + gridH + recentH
	// Visually center the launchpad card inside the editor viewport.
	// The 2-column action grid has a 10px center gutter so centering keeps the
	// editor midpoint free of clickable tiles; only nudge if the full-width
	// recent-files section would intersect the editor vertical midpoint.
	startX := bounds.X + (bounds.Width-panelWidth)/2
	startY := bounds.Y + max(20, (bounds.Height-panelHeight)/2)
	if recentCount > 0 {
		editorMidY := bounds.Y + bounds.Height/2
		recentTopOffset := padY + headerH + 8 + gridH + 10
		if startY+recentTopOffset <= editorMidY+4 && startY+panelHeight >= editorMidY-4 {
			shiftedDown := editorMidY + 6 - recentTopOffset
			if shiftedDown+panelHeight <= bounds.Y+bounds.Height-16 {
				startY = shiftedDown
			} else {
				startY = max(bounds.Y+16, editorMidY-panelHeight-8)
			}
		}
	}
	if startY+panelHeight > bounds.Y+bounds.Height-16 {
		return
	}

	card := gfx.Rect{X: startX, Y: startY, Width: panelWidth, Height: panelHeight}
	cardFill := surface.card
	if state.renderTheme == syntax.ClassicLight {
		cardFill.Alpha = 0.94
	}
	canvas.Elevate(card, 12, gfx.ShadowXS)
	canvas.RoundedBorder(card, 12, 1, borderColor, cardFill)

	crest := gfx.Rect{X: card.X + padX, Y: card.Y + padY + 3, Width: 22, Height: 22}
	canvas.FillGradient(crest, 6, 135, []gfx.GradientStop{
		gfx.Stop(0, surface.brandStops[0]),
		gfx.Stop(1, surface.brandStops[1]),
	})
	crestInk := palette.editorBackground
	if state.renderTheme == syntax.ClassicLight {
		crestInk = surface.brandText
	}
	canvas.DrawIcon(codeIcon, crest.Inset(gfx.All(4)), crestInk)
	titleX := crest.X + crest.Width + 9
	verText := shortVersionBadge()
	verW := max(26, canvas.TextWidthWeight(verText, 9.5, gfx.WeightSemibold)+12)
	verRect := gfx.Rect{X: card.X + card.Width - padX - verW, Y: card.Y + padY + 5, Width: verW, Height: 18}
	rightHeaderX := verRect.X
	openQuickSetup := false
	openScratchDiff := false
	setupText := state.tr("Quick Setup", "30s 上手")
	setupW := max(52, canvas.TextWidthWeight(setupText, 9.5, gfx.WeightMedium)+14)
	setupRect := gfx.Rect{X: rightHeaderX - setupW - 6, Y: card.Y + padY + 4, Width: setupW, Height: 20}
	if setupRect.X > titleX+96 {
		setupBg, setupBorder := surface.tile, borderColor
		if canvas.Hovered() == emptyLaunchQuickSetupID {
			setupBg, setupBorder = surface.navHover, surface.accentBorder
		}
		canvas.RoundedBorder(setupRect, 10, 1, setupBorder, setupBg)
		canvas.LabelCenter(setupText, setupRect, gfx.TextStyle{Size: 9.5, Weight: gfx.WeightMedium, Color: palette.text})
		canvas.HitWithOptions(emptyLaunchQuickSetupID, setupRect, setupText, gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand, SkipFocus: true})
		openQuickSetup = canvas.Clicked(emptyLaunchQuickSetupID)
		rightHeaderX = setupRect.X
	}
	diffPillText := state.tr("Scratch Diff", "双栏速比")
	diffPillW := max(54, canvas.TextWidthWeight(diffPillText, 9.5, gfx.WeightMedium)+14)
	diffPillRect := gfx.Rect{X: rightHeaderX - diffPillW - 6, Y: card.Y + padY + 4, Width: diffPillW, Height: 20}
	if diffPillRect.X > titleX+96 {
		diffBg, diffBorder := surface.tile, borderColor
		if canvas.Hovered() == emptyLaunchScratchDiffID {
			diffBg, diffBorder = surface.navHover, surface.accentBorder
		}
		canvas.RoundedBorder(diffPillRect, 10, 1, diffBorder, diffBg)
		canvas.LabelCenter(diffPillText, diffPillRect, gfx.TextStyle{Size: 9.5, Weight: gfx.WeightMedium, Color: palette.text})
		canvas.HitWithOptions(emptyLaunchScratchDiffID, diffPillRect, diffPillText, gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand, SkipFocus: true})
		openScratchDiff = canvas.Clicked(emptyLaunchScratchDiffID)
		rightHeaderX = diffPillRect.X
	}
	draftCount := state.draftTrashCount()
	openDraftTrash := false
	if draftCount > 0 {
		draftText := fmt.Sprintf("Drafts (%d)", draftCount)
		if state.chineseUI {
			draftText = fmt.Sprintf("草稿箱 (%d)", draftCount)
		}
		draftW := max(52, canvas.TextWidthWeight(draftText, 9.5, gfx.WeightMedium)+14)
		draftRect := gfx.Rect{X: rightHeaderX - draftW - 6, Y: card.Y + padY + 4, Width: draftW, Height: 20}
		if draftRect.X > titleX+90 {
			draftBg, draftBorder := surface.tile, borderColor
			if canvas.Hovered() == emptyLaunchDraftTrashID {
				draftBg, draftBorder = surface.navHover, surface.accentBorder
			}
			canvas.RoundedBorder(draftRect, 10, 1, draftBorder, draftBg)
			canvas.LabelCenter(draftText, draftRect, gfx.TextStyle{Size: 9.5, Weight: gfx.WeightMedium, Color: palette.text})
			canvas.HitWithOptions(emptyLaunchDraftTrashID, draftRect, draftText, gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand, SkipFocus: true})
			openDraftTrash = canvas.Clicked(emptyLaunchDraftTrashID)
			rightHeaderX = draftRect.X - 6
		}
	}
	state.settingsLabel(canvas, state.tr("VivaPad · Quick Start", "VivaPad · 快速开始"), gfx.Rect{X: titleX, Y: card.Y + padY, Width: max(40, rightHeaderX-titleX-4), Height: headerH}, palette.text, 12, gfx.WeightSemibold)
	canvas.RoundedBorder(verRect, 9, 1, surface.accentBorder, surface.accentSoft)
	canvas.LabelCenter(verText, verRect, gfx.TextStyle{Size: 9.5, Weight: gfx.WeightSemibold, Color: surface.accent})
	if openQuickSetup {
		state.openOnboardingDialog()
		return
	}
	if openScratchDiff {
		state.command(scratchDiffCommand)
		return
	}
	if openDraftTrash {
		state.openDraftTrashDialog()
		return
	}

	fontSize := state.interfaceSize(11.5)
	badgeSize := state.interfaceSize(10)
	gridTop := card.Y + padY + headerH + 8
	colW := (panelWidth - padX*2 - tileGap) / 2
	hovered := canvas.Hovered()

	for index, item := range items {
		col := float32(index % 2)
		rowIdx := float32(index / 2)
		tile := gfx.Rect{
			X:      card.X + padX + col*(colW+tileGap),
			Y:      gridTop + rowIdx*(tileH+tileGap),
			Width:  colW,
			Height: tileH,
		}
		label := state.tr(item.english, item.chinese)
		isHovered := hovered == item.id
		tileBg, tileBorder := surface.tile, borderColor
		iconColor := muted
		if isHovered {
			tileBg = surface.navHover
			tileBorder = surface.accentBorder
			iconColor = surface.accent
		}
		canvas.RoundedBorder(tile, 8, 1, tileBorder, tileBg)
		canvas.DrawIcon(item.icon, gfx.Rect{X: tile.X + 10, Y: tile.Y + (tileH-14)/2, Width: 14, Height: 14}, iconColor)
		badge := formatShortcut(state.shortcuts.Binding(item.command))
		badgeWidth := float32(0)
		if badge != "" {
			badgeWidth = canvas.TextWidth(badge, badgeSize) + 12
			badgeRect := gfx.Rect{X: tile.X + tile.Width - badgeWidth - 8, Y: tile.Y + (tileH-19)/2, Width: badgeWidth, Height: 19}
			canvas.RoundedBorder(badgeRect, 5, 1, borderColor, keyFill)
			canvas.LabelCenter(badge, badgeRect, gfx.TextStyle{Size: badgeSize, Color: palette.muted})
		}
		labelX := tile.X + 30
		labelW := max(0, tile.Width-30-badgeWidth-14)
		canvas.Label(canvas.FitLine(label, fontSize, gfx.WeightMedium, labelW), gfx.Rect{X: labelX, Y: tile.Y, Width: labelW, Height: tileH}, gfx.TextStyle{Size: fontSize, Weight: gfx.WeightMedium, Color: palette.text})
		canvas.HitWithOptions(item.id, tile, label, gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand, SkipFocus: true, Hint: badge})
		if canvas.Clicked(item.id) && item.run != nil {
			run := item.run
			canvas.AfterPaint(run)
		}
	}

	if recentCount > 0 {
		y := gridTop + gridH + 8
		canvas.Fill(gfx.Rect{X: card.X + padX, Y: y, Width: panelWidth - padX*2, Height: 1}, surface.divider)
		y += 5
		canvas.Label(state.tr("RECENT FILES", "最近打开"), gfx.Rect{X: card.X + padX + 2, Y: y, Width: panelWidth - padX*2, Height: 15}, gfx.TextStyle{Size: 9.5, Weight: gfx.WeightSemibold, Color: palette.muted})
		y += 16
		clickedRecent := -1
		for index := range recentCount {
			entry := state.recentEntries[index]
			id := emptyLaunchRecentScope.At(index)
			row := gfx.Rect{X: card.X + 8, Y: y, Width: panelWidth - 16, Height: recentRowH}
			isHovered := hovered == id
			if isHovered {
				canvas.Rounded(row, 6, surface.navHover)
			}
			iconTint := palette.muted
			if isHovered {
				iconTint = surface.accent
			}
			canvas.DrawIcon(fileIcon, gfx.Rect{X: row.X + 10, Y: row.Y + (recentRowH-13)/2, Width: 13, Height: 13}, iconTint)
			name := filepath.Base(entry.Path)
			dir := filepath.Dir(entry.Path)
			dirW := min(float32(150), max(60, row.Width*0.38))
			nameW := max(40, row.Width-32-dirW-14)
			canvas.Label(canvas.FitLine(name, 11, gfx.WeightMedium, nameW), gfx.Rect{X: row.X + 30, Y: row.Y, Width: nameW, Height: recentRowH}, gfx.TextStyle{Size: 11, Weight: gfx.WeightMedium, Color: palette.text})
			fittedDir := truncateMiddlePath(canvas, dir, 10, dirW)
			actualDirW := canvas.TextWidth(fittedDir, 10)
			canvas.Label(fittedDir, gfx.Rect{X: row.X + row.Width - actualDirW - 8, Y: row.Y, Width: actualDirW + 2, Height: recentRowH}, gfx.TextStyle{Size: 10, Color: palette.muted})
			canvas.HitWithOptions(id, row, entry.Path, gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand, SkipFocus: true, Hint: entry.Path})
			if canvas.Clicked(id) {
				clickedRecent = index
			}
			y += recentRowH
		}
		if clickedRecent >= 0 {
			state.openRecent(clickedRecent)
		}
	}
}
