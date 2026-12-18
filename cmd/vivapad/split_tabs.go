package main

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/vivaui/viva/gfx"
	"vivapad/internal/document"
)

func isDefaultUntitledName(name string) bool {
	if !strings.HasPrefix(name, "new ") {
		return false
	}
	suffix := strings.TrimPrefix(name, "new ")
	if suffix == "" {
		return false
	}
	for i := 0; i < len(suffix); i++ {
		if suffix[i] < '0' || suffix[i] > '9' {
			return false
		}
	}
	return true
}

func (state *model) localizedUntitledName(doc *document.Document) string {
	if doc == nil {
		return ""
	}
	if doc.Path == "" && isDefaultUntitledName(doc.Name) {
		num := strings.TrimPrefix(doc.Name, "new ")
		if derived := state.cachedDerivedScratchTitle(doc); derived != "" {
			return "#" + num + " · " + derived
		}
		if state.chineseUI {
			return "未命名 " + num
		}
	}
	return doc.Name
}

func (state *model) tabDisplayName(doc *document.Document, index int) string {
	name := state.localizedUntitledName(doc)
	if doc.Path != "" {
		duplicate := false
		for _, other := range state.space.Documents {
			if other != doc && other.Name == doc.Name {
				duplicate = true
				break
			}
		}
		if duplicate {
			parent := filepath.Base(filepath.Dir(doc.Path))
			if parent != "" && parent != "." && parent != string(filepath.Separator) {
				name += " · " + parent
			}
		}
	}
	return state.numberedTabName(name, index)
}

func (state *model) reorderDraggedTab(doc *document.Document, pane, targetLocal int) {
	if doc == nil {
		return
	}
	tabs := state.space.Documents
	if state.splitEnabled && pane >= 0 {
		tabs = state.paneTabs(pane)
		if state.paneOwner[doc] != pane {
			return
		}
	}
	fromLocal := slices.Index(tabs, doc)
	if fromLocal < 0 {
		return
	}
	firstUnpinned := len(tabs)
	for index, candidate := range tabs {
		if !state.isPinned(candidate) {
			firstUnpinned = index
			break
		}
	}
	start, end := firstUnpinned, len(tabs)-1
	if state.isPinned(doc) {
		start, end = 0, firstUnpinned-1
	}
	if start > end {
		return
	}
	target := min(max(targetLocal, start), end)
	if target == fromLocal {
		return
	}
	peer := tabs[target]
	fromGlobal := state.documentIndex(doc)
	if fromGlobal < 0 {
		return
	}
	state.space.Documents = append(state.space.Documents[:fromGlobal], state.space.Documents[fromGlobal+1:]...)
	insertAt := state.documentIndex(peer)
	if target > fromLocal {
		insertAt++
	}
	state.space.Documents = append(state.space.Documents, nil)
	copy(state.space.Documents[insertAt+1:], state.space.Documents[insertAt:])
	state.space.Documents[insertAt] = doc
	state.space.Select(insertAt)
	if pane >= 0 {
		state.paneDocs[pane] = doc
		state.paneTabAnchor[pane] = nil
	} else {
		state.paneDocs[state.activePane] = doc
		state.paneTabAnchor[state.activePane] = nil
	}
	state.tabActive = -1
	state.paneTabScratch = [2][]*document.Document{}
}

func (state *model) tabByHitTarget(target gfx.ID) (*document.Document, int, bool) {
	scope := target.Scope()
	pane := -1
	switch scope {
	case tabScope, tabPinScope, tabCloseScope:
		pane = -2
	case leftTabScope, leftPinScope, leftCloseScope:
		pane = 0
	case rightTabScope, rightPinScope, rightCloseScope:
		pane = 1
	default:
		return nil, -1, false
	}
	for doc, idx := range state.tabHitIndices {
		if scope.At(idx) == target {
			return doc, pane, true
		}
	}
	return nil, -1, false
}

