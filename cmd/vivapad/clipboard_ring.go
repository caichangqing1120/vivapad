package main

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/macro"
)

const (
	clipboardRingCommand  = "Clipboard History..."
	maxClipboardRingItems = 15
	maxClipboardItemBytes = 64 << 10
)

var (
	clipboardRingPanelID       = tree.ID(page, "clipboard-ring-panel")
	clipboardRingHeaderCloseID = tree.ID(page, "clipboard-ring-header-close")
	clipboardRingCloseID       = tree.ID(page, "clipboard-ring-close")
	clipboardRingClearID       = tree.ID(page, "clipboard-ring-clear")
	clipboardRingPasteID       = tree.ID(page, "clipboard-ring-paste")
	clipboardRingFilterID      = tree.ID(page, "clipboard-ring-filter")
	clipboardRingListID        = tree.ID(page, "clipboard-ring-list")
	clipboardRingPreviewID     = tree.ID(page, "clipboard-ring-preview")
	clipboardRingRowScope      = tree.Sub(page, tree.Name("clipboard-ring-rows"))
	clipboardRingPinScope      = tree.Sub(page, tree.Name("clipboard-ring-pin"))
	clipboardRingDelScope      = tree.Sub(page, tree.Name("clipboard-ring-del"))
	preferencesLargeUndoID     = tree.ID(page, "preferences-large-group-undo")
)

type clipboardRingEntry struct {
	text     string
	preview  string
	lines    int
	bytes    int
	copiedAt time.Time
	pinned   bool
}

type clipboardRingUIState struct {
	open           bool
	filter         *text.Editor
	filtered       []int
	selected       int
	offset         int
	visible        int
	previewOffset  int
	previewVisible int
	previewLines   int
	focusPend      bool
}

func (state *model) ensureClipboardRingUI() *clipboardRingUIState {
	if state.clipboardRingUI == nil {
		state.clipboardRingUI = &clipboardRingUIState{
			filter:   text.NewEditor(""),
			selected: -1,
		}
	}
	return state.clipboardRingUI
}

func summarizeClipboardPreview(raw string) string {
	collapsed := strings.Join(strings.Fields(raw), " ")
	if collapsed == "" {
		collapsed = strings.NewReplacer("\r\n", "↵", "\n", "↵", "\t", "⇥").Replace(raw)
	}
	if utf8.RuneCountInString(collapsed) > 44 {
		var b strings.Builder
		n := 0
		for _, r := range collapsed {
			if n >= 43 {
				break
			}
			b.WriteRune(r)
			n++
		}
		return b.String() + "…"
	}
	return collapsed
}

func (state *model) normalizeClipboardRingOrder() {
	var pinned, unpinned []clipboardRingEntry
	for _, item := range state.clipboardRing {
		if item.pinned {
			pinned = append(pinned, item)
		} else {
			unpinned = append(unpinned, item)
		}
	}
	maxUnpinned := max(0, maxClipboardRingItems-len(pinned))
	if len(unpinned) > maxUnpinned {
		unpinned = unpinned[:maxUnpinned]
	}
	state.clipboardRing = append(pinned, unpinned...)
}

func (state *model) recordClipboardHistory(raw string) {
	if raw == "" {
		return
	}
	clipped := raw
	if len(clipped) > maxClipboardItemBytes {
		n := maxClipboardItemBytes
		for n > 0 && !utf8.RuneStart(clipped[n]) {
			n--
		}
		clipped = clipped[:n]
	}
	wasPinned := false
	rest := make([]clipboardRingEntry, 0, len(state.clipboardRing))
	for _, existing := range state.clipboardRing {
		if existing.text == clipped {
			wasPinned = wasPinned || existing.pinned
			continue
		}
		rest = append(rest, existing)
	}
	fresh := clipboardRingEntry{
		text:     clipped,
		preview:  summarizeClipboardPreview(clipped),
		lines:    strings.Count(strings.ReplaceAll(clipped, "\r\n", "\n"), "\n") + 1,
		bytes:    len(clipped),
		copiedAt: state.nowTime(),
		pinned:   wasPinned,
	}
	state.clipboardRing = append([]clipboardRingEntry{fresh}, rest...)
	state.normalizeClipboardRingOrder()
}

