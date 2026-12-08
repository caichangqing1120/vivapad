package main

import (
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/gfx"
	"vivapad/internal/shortcuts"
	"vivapad/internal/syntax"
)

func (state *model) paintToolbar(canvas *gfx.Canvas, width float32) {
	palette := state.palette()
	y := state.toolbarTopY()
	canvas.Fill(gfx.Rect{Y: y, Width: width, Height: toolbarHeight}, palette.toolbarBar)
	canvas.Fill(gfx.Rect{Y: y + toolbarHeight - 1, Width: width, Height: 1}, palette.chromeLine)
	const edge, buttonWidth, stride = 10, 26, 30
	btnY := y + (toolbarHeight-buttonWidth)/2
	x, limit := float32(edge), width-edge
	quickX := limit - stride - buttonWidth
	type toolbarToggleItem struct {
		id       gfx.ID
		icon     gfx.Icon
		label    string
		command  string
		selected bool
	}
	var ctxBtn *toolbarToggleItem
	if width >= 960 {
		curDoc := state.space.Current()
		if state.splitEnabled {
			curDoc = state.paneDocument(state.activePane)
		}
		lang := state.languageFor(curDoc)
		ext := strings.ToLower(filepath.Ext(curDoc.Name))
		switch {
		case lang == ".md" || ext == ".md" || ext == ".markdown":
			ctxBtn = &toolbarToggleItem{toolbarContextModeID, eyeIcon, state.tr("Toggle Markdown Preview", "切换 Markdown 实时预览"), markdownPreviewCommand, state.markdownPreviewOpen}
		case lang == ".csv" || ext == ".csv" || ext == ".tsv" || ext == ".jsonl" || ext == ".ndjson" || state.isCSVTableActive(curDoc):
			ctxBtn = &toolbarToggleItem{toolbarContextModeID, codeIcon, state.tr("Toggle CSV Table View", "切换 CSV 表格视图"), csvTableCommand, state.isCSVTableActive(curDoc)}
		case lang == ".json" || lang == ".json5" || lang == ".yaml" || lang == ".xml":
			ctxBtn = &toolbarToggleItem{toolbarContextModeID, codeIcon, state.tr("Toggle Outline Panel", "切换结构大纲面板"), outlinePanelCommand, state.outlineVisible}
		}
	}
	extraRight := 0
	if quickX >= edge+340 {
		extraRight = 3
		if ctxBtn != nil {
			extraRight = 4
		}
		limit = quickX - float32(extraRight)*stride - 10 - edge
	} else if quickX >= edge {
		limit = quickX - edge
	}
	button := func(id gfx.ID, icon gfx.Icon, label string, enabled bool) bool {
		bounds := gfx.Rect{X: x, Y: btnY, Width: buttonWidth, Height: buttonWidth}
		x += stride
		if bounds.X+bounds.Width > limit {
			return false
		}
		tint := palette.toolbarTint(enabled)
		selected := id == searchID && state.searchOpen
		if selected {
			tint = palette.pin
		}
		return palette.toolbarButton(canvas, id, bounds, icon, label, tint, enabled, selected)
	}
	if button(newID, newIcon, "New", true) {
		state.cancelMacroForCommand()
		state.showInActivePane(state.space.NewDocument())
	}
	if button(openID, openIcon, "Open", true) {
		canvas.AfterPaint(func() {
			state.cancelMacroForCommand()
			state.openFiles()
		})
	}
	if button(saveID, saveIcon, "Save", true) {
		canvas.AfterPaint(func() {
			state.cancelMacroForCommand()
			state.save(state.space.Active, false)
		})
	}
	separator := func() {
		if x+10+buttonWidth <= limit {
			canvas.Fill(gfx.Rect{X: x + 3, Y: y + (toolbarHeight-14)/2, Width: 1, Height: 14}, palette.toolbarSeparator)
		}
		x += 10
	}
	doc := state.space.Current()
	editable := !state.isReadOnly(doc)
	canUndo, canRedo := false, false
	if doc.OverlayEditing() && !doc.OverlaySaving() {
		_, canUndo = doc.Overlay().HistoryStart(false)
		_, canRedo = doc.Overlay().HistoryStart(true)
	} else if doc.LargeFile() == nil {
		canUndo, canRedo = doc.CanUndo(), doc.CanRedo()
	}
	separator()
	if button(undoID, undoIcon, "Undo", editable && canUndo) {
		state.command("Undo")
	}
	if button(redoID, redoIcon, "Redo", editable && canRedo) {
		state.command("Redo")
	}
	separator()
	if button(cutID, cutIcon, "Cut", editable) {
		state.command("Cut")
	}
	if button(copyID, copyIcon, "Copy", true) {
		state.command("Copy")
	}
	if button(pasteID, pasteIcon, "Paste", editable) {
		state.command("Paste")
	}
	separator()
	if button(searchID, searchIcon, "Find", true) {
		state.cancelMacroForCommand()
		state.closeIncrementalSearch()
		state.markDialogOpen = false
		state.searchOpen, state.goToOpen = !state.searchOpen, false
	}
	rightStart := quickX
	if extraRight > 0 {
		rightStart = quickX - float32(extraRight)*stride - 10
		canvas.Fill(gfx.Rect{X: quickX - 7, Y: y + (toolbarHeight-14)/2, Width: 1, Height: 14}, palette.toolbarSeparator)
		rightButtons := make([]toolbarToggleItem, 0, 4)
		if ctxBtn != nil {
			rightButtons = append(rightButtons, *ctxBtn)
		}
		rightButtons = append(rightButtons,
			toolbarToggleItem{toolbarSidebarID, sidebarIcon, state.tr("Toggle Workspace Panel", "切换工作区面板"), "Folder as Workspace", state.folderVisible},
			toolbarToggleItem{toolbarSplitID, splitIcon, state.tr("Toggle Split View", "切换分屏视图"), "Split View", state.splitEnabled},
			toolbarToggleItem{toolbarWrapID, wrapIcon, state.tr("Toggle Word Wrap", "切换自动换行"), "Word Wrap", state.wrap},
		)
		rx := rightStart
		for _, item := range rightButtons {
			b := gfx.Rect{X: rx, Y: btnY, Width: buttonWidth, Height: buttonWidth}
			tint := palette.toolbarInk
			if item.selected {
				tint = palette.accent
			}
			if palette.toolbarButton(canvas, item.id, b, item.icon, item.label, tint, true, item.selected) {
				state.command(item.command)
			}
			if canvas.Hovered() == item.id {
				state.paintToolbarTooltip(canvas, b, item.label)
			}
			rx += stride
		}
	}
	if avail := rightStart - x; avail >= 230 {
		pillW := min(float32(340), avail-24)
		pillX := x + (avail-pillW)/2
		pill := gfx.Rect{X: pillX, Y: y + (toolbarHeight-26)/2, Width: pillW, Height: 26}
		bg, border := palette.inputBackground, palette.chromeLine
		if canvas.Hovered() == toolbarCommandCenterID {
			bg, border = palette.toolbarHover, palette.border
		}
		canvas.RoundedBorder(pill, 8, 1, border, bg)
		canvas.DrawIcon(searchIcon, gfx.Rect{X: pill.X + 9, Y: pill.Y + 6, Width: 13, Height: 13}, palette.muted)
		badge := formatShortcut(state.shortcuts.Binding(shortcuts.QuickSwitcher))
		badgeW := float32(0)
		if badge != "" && pill.Width >= 200 {
			badgeW = canvas.TextWidth(badge, 10) + 10
			badgeRect := gfx.Rect{X: pill.X + pill.Width - badgeW - 5, Y: pill.Y + 4, Width: badgeW, Height: 18}
			canvas.RoundedBorder(badgeRect, 4, 1, palette.chromeLine, palette.popup)
			canvas.LabelCenter(badge, badgeRect, gfx.TextStyle{Size: 10, Color: palette.muted})
			badgeW += 10
		}
		prompt := state.tr("Search files, symbols, commands…", "搜索文件、符号或命令…")
		promptRect := gfx.Rect{X: pill.X + 27, Y: pill.Y, Width: max(20, pill.Width-34-badgeW), Height: pill.Height}
		state.interfaceLabel(canvas, canvas.FitLine(prompt, state.interfaceSize(11), gfx.WeightRegular, promptRect.Width), promptRect, palette.muted, 11)
		if hitButton(canvas, toolbarCommandCenterID, pill, prompt) {
			state.openCommandPalette(shortcuts.QuickSwitcher, state.commandEditorFocusID())
		}
	}
	if quickX >= edge {
		bounds := gfx.Rect{X: quickX, Y: btnY, Width: buttonWidth, Height: buttonWidth}
		icon, label, command := moonIcon, state.tr("Switch to Modern Dark", "切换至现代深色"), "Theme: Modern Dark"
		if state.renderTheme != syntax.ClassicLight {
			icon, label, command = sunIcon, state.tr("Switch to Classic Light", "切换至经典浅色"), "Theme: Classic Light"
		}
		if palette.toolbarButton(canvas, toolbarThemeID, bounds, icon, label, palette.toolbarInk, true, false) {
			state.command(command)
		}
		if canvas.Hovered() == toolbarThemeID {
			state.paintToolbarTooltip(canvas, bounds, label)
		}
		bounds.X += stride
		label = state.tr("Preferences", "偏好设置")
		if palette.toolbarButton(canvas, toolbarSettingsID, bounds, settingsIcon, label, palette.toolbarInk, true, false) {
			state.command("Preferences...")
		}
		if canvas.Hovered() == toolbarSettingsID {
			state.paintToolbarTooltip(canvas, bounds, label)
		}
	}
}