func (state *model) tabHitIndex(doc *document.Document) int {
	if index, ok := state.tabHitIndices[doc]; ok {
		return index
	}
	if state.tabHitIndices == nil {
		state.tabHitIndices = make(map[*document.Document]int)
	}
	// Reordering must not transfer a pointer press to a different document.
	index := state.tabNextHitIndex
	state.tabNextHitIndex = (index + 1) & ((1 << 31) - 1)
	state.tabHitIndices[doc] = index
	return index
}

func (state *model) paintSplitTabs(canvas *gfx.Canvas, width, origin float32) {
	palette := state.palette()
	totalWidth := origin + width
	inTitlebar := state.tabsInTitlebar()
	var leading, trailing float32
	if inTitlebar {
		leading, trailing = state.titlebarInsets(canvas)
	}
	y := state.tabBarTopY()
	stripH := state.tabStripHeight()
	if origin > 0 {
		stub := gfx.Rect{X: 0, Y: y, Width: origin, Height: stripH}
		canvas.Fill(stub, palette.tabs)
		canvas.Fill(gfx.Rect{X: 0, Y: y + stripH - 1, Width: origin, Height: 1}, palette.chromeLine)
		canvas.Fill(gfx.Rect{X: origin - 1, Y: y, Width: 1, Height: stripH}, palette.border)
		if inTitlebar && state.customTitlebar {
			canvas.MoveRegion(stub)
		}
	}
	startX := origin
	rightEdge := max(leading, totalWidth-trailing)
	leadReserve := leading
	if state.winSchemeATitleTabs() && leading+46 <= rightEdge {
		leadReserve = leading + 46
	}
	if leadReserve > startX {
		leadPad := gfx.Rect{X: startX, Y: y, Width: leadReserve - startX, Height: stripH}
		canvas.Fill(leadPad, palette.tabs)
		canvas.Fill(gfx.Rect{X: leadPad.X, Y: y + stripH - 1, Width: leadPad.Width, Height: 1}, palette.chromeLine)
		if inTitlebar && state.customTitlebar {
			canvas.MoveRegion(leadPad)
		}
		startX = leadReserve
	}
	rightEdge = max(startX, totalWidth-trailing)
	if trailing > 0 {
		trailPad := gfx.Rect{X: rightEdge, Y: y, Width: totalWidth - rightEdge, Height: stripH}
		canvas.Fill(trailPad, palette.tabs)
		canvas.Fill(gfx.Rect{X: trailPad.X, Y: y + stripH - 1, Width: trailPad.Width, Height: 1}, palette.chromeLine)
	}
	if state.winSchemeATitleTabs() {
		state.paintWinAppMenuButton(canvas, leading, max(leading, totalWidth-trailing), y, stripH, totalWidth)
	}
	spanWidth := max(0, rightEdge-startX)
	if state.splitHorizontal {
		fullW := spanWidth
		if state.fullscreen {
			fullW -= 30
		}
		state.paintPaneTabs(canvas, 0, gfx.Rect{X: startX, Y: y, Width: max(60, fullW), Height: stripH})
		return
	}
	position := state.splitPosition(spanWidth)
	state.paintPaneTabs(canvas, 0, gfx.Rect{X: startX, Y: y, Width: position, Height: stripH})
	divider := gfx.Rect{X: startX + position, Y: y, Width: 8, Height: stripH}
	canvas.Fill(divider, palette.tabs)
	canvas.Fill(gfx.Rect{X: divider.X + 3, Y: y, Width: 1, Height: stripH}, palette.chromeLine)
	if inTitlebar && state.customTitlebar {
		canvas.MoveRegion(divider)
	}
	rightWidth := spanWidth - position - 8
	if state.fullscreen {
		rightWidth -= 30
	}
	state.paintPaneTabs(canvas, 1, gfx.Rect{X: startX + position + 8, Y: y, Width: rightWidth, Height: stripH})
}