func (state *model) toggleClipboardRingPin(ringIdx int) {
	if ringIdx < 0 || ringIdx >= len(state.clipboardRing) {
		return
	}
	state.clipboardRing[ringIdx].pinned = !state.clipboardRing[ringIdx].pinned
	state.normalizeClipboardRingOrder()
	state.rebuildClipboardRingFilter()
	state.invalidator.Invalidate()
}

func (state *model) deleteClipboardRingEntry(ringIdx int) {
	if ringIdx < 0 || ringIdx >= len(state.clipboardRing) {
		return
	}
	state.clipboardRing = append(state.clipboardRing[:ringIdx], state.clipboardRing[ringIdx+1:]...)
	if state.clipboardRingUI != nil {
		state.clipboardRingUI.previewOffset = 0
	}
	state.rebuildClipboardRingFilter()
	state.invalidator.Invalidate()
}

func (state *model) captureDocSelectionToClipboardRing(doc *document.Document, pane int) {
	if doc == nil || doc.LargeFile() != nil || doc.Editor == nil {
		return
	}
	if ms := state.multiSelections[pane]; ms.active && ms.doc == doc && ms.value == doc.Editor.String() {
		var parts []string
		runes := []rune(doc.Editor.String())
		for _, r := range ms.ranges {
			lo, hi := min(r.Start, r.End), max(r.Start, r.End)
			if lo >= 0 && hi <= len(runes) && lo < hi {
				parts = append(parts, string(runes[lo:hi]))
			}
		}
		if len(parts) > 0 {
			state.recordClipboardHistory(strings.Join(parts, "\n"))
		}
		return
	}
	if rect := state.rectangles[pane]; rect.active && rect.doc == doc && rect.value == doc.Editor.String() {
		if val, err := doc.RectangleText(state.rectangleForPane(pane)); err == nil && val != "" {
			state.recordClipboardHistory(val)
		}
		return
	}
	sel := doc.Editor.Selection()
	if sel.Start != sel.End {
		val := doc.Editor.String()
		b0, b1 := doc.Editor.ByteOffset(min(sel.Start, sel.End)), doc.Editor.ByteOffset(max(sel.Start, sel.End))
		if b0 >= 0 && b1 <= len(val) && b0 < b1 {
			state.recordClipboardHistory(val[b0:b1])
		}
	}
}

func (state *model) rebuildClipboardRingFilter() {
	ui := state.ensureClipboardRingUI()
	q := strings.ToLower(strings.TrimSpace(ui.filter.String()))
	ui.filtered = ui.filtered[:0]
	for idx, item := range state.clipboardRing {
		if q == "" || strings.Contains(strings.ToLower(item.text), q) {
			ui.filtered = append(ui.filtered, idx)
		}
	}
	if len(ui.filtered) == 0 {
		ui.selected = -1
		ui.offset = 0
	} else if ui.selected < 0 || ui.selected >= len(ui.filtered) {
		ui.selected = 0
		ui.offset = 0
	}
}

func (state *model) openClipboardRingDialog() {
	state.closeAllMenus()
	if sysClip, err := app.ClipboardText(); err == nil && sysClip != "" {
		if len(state.clipboardRing) == 0 || state.clipboardRing[0].text != sysClip {
			state.recordClipboardHistory(sysClip)
		}
	}
	ui := state.ensureClipboardRingUI()
	ui.open = true
	ui.filter = text.NewEditor("")
	ui.selected = 0
	ui.offset = 0
	ui.visible = 8
	ui.focusPend = true
	state.rebuildClipboardRingFilter()
	state.invalidator.Invalidate()
}

func (state *model) closeClipboardRingDialog() {
	if state.clipboardRingUI != nil {
		state.clipboardRingUI.open = false
		state.clipboardRingUI.focusPend = false
	}
	state.requestEditorCommandFocus()
	state.invalidator.Invalidate()
}

