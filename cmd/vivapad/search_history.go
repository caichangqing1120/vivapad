package main

import (
	"fmt"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/shortcuts"
)

type searchPopoverKind uint8

const (
	searchPopoverNone searchPopoverKind = iota
	searchPopoverFindHistory
	searchPopoverReplaceHistory
	searchPopoverRegexPresets
)

type searchAssistState struct {
	findHistory           []string
	replaceHistory        []string
	popover               searchPopoverKind
	anchor                gfx.Rect
	historyIndex          int
	popoverOffset         int
	popoverVisible        int
	replaceConfirmOffset  int
	replaceConfirmVisible int
}

type regexPresetItem struct {
	english string
	chinese string
	pattern string
}

var regexQuickPresets = [...]regexPresetItem{
	{"IPv4 Address", "IPv4 地址", `\b(?:\d{1,3}\.){3}\d{1,3}\b`},
	{"UUID", "UUID 标识符", `[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`},
	{"ISO Timestamp", "ISO 时间戳", `\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:?\d{2})?`},
	{"URL", "网址 URL", `https?://[^\s"'<>]+`},
	{"Email Address", "邮箱地址", `[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`},
	{"Blank Lines", "空白行", `^\s*$\n?`},
	{"JSON Key-Value", "JSON 键值对", `"([^"]+)"\s*:\s*("[^"]*"|\d+|true|false|null)`},
}

var (
	findHistoryBtnID       = tree.ID(page, "find-history-btn")
	replaceHistoryBtnID    = tree.ID(page, "replace-history-btn")
	regexPresetBtnID       = tree.ID(page, "regex-preset-btn")
	searchPopoverDismissID = tree.ID(page, "search-popover-dismiss")
	searchPopoverPanelID   = tree.ID(page, "search-popover-panel")
	searchPopoverScope     = tree.Sub(page, tree.Name("search-popover-items"))
	resultsExportID        = tree.ID(page, "results-export-tab")
)

func recordMRUHistory(entries []string, value string) ([]string, bool) {
	if value == "" || len(value) > 512 {
		return entries, false
	}
	if len(entries) > 0 && entries[0] == value {
		return entries, false
	}
	out := make([]string, 0, min(20, len(entries)+1))
	out = append(out, value)
	for _, existing := range entries {
		if existing == value || len(out) >= 20 {
			continue
		}
		out = append(out, existing)
	}
	return out, true
}

func (state *model) recordFindHistory(query string) {
	updated, changed := recordMRUHistory(state.searchAssist.findHistory, query)
	if !changed {
		return
	}
	state.searchAssist.findHistory = updated
	state.searchAssist.historyIndex = -1
	if state.preferencesPath != "" {
		_ = state.savePreferences()
	}
}

func (state *model) recordReplaceHistory(replacement string) {
	updated, changed := recordMRUHistory(state.searchAssist.replaceHistory, replacement)
	if !changed {
		return
	}
	state.searchAssist.replaceHistory = updated
	if state.preferencesPath != "" {
		_ = state.savePreferences()
	}
}

func setSearchFieldText(editor *text.Editor, value string) {
	if editor == nil {
		return
	}
	end := editor.RuneCount()
	if end > 0 {
		editor.SetSelection(text.Range{Start: 0, End: end})
	}
	editor.Insert(value)
}

func (state *model) handleSearchHistoryKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if state.searchAssist.popover != searchPopoverNone && event.Key == gfx.KeyEscape {
		if event.Release {
			return gfx.EventResult{Handled: true}, true
		}
		state.searchAssist.popover = searchPopoverNone
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if !state.searchOpen || event.Release || event.Modifiers != gfx.ModifierAlt {
		return gfx.EventResult{}, false
	}
	if event.Key != gfx.KeyUp && event.Key != gfx.KeyDown {
		return gfx.EventResult{}, false
	}
	var list []string
	var target *text.Editor
	switch event.Target {
	case queryID:
		list = state.searchAssist.findHistory
		target = state.query
	case replacementID:
		list = state.searchAssist.replaceHistory
		target = state.replacement
	default:
		return gfx.EventResult{}, false
	}
	if len(list) == 0 || target == nil {
		return gfx.EventResult{Handled: true}, true
	}
	idx := state.searchAssist.historyIndex
	if event.Key == gfx.KeyDown {
		idx++
	} else {
		if idx < 0 {
			idx = 0
		} else {
			idx--
		}
	}
	if idx < 0 {
		idx = len(list) - 1
	} else if idx >= len(list) {
		idx = 0
	}
	state.searchAssist.historyIndex = idx
	setSearchFieldText(target, list[idx])
	if target == state.query {
		state.livePreviewFindMatch()
	}
	return gfx.EventResult{Handled: true, Repaint: true}, true
}

