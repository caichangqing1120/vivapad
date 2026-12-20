package main

import (
	"runtime"
	"slices"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"vivapad/internal/shortcuts"
	"vivapad/internal/syntax"
)

type shortcutMapperViewIDs struct {
	search, panel, prev, next              gfx.ID
	capture, clear, reset, resetAll, apply gfx.ID
	replace, closeBtn                      gfx.ID
	rows, categories                       gfx.Scope
	embedded                               bool
}

func (state *model) paintShortcutMapper(canvas *gfx.Canvas, size gfx.Size) {
	mapper := state.mapper
	state.refreshMapperRows()
	width, height := min(float32(690), size.Width-32), min(float32(584), size.Height-32)
	shell, closeShell, closed := state.beginModalShell(canvas, size, modalShellSpec{
		PanelID:       mapperDialogID,
		EscapeID:      mapperCloseID,
		HeaderCloseID: mapperHeaderCloseID,
		BackdropLabel: "Shortcut Mapper",
		Title:         state.tr("Shortcut Mapper", "快捷键管理"),
		Width:         width,
		Height:        height,
		BaseLayer:     5,
		TrapFocus:     true,
		OnClose: func() {
			state.closeShortcutMapper()
			canvas.RequestFocusOnce(state.commandEditorFocusID())
		},
	})
	if closed {
		return
	}
	defer closeShell()

	body := gfx.Rect{X: shell.X + 20, Y: shell.Y + 46, Width: shell.Width - 40, Height: shell.Height - 62}
	canvas.Clip(body)
	state.paintShortcutMapperWorkbench(canvas, body, mapper, shortcutMapperViewIDs{
		search:     mapperSearchID,
		panel:      mapperPanelID,
		prev:       mapperPrevID,
		next:       mapperNextID,
		capture:    mapperCaptureID,
		clear:      mapperClearID,
		reset:      mapperResetID,
		resetAll:   mapperResetAll,
		apply:      mapperApplyID,
		replace:    mapperReplaceID,
		closeBtn:   mapperCloseID,
		rows:       mapperRows,
		categories: mapperCategories,
		embedded:   false,
	})
	canvas.Unclip()
}

var preferencesKeymapPresetScope = tree.Sub(page, tree.Name("preferences-keymap-preset"))

func (state *model) paintShortcutsPreferences(canvas *gfx.Canvas, body gfx.Rect) {
	presetRowH := float32(30)
	presetRow := gfx.Rect{X: body.X, Y: body.Y, Width: body.Width, Height: presetRowH}
	presetIDs := []string{"notepad++", "vscode", "sublime", "jetbrains"}
	presetLabels := []string{"Notepad++", "VS Code", "Sublime", "JetBrains"}
	if body.Width < 460 {
		presetLabels = []string{"N++", "VS Code", "Sublime", "JB"}
	}
	curPreset := state.activeKeymapPreset
	if curPreset == "" {
		curPreset = "notepad++"
	}
	selectedPreset := slices.Index(presetIDs, curPreset)
	if selectedPreset < 0 {
		selectedPreset = 0
	}
	presetTitle := state.tr("Keymap preset", "键位预设")
	if body.Width < 440 {
		presetTitle = state.tr("Preset", "预设")
	}
	if idx := state.settingsSegments(canvas, presetRow, presetTitle, preferencesKeymapPresetScope, presetLabels, presetLabels, selectedPreset); idx >= 0 {
		state.applyKeymapPresetByID(presetIDs[idx])
		if state.prefMapper != nil {
			state.refreshMapperRowsFor(state.prefMapper)
		}
	}
	body.Y += presetRowH + 6
	body.Height = max(80, body.Height-presetRowH-6)
	if status, failed := state.globalHotkeyStatusText(); failed {
		palette := state.palette()
		lineH := float32(15)
		lines := canvas.WrapLines(nil, status, 10.5, gfx.WeightRegular, body.Width, 2)
		for index, line := range lines {
			state.interfaceLabel(canvas, line,
				gfx.Rect{X: body.X, Y: body.Y + float32(index)*lineH, Width: body.Width, Height: lineH}, palette.warning, 10.5)
		}
		used := float32(len(lines))*lineH + 4
		body.Y += used
		body.Height = max(80, body.Height-used)
	}

	mapper := state.ensurePrefMapper()
	state.refreshMapperRowsFor(mapper)
	state.paintShortcutMapperWorkbench(canvas, body, mapper, shortcutMapperViewIDs{
		search:     prefMapperSearchID,
		panel:      prefMapperPanelID,
		prev:       prefMapperPrevID,
		next:       prefMapperNextID,
		capture:    prefMapperCaptureID,
		clear:      prefMapperClearID,
		reset:      prefMapperResetID,
		resetAll:   prefMapperResetAll,
		apply:      prefMapperApplyID,
		replace:    prefMapperReplaceID,
		rows:       prefMapperRows,
		categories: prefMapperCategories,
		embedded:   true,
	})
}