func (state *model) paintToolbarTooltip(canvas *gfx.Canvas, bounds gfx.Rect, label string) {
	if state.editorCommandFocusBlocked() || state.menuOverflowOpen || !state.statusPopup.kind.IsZero() || !canvas.Pressed().IsZero() {
		return
	}
	palette := state.palette()
	right := bounds.X + bounds.Width
	width := min(right-8, canvas.TextWidth(label, state.interfaceSize(11))+16)
	tooltip := gfx.Rect{X: right - width, Y: bounds.Y + bounds.Height + 5, Width: width, Height: 23}
	canvas.PushLayer(4)
	canvas.RoundedBorder(tooltip, 4, 1, palette.border, palette.popup)
	state.interfaceLabel(canvas, label, tooltip.Inset(gfx.Insets{Left: 8, Right: 8}), palette.text, 11)
	canvas.PopLayer()
}

func (state *model) paintTabs(canvas *gfx.Canvas, width float32) {
	palette := state.palette()
	if state.splitEnabled {
		origin := state.folderPanelWidth(width)
		state.paintSplitTabs(canvas, width-origin, origin)
		return
	}
	inTitlebar := state.tabsInTitlebar()
	var leading, trailing float32
	if inTitlebar {
		leading, trailing = state.titlebarInsets(canvas)
	}
	y := state.tabBarTopY()
	canvas.Fill(gfx.Rect{Y: y, Width: width, Height: tabHeight}, palette.tabs)
	canvas.Fill(gfx.Rect{Y: y + tabHeight - 1, Width: width, Height: 1}, palette.chromeLine)
	leftEdge := leading
	rightEdge := max(leftEdge, width-trailing)
	if state.fullscreen {
		rightEdge = max(leftEdge, width-30)
	}
	contentWidth := max(0, rightEdge-leftEdge)
	canvas.HitWithOptions(tabBarID, gfx.Rect{X: leftEdge, Y: y, Width: contentWidth, Height: tabHeight}, state.tr("Double-click to create new tab", "双击空白处新建标签页"), gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})
	if inTitlebar && state.customTitlebar {
		canvas.MoveRegion(gfx.Rect{Y: y, Width: rightEdge, Height: tabHeight})
	}
	const tabGap = float32(4)
	if state.tabCloseLockedWidth > 0 {
		h := canvas.Hovered()
		if h != tabBarID && h.Scope() != tabScope && h.Scope() != tabCloseScope && h.Scope() != tabPinScope {
			state.tabCloseLockedWidth = 0
		}
	}
	tabWidthFor := func(index int) float32 {
		if state.tabCloseLockedWidth > 0 {
			return state.tabCloseLockedWidth
		}
		doc := state.space.Documents[index]
		if doc.Path == "" && isDefaultUntitledName(doc.Name) {
			return 154
		}
		label := state.tabDisplayName(doc, index)
		w := canvas.TextWidth(label, state.interfaceSize(12)) + 58
		return min(float32(166), max(float32(118), w))
	}
	countVisibleFrom := func(from int, avail float32) int {
		used := float32(0)
		n := 0
		for i := from; i < len(state.space.Documents); i++ {
			strideW := tabWidthFor(i) + tabGap
			if n > 0 && used+strideW > avail {
				break
			}
			used += strideW
			n++
		}
		return max(1, n)
	}
	totalTabsW := float32(0)
	for i := range state.space.Documents {
		totalTabsW += tabWidthFor(i) + tabGap
	}
	overflow := totalTabsW > contentWidth-10
	if !overflow && len(state.space.Documents) >= 2 && 7+totalTabsW+26 > contentWidth-30 {
		overflow = true
	}
	availTabSpan := contentWidth - 10
	if overflow {
		availTabSpan = contentWidth - 82
	}
	startGuess := min(max(0, state.tabOffset), max(0, len(state.space.Documents)-1))
	visible := countVisibleFrom(startGuess, availTabSpan)
	if state.tabActive != state.space.Active || state.tabVisible != visible {
		if state.space.Active < state.tabOffset {
			state.tabOffset = state.space.Active
		} else if state.space.Active >= state.tabOffset+visible {
			state.tabOffset = state.space.Active - visible + 1
		}
		visible = countVisibleFrom(min(max(0, state.tabOffset), max(0, len(state.space.Documents)-1)), availTabSpan)
		if state.space.Active >= state.tabOffset+visible {
			state.tabOffset = state.space.Active - visible + 1
		}
		state.tabActive = state.space.Active
		state.tabVisible = visible
	}
	state.tabOffset = min(max(0, state.tabOffset), max(0, len(state.space.Documents)-visible))
	start := state.tabOffset
	visible = countVisibleFrom(start, availTabSpan)
	selected, closed, pinning := -1, -1, -1
	hovered, focused := canvas.Hovered(), canvas.FocusVisible()
	dragActive := state.tabDragging && !state.splitEnabled
	dragSlot := -1
	renderedCount := min(visible, len(state.space.Documents)-start)
	slotXs := make([]float32, renderedCount+1)
	slotXs[0] = leftEdge + 7
	for s := 0; s < renderedCount; s++ {
		slotXs[s+1] = slotXs[s] + tabWidthFor(start+s) + tabGap
	}
	if dragActive {
		dragSlot = renderedCount
		for s := 0; s < renderedCount; s++ {
			mid := (slotXs[s] + slotXs[s+1]) / 2
			if state.tabDragX < mid {
				dragSlot = s
				break
			}
		}
		state.tabDragTarget = start + min(dragSlot, max(0, renderedCount-1))
	}
	for index := start; index < len(state.space.Documents) && index-start < visible; index++ {
		doc := state.space.Documents[index]
		slotIdx := index - start
		x := slotXs[slotIdx]
		tw := tabWidthFor(index)
		rect := gfx.Rect{X: x, Y: y + 4, Width: tw, Height: tabHeight - 4}
		label := state.tabDisplayName(doc, index)
		hitIndex := state.tabHitIndex(doc)
		id, pinID, closeID := tabScope.At(hitIndex), tabPinScope.At(hitIndex), tabCloseScope.At(hitIndex)
		tabSelected := index == state.space.Active
		tabHovered := hovered == id || hovered == pinID || hovered == closeID
		pinned := state.isPinned(doc)
		soleBlank := state.space.IsSoleBlankUntitled() && !pinned
		showPin := pinned || tabHovered || focused == pinID
		showDirtyDot := doc.Dirty() && hovered != closeID && focused != closeID
		showCloseIcon := !showDirtyDot && (tabSelected || tabHovered || focused == closeID)
		showSeparator := !tabHovered && index+1 < len(state.space.Documents) && index-start+1 < visible && index+1 != state.space.Active
		state.paintTabFace(canvas, doc, rect, id, pinID, closeID, label, tabSelected, showPin, showDirtyDot || showCloseIcon, showSeparator)
		canvas.HitWithOptions(id, rect, label, gfx.HitOptions{Role: gfx.RoleTab, Selected: tabSelected})
		if canvas.Clicked(id) {
			selected = index
		}
		pinRect := gfx.Rect{X: x + tw - 44, Y: y + 7, Width: 17, Height: 18}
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
			pinning = index
		}
		closeRect := gfx.Rect{X: x + tw - 22, Y: y + 7, Width: 17, Height: 18}
		if showDirtyDot {
			dot := gfx.Rect{X: closeRect.X + (closeRect.Width-7)/2, Y: closeRect.Y + (closeRect.Height-7)/2, Width: 7, Height: 7}
			canvas.Rounded(dot, 3.5, palette.accent)
		} else if showCloseIcon {
			if !soleBlank && hovered == closeID {
				canvas.Rounded(closeRect, 4, palette.toolbarHover)
			}
			closeColor := palette.muted
			if soleBlank {
				closeColor.Alpha = 0.35
			}
			canvas.DrawIcon(closeIcon, centeredIconBounds(closeRect, 13), closeColor)
		}
		if hitButton(canvas, closeID, closeRect, state.preferenceText("Close "+doc.Name)) {
			closed = index
		}
	}
	if dragActive && dragSlot >= 0 && dragSlot < len(slotXs) {
		indicatorX := slotXs[dragSlot] - 2
		canvas.Rounded(gfx.Rect{X: indicatorX, Y: y + 6, Width: 2, Height: tabHeight - 10}, 1, palette.accent)
	}
	if selected >= 0 {
		state.space.Select(selected)
		state.showInActivePane(state.space.Current())
		state.focusEditorOnTabClick(canvas)
	}
	if closed >= 0 {
		state.tabCloseLockedWidth = tabWidthFor(closed)
		state.closeTab(closed)
	}
	if pinning >= 0 {
		state.togglePinned(state.space.Documents[pinning], 0)
	}
	plusLimit := rightEdge - 6
	showQuickPicker := overflow || len(state.space.Documents) >= 2
	if overflow {
		plusLimit = rightEdge - 78
	} else if showQuickPicker {
		plusLimit = rightEdge - 32
	}
	plusRect := gfx.Rect{X: slotXs[renderedCount] + 2, Y: y + 6, Width: 22, Height: 22}
	if plusRect.X+plusRect.Width <= plusLimit {
		if canvas.Hovered() == tabNewID {
			canvas.Rounded(plusRect, 5, palette.toolbarHover)
		}
		canvas.DrawIcon(plusIcon, centeredIconBounds(plusRect, 14), palette.muted)
		newTabLabel := state.tr("New Tab (or double-click empty space)", "新建标签页（或双击右侧空白处）")
		if hitButton(canvas, tabNewID, plusRect, newTabLabel) {
			state.cancelMacroForCommand()
			state.showInActivePane(state.space.NewDocument())
			state.focusEditorOnTabClick(canvas)
		}
		if canvas.Hovered() == tabNewID {
			state.paintToolbarTooltip(canvas, plusRect, newTabLabel)
		}
	}
	if overflow {
		left := gfx.Rect{X: rightEdge - 73, Y: y + 5, Width: 22, Height: 22}
		right := gfx.Rect{X: rightEdge - 49, Y: y + 5, Width: 22, Height: 22}
		canvas.RoundedBorder(left, 5, 1, palette.border, palette.toolbar)
		canvas.RoundedBorder(right, 5, 1, palette.border, palette.toolbar)
		canvas.DrawIcon(leftIcon, controlIconBounds(left), palette.text)
		canvas.DrawIcon(rightIcon, controlIconBounds(right), palette.text)
		if hitButton(canvas, tabLeftID, left, state.preferenceText("Previous tabs")) {
			state.tabOffset = max(0, state.tabOffset-1)
		}
		if hitButton(canvas, tabRightID, right, state.preferenceText("Next tabs")) {
			state.tabOffset = min(len(state.space.Documents)-visible, state.tabOffset+1)
		}
	}
	if showQuickPicker {
		pickerRect := gfx.Rect{X: rightEdge - 25, Y: y + 5, Width: 22, Height: 22}
		pickerBg := palette.toolbar
		if state.tabPicker.open {
			pickerBg = palette.selectedRow
		}
		canvas.RoundedBorder(pickerRect, 5, 1, palette.border, pickerBg)
		canvas.DrawIcon(downIcon, controlIconBounds(pickerRect), palette.text)
		pickerLabel := state.tr("All Open Tabs", "全部标签页")
		if hitButton(canvas, tabPickerBtnID, pickerRect, pickerLabel) {
			if state.tabPicker.open {
				state.closeTabOverflowPicker(true)
			} else {
				state.openTabOverflowPicker()
			}
		}
		if canvas.Hovered() == tabPickerBtnID {
			state.paintToolbarTooltip(canvas, pickerRect, pickerLabel)
		}
	}
}