func (state *model) paintSearchHistoryButton(canvas *gfx.Canvas, id gfx.ID, kind searchPopoverKind, bounds gfx.Rect, label string) {
	surface := state.settingsColors()
	palette := state.palette()
	bg, borderColor := surface.btnBg, surface.btnBorder
	if state.searchAssist.popover == kind || canvas.Hovered() == id {
		bg = surface.btnHoverBg
		borderColor = surface.accentBorder
	}
	canvas.RoundedBorder(bounds, 6, 1, borderColor, bg)
	canvas.DrawIcon(downIcon, bounds.Inset(gfx.Insets{Top: 6, Right: 4, Bottom: 6, Left: 4}), palette.muted)
	if hitButton(canvas, id, bounds, label) {
		if state.searchAssist.popover == kind {
			state.searchAssist.popover = searchPopoverNone
		} else {
			state.searchAssist.popover = kind
			state.searchAssist.anchor = bounds
			state.searchAssist.popoverOffset = 0
		}
	}
}

func (state *model) paintRegexPresetButton(canvas *gfx.Canvas, width, y float32) float32 {
	if !state.searchOptions.Regex {
		if state.searchAssist.popover == searchPopoverRegexPresets {
			state.searchAssist.popover = searchPopoverNone
		}
		return 0
	}
	surface := state.settingsColors()
	palette := state.palette()
	label := state.tr("Presets", "正则模板")
	btnW := max(68, canvas.TextWidthWeight(label, 11, gfx.WeightMedium)+22)
	btnRect := gfx.Rect{X: max(12, width-btnW-16), Y: y + 87, Width: btnW, Height: 21}
	bg, border, ink := surface.btnBg, surface.btnBorder, palette.text
	if state.searchAssist.popover == searchPopoverRegexPresets || canvas.Hovered() == regexPresetBtnID {
		bg, border, ink = surface.accentSoft, surface.accentBorder, surface.accent
	}
	canvas.RoundedBorder(btnRect, 6, 1, border, bg)
	canvas.LabelCenter(label, btnRect, gfx.TextStyle{Size: 11, Weight: gfx.WeightMedium, Color: ink})
	if hitButton(canvas, regexPresetBtnID, btnRect, state.tr("Regex Quick Presets", "常用正则模板")) {
		if state.searchAssist.popover == searchPopoverRegexPresets {
			state.searchAssist.popover = searchPopoverNone
		} else {
			state.searchAssist.popover = searchPopoverRegexPresets
			state.searchAssist.anchor = btnRect
			state.searchAssist.popoverOffset = 0
		}
	}
	return btnW + 14
}