func (state *model) mapperActionButtonWidth(canvas *gfx.Canvas, label string, minW, padX float32) float32 {
	sz := state.interfaceSize(11.5)
	return max(minW, canvas.TextWidthWeight(label, sz, gfx.WeightMedium)+padX*2)
}

func (state *model) paintShortcutMapperWorkbench(canvas *gfx.Canvas, body gfx.Rect, mapper *shortcutMapper, ids shortcutMapperViewIDs) {
	palette := state.palette()
	surface := state.settingsColors()
	compact := body.Width < 480 || body.Height < 355

	// 1. Top Search Bar + Global Reset All Action
	searchH := float32(30)
	if compact {
		searchH = 28
	}
	resetAllLabel := state.tr("Reset All", "全部重置")
	if compact {
		resetAllLabel = state.tr("Reset", "重设")
	}
	resetAllW := state.settingsButtonWidth(canvas, resetAllLabel)
	searchRect := gfx.Rect{X: body.X, Y: body.Y, Width: max(80, body.Width-resetAllW-8), Height: searchH}
	resetAllRect := gfx.Rect{X: searchRect.X + searchRect.Width + 8, Y: body.Y, Width: resetAllW, Height: searchH}
	if state.settingsButton(canvas, ids.resetAll, resetAllRect, resetAllLabel, false) {
		state.updateShortcutFor(mapper, ids.resetAll)
	}

	searchBorder, searchBorderW := surface.border, float32(1)
	if canvas.Focused() == ids.search {
		searchBorder, searchBorderW = surface.accent, 1.5
	}
	canvas.RoundedBorder(searchRect, 8, searchBorderW, searchBorder, surface.card)
	canvas.DrawIcon(searchIcon, gfx.Rect{X: searchRect.X + 9, Y: searchRect.Y + (searchH-13)/2, Width: 13, Height: 13}, palette.muted)
	textContent := gfx.Rect{X: searchRect.X + 27, Y: searchRect.Y, Width: max(0, searchRect.Width-35), Height: searchRect.Height}
	inputTheme := state.uiTheme()
	inputTheme.Metrics.ControlHeight, inputTheme.Metrics.FontSizeM, inputTheme.Metrics.RadiusControl = searchRect.Height, state.interfaceSize(11), 8
	inputTheme.Background, inputTheme.Foreground = surface.card, palette.text
	inputTheme.MutedForeground = palette.muted
	placeholder := state.tr("Search command name, Unassigned, or keys (e.g. Save, Ctrl+S)", "搜索命令名称、未绑定或按键组合（如 保存、未绑定、⌘S）")
	if compact {
		placeholder = state.tr("Search shortcuts", "搜索快捷键")
	} else if ids.embedded {
		placeholder = state.tr("Filter command, keys, or Unassigned", "搜索命令、按键组合或未绑定")
	}
	components.PaintInputContent(canvas, inputTheme, searchRect, textContent, components.InputSnapshot{
		ID:              ids.search,
		Label:           state.tr("Search shortcuts", "搜索快捷键"),
		Placeholder:     placeholder,
		Value:           mapper.search.String(),
		PlatformEditing: canvas.Focused() == ids.search,
	})
	if mapper.focusSearch && !ids.embedded {
		canvas.RequestFocusOnce(ids.search)
		mapper.focusSearch = false
	}
	if canvas.Clicked(ids.search) {
		mapper.capturing = false
	}

	// 2. Category Filter Pill Bar (gracefully hides trailing pills on narrow widths)
	vGap := float32(7)
	catH := float32(24)
	catFontSize := state.interfaceSize(11)
	pillGap := float32(6)
	pillPadX := float32(10)
	if compact {
		vGap = 5
		catH = 22
		catFontSize = state.interfaceSize(10)
		pillGap = 4
		pillPadX = 7.5
	}
	catTop := body.Y + searchH + vGap
	curX := body.X
	for i, cat := range shortcutCategoryFilters {
		lbl := state.tr(cat.en, cat.zh)
		pillW := max(30, canvas.TextWidthWeight(lbl, catFontSize, gfx.WeightSemibold)+pillPadX*2)
		if i > 0 && curX+pillW > body.X+body.Width {
			break
		}
		pRect := gfx.Rect{X: curX, Y: catTop, Width: pillW, Height: catH}
		curX += pillW + pillGap
		catID := ids.categories.At(i)
		active := mapper.category == cat.key
		ink, weight := palette.muted, gfx.WeightMedium
		bg, border := surface.tile, surface.divider
		if active {
			ink, weight = surface.accent, gfx.WeightSemibold
			bg, border = surface.accentSoft, surface.accentBorder
		} else if canvas.Hovered() == catID {
			ink = palette.text
			bg, border = surface.tileHover, surface.border
		}
		canvas.RoundedBorder(pRect, catH/2, 1, border, bg)
		if canvas.FocusVisible() == catID {
			canvas.RoundedOutline(pRect, catH/2, 1.5, surface.accent)
		}
		canvas.LabelCenter(lbl, pRect, gfx.TextStyle{Size: catFontSize, Weight: weight, Color: ink})
		canvas.HitWithOptions(catID, pRect, lbl, gfx.HitOptions{Role: gfx.RoleTab, Selected: active})
		if canvas.Clicked(catID) && mapper.category != cat.key {
			mapper.category = cat.key
			mapper.capturing = false
			state.refreshMapperRowsFor(mapper)
		}
	}

	// 3. Bottom Action Zone Height Budget (anchored with 3px bottom safety margin so zero clipping occurs)
	bottomSafe := float32(3)
	actionH := float32(30)
	bannerH := float32(28)
	if compact {
		actionH = 28
		bannerH = 26
	}
	btnY := body.Y + body.Height - bottomSafe - actionH
	hasBanner := mapper.capturing || mapper.failed || mapper.warning != "" || mapper.message != ""
	bannerY := btnY
	listBottom := btnY - (vGap + 1)
	if hasBanner {
		bannerY = btnY - 6 - bannerH
		listBottom = bannerY - vGap
	}

	// 4. Modern Elevated Table Card
	listTop := catTop + catH + vGap
	listH := max(float32(76), listBottom-listTop)
	listRect := gfx.Rect{X: body.X, Y: listTop, Width: body.Width, Height: listH}
	if state.renderTheme == syntax.ClassicLight {
		canvas.Elevate(listRect, 10, gfx.ShadowXS)
	}
	canvas.RoundedBorder(listRect, 10, 1, surface.border, surface.card)
	canvas.HitWithOptions(ids.panel, listRect, state.tr("Shortcut list", "快捷键列表"), gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})

	headH := float32(28)
	if compact {
		headH = 26
	}
	canvas.ClipRounded(listRect.Inset(gfx.All(1)), 9)
	canvas.Fill(gfx.Rect{X: listRect.X + 1, Y: listRect.Y + 1, Width: listRect.Width - 2, Height: headH}, surface.tile)
	canvas.Fill(gfx.Rect{X: listRect.X + 1, Y: listRect.Y + headH, Width: listRect.Width - 2, Height: 1}, surface.divider)
	canvas.Unclip()

	scrollGutter := float32(12)
	rowX := listRect.X + 5
	rowW := max(80, listRect.Width-5-scrollGutter)
	rightEdge := rowX + rowW - 8

	hdrSize := state.interfaceSize(11)
	if compact {
		hdrSize = state.interfaceSize(10.5)
	}
	hdrStyle := gfx.TextStyle{Size: hdrSize, Weight: gfx.WeightSemibold, Color: palette.muted}
	cmdHdr := state.tr("Command", "命令")
	shortHdr := state.tr("Shortcut", "快捷键")
	shortHdrW := canvas.TextWidthStyle(shortHdr, hdrStyle) + 4
	cmdHdrX := rowX + 11
	canvas.Label(cmdHdr, gfx.Rect{X: cmdHdrX, Y: listRect.Y + 1, Width: max(40, rightEdge-shortHdrW-cmdHdrX-8), Height: headH}, hdrStyle)
	canvas.LabelAligned(shortHdr, gfx.Rect{X: rightEdge - shortHdrW, Y: listRect.Y + 1, Width: shortHdrW, Height: headH}, hdrStyle, gfx.AlignRight)

	rowH := float32(30)
	if compact {
		rowH = 26
	}
	rowsAreaTop := listRect.Y + headH + 2
	rowsAreaH := max(0, listRect.Height-headH-4)
	mapper.visible = max(1, int(rowsAreaH/rowH))
	maximum := max(0, len(mapper.rows)-mapper.visible)
	mapper.offset = min(max(0, mapper.offset), maximum)

	rowsClip := gfx.Rect{X: listRect.X + 1, Y: listRect.Y + headH + 1, Width: listRect.Width - 2, Height: max(0, listRect.Height-headH-2)}
	canvas.Clip(rowsClip)
	visibleRows := mapper.rows[mapper.offset:min(len(mapper.rows), mapper.offset+mapper.visible)]
	for row, command := range visibleRows {
		rowID := ids.rows.At(mapper.offset + row)
		bounds := gfx.Rect{X: rowX, Y: rowsAreaTop + float32(row)*rowH, Width: rowW, Height: rowH}
		binding := state.shortcuts.Binding(command.ID)
		selected := command.ID == mapper.selected
		prevSelected := row > 0 && visibleRows[row-1].ID == mapper.selected
		if row > 0 && !selected && !prevSelected {
			divCol := surface.divider
			divCol.Alpha = 0.55
			canvas.Fill(gfx.Rect{X: bounds.X + 10, Y: bounds.Y, Width: max(0, bounds.Width-18), Height: 1}, divCol)
		}

		visualBox := bounds.Inset(gfx.Insets{Top: 1, Bottom: 1})
		if selected {
			if canvas.FocusVisible() == rowID {
				canvas.RoundedBorder(visualBox, 6, 1, surface.accentBorder, surface.accentSoft)
			} else {
				canvas.Rounded(visualBox, 6, surface.accentSoft)
			}
			barH := min(float32(16), max(10, visualBox.Height-10))
			canvas.Rounded(gfx.Rect{X: visualBox.X + 3, Y: visualBox.Y + (visualBox.Height-barH)/2, Width: 3, Height: barH}, 1.5, surface.accent)
		} else if canvas.Hovered() == rowID {
			canvas.Rounded(visualBox, 6, surface.tile)
		} else if canvas.FocusVisible() == rowID {
			canvas.RoundedOutline(visualBox, 6, 1, surface.accent)
		}

		// Right-aligned keycap & independent proportional status badge
		isCapturingRow := selected && mapper.capturing
		isPendingRow := selected && mapper.pending
		effective := binding
		if isPendingRow {
			effective = mapper.draft
		}
		rightClusterLeftX := rightEdge
		var hintLabel string

		if isCapturingRow {
			capText := state.tr("Press keys…", "按下按键…")
			keySize := state.interfaceSize(10.5)
			if compact {
				keySize = state.interfaceSize(9.5)
			}
			keyStyle := gfx.TextStyle{Size: keySize, Weight: gfx.WeightMedium, Color: surface.accent}
			pillW := max(28, canvas.TextWidthStyle(capText, keyStyle)+16)
			pillH := min(float32(21), bounds.Height-6)
			pillRect := gfx.Rect{X: rightEdge - pillW, Y: bounds.Y + (bounds.Height-pillH)/2, Width: pillW, Height: pillH}
			canvas.RoundedBorder(pillRect, 5.5, 1, surface.accent, surface.accentSoft)
			canvas.LabelCenter(capText, pillRect, keyStyle)
			rightClusterLeftX = pillRect.X
			hintLabel = capText
		} else if effective.Empty() {
			unassigned := state.tr("Unassigned", "未绑定")
			hintLabel = unassigned
			if isPendingRow {
				uSize := state.interfaceSize(10.5)
				if compact {
					uSize = state.interfaceSize(9.5)
				}
				uStyle := gfx.TextStyle{Size: uSize, Weight: gfx.WeightMedium, Color: surface.accent}
				pillW := max(28, canvas.TextWidthStyle(unassigned, uStyle)+14)
				pillH := min(float32(20), bounds.Height-6)
				pillRect := gfx.Rect{X: rightEdge - pillW, Y: bounds.Y + (bounds.Height-pillH)/2, Width: pillW, Height: pillH}
				canvas.RoundedBorder(pillRect, 5, 1, surface.accentBorder, surface.accentSoft)
				canvas.LabelCenter(unassigned, pillRect, uStyle)
				rightClusterLeftX = pillRect.X
			} else {
				uCol := palette.muted
				uCol.Alpha = 0.78
				uSize := state.interfaceSize(10.5)
				if compact {
					uSize = state.interfaceSize(10)
				}
				uStyle := gfx.TextStyle{Size: uSize, Weight: gfx.WeightRegular, Color: uCol}
				uW := canvas.TextWidthStyle(unassigned, uStyle) + 2
				uRect := gfx.Rect{X: rightEdge - uW, Y: bounds.Y, Width: uW, Height: bounds.Height}
				canvas.LabelAligned(unassigned, uRect, uStyle, gfx.AlignRight)
				rightClusterLeftX = uRect.X
			}
		} else {
			keyText := effective.Format(shortcutDisplayGOOS())
			hintLabel = keyText
			keySize := state.interfaceSize(11)
			if compact {
				keySize = state.interfaceSize(10)
			}
			keyInk := palette.text
			pillBg, pillBorder := surface.tile, surface.border
			bevelCol := gfx.RGBA(15, 23, 42, 0.08)
			if state.renderTheme == syntax.ClassicLight {
				pillBg = gfx.RGB24(0xf8f9fd)
				if selected || canvas.Hovered() == rowID {
					pillBg = gfx.RGB24(0xffffff)
				}
			} else {
				pillBorder = surface.btnBorder
				bevelCol = gfx.RGBA(0, 0, 0, 0.24)
			}
			if isPendingRow {
				bevelCol = gfx.Color{}
				switch {
				case mapper.failed:
					keyInk = palette.danger
					pillBg, pillBorder = palette.danger, palette.danger
					pillBg.Alpha, pillBorder.Alpha = 0.11, 0.42
				case mapper.warning != "":
					keyInk = palette.warning
					pillBg, pillBorder = palette.warning, palette.warning
					pillBg.Alpha, pillBorder.Alpha = 0.13, 0.44
				default:
					keyInk, pillBg, pillBorder = surface.accent, surface.accentSoft, surface.accent
				}
			}
			keyStyle := gfx.TextStyle{Size: keySize, Weight: gfx.WeightMedium, Color: keyInk}
			keyW := canvas.TextWidthStyle(keyText, keyStyle)
			pillW := max(float32(26), keyW+16)
			pillH := min(float32(21), bounds.Height-7)
			pillRect := gfx.Rect{X: rightEdge - pillW, Y: bounds.Y + (bounds.Height-pillH)/2, Width: pillW, Height: pillH}
			canvas.RoundedBorder(pillRect, 5.5, 1, pillBorder, pillBg)
			if bevelCol.Alpha > 0 {
				canvas.ClipRounded(pillRect.Inset(gfx.All(1)), 4.5)
				canvas.Fill(gfx.Rect{X: pillRect.X + 1, Y: pillRect.Y + pillRect.Height - 2, Width: pillRect.Width - 2, Height: 1.5}, bevelCol)
				canvas.Unclip()
			}
			canvas.LabelCenter(keyText, pillRect, keyStyle)
			rightClusterLeftX = pillRect.X
		}

		// Independent proportional status pill ("内置" / "系统冲突") strictly outside the keycap
		if !isCapturingRow {
			badgeText := ""
			var badgeInk, badgeBg, badgeBorder gfx.Color
			if command.Fixed {
				badgeText = state.tr("Built-in", "内置")
				badgeInk = palette.muted
				badgeBg = surface.tile
				if selected {
					badgeBg = surface.card
				}
				badgeBorder = surface.border
				badgeBorder.Alpha = 0.75
			} else if !isPendingRow && !binding.Empty() {
				if _, ok := shortcuts.SystemConflictFor(runtime.GOOS, binding); ok {
					if compact {
						badgeText = state.tr("OS", "系统冲突")
					} else {
						badgeText = state.tr("OS Conflict", "系统冲突")
					}
					badgeInk = palette.warning
					badgeBg, badgeBorder = palette.warning, palette.warning
					badgeBg.Alpha, badgeBorder.Alpha = 0.12, 0.38
				}
			}
			if badgeText != "" {
				bSize := state.interfaceSize(9.5)
				if compact {
					bSize = state.interfaceSize(9)
				}
				bStyle := gfx.TextStyle{Size: bSize, Weight: gfx.WeightMedium, Color: badgeInk}
				bW := canvas.TextWidthStyle(badgeText, bStyle) + 12
				bH := min(float32(18), bounds.Height-9)
				bRect := gfx.Rect{X: rightClusterLeftX - 6 - bW, Y: bounds.Y + (bounds.Height-bH)/2, Width: bW, Height: bH}
				canvas.RoundedBorder(bRect, 4.5, 1, badgeBorder, badgeBg)
				canvas.LabelCenter(badgeText, bRect, bStyle)
				rightClusterLeftX = bRect.X
				hintLabel = badgeText + " · " + hintLabel
			}
		}

		// Left command display & optional category badge (auto-hidden when filtering a specific category)
		displayName := state.mapperCommandDisplay(command)
		nameStartX := bounds.X + 11
		availW := max(24, rightClusterLeftX-nameStartX-10)
		nameSize := state.interfaceSize(11.5)
		if compact {
			nameSize = state.interfaceSize(10.5)
		}
		nameWeight := gfx.WeightRegular
		if selected {
			nameWeight = gfx.WeightMedium
		}
		nameFullW := canvas.TextWidthWeight(displayName, nameSize, nameWeight)
		if mapper.category == "" && !compact {
			if catTag := state.shortcutCategoryLabel(command.ID); catTag != "" {
				catSize := state.interfaceSize(9.5)
				catStyle := gfx.TextStyle{Size: catSize, Weight: gfx.WeightMedium, Color: palette.muted}
				tagW := canvas.TextWidthStyle(catTag, catStyle) + 12
				if availW >= nameFullW+tagW+10 || availW >= 320 {
					tagH := min(float32(17), bounds.Height-10)
					tagRect := gfx.Rect{X: nameStartX, Y: bounds.Y + (bounds.Height-tagH)/2, Width: tagW, Height: tagH}
					tagBg := surface.tile
					if selected {
						tagBg = surface.card
					}
					canvas.Rounded(tagRect, 4, tagBg)
					canvas.LabelCenter(catTag, tagRect, catStyle)
					nameStartX += tagW + 7
					availW = max(24, availW-tagW-7)
				}
			}
		}
		canvas.Label(canvas.FitLine(displayName, nameSize, nameWeight, availW), gfx.Rect{X: nameStartX, Y: bounds.Y, Width: availW, Height: bounds.Height}, gfx.TextStyle{
			Color: palette.text, Size: nameSize, Weight: nameWeight,
		})

		canvas.HitWithOptions(rowID, bounds, command.Name, gfx.HitOptions{Role: gfx.RoleButton, Hint: hintLabel, Selected: selected})
		if canvas.Clicked(rowID) {
			if !selected {
				mapper.selected = command.ID
				mapper.message, mapper.conflictID = "", ""
				mapper.pending, mapper.capturing, mapper.failed = false, false, false
				mapper.warning = state.systemConflictWarning(binding)
			} else if !command.Fixed && !nativeEditShortcut(command.ID) {
				mapper.capturing, mapper.failed, mapper.pending, mapper.conflictID = !mapper.capturing, false, false, ""
				mapper.message, mapper.warning = "", ""
			}
		}
	}
	if len(mapper.rows) == 0 {
		state.interfaceLabel(canvas, state.tr("No matching commands", "没有匹配的命令"), gfx.Rect{X: listRect.X + 16, Y: listRect.Y + headH + 10, Width: listRect.Width - 32, Height: rowH}, palette.muted, 11.5)
	}
	canvas.Unclip()

	// Ultra-thin modern rounded scrollbar + non-overlapping subtle scroll-gutter hit targets for prev/next compatibility
	if maximum > 0 {
		trackTop := listRect.Y + headH + 5
		trackH := max(18, listRect.Height-headH-10)
		thumbW := float32(4.5)
		thumbX := listRect.X + listRect.Width - 8.5
		ratio := float32(mapper.visible) / float32(len(mapper.rows))
		thumbH := max(float32(22), min(trackH, trackH*ratio))
		thumbY := trackTop + (trackH-thumbH)*(float32(mapper.offset)/float32(maximum))
		thumbCol := palette.muted
		thumbCol.Alpha = 0.34
		if canvas.Hovered() == ids.prev || canvas.Hovered() == ids.next || canvas.Hovered() == ids.panel {
			thumbCol.Alpha = 0.54
		}
		canvas.Rounded(gfx.Rect{X: thumbX, Y: thumbY, Width: thumbW, Height: thumbH}, thumbW/2, thumbCol)

		gutterX := listRect.X + listRect.Width - 11
		halfH := trackH / 2
		prevRect := gfx.Rect{X: gutterX, Y: trackTop, Width: 10, Height: halfH}
		nextRect := gfx.Rect{X: gutterX, Y: trackTop + halfH, Width: 10, Height: halfH}
		canvas.HitWithOptions(ids.prev, prevRect, state.tr("Previous shortcuts", "上一页快捷键"), gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
		canvas.HitWithOptions(ids.next, nextRect, state.tr("Next shortcuts", "下一页快捷键"), gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
		if canvas.Clicked(ids.prev) {
			mapper.offset = min(max(0, mapper.offset-max(1, mapper.visible/2)), maximum)
		}
		if canvas.Clicked(ids.next) {
			mapper.offset = min(max(0, mapper.offset+max(1, mapper.visible/2)), maximum)
		}
	}

	// 5. Semantic Alert / Recording / Conflict Banner (shown only when active)
	if hasBanner {
		bannerRect := gfx.Rect{X: body.X, Y: bannerY, Width: body.Width, Height: bannerH}
		statusText, statusColor := mapper.message, surface.accent
		switch {
		case mapper.failed:
			statusColor = palette.danger
			fill, border := palette.danger, palette.danger
			fill.Alpha, border.Alpha = 0.10, 0.35
			canvas.RoundedBorder(bannerRect, 7, 1, border, fill)
		case mapper.capturing:
			if statusText == "" {
				statusText = state.tr("Press target key combo (Esc to cancel)", "请按下目标快捷键组合（按 Esc 取消）")
			}
			statusColor = surface.accent
			canvas.RoundedBorder(bannerRect, 7, 1, surface.accentBorder, surface.accentSoft)
		case mapper.warning != "":
			statusText, statusColor = mapper.warning, palette.warning
			fill, border := palette.warning, palette.warning
			fill.Alpha, border.Alpha = 0.12, 0.38
			canvas.RoundedBorder(bannerRect, 7, 1, border, fill)
		default:
			statusColor = surface.accent
			canvas.RoundedBorder(bannerRect, 7, 1, surface.accentBorder, surface.accentSoft)
		}

		canvas.Rounded(gfx.Rect{X: bannerRect.X + 10, Y: bannerRect.Y + (bannerH-6)/2, Width: 6, Height: 6}, 3, statusColor)
		textStartX := bannerRect.X + 22
		textW := max(40, bannerRect.X+bannerRect.Width-textStartX-10)
		if mapper.failed && mapper.conflictID != "" && mapper.pending {
			replaceLabel := state.tr("Override", "覆盖占用")
			repSize := state.interfaceSize(10.5)
			repW := max(54, canvas.TextWidthWeight(replaceLabel, repSize, gfx.WeightSemibold)+18)
			repH := bannerH - 6
			replaceRect := gfx.Rect{X: bannerRect.X + bannerRect.Width - repW - 4, Y: bannerRect.Y + 3, Width: repW, Height: repH}
			textW = max(40, replaceRect.X-textStartX-8)
			replaceBg := palette.danger
			if canvas.Hovered() == ids.replace || canvas.Focused() == ids.replace {
				replaceBg.Alpha = 0.88
			}
			canvas.Rounded(replaceRect, 5.5, replaceBg)
			if canvas.FocusVisible() == ids.replace {
				canvas.RoundedOutline(replaceRect, 5.5, 1.5, surface.accent)
			}
			canvas.LabelCenter(replaceLabel, replaceRect, gfx.TextStyle{Size: repSize, Color: gfx.RGBA(1, 1, 1, 1), Weight: gfx.WeightSemibold})
			canvas.HitWithOptions(ids.replace, replaceRect, replaceLabel, gfx.HitOptions{Role: gfx.RoleButton})
			if canvas.Clicked(ids.replace) {
				state.updateShortcutFor(mapper, ids.replace)
			}
		}
		bannerFontSize := state.interfaceSize(11)
		if compact {
			bannerFontSize = state.interfaceSize(10.5)
		}
		smallLabel(canvas, canvas.FitLine(statusText, bannerFontSize, gfx.WeightRegular, textW), gfx.Rect{X: textStartX, Y: bannerRect.Y, Width: textW, Height: bannerRect.Height}, statusColor, bannerFontSize)
	}

	// 6. Compact Natural-Width Footer Action Bar (Left: secondary item actions; Right: primary record/apply actions)
	locked := mapper.selected == "" || nativeEditShortcut(mapper.selected) || state.shortcuts.IsFixed(mapper.selected)
	clearLabel := state.tr("Clear", "清空")
	resetLabel := state.tr("Reset Item", "重置此项")
	captureLabel := state.tr("Record Keys", "录制按键")
	applyLabel := state.tr("Apply", "应用")
	if mapper.pending && !mapper.failed && mapper.warning != "" {
		applyLabel = state.tr("Apply Anyway", "仍要应用")
	}
	if compact {
		captureLabel, resetLabel = state.tr("Record", "录制"), state.tr("Reset", "重置")
		if mapper.pending && !mapper.failed && mapper.warning != "" {
			applyLabel = state.tr("Force", "强制")
		}
	}
	if mapper.capturing {
		captureLabel = state.tr("Listening...", "等待按键...")
	}

	btnGap := float32(6)
	padX := float32(12)
	if compact {
		padX = 9.5
	}
	clearW := state.mapperActionButtonWidth(canvas, clearLabel, 54, padX)
	resetW := state.mapperActionButtonWidth(canvas, resetLabel, 58, padX)
	captureW := state.mapperActionButtonWidth(canvas, captureLabel, 68, padX+2)
	applyW := state.mapperActionButtonWidth(canvas, applyLabel, 58, padX+2)

	// Left group: Clear + Reset Item
	clearRect := gfx.Rect{X: body.X, Y: btnY, Width: clearW, Height: actionH}
	resetRect := gfx.Rect{X: clearRect.X + clearW + btnGap, Y: btnY, Width: resetW, Height: actionH}
	if state.paintDialogButton(canvas, ids.clear, clearRect, clearLabel, false, locked) {
		state.stageShortcutFor(mapper, shortcuts.Chord{})
	}
	if state.paintDialogButton(canvas, ids.reset, resetRect, resetLabel, false, locked) {
		state.updateShortcutFor(mapper, ids.reset)
	}

	// Right group: Record Keys + Apply (+ Close in standalone modal)
	rightCursor := body.X + body.Width
	if !ids.embedded {
		closeLabel := state.tr("Close", "关闭")
		closeW := state.mapperActionButtonWidth(canvas, closeLabel, 58, padX)
		closeRect := gfx.Rect{X: rightCursor - closeW, Y: btnY, Width: closeW, Height: actionH}
		rightCursor = closeRect.X - btnGap
		if state.paintDialogButton(canvas, ids.closeBtn, closeRect, closeLabel, false, false) {
			state.closeShortcutMapper()
			canvas.RequestFocusOnce(state.commandEditorFocusID())
		}
	}
	applyReady := mapper.pending && !mapper.failed
	applyRect := gfx.Rect{X: rightCursor - applyW, Y: btnY, Width: applyW, Height: actionH}
	rightCursor = applyRect.X - btnGap
	capturePrimary := !locked && (!applyReady || mapper.capturing)
	captureRect := gfx.Rect{X: rightCursor - captureW, Y: btnY, Width: captureW, Height: actionH}

	if state.paintDialogButton(canvas, ids.capture, captureRect, captureLabel, capturePrimary, locked) {
		mapper.capturing, mapper.failed, mapper.pending, mapper.conflictID = true, false, false, ""
		mapper.message, mapper.warning = "", ""
		canvas.RequestFocusOnce(ids.capture)
	}
	if state.paintDialogButton(canvas, ids.apply, applyRect, applyLabel, applyReady, !applyReady) {
		state.updateShortcutFor(mapper, ids.apply)
	}

	// Optional non-truncating subtle hint in middle space when spacious & idle
	if !compact && !hasBanner {
		midLeft := resetRect.X + resetRect.Width + 10
		midW := captureRect.X - 10 - midLeft
		if midW >= 90 {
			hint := state.tr("Double-click row to record", "再次点击选中行可直接录制")
			if mapper.selected != "" && (nativeEditShortcut(mapper.selected) || state.shortcuts.IsFixed(mapper.selected)) {
				hint = state.tr("Built-in shortcut (read-only)", "内置系统快捷键不可修改")
			}
			hintSize := state.interfaceSize(10.5)
			if canvas.TextWidth(hint, hintSize)+4 <= midW {
				hintCol := palette.muted
				hintCol.Alpha = 0.8
				canvas.LabelCenter(hint, gfx.Rect{X: midLeft, Y: btnY, Width: midW, Height: actionH}, gfx.TextStyle{
					Size: hintSize, Color: hintCol, Weight: gfx.WeightRegular,
				})
			}
		}
	}
}