func (state *model) clearClipboardRing() {
	var pinned []clipboardRingEntry
	unpinnedCount := 0
	for _, item := range state.clipboardRing {
		if item.pinned {
			pinned = append(pinned, item)
		} else {
			unpinnedCount++
		}
	}
	if unpinnedCount > 0 {
		state.clipboardRing = pinned
	} else {
		state.clipboardRing = nil
	}
	if state.clipboardRingUI != nil {
		state.clipboardRingUI.offset = 0
		state.clipboardRingUI.previewOffset = 0
		state.rebuildClipboardRingFilter()
	}
	state.invalidator.Invalidate()
}

func (state *model) pasteClipboardRingSelection(filteredIdx int) {
	ui := state.clipboardRingUI
	if ui == nil || filteredIdx < 0 || filteredIdx >= len(ui.filtered) {
		return
	}
	ringIdx := ui.filtered[filteredIdx]
	if ringIdx < 0 || ringIdx >= len(state.clipboardRing) {
		return
	}
	chosen := state.clipboardRing[ringIdx].text
	state.recordClipboardHistory(chosen)
	_ = app.SetClipboardText(chosen)
	ui.open = false
	ui.focusPend = false

	doc := state.space.Current()
	if doc != nil {
		if doc.LargeFile() != nil {
			if state.largeInputAllowed(doc) {
				state.insertLarge(doc, chosen, true)
			}
		} else if !state.isReadOnly(doc) && doc.Editor != nil {
			if state.multiSelections[state.activePane].active && state.multiSelections[state.activePane].doc == doc {
				state.pasteMultiSelection(state.activePane, chosen)
			} else {
				state.editWithBookmarkAnchor(doc, func() { doc.Editor.Paste(chosen) })
				state.recordMacro(doc, macro.Step{Kind: macro.TextStep, TextKind: app.TextPaste, Text: chosen})
			}
		} else if state.isReadOnly(doc) {
			state.notice = state.tr("Read-only document; copied item to clipboard", "只读文档；已将该项写回系统剪贴板")
		}
	}
	state.requestEditorCommandFocus()
	state.invalidator.Invalidate()
}