func (state *model) paintSearchAssistOverlay(canvas *gfx.Canvas, size gfx.Size) {
	if !state.searchOpen || state.searchAssist.popover == searchPopoverNone || state.commandPalette != nil || state.preferencesOpen {
		state.searchAssist.popover = searchPopoverNone
		return
	}
	palette := state.palette()
	surface := state.settingsColors()
	anchor := state.searchAssist.anchor
	isPresets := state.searchAssist.popover == searchPopoverRegexPresets

	var history []string
	var title string
	if state.searchAssist.popover == searchPopoverFindHistory {
		history = state.searchAssist.findHistory
		title = state.tr("Recent Finds (Alt+Up/Down)", "最近查找（Alt+↑/↓）")
	} else if state.searchAssist.popover == searchPopoverReplaceHistory {
		history = state.searchAssist.replaceHistory
		title = state.tr("Recent Replacements (Alt+Up/Down)", "最近替换（Alt+↑/↓）")
	} else {
		title = state.tr("Regex Quick Presets", "高频正则模板")
	}

	itemCount := len(history)
	if isPresets {
		itemCount = len(regexQuickPresets)
	}
	const rowH = float32(28)
	bodyH := float32(max(1, itemCount)) * rowH
	panelW := min(float32(360), size.Width-24)
	if isPresets {
		panelW = min(float32(548), size.Width-24)
	}
	panelH := 42 + min(bodyH, float32(236))
	x := min(max(12, anchor.X-panelW+anchor.Width), size.Width-panelW-14)
	if !isPresets {
		x = min(max(12, anchor.X-240), size.Width-panelW-12)
	}
	y := anchor.Y + anchor.Height + 4
	if y+panelH > size.Height-statusHeight-8 {
		y = max(menuHeight+4, anchor.Y-panelH-6)
	}

	canvas.PushLayer(3)
	canvas.SetEscapeTarget(searchPopoverDismissID)
	canvas.HitWithOptions(searchPopoverDismissID, gfx.Rect{Width: size.Width, Height: size.Height}, state.tr("Close search menu", "关闭查找浮层"), gfx.HitOptions{Role: gfx.RoleButton})
	if canvas.Clicked(searchPopoverDismissID) {
		state.searchAssist.popover = searchPopoverNone
		canvas.PopLayer()
		return
	}

	panel := gfx.Rect{X: x, Y: y, Width: panelW, Height: panelH}
	canvas.Elevate(panel, 10, gfx.ShadowSM)
	canvas.RoundedBorder(panel, 10, 1, surface.border, surface.card)
	canvas.HitWithOptions(searchPopoverPanelID, panel, title, gfx.HitOptions{Role: gfx.RoleMenu})
	canvas.Label(title, gfx.Rect{X: panel.X + 12, Y: panel.Y + 4, Width: panel.Width - 24, Height: 24}, gfx.TextStyle{Size: 10.5, Weight: gfx.WeightSemibold, Color: palette.muted})
	canvas.Fill(gfx.Rect{X: panel.X + 10, Y: panel.Y + 29, Width: panel.Width - 20, Height: 1}, surface.divider)

	contentTop := panel.Y + 33
	if !isPresets && len(history) == 0 {
		canvas.LabelCenter(state.tr("No history yet", "暂无历史记录"), gfx.Rect{X: panel.X + 10, Y: contentTop, Width: panel.Width - 20, Height: rowH}, gfx.TextStyle{Size: 11.5, Color: palette.muted})
		canvas.PopLayer()
		return
	}

	maxRows := max(1, min(itemCount, int((panelH-40)/rowH)))
	state.searchAssist.popoverVisible = maxRows
	maxOffset := max(0, itemCount-maxRows)
	state.searchAssist.popoverOffset = min(max(0, state.searchAssist.popoverOffset), maxOffset)
	offset := state.searchAssist.popoverOffset
	if !isPresets && itemCount > maxRows {
		rangeText := fmt.Sprintf("%d–%d / %d", offset+1, min(itemCount, offset+maxRows), itemCount)
		rangeW := canvas.TextWidth(rangeText, 10) + 6
		canvas.Label(rangeText, gfx.Rect{X: panel.X + panel.Width - rangeW - 10, Y: panel.Y + 4, Width: rangeW, Height: 24}, gfx.TextStyle{Size: 10, Color: palette.muted})
	}
	for rowIdx := range maxRows {
		index := offset + rowIdx
		if index >= itemCount {
			break
		}
		row := gfx.Rect{X: panel.X + 6, Y: contentTop + float32(rowIdx)*rowH, Width: panel.Width - 12, Height: rowH}
		id := searchPopoverScope.At(index)
		if canvas.Hovered() == id {
			canvas.Rounded(row, 6, surface.navHover)
		}
		if isPresets {
			preset := regexQuickPresets[index]
			label := state.tr(preset.english, preset.chinese)
			labelW := float32(114)
			patX := row.X + labelW + 14
			patW := max(60, row.X+row.Width-patX-12)
			maxRunes := max(12, int((patW-14)/7.1))
			patDisplay := preset.pattern
			if runes := []rune(patDisplay); len(runes) > maxRunes {
				patDisplay = string(runes[:maxRunes-1]) + "…"
			}
			canvas.Label(canvas.FitLine(label, 11.5, gfx.WeightMedium, labelW), gfx.Rect{X: row.X + 8, Y: row.Y, Width: labelW, Height: rowH}, gfx.TextStyle{Size: 11.5, Weight: gfx.WeightMedium, Color: palette.text})
			canvas.Label(patDisplay, gfx.Rect{X: patX, Y: row.Y, Width: patW, Height: rowH}, gfx.TextStyle{Size: 11, Mono: true, Color: surface.accent})
			if hitButton(canvas, id, row, label) {
				state.searchOptions.Regex = true
				setSearchFieldText(state.query, preset.pattern)
				state.clearLargeSearchHit(state.space.Current())
				state.livePreviewFindMatch()
				state.searchAssist.popover = searchPopoverNone
				canvas.RequestFocusOnce(queryID)
			}
			continue
		}
		entry := history[index]
		display := strings.ReplaceAll(strings.ReplaceAll(entry, "\n", `\n`), "\t", `\t`)
		canvas.Label(canvas.FitLine(display, 11.5, gfx.WeightRegular, row.Width-16), gfx.Rect{X: row.X + 8, Y: row.Y, Width: row.Width - 16, Height: rowH}, gfx.TextStyle{Size: 11.5, Mono: true, Color: palette.text})
		if hitButton(canvas, id, row, display) {
			if state.searchAssist.popover == searchPopoverFindHistory {
				setSearchFieldText(state.query, entry)
				state.clearLargeSearchHit(state.space.Current())
				state.livePreviewFindMatch()
				canvas.RequestFocusOnce(queryID)
			} else {
				setSearchFieldText(state.replacement, entry)
				canvas.RequestFocusOnce(replacementID)
			}
			state.searchAssist.popover = searchPopoverNone
		}
	}
	canvas.PopLayer()
}