var (
	leftTabNewID     = tree.ID(page, "left-tab-new")
	rightTabNewID    = tree.ID(page, "right-tab-new")
	leftTabPickerID  = tree.ID(page, "left-tab-picker")
	rightTabPickerID = tree.ID(page, "right-tab-picker")
)

func (state *model) tabTooltipText(doc *document.Document) string {
	if doc == nil {
		return ""
	}
	tip := doc.Path
	if tip == "" {
		tip = state.localizedUntitledName(doc)
	}
	var tags []string
	if state.isReadOnlyForPaint(doc) {
		tags = append(tags, state.tr("Read-Only", "只读"))
	}
	if doc.LargeFile() != nil {
		tags = append(tags, state.tr("Large File", "大文件"))
	}
	if state.monitors[doc] != nil {
		tags = append(tags, state.tr("Live Tail", "实时跟随"))
	}
	if len(tags) > 0 {
		tip += "  [" + strings.Join(tags, " · ") + "]"
	}
	return tip
}

func (state *model) paintPaneTabs(canvas *gfx.Canvas, pane int, bounds gfx.Rect) {
	palette := state.palette()
	state.paneTabBounds[pane] = bounds
	canvas.Fill(bounds, palette.tabs)
	canvas.Fill(gfx.Rect{X: bounds.X, Y: bounds.Y + bounds.Height - 1, Width: bounds.Width, Height: 1}, palette.chromeLine)
	paneID := leftPaneID
	tabScope, closeScope := leftTabScope, leftCloseScope
	backID, nextID := leftTabsBackID, leftTabsNextID
	pinScope := leftPinScope
	newBtnID, pickerBtnID := leftTabNewID, leftTabPickerID
	if pane == 1 {
		paneID, tabScope, closeScope = rightPaneID, rightTabScope, rightCloseScope
		backID, nextID = rightTabsBackID, rightTabsNextID
		pinScope = rightPinScope
		newBtnID, pickerBtnID = rightTabNewID, rightTabPickerID
	}
	canvas.HitWithOptions(paneID, bounds, state.preferenceText("Activate editor view"), gfx.HitOptions{Role: gfx.RoleGroup})
	if state.tabsInTitlebar() && state.customTitlebar {
		canvas.MoveRegion(bounds)
	}
	if canvas.Clicked(paneID) {
		state.activatePane(pane)
	}
	docs := state.paneTabs(pane)
	tabWidth := min(float32(157), max(90, bounds.Width-42))
	visible := max(1, int((bounds.Width-36)/(tabWidth+4)))
	overflow := len(docs) > visible
	if overflow {
		tabWidth = min(157, max(82, bounds.Width-114))
		visible = max(1, int((bounds.Width-104)/(tabWidth+4)))
	}
	selected := state.paneDocument(pane)
	selectedIndex := 0
	for index, doc := range docs {
		if doc == selected {
			selectedIndex = index
			break
		}
	}
	if state.paneTabAnchor[pane] != selected || state.paneTabVisible[pane] != visible || state.paneTabIndex[pane] != selectedIndex {
		if selectedIndex < state.paneTabOffset[pane] {
			state.paneTabOffset[pane] = selectedIndex
		} else if selectedIndex >= state.paneTabOffset[pane]+visible {
			state.paneTabOffset[pane] = selectedIndex - visible + 1
		}
		state.paneTabAnchor[pane] = selected
		state.paneTabVisible[pane], state.paneTabIndex[pane] = visible, selectedIndex
	}
	state.paneTabOffset[pane] = min(max(0, state.paneTabOffset[pane]), max(0, len(docs)-visible))
	chosen, closing := -1, -1
	var pinning *document.Document
	hovered, focused := canvas.Hovered(), canvas.FocusVisible()
	dragActive := state.tabDragging && state.splitEnabled && state.tabDragPane == pane
	dragSlot := -1
	if dragActive {
		rel := state.tabDragX - (bounds.X + 7)
		slot := int((rel + (tabWidth+4)/2) / (tabWidth + 4))
		dragSlot = min(max(0, slot), min(visible, len(docs)-state.paneTabOffset[pane]))
		state.tabDragTarget = state.paneTabOffset[pane] + min(dragSlot, max(0, min(visible, len(docs)-state.paneTabOffset[pane])-1))
	}
	for local := state.paneTabOffset[pane]; local < len(docs) && local-state.paneTabOffset[pane] < visible; local++ {
		doc := docs[local]
		global := state.documentIndex(doc)
		if global < 0 {
			continue
		}
		x := bounds.X + 7 + float32(local-state.paneTabOffset[pane])*(tabWidth+4)
		rect := gfx.Rect{X: x, Y: bounds.Y + 4, Width: tabWidth, Height: bounds.Height - 4}
		label := state.tabDisplayName(doc, local)
		hitIndex := state.tabHitIndex(doc)
		id, pinID, closeID := tabScope.At(hitIndex), pinScope.At(hitIndex), closeScope.At(hitIndex)
		tabSelected := doc == selected
		tabHovered := hovered == id || hovered == pinID || hovered == closeID
		pinned := state.isPinned(doc)
		showPin := pinned || tabHovered || focused == pinID
		showDirtyDot := doc.Dirty() && hovered != closeID && focused != closeID
		showCloseIcon := !showDirtyDot && (tabSelected || tabHovered || focused == closeID)
		nextSelected := local+1 < len(docs) && docs[local+1] == selected
		showSeparator := !tabHovered && local+1 < len(docs) && local-state.paneTabOffset[pane]+1 < visible && !nextSelected
		tip := ""
		if tabHovered || focused == id {
			tip = state.tabTooltipText(doc)
		}
		state.paintTabFace(canvas, doc, rect, id, pinID, closeID, label, tabSelected, showPin, showDirtyDot || showCloseIcon, showSeparator)
		canvas.HitWithOptions(id, rect, label, gfx.HitOptions{Role: gfx.RoleTab, Selected: tabSelected, Hint: tip})
		if tip != "" {
			canvas.HoverHint(page, rect, tip, id)
		}
		if canvas.Clicked(id) {
			chosen = global
		}
		ctrlY := bounds.Y + bounds.Height - 25
		pinRect := gfx.Rect{X: x + tabWidth - 42, Y: ctrlY, Width: 17, Height: 18}
		if showPin {
			if hovered == pinID {
				canvas.Rounded(pinRect, 4, palette.toolbarHover)
			}
			pinColor := palette.muted
			if pinned {
				pinColor = palette.pin
			}
			canvas.DrawIcon(pinIcon, controlIconBounds(pinRect), pinColor)
		}
		pinLabel := "Pin " + doc.Name
		if pinned {
			pinLabel = "Unpin " + doc.Name
		}
		if hitButton(canvas, pinID, pinRect, pinLabel) {
			pinning = doc
		}
		closeRect := gfx.Rect{X: x + tabWidth - 22, Y: ctrlY, Width: 17, Height: 18}
		if showDirtyDot {
			dot := gfx.Rect{X: closeRect.X + (closeRect.Width-7)/2, Y: closeRect.Y + (closeRect.Height-7)/2, Width: 7, Height: 7}
			canvas.Rounded(dot, 3.5, palette.accent)
		} else if showCloseIcon {
			if hovered == closeID {
				canvas.Rounded(closeRect, 4, palette.toolbarHover)
			}
			canvas.DrawIcon(closeIcon, centeredIconBounds(closeRect, 13), palette.muted)
		}
		if hitButton(canvas, closeID, closeRect, state.preferenceText("Close "+doc.Name)) {
			closing = global
		}
	}
	if dragActive && dragSlot >= 0 {
		indicatorX := bounds.X + 5 + float32(dragSlot)*(tabWidth+4)
		canvas.Rounded(gfx.Rect{X: indicatorX, Y: bounds.Y + 6, Width: 2, Height: bounds.Height - 10}, 1, palette.accent)
	}
	if chosen >= 0 {
		state.activePane = pane
		state.space.Select(chosen)
		state.paneDocs[pane] = state.space.Current()
		state.focusEditorOnTabClick(canvas)
	}
	if closing >= 0 {
		state.closePaneTab(pane, state.space.Documents[closing])
	}
	if pinning != nil {
		state.togglePinned(pinning, pane)
	}
	if overflow {
		btnY := bounds.Y + (bounds.Height-22)/2
		newBtn := gfx.Rect{X: bounds.X + bounds.Width - 95, Y: btnY, Width: 20, Height: 22}
		picker := gfx.Rect{X: bounds.X + bounds.Width - 73, Y: btnY, Width: 22, Height: 22}
		left := gfx.Rect{X: bounds.X + bounds.Width - 49, Y: btnY, Width: 22, Height: 22}
		right := gfx.Rect{X: bounds.X + bounds.Width - 25, Y: btnY, Width: 22, Height: 22}
		if canvas.Hovered() == newBtnID {
			canvas.Rounded(newBtn, 5, palette.toolbarHover)
		}
		canvas.LabelCenter("+", newBtn, gfx.TextStyle{Size: 13, Weight: gfx.WeightSemibold, Color: palette.muted})
		if hitButton(canvas, newBtnID, newBtn, state.tr("New tab in pane", "在此分屏新建标签")) {
			state.activatePane(pane)
			doc := state.space.NewDocument()
			state.paneOwner[doc] = pane
			state.paneDocs[pane] = doc
			state.showInActivePane(doc)
			state.focusEditorOnTabClick(canvas)
		}
		if canvas.Hovered() == pickerBtnID {
			canvas.Rounded(picker, 5, palette.toolbarHover)
		}
		canvas.Border(picker, 1, palette.border, palette.toolbar)
		canvas.DrawIcon(downIcon, controlIconBounds(picker), palette.text)
		if hitButton(canvas, pickerBtnID, picker, state.tr("List all open tabs", "展开全部标签页列表")) {
			state.activatePane(pane)
			state.openTabOverflowPicker()
		}
		canvas.Border(left, 1, palette.border, palette.toolbar)
		canvas.Border(right, 1, palette.border, palette.toolbar)
		canvas.DrawIcon(leftIcon, controlIconBounds(left), palette.text)
		canvas.DrawIcon(rightIcon, controlIconBounds(right), palette.text)
		if hitButton(canvas, backID, left, state.preferenceText("Previous view tabs")) {
			state.paneTabOffset[pane] = max(0, state.paneTabOffset[pane]-1)
		}
		if hitButton(canvas, nextID, right, state.preferenceText("Next view tabs")) {
			state.paneTabOffset[pane] = min(len(docs)-visible, state.paneTabOffset[pane]+1)
		}
	} else {
		shownCount := min(visible, len(docs)-state.paneTabOffset[pane])
		plusX := bounds.X + 7 + float32(shownCount)*(tabWidth+4) + 2
		if plusX+22 <= bounds.X+bounds.Width-4 {
			btnY := bounds.Y + (bounds.Height-22)/2
			newBtn := gfx.Rect{X: plusX, Y: btnY, Width: 22, Height: 22}
			if canvas.Hovered() == newBtnID {
				canvas.Rounded(newBtn, 5, palette.toolbarHover)
			}
			canvas.LabelCenter("+", newBtn, gfx.TextStyle{Size: 13.5, Weight: gfx.WeightSemibold, Color: palette.muted})
			if hitButton(canvas, newBtnID, newBtn, state.tr("New tab in pane", "在此分屏新建标签")) {
				state.activatePane(pane)
				doc := state.space.NewDocument()
				state.paneOwner[doc] = pane
				state.paneDocs[pane] = doc
				state.showInActivePane(doc)
				state.focusEditorOnTabClick(canvas)
			}
		}
	}
}

func (state *model) documentIndex(doc *document.Document) int {
	for index, candidate := range state.space.Documents {
		if candidate == doc {
			return index
		}
	}
	return -1
}