func (state *model) handleClipboardRingKey(event gfx.KeyEvent) gfx.EventResult {
	ui := state.clipboardRingUI
	if event.Release {
		switch event.Key {
		case gfx.KeyEscape, gfx.KeyEnter, gfx.KeyUp, gfx.KeyDown:
			return gfx.EventResult{Handled: true}
		}
		if event.Target == clipboardRingFilterID {
			return gfx.EventResult{}
		}
		return gfx.EventResult{Handled: true}
	}
	switch event.Key {
	case gfx.KeyEscape:
		state.closeClipboardRingDialog()
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}
	case gfx.KeyEnter:
		if ui.selected >= 0 && ui.selected < len(ui.filtered) {
			state.pasteClipboardRingSelection(ui.selected)
			return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}
		}
		return gfx.EventResult{Handled: true}
	case gfx.KeyUp, gfx.KeyDown:
		if len(ui.filtered) > 0 {
			step := 1
			if event.Key == gfx.KeyUp {
				step = -1
			}
			ui.selected = (ui.selected + step + len(ui.filtered)) % len(ui.filtered)
			ui.previewOffset = 0
			if ui.selected < ui.offset {
				ui.offset = ui.selected
			} else if ui.selected >= ui.offset+max(1, ui.visible) {
				ui.offset = ui.selected - max(1, ui.visible) + 1
			}
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	// Quick 1..9 paste when filter query is empty and user presses Alt/Option+1..9 (or 1..9 when list focused).
	if r, ok := normalizedAltRune(event); ok && r >= '1' && r <= '9' {
		if event.Target != clipboardRingFilterID || event.Modifiers&gfx.ModifierAlt != 0 {
			idx := int(r - '1')
			if idx < len(ui.filtered) {
				state.pasteClipboardRingSelection(idx)
				return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}
			}
		}
	}
	if event.Target == clipboardRingFilterID {
		return gfx.EventResult{}
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (state *model) paintClipboardRingDialog(canvas *gfx.Canvas, size gfx.Size) {
	ui := state.clipboardRingUI
	if ui == nil || !ui.open {
		return
	}
	if ui.focusPend {
		ui.focusPend = false
		canvas.RequestFocusOnce(clipboardRingFilterID)
	}
	state.rebuildClipboardRingFilter()

	palette := state.palette()
	surface := state.settingsColors()
	canvas.SetEscapeTarget(clipboardRingCloseID)
	canvas.PushFocusScope(clipboardRingPanelID)
	canvas.TrapFocus(clipboardRingPanelID)
	canvas.PushLayer(3)
	viewport := gfx.Rect{Width: size.Width, Height: size.Height}
	// Backdrop-free quick-paste popover: keep live editor fully legible behind the card.
	canvas.HitWithOptions(dialogBackdropID, viewport, state.tr("Clipboard History", "剪贴板历史"), gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
	canvas.PushLayer(4)
	cleanup := func() {
		canvas.PopLayer()
		canvas.PopLayer()
		canvas.PopFocusScope()
	}

	width := min(float32(620), max(290, size.Width-28))
	height := min(float32(420), max(250, size.Height-34))
	topMinY := state.customTitlebarTopClearance(canvas, 8)
	if topMinY > 0 && size.Height > 0 {
		height = min(height, max(140, size.Height-topMinY-12))
	}
	x, y := (size.Width-width)/2, (size.Height-height)/2
	if size.Width >= 760 && size.Height >= 520 {
		if cb, ok := state.codeEditor().CaretBounds(); ok && cb.Width >= 0 && cb.Height > 0 {
			x = min(max(16, cb.X), size.Width-width-16)
			if cb.Y+cb.Height+height+12 <= size.Height-28 {
				y = cb.Y + cb.Height + 8
			} else {
				y = max(max(44, topMinY), cb.Y-height-8)
			}
		}
	}
	if topMinY > 0 {
		y = max(topMinY, y)
	}
	shell := gfx.Rect{X: x, Y: y, Width: width, Height: height}
	canvas.Elevate(shell, 12, gfx.ShadowLG)
	canvas.RoundedBorder(shell, 12, 1, surface.accentBorder, surface.canvas)
	canvas.Block(shell)
	canvas.HitWithOptions(clipboardRingPanelID, shell, state.tr("Clipboard History", "剪贴板历史"), gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})
	if canvas.Clicked(dialogBackdropID) {
		state.closeClipboardRingDialog()
		cleanup()
		return
	}

	title := state.tr("Clipboard History Ring", "内存剪贴板历史环")
	subtitle := state.tr("Up to 15 recent copies kept strictly in memory (never written to disk).", "保留最近 15 条复制内容，仅驻留进程内存、绝不落盘。")
	state.settingsLabel(canvas, title, gfx.Rect{X: x + 20, Y: y + 12, Width: width - 70, Height: 22}, palette.text, 15, gfx.WeightSemibold)
	state.interfaceLabel(canvas, subtitle, gfx.Rect{X: x + 20, Y: y + 33, Width: width - 70, Height: 16}, palette.muted, 10.5)
	if state.paintDialogHeaderClose(canvas, clipboardRingHeaderCloseID, gfx.Rect{X: x + width - 42, Y: y + 13, Width: 26, Height: 26}, state.tr("Close", "关闭")) {
		state.closeClipboardRingDialog()
		cleanup()
		return
	}

	fieldTheme := state.uiTheme()
	fieldTheme.Metrics.ControlHeight, fieldTheme.Metrics.FontSizeM, fieldTheme.Metrics.RadiusControl = 28, 11.5, 6
	fieldTheme.Border, fieldTheme.Ring = surface.border, surface.accent
	fieldTheme.Background, fieldTheme.Foreground = palette.inputBackground, palette.text
	filterRect := gfx.Rect{X: x + 16, Y: y + 54, Width: width - 32, Height: 28}
	components.PaintInput(canvas, fieldTheme, filterRect, components.InputSnapshot{
		ID: clipboardRingFilterID, Label: state.tr("Filter clipboard items", "搜索剪贴板记录"),
		Placeholder:     state.tr("Filter copied snippets… (↑/↓ select, Enter paste)", "输入关键词筛选…（↑/↓ 选择，Enter 粘贴）"),
		Value:           ui.filter.String(),
		PlatformEditing: canvas.Focused() == clipboardRingFilterID,
	})

	bodyTop := y + 90
	bodyH := max(72, height-142)
	listW := min(float32(272), max(150, width*0.39))
	listBox := gfx.Rect{X: x + 16, Y: bodyTop, Width: listW, Height: bodyH}
	previewBox := gfx.Rect{X: listBox.X + listW + 12, Y: bodyTop, Width: max(80, width-32-listW-12), Height: bodyH}
	canvas.RoundedBorder(listBox, 9, 1, surface.border, surface.card)
	canvas.RoundedBorder(previewBox, 9, 1, surface.border, palette.editorBackground)
	canvas.HitWithOptions(clipboardRingListID, listBox, state.tr("Clipboard items", "剪贴板条目"), gfx.HitOptions{Role: gfx.RoleGroup})

	if len(ui.filtered) == 0 {
		empty := state.tr("No matching clipboard items", "没有匹配的剪贴板记录")
		if len(state.clipboardRing) == 0 {
			empty = state.tr("Clipboard ring is empty", "剪贴板历史为空")
		}
		state.interfaceLabel(canvas, empty, listBox.Inset(gfx.All(14)), palette.muted, 11.5)
		hint := state.tr("Copy or cut text in VivaPad, then press Cmd/Ctrl+Shift+V to pick and paste any recent snippet.", "复制或剪切任意文本后，按 Cmd/Ctrl+Shift+V 即可随时检索并粘贴历史片段。")
		state.interfaceLabel(canvas, hint, previewBox.Inset(gfx.All(16)), palette.muted, 11.5)
	} else {
		rowH := float32(42)
		ui.visible = max(1, int((listBox.Height-8)/rowH))
		ui.offset = min(ui.offset, max(0, len(ui.filtered)-ui.visible))
		canvas.Clip(listBox.Inset(gfx.All(4)))
		pinToggleIdx := -1
		delItemIdx := -1
		for i := 0; i < ui.visible && ui.offset+i < len(ui.filtered); i++ {
			fIdx := ui.offset + i
			ringIdx := ui.filtered[fIdx]
			entry := state.clipboardRing[ringIdx]
			id := clipboardRingRowScope.At(fIdx)
			pinID := clipboardRingPinScope.At(fIdx)
			delID := clipboardRingDelScope.At(fIdx)
			row := gfx.Rect{X: listBox.X + 4, Y: listBox.Y + 4 + float32(i)*rowH, Width: listBox.Width - 8, Height: rowH - 2}
			hoveredRow := canvas.Hovered() == id || canvas.Hovered() == pinID || canvas.Hovered() == delID
			if fIdx == ui.selected {
				canvas.Rounded(row, 6, surface.navActive)
			} else if hoveredRow {
				canvas.Rounded(row, 6, surface.navHover)
			}
			badgeW := float32(0)
			if fIdx < 9 {
				badge := gfx.Rect{X: row.X + 7, Y: row.Y + 6, Width: 18, Height: 16}
				canvas.RoundedBorder(badge, 4, 1, surface.border, surface.tile)
				canvas.LabelCenter(fmt.Sprintf("%d", fIdx+1), badge, gfx.TextStyle{Size: 9.5, Weight: gfx.WeightSemibold, Color: palette.accent})
				badgeW = 24
			}
			actionsW := float32(42)
			delRect := gfx.Rect{X: row.X + row.Width - 20, Y: row.Y + 5, Width: 17, Height: 17}
			pinRect := gfx.Rect{X: delRect.X - 20, Y: row.Y + 5, Width: 18, Height: 17}
			labelRect := gfx.Rect{X: row.X + 8 + badgeW, Y: row.Y + 4, Width: max(20, row.Width-14-badgeW-actionsW), Height: 17}
			state.settingsLabel(canvas, canvas.FitLine(entry.preview, 11.5, gfx.WeightMedium, labelRect.Width), labelRect, palette.text, 11.5, gfx.WeightMedium)
			meta := fmt.Sprintf("%dL · %d B · %s", entry.lines, entry.bytes, entry.copiedAt.Local().Format("15:04:05"))
			if state.chineseUI {
				meta = fmt.Sprintf("%d 行 · %d B · %s", entry.lines, entry.bytes, entry.copiedAt.Local().Format("15:04:05"))
			}
			if entry.pinned {
				meta = state.tr("Pinned · ", "已置顶 · ") + meta
			}
			metaRect := gfx.Rect{X: row.X + 8 + badgeW, Y: row.Y + 22, Width: max(20, row.Width-16-badgeW), Height: 14}
			state.interfaceLabel(canvas, meta, metaRect, palette.muted, 10)

			hitRowRect := gfx.Rect{X: row.X, Y: row.Y, Width: max(20, pinRect.X-row.X-2), Height: row.Height}
			canvas.HitWithOptions(id, hitRowRect, entry.preview, gfx.HitOptions{Role: gfx.RoleButton, Selected: fIdx == ui.selected})
			if canvas.Clicked(id) {
				if ui.selected == fIdx {
					state.pasteClipboardRingSelection(fIdx)
					canvas.Unclip()
					cleanup()
					return
				}
				ui.selected = fIdx
				ui.previewOffset = 0
			}
			pinColor := palette.muted
			if entry.pinned {
				pinColor = palette.pin
				canvas.Rounded(pinRect, 4, surface.accentSoft)
			} else if canvas.Hovered() == pinID {
				canvas.Rounded(pinRect, 4, palette.toolbarHover)
			}
			pinGlyph := "☆"
			pinHint := state.tr("Pin snippet", "置顶此条")
			if entry.pinned {
				pinGlyph = "★"
				pinHint = state.tr("Unpin snippet", "取消置顶")
			}
			canvas.LabelCenter(pinGlyph, pinRect, gfx.TextStyle{Size: 10.5, Color: pinColor})
			if hitButton(canvas, pinID, pinRect, pinHint) {
				pinToggleIdx = ringIdx
			}
			if canvas.Hovered() == delID {
				canvas.Rounded(delRect, 4, palette.toolbarHover)
			}
			canvas.LabelCenter("×", delRect, gfx.TextStyle{Size: 11, Color: palette.muted})
			if hitButton(canvas, delID, delRect, state.tr("Delete snippet", "删除此条")) {
				delItemIdx = ringIdx
			}
		}
		canvas.Unclip()
		if pinToggleIdx >= 0 {
			state.toggleClipboardRingPin(pinToggleIdx)
		} else if delItemIdx >= 0 {
			state.deleteClipboardRingEntry(delItemIdx)
		}

		if ui.selected >= 0 && ui.selected < len(ui.filtered) {
			entry := state.clipboardRing[ui.filtered[ui.selected]]
			headH := float32(25)
			canvas.Clip(previewBox.Inset(gfx.All(1)))
			canvas.Fill(gfx.Rect{X: previewBox.X + 1, Y: previewBox.Y + 1, Width: previewBox.Width - 2, Height: headH}, surface.tile)
			canvas.Fill(gfx.Rect{X: previewBox.X + 1, Y: previewBox.Y + headH, Width: previewBox.Width - 2, Height: 1}, surface.border)
			headMeta := fmt.Sprintf("#%d  ·  %d lines  ·  %d bytes", ui.selected+1, entry.lines, entry.bytes)
			if state.chineseUI {
				headMeta = fmt.Sprintf("#%d  ·  %d 行  ·  %d 字节", ui.selected+1, entry.lines, entry.bytes)
			}
			state.interfaceLabel(canvas, headMeta, gfx.Rect{X: previewBox.X + 10, Y: previewBox.Y + 3, Width: previewBox.Width - 20, Height: 20}, palette.muted, 10.5)
			canvas.Unclip()

			contentArea := gfx.Rect{X: previewBox.X + 2, Y: previewBox.Y + headH + 2, Width: previewBox.Width - 4, Height: max(20, previewBox.Height-headH-4)}
			canvas.HitWithOptions(clipboardRingPreviewID, contentArea, state.tr("Clipboard snippet preview", "剪贴板片段预览"), gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})
			canvas.Clip(contentArea)
			lineH := float32(18)
			ui.previewVisible = max(1, int((contentArea.Height-8)/lineH))
			maxCols := max(10, int((contentArea.Width-20)/7.3))
			mono := gfx.TextStyle{Size: 11.5, Color: palette.editorForeground, Mono: true, MonoFace: state.editorMonoFace()}
			rawLines := strings.Split(strings.ReplaceAll(entry.text, "\r\n", "\n"), "\n")
			wrapped := make([]string, 0, min(len(rawLines), 512))
			for _, raw := range rawLines {
				if len(wrapped) >= 1000 {
					break
				}
				expanded := strings.ReplaceAll(raw, "\t", "    ")
				if expanded == "" {
					wrapped = append(wrapped, "")
					continue
				}
				for expanded != "" && len(wrapped) < 1000 {
					cols, splitAt := 0, len(expanded)
					for idx, r := range expanded {
						w := 1
						if isWidePreviewRune(r) {
							w = 2
						}
						if cols+w > maxCols && idx > 0 {
							splitAt = idx
							break
						}
						cols += w
					}
					wrapped = append(wrapped, expanded[:splitAt])
					expanded = expanded[splitAt:]
				}
			}
			ui.previewLines = len(wrapped)
			ui.previewOffset = min(max(0, ui.previewOffset), max(0, len(wrapped)-ui.previewVisible))
			for li := 0; li < ui.previewVisible && ui.previewOffset+li < len(wrapped); li++ {
				ly := contentArea.Y + 4 + float32(li)*lineH
				canvas.Label(wrapped[ui.previewOffset+li], gfx.Rect{X: contentArea.X + 8, Y: ly, Width: contentArea.Width - 16, Height: lineH}, mono)
			}
			canvas.Unclip()
		}
	}

	footerY := y + height - 40
	clearLabel := state.tr("Clear Ring", "清空历史")
	closeLabel := state.tr("Close", "关闭")
	pasteLabel := state.tr("Paste", "粘贴")
	clearW := state.settingsButtonWidth(canvas, clearLabel)
	closeW := state.settingsButtonWidth(canvas, closeLabel)
	pasteW := state.settingsButtonWidth(canvas, pasteLabel)

	if len(state.clipboardRing) > 0 {
		clearRect := gfx.Rect{X: x + 16, Y: footerY, Width: clearW, Height: 28}
		if state.settingsButton(canvas, clipboardRingClearID, clearRect, clearLabel, false) {
			state.clearClipboardRing()
		}
	}
	closeRect := gfx.Rect{X: x + width - 16 - closeW, Y: footerY, Width: closeW, Height: 28}
	pasteRect := gfx.Rect{X: closeRect.X - 8 - pasteW, Y: footerY, Width: pasteW, Height: 28}
	if ui.selected >= 0 && ui.selected < len(ui.filtered) {
		if state.settingsButton(canvas, clipboardRingPasteID, pasteRect, pasteLabel, true) {
			state.pasteClipboardRingSelection(ui.selected)
			cleanup()
			return
		}
	}
	if state.settingsButton(canvas, clipboardRingCloseID, closeRect, closeLabel, false) {
		state.closeClipboardRingDialog()
		cleanup()
		return
	}

	cleanup()
}
