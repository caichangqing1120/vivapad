package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
)

const tabOverflowPickerCommand = "Switch Open Tab..."

var (
	tabPickerBtnID      = tree.ID(page, "tab-picker-btn")
	tabPickerDismissID  = tree.ID(page, "tab-picker-dismiss")
	tabPickerPanelID    = tree.ID(page, "tab-picker-panel")
	tabPickerInputID    = tree.ID(page, "tab-picker-input")
	tabPickerListID     = tree.ID(page, "tab-picker-list")
	tabPickerRowScope   = tree.Sub(page, tree.Name("tab-picker-rows"))
	tabPickerCloseScope = tree.Sub(page, tree.Name("tab-picker-close"))
)

type tabOverflowPickerState struct {
	open      bool
	query     *text.Editor
	lastQuery string
	selected  int
	offset    int
	visible   int
	focusNext bool
}

type tabPickerEntry struct {
	index   int
	doc     *document.Document
	label   string
	dirHint string
	pinned  bool
	active  bool
}

func (state *model) ensureTabPickerQuery() *text.Editor {
	if state.tabPicker.query == nil {
		state.tabPicker.query = text.NewEditor("")
	}
	return state.tabPicker.query
}

func (state *model) openTabOverflowPicker() {
	ed := state.ensureTabPickerQuery()
	if n := ed.RuneCount(); n > 0 {
		ed.ReplaceRange(text.Range{Start: 0, End: n}, "")
		ed.MoveTo(0, false)
	}
	state.tabPicker.open = true
	state.tabPicker.lastQuery = ""
	state.tabPicker.selected = max(0, state.space.Active)
	state.tabPicker.offset = 0
	state.tabPicker.focusNext = true
	state.invalidator.Invalidate()
}

func (state *model) closeTabOverflowPicker(focusEditor bool) {
	if !state.tabPicker.open {
		return
	}
	state.tabPicker.open = false
	state.tabPicker.focusNext = false
	if focusEditor {
		state.requestEditorCommandFocus()
	}
	state.invalidator.Invalidate()
}

func (state *model) filteredTabPickerEntries() []tabPickerEntry {
	q := ""
	if state.tabPicker.query != nil {
		q = strings.ToLower(strings.TrimSpace(state.tabPicker.query.String()))
	}
	if q != state.tabPicker.lastQuery {
		state.tabPicker.lastQuery = q
		state.tabPicker.selected = 0
		state.tabPicker.offset = 0
	}
	tabs := state.space.Documents
	type scoredEntry struct {
		entry tabPickerEntry
		score int
	}
	scored := make([]scoredEntry, 0, len(tabs))
	for i, doc := range tabs {
		if doc == nil {
			continue
		}
		label := state.tabDisplayName(doc, i)
		dirHint := ""
		if doc.Path != "" {
			dirHint = filepath.Base(filepath.Dir(doc.Path))
			if dirHint == "." || dirHint == string(filepath.Separator) {
				dirHint = doc.Path
			}
		}
		score := 0
		if q != "" {
			qRunes := []rune(q)
			s1 := paletteMatch(qRunes, label+" "+doc.Name)
			s2 := paletteMatch(qRunes, doc.Path)
			if s1 <= 0 && s2 <= 0 {
				continue
			}
			score = max(s1, s2)
		}
		scored = append(scored, scoredEntry{
			entry: tabPickerEntry{
				index:   i,
				doc:     doc,
				label:   label,
				dirHint: dirHint,
				pinned:  state.isPinned(doc),
				active:  i == state.space.Active,
			},
			score: score,
		})
	}
	if q != "" {
		slices.SortStableFunc(scored, func(a, b scoredEntry) int {
			return b.score - a.score
		})
	}
	out := make([]tabPickerEntry, len(scored))
	for i, s := range scored {
		out[i] = s.entry
	}
	return out
}