func (state *model) paintResultsExportButton(canvas *gfx.Canvas, width, y float32) float32 {
	if len(state.fileResults.Matches) == 0 {
		return 0
	}
	surface := state.settingsColors()
	palette := state.palette()
	label := state.tr("Export to Tab", "导出到新标签")
	if state.openResults != nil && state.openResults.total > openPageSize {
		label = state.tr("Export Page", "导出本页")
	}
	btnW := max(76, canvas.TextWidthWeight(label, 11, gfx.WeightMedium)+18)
	btnRect := gfx.Rect{X: max(10, width-34-btnW), Y: y + 4, Width: btnW, Height: 21}
	bg := surface.btnBg
	if canvas.Hovered() == resultsExportID {
		bg = surface.btnHoverBg
	}
	canvas.RoundedBorder(btnRect, 5, 1, surface.btnBorder, bg)
	canvas.LabelCenter(label, btnRect, gfx.TextStyle{Size: 11, Weight: gfx.WeightMedium, Color: palette.text})
	if hitButton(canvas, resultsExportID, btnRect, label) {
		state.exportFileResultsToTab()
	}
	return btnW + 8
}

func (state *model) exportFileResultsToTab() {
	indices := state.resultFilteredIndices()
	if len(indices) == 0 {
		return
	}
	var out strings.Builder
	query := state.resultQuery
	if query == "" {
		query = state.query.String()
	}
	out.WriteString(fmt.Sprintf("# %s: %s (%d)\n\n", state.tr("Find Results", "查找结果"), query, len(indices)))
	for _, index := range indices {
		match := state.fileResults.Matches[index]
		name := state.resultMatchDisplayName(index, match)
		out.WriteString(fmt.Sprintf("%s:%d:%d\t%s\n", name, match.Line, match.Column, match.Preview))
	}
	doc := state.space.NewDocument()
	doc.Name = state.tr("Find Results", "查找结果") + ".txt"
	doc.Editor.Insert(out.String())
	doc.Editor.ClearHistory()
	state.showInActivePane(doc)
	doc.GoToLine(1)
	state.notice = fmt.Sprintf(state.tr("Exported %d matches", "已导出 %d 条匹配结果"), len(indices))
	_ = shortcuts.QuickSwitcher
}
