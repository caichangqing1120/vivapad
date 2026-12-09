package main

import (
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/gfx"
	"vivapad/internal/shortcuts"
	"vivapad/internal/syntax"
)

var (
	csvTableIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(3, 5), gfx.LineTo(21, 5), gfx.LineTo(21, 19), gfx.LineTo(3, 19), gfx.ClosePath(),
		gfx.MoveTo(3, 10), gfx.LineTo(21, 10),
		gfx.MoveTo(3, 14.5), gfx.LineTo(21, 14.5),
		gfx.MoveTo(9.5, 5), gfx.LineTo(9.5, 19),
		gfx.MoveTo(15.5, 5), gfx.LineTo(15.5, 19),
	}}
	outlineTreeIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(4, 6), gfx.LineTo(20, 6),
		gfx.MoveTo(6, 10), gfx.LineTo(6, 18),
		gfx.MoveTo(6, 12), gfx.LineTo(9, 12), gfx.MoveTo(11.5, 12), gfx.LineTo(20, 12),
		gfx.MoveTo(6, 18), gfx.LineTo(9, 18), gfx.MoveTo(11.5, 18), gfx.LineTo(17.5, 18),
	}}
)

type toolbarToggleItem struct {
	id       gfx.ID
	icon     gfx.Icon
	label    string
	command  string
	selected bool
}

func (state *model) activeToolbarContextModeItem(width float32) *toolbarToggleItem {
	if width < 960 {
		return nil
	}
	curDoc := state.space.Current()
	if state.splitEnabled {
		curDoc = state.paneDocument(state.activePane)
	}
	lang := state.languageFor(curDoc)
	ext := strings.ToLower(filepath.Ext(curDoc.Name))
	switch {
	case lang == ".md" || ext == ".md" || ext == ".markdown":
		return &toolbarToggleItem{toolbarContextModeID, eyeIcon, state.tr("Toggle Markdown Preview", "切换 Markdown 实时预览"), markdownPreviewCommand, state.markdownPreviewOpen}
	case lang == ".csv" || ext == ".csv" || ext == ".tsv" || ext == ".jsonl" || ext == ".ndjson" || state.isCSVTableActive(curDoc):
		return &toolbarToggleItem{toolbarContextModeID, csvTableIcon, state.tr("Toggle CSV Table View", "切换 CSV 表格视图"), csvTableCommand, state.isCSVTableActive(curDoc)}
	case lang == ".json" || lang == ".json5" || lang == ".yaml" || lang == ".xml":
		return &toolbarToggleItem{toolbarContextModeID, outlineTreeIcon, state.tr("Toggle Outline Panel", "切换结构大纲面板"), outlinePanelCommand, state.outlineVisible}
	}
	return nil
}