func (state *model) scrollTabOverflowPicker(event gfx.ScrollEvent) gfx.EventResult {
	entries := state.filteredTabPickerEntries()
	visible := max(1, state.tabPicker.visible)
	maxOff := max(0, len(entries)-visible)
	step := 1
	if event.StepY(30) < 0 {
		step = -1
	}
	state.tabPicker.offset = min(max(0, state.tabPicker.offset+step), maxOff)
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (state *model) handleTabOverflowPickerKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if !state.tabPicker.open {
		return gfx.EventResult{}, false
	}
	if event.Release {
		switch event.Key {
		case gfx.KeyEscape, gfx.KeyUp, gfx.KeyDown, gfx.KeyEnter:
			return gfx.EventResult{Handled: true}, true
		}
		if event.Target == tabPickerInputID {
			return gfx.EventResult{}, true
		}
		return gfx.EventResult{Handled: true}, true
	}
	entries := state.filteredTabPickerEntries()
	switch event.Key {
	case gfx.KeyEscape:
		state.closeTabOverflowPicker(true)
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}, true
	case gfx.KeyUp:
		if len(entries) > 0 {
			state.tabPicker.selected = (state.tabPicker.selected - 1 + len(entries)) % len(entries)
			if state.tabPicker.selected < state.tabPicker.offset {
				state.tabPicker.offset = state.tabPicker.selected
			} else if visible := max(1, state.tabPicker.visible); state.tabPicker.selected >= state.tabPicker.offset+visible {
				state.tabPicker.offset = max(0, state.tabPicker.selected-visible+1)
			}
		}
		return gfx.EventResult{Handled: true, Repaint: true}, true
	case gfx.KeyDown:
		if len(entries) > 0 {
			state.tabPicker.selected = (state.tabPicker.selected + 1) % len(entries)
			if state.tabPicker.selected < state.tabPicker.offset {
				state.tabPicker.offset = state.tabPicker.selected
			} else if visible := max(1, state.tabPicker.visible); state.tabPicker.selected >= state.tabPicker.offset+visible {
				state.tabPicker.offset = max(0, state.tabPicker.selected-visible+1)
			}
		}
		return gfx.EventResult{Handled: true, Repaint: true}, true
	case gfx.KeyDelete:
		if len(entries) > 0 && (event.Target != tabPickerInputID || event.Modifiers&gfx.ModifierAlt != 0 || state.ensureTabPickerQuery().String() == "") {
			idx := min(max(0, state.tabPicker.selected), len(entries)-1)
			chosen := entries[idx]
			if !chosen.pinned {
				state.closeTab(chosen.index)
				if len(state.space.Documents) <= 1 {
					state.closeTabOverflowPicker(true)
				}
			}
			return gfx.EventResult{Handled: true, Repaint: true}, true
		}
	case gfx.KeyEnter:
		if len(entries) > 0 {
			idx := min(max(0, state.tabPicker.selected), len(entries)-1)
			chosen := entries[idx]
			state.space.Select(chosen.index)
			state.showInActivePane(chosen.doc)
			state.closeTabOverflowPicker(true)
			return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}, true
		}
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if event.Target == tabPickerInputID {
		return gfx.EventResult{}, true
	}
	return gfx.EventResult{Handled: true}, true
}

func (state *model) paintTabOverflowPicker(canvas *gfx.Canvas, size gfx.Size) {
	if !state.tabPicker.open {
		return
	}
	palette := state.palette()
	surface := state.settingsColors()
	entries := state.filteredTabPickerEntries()
	if len(entries) == 0 {
		state.tabPicker.selected = 0
	} else {
		state.tabPicker.selected = min(max(0, state.tabPicker.selected), len(entries)-1)
	}

	topY := state.tabBarTopY() + state.tabStripHeight() + 4
	var trailing float32
	if state.tabsInTitlebar() {
		_, trailing = state.titlebarInsets(canvas)
	}
	panelW := min(float32(360), max(220, size.Width-24))
	rightAnchor := size.Width - trailing - 10
	if btnRect, ok := canvas.HitBounds(tabPickerBtnID); ok && btnRect.Width > 0 {
		rightAnchor = btnRect.X + btnRect.Width
	}
	panelX := max(12, min(rightAnchor-panelW, size.Width-panelW-10))
	const headerH = float32(44)
	const rowH = float32(30)
	maxListH := max(rowH, min(float32(330), size.Height-topY-statusHeight-headerH-20))
	visible := max(1, int(maxListH/rowH))
	state.tabPicker.visible = visible
	listRows := max(1, min(visible, len(entries)))
	if len(entries) == 0 {
		listRows = 1
	}
	panelH := headerH + float32(listRows)*rowH + 10
	panel := gfx.Rect{X: panelX, Y: topY, Width: panelW, Height: panelH}

	canvas.PushLayer(5)
	defer canvas.PopLayer()

	canvas.HitWithOptions(tabPickerDismissID, gfx.Rect{Width: size.Width, Height: size.Height}, state.tr("Close tab picker", "关闭标签选择器"), gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
	if canvas.Clicked(tabPickerDismissID) {
		state.closeTabOverflowPicker(true)
		return
	}

	canvas.Elevate(panel, 10, gfx.ShadowLG)
	canvas.RoundedBorder(panel, 10, 1, surface.border, palette.popup)
	canvas.HitWithOptions(tabPickerPanelID, panel, state.tr("Open tabs picker", "全部标签页选择器"), gfx.HitOptions{Role: gfx.RoleGroup})

	// Header filter input + count badge.
	ed := state.ensureTabPickerQuery()
	countText := fmt.Sprintf("%d/%d", len(entries), len(state.space.Documents))
	countW := max(34, canvas.TextWidthWeight(countText, 10, gfx.WeightMedium)+12)
	inputRect := gfx.Rect{X: panel.X + 10, Y: panel.Y + 9, Width: max(80, panel.Width-28-countW), Height: 26}
	theme := state.uiTheme()
	theme.Metrics.ControlHeight, theme.Metrics.FontSizeM, theme.Metrics.RadiusControl = 26, 11.5, 6
	theme.Border, theme.Ring = palette.border, palette.accent
	components.PaintInput(canvas, theme, inputRect, components.InputSnapshot{
		ID:              tabPickerInputID,
		Label:           state.tr("Filter open tabs", "筛选已打开标签页"),
		Placeholder:     state.tr("Filter open tabs...", "筛选已打开标签..."),
		Value:           ed.String(),
		PlatformEditing: canvas.Focused() == tabPickerInputID,
	})
	if state.tabPicker.focusNext {
		canvas.RequestFocus(tabPickerInputID)
		state.tabPicker.focusNext = false
	}

	countRect := gfx.Rect{X: panel.X + panel.Width - 10 - countW, Y: panel.Y + 13, Width: countW, Height: 18}
	canvas.RoundedBorder(countRect, 9, 1, surface.border, surface.segTrack)
	canvas.LabelCenter(countText, countRect, gfx.TextStyle{Size: 10, Weight: gfx.WeightMedium, Color: palette.muted})
	canvas.Fill(gfx.Rect{X: panel.X + 1, Y: panel.Y + headerH, Width: panel.Width - 2, Height: 1}, palette.border)

	listRect := gfx.Rect{X: panel.X + 6, Y: panel.Y + headerH + 4, Width: panel.Width - 12, Height: float32(listRows) * rowH}
	canvas.HitWithOptions(tabPickerListID, listRect, state.tr("Open tab list", "已打开标签列表"), gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})

	if len(entries) == 0 {
		canvas.LabelCenter(state.tr("No matching tabs", "无匹配标签页"), listRect, gfx.TextStyle{Size: 11.5, Color: palette.muted})
		return
	}

	maxOff := max(0, len(entries)-visible)
	state.tabPicker.offset = min(max(0, state.tabPicker.offset), maxOff)
	endIdx := min(len(entries), state.tabPicker.offset+visible)

	var selectIdx = -1
	var closeIdx = -1
	hovered := canvas.Hovered()

	canvas.Clip(listRect)
	for row := state.tabPicker.offset; row < endIdx; row++ {
		entry := entries[row]
		y := listRect.Y + float32(row-state.tabPicker.offset)*rowH
		rowRect := gfx.Rect{X: listRect.X, Y: y, Width: listRect.Width, Height: rowH - 2}
		rowID := tabPickerRowScope.At(entry.index)
		closeID := tabPickerCloseScope.At(entry.index)

		isSel := row == state.tabPicker.selected
		isRowHover := hovered == rowID || hovered == closeID
		if isSel {
			canvas.Rounded(rowRect, 6, palette.selectedRow)
			canvas.Rounded(gfx.Rect{X: rowRect.X + 2, Y: rowRect.Y + 5, Width: 2.5, Height: rowRect.Height - 10}, 1.25, palette.accent)
		} else if isRowHover {
			canvas.Rounded(rowRect, 6, palette.hover)
		}

		// Leading swatch or icon
		leadX := rowRect.X + 8
		if colorIdx := state.tabColors[entry.doc]; colorIdx >= 1 && colorIdx <= 5 {
			canvas.Rounded(gfx.Rect{X: leadX + 2, Y: rowRect.Y + 9, Width: 10, Height: 10}, 5, tabColorAccents[colorIdx-1])
		} else if entry.pinned {
			canvas.DrawIcon(pinIcon, gfx.Rect{X: leadX, Y: rowRect.Y + 7, Width: 14, Height: 14}, palette.pin)
		} else {
			canvas.DrawIcon(fileIcon, gfx.Rect{X: leadX, Y: rowRect.Y + 7, Width: 14, Height: 14}, palette.muted)
		}

		closeRect := gfx.Rect{X: rowRect.X + rowRect.Width - 24, Y: rowRect.Y + 5, Width: 18, Height: 18}
		soleBlank := state.space.IsSoleBlankUntitled() && !entry.pinned
		if hovered == closeID && !soleBlank {
			canvas.Rounded(closeRect, 4, palette.toolbarHover)
		}
		if entry.doc.Dirty() && hovered != closeID {
			canvas.Rounded(gfx.Rect{X: closeRect.X + 5.5, Y: closeRect.Y + 5.5, Width: 7, Height: 7}, 3.5, palette.accent)
		} else {
			closeInk := palette.muted
			if soleBlank {
				closeInk.Alpha = 0.35
			}
			canvas.DrawIcon(closeIcon, centeredIconBounds(closeRect, 12), closeInk)
		}

		textLeft := leadX + 20
		rightLimit := closeRect.X - 6
		hintW := float32(0)
		if entry.dirHint != "" {
			hintFit := canvas.FitLine(entry.dirHint, 10, gfx.WeightRegular, max(24, (rightLimit-textLeft)*0.36))
			if hintFit != "" {
				hintW = canvas.TextWidth(hintFit, 10) + 8
				hintRect := gfx.Rect{X: rightLimit - hintW + 4, Y: rowRect.Y, Width: hintW - 4, Height: rowRect.Height}
				smallLabel(canvas, hintFit, hintRect, palette.muted, 10)
			}
		}
		weight := gfx.WeightRegular
		if entry.active {
			weight = gfx.WeightSemibold
		}
		titleW := max(24, rightLimit-hintW-textLeft)
		titleFit := canvas.FitLine(entry.label, 11.5, weight, titleW)
		canvas.Label(titleFit, gfx.Rect{X: textLeft, Y: rowRect.Y + (rowRect.Height-15)/2, Width: titleW, Height: 16}, gfx.TextStyle{Size: 11.5, Weight: weight, Color: palette.text})

		canvas.HitWithOptions(rowID, gfx.Rect{X: rowRect.X, Y: rowRect.Y, Width: max(20, closeRect.X-rowRect.X), Height: rowRect.Height}, entry.label, gfx.HitOptions{Role: gfx.RoleButton, Selected: entry.active, SkipFocus: true})
		if canvas.Clicked(rowID) {
			selectIdx = entry.index
		}
		if hitButton(canvas, closeID, closeRect, state.tr("Close ", "关闭 ")+entry.label) {
			closeIdx = entry.index
		}
	}
	canvas.Unclip()

	if selectIdx >= 0 && selectIdx < len(state.space.Documents) {
		doc := state.space.Documents[selectIdx]
		state.space.Select(selectIdx)
		state.showInActivePane(doc)
		state.closeTabOverflowPicker(true)
		state.focusEditorOnTabClick(canvas)
		return
	}
	if closeIdx >= 0 && closeIdx < len(state.space.Documents) {
		state.closeTab(closeIdx)
		if len(state.space.Documents) <= 1 && state.space.IsSoleBlankUntitled() {
			state.closeTabOverflowPicker(true)
		} else {
			remaining := len(state.filteredTabPickerEntries())
			if remaining > 0 {
				state.tabPicker.selected = min(state.tabPicker.selected, remaining-1)
			}
		}
	}
}

func (state *model) tabPickerContainsTarget(id gfx.ID) bool {
	return id == tabPickerInputID || id == tabPickerPanelID || id == tabPickerListID ||
		id.Scope() == tabPickerRowScope || id.Scope() == tabPickerCloseScope ||
		slices.Contains([]gfx.ID{tabPickerBtnID}, id)
}