func (state *model) paintCommandCenterPill(canvas *gfx.Canvas, pill gfx.Rect) {
	palette := state.palette()
	bg, border := palette.inputBackground, palette.chromeLine
	if canvas.Hovered() == toolbarCommandCenterID {
		bg, border = palette.toolbarHover, palette.border
	}
	canvas.RoundedBorder(pill, 7, 1, border, bg)
	canvas.DrawIcon(searchIcon, gfx.Rect{X: pill.X + 9, Y: pill.Y + (pill.Height-13)/2, Width: 13, Height: 13}, palette.muted)
	badge := formatShortcut(state.shortcuts.Binding(shortcuts.QuickSwitcher))
	badgeW := float32(0)
	if badge != "" && pill.Width >= 200 {
		badgeW = canvas.TextWidth(badge, 10) + 10
		badgeRect := gfx.Rect{X: pill.X + pill.Width - badgeW - 5, Y: pill.Y + (pill.Height-18)/2, Width: badgeW, Height: 18}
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

func (state *model) paintThemeAndSettingsButtons(canvas *gfx.Canvas, startX, btnY, buttonWidth, stride, viewportWidth float32) {
	palette := state.palette()
	bounds := gfx.Rect{X: startX, Y: btnY, Width: buttonWidth, Height: buttonWidth}
	icon, label, command := moonIcon, state.tr("Switch to Modern Dark", "切换至现代深色"), "Theme: Modern Dark"
	if state.renderTheme != syntax.ClassicLight {
		icon, label, command = sunIcon, state.tr("Switch to Classic Light", "切换至经典浅色"), "Theme: Classic Light"
	}
	if palette.toolbarButton(canvas, toolbarThemeID, bounds, icon, label, palette.toolbarInk, true, false) {
		state.command(command)
	}
	if canvas.Hovered() == toolbarThemeID {
		state.paintToolbarTooltip(canvas, bounds, label, viewportWidth)
	}
	bounds.X += stride
	label = state.tr("Preferences", "偏好设置")
	if palette.toolbarButton(canvas, toolbarSettingsID, bounds, settingsIcon, label, palette.toolbarInk, true, false) {
		state.command("Preferences...")
	}
	if canvas.Hovered() == toolbarSettingsID {
		state.paintToolbarTooltip(canvas, bounds, label, viewportWidth)
	}
}

func (state *model) quickEditDockSpec(availWidth float32, splitTwoPanes bool) (dockW float32, full bool) {
	if state == nil || state.usesNativeMenuBar() || state.fullscreen || state.distractionFree || state.postIt.active {
		return 0, false
	}
	if availWidth >= 620 {
		return 278, true
	}
	minCompact := float32(460)
	if splitTwoPanes {
		minCompact = 520
	}
	if availWidth >= minCompact {
		return 188, false
	}
	return 0, false
}

func (state *model) paintQuickEditDock(canvas *gfx.Canvas, y, dockX, dockW float32, full bool, viewportWidth float32) {
	if dockW <= 0 {
		return
	}
	palette := state.palette()
	canvas.Fill(gfx.Rect{X: dockX, Y: y, Width: dockW, Height: tabHeight}, palette.tabs)
	canvas.Fill(gfx.Rect{X: dockX, Y: y + tabHeight - 1, Width: dockW, Height: 1}, palette.chromeLine)
	canvas.Fill(gfx.Rect{X: dockX, Y: y + 6, Width: 1, Height: tabHeight - 12}, palette.chromeLine)

	const buttonWidth, stride = float32(26), float32(28)
	btnY := y + (tabHeight-buttonWidth)/2
	x := dockX + 5
	limit := dockX + dockW - 4
	button := func(id gfx.ID, icon gfx.Icon, english, chinese string, enabled bool) bool {
		bounds := gfx.Rect{X: x, Y: btnY, Width: buttonWidth, Height: buttonWidth}
		if bounds.X+bounds.Width > limit {
			return false
		}
		x += stride
		label := state.tr(english, chinese)
		tint := palette.toolbarTint(enabled)
		selected := id == searchID && state.searchOpen
		if selected {
			tint = palette.pin
		}
		clicked := palette.toolbarButton(canvas, id, bounds, icon, label, tint, enabled, selected)
		if canvas.Hovered() == id {
			state.paintToolbarTooltip(canvas, bounds, label, viewportWidth)
		}
		return clicked
	}
	separator := func() {
		if x+6+buttonWidth <= limit {
			canvas.Fill(gfx.Rect{X: x + 1.5, Y: y + (tabHeight-14)/2, Width: 1, Height: 14}, palette.toolbarSeparator)
		}
		x += 6
	}

	if button(newID, newIcon, "New", "新建", true) {
		state.cancelMacroForCommand()
		state.showInActivePane(state.space.NewDocument())
	}
	if button(openID, openIcon, "Open", "打开", true) {
		canvas.AfterPaint(func() {
			state.cancelMacroForCommand()
			state.openFiles()
		})
	}
	if button(saveID, saveIcon, "Save", "保存", true) {
		canvas.AfterPaint(func() {
			state.cancelMacroForCommand()
			state.save(state.space.Active, false)
		})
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
	if button(undoID, undoIcon, "Undo", "撤销", editable && canUndo) {
		state.command("Undo")
	}
	if button(redoID, redoIcon, "Redo", "重做", editable && canRedo) {
		state.command("Redo")
	}

	if full {
		separator()
		if button(cutID, cutIcon, "Cut", "剪切", editable) {
			state.command("Cut")
		}
		if button(copyID, copyIcon, "Copy", "复制", true) {
			state.command("Copy")
		}
		if button(pasteID, pasteIcon, "Paste", "粘贴", editable) {
			state.command("Paste")
		}
	}

	separator()
	if button(searchID, searchIcon, "Find", "查找", true) {
		state.cancelMacroForCommand()
		state.closeIncrementalSearch()
		state.markDialogOpen = false
		state.searchOpen, state.goToOpen = !state.searchOpen, false
	}
}

func (state *model) paintToolbar(canvas *gfx.Canvas, width float32) {
	palette := state.palette()
	y := state.toolbarTopY()
	canvas.Fill(gfx.Rect{Y: y, Width: width, Height: toolbarHeight}, palette.toolbarBar)
	canvas.Fill(gfx.Rect{Y: y + toolbarHeight - 1, Width: width, Height: 1}, palette.chromeLine)
	const edge, buttonWidth, stride = 10, 26, 30
	btnY := y + (toolbarHeight-buttonWidth)/2
	x, limit := float32(edge), width-edge
	quickX := limit - stride - buttonWidth
	ctxBtn := state.activeToolbarContextModeItem(width)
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
	button := func(id gfx.ID, icon gfx.Icon, english, chinese string, enabled bool) bool {
		bounds := gfx.Rect{X: x, Y: btnY, Width: buttonWidth, Height: buttonWidth}
		x += stride
		if bounds.X+bounds.Width > limit {
			return false
		}
		label := state.tr(english, chinese)
		tint := palette.toolbarTint(enabled)
		selected := id == searchID && state.searchOpen
		if selected {
			tint = palette.pin
		}
		clicked := palette.toolbarButton(canvas, id, bounds, icon, label, tint, enabled, selected)
		if canvas.Hovered() == id {
			state.paintToolbarTooltip(canvas, bounds, label, width)
		}
		return clicked
	}
	if button(newID, newIcon, "New", "新建", true) {
		state.cancelMacroForCommand()
		state.showInActivePane(state.space.NewDocument())
	}
	if button(openID, openIcon, "Open", "打开", true) {
		canvas.AfterPaint(func() {
			state.cancelMacroForCommand()
			state.openFiles()
		})
	}
	if button(saveID, saveIcon, "Save", "保存", true) {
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
	if button(undoID, undoIcon, "Undo", "撤销", editable && canUndo) {
		state.command("Undo")
	}
	if button(redoID, redoIcon, "Redo", "重做", editable && canRedo) {
		state.command("Redo")
	}
	separator()
	if button(cutID, cutIcon, "Cut", "剪切", editable) {
		state.command("Cut")
	}
	if button(copyID, copyIcon, "Copy", "复制", true) {
		state.command("Copy")
	}
	if button(pasteID, pasteIcon, "Paste", "粘贴", editable) {
		state.command("Paste")
	}
	separator()
	if button(searchID, searchIcon, "Find", "查找", true) {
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
				state.paintToolbarTooltip(canvas, b, item.label, width)
			}
			rx += stride
		}
	}
	if avail := rightStart - x; avail >= 230 {
		pillW := min(float32(340), avail-24)
		pillX := x + (avail-pillW)/2
		pill := gfx.Rect{X: pillX, Y: y + (toolbarHeight-26)/2, Width: pillW, Height: 26}
		state.paintCommandCenterPill(canvas, pill)
	}
	if quickX >= edge {
		state.paintThemeAndSettingsButtons(canvas, quickX, btnY, buttonWidth, stride, width)
	}
}

func (state *model) paintToolbarTooltip(canvas *gfx.Canvas, bounds gfx.Rect, label string, viewportWidth float32) {
	if state.editorCommandFocusBlocked() || state.menuOverflowOpen || !state.statusPopup.kind.IsZero() || !canvas.Pressed().IsZero() {
		return
	}
	palette := state.palette()
	tipW := canvas.TextWidth(label, state.interfaceSize(11)) + 16
	if viewportWidth > 16 {
		tipW = min(tipW, viewportWidth-16)
	}
	tipX := bounds.X + (bounds.Width-tipW)/2
	if viewportWidth > 0 && tipX+tipW > viewportWidth-8 {
		tipX = viewportWidth - tipW - 8
	}
	if tipX < 8 {
		tipX = 8
	}
	tooltip := gfx.Rect{X: tipX, Y: bounds.Y + bounds.Height + 5, Width: tipW, Height: 23}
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
	dockW, dockFull := state.quickEditDockSpec(width, false)
	leftEdge := leading
	rightEdge := max(leftEdge, width-trailing)
	if state.fullscreen {
		rightEdge = max(leftEdge, width-30)
	} else if dockW > 0 {
		rightEdge = max(leftEdge, width-dockW)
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
		pinRect := gfx.Rect{X: x + tw - 44, Y: y + 9, Width: 17, Height: 18}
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
		closeRect := gfx.Rect{X: x + tw - 22, Y: y + 9, Width: 17, Height: 18}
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
			state.paintToolbarTooltip(canvas, plusRect, newTabLabel, width)
		}
	}
	if overflow {
		left := gfx.Rect{X: rightEdge - 73, Y: y + 6, Width: 22, Height: 22}
		right := gfx.Rect{X: rightEdge - 49, Y: y + 6, Width: 22, Height: 22}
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
		pickerRect := gfx.Rect{X: rightEdge - 25, Y: y + 6, Width: 22, Height: 22}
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
			state.paintToolbarTooltip(canvas, pickerRect, pickerLabel, width)
		}
	}
	if dockW > 0 {
		state.paintQuickEditDock(canvas, y, width-dockW, dockW, dockFull, width)
	}
}
