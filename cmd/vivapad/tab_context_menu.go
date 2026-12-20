package main

import (
	"runtime"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"vivapad/internal/document"
)

var tabContextColorScope = tree.Sub(page, tree.Name("tab-context-colors"))

type tabContextMenu struct {
	state components.ContextMenuState
	point gfx.Point
	doc   *document.Document
	pane  int
}

func (state *model) openTabContextMenu(event gfx.PointerEvent, doc *document.Document, pane int) gfx.EventResult {
	state.closeAllMenus()
	state.wordCompletion = nil
	state.editorContext.state = state.editorContext.state.Close()
	state.tabContext = tabContextMenu{
		state: components.ContextMenuState(false).Open(),
		point: gfx.Point{X: event.X, Y: event.Y},
		doc:   doc,
		pane:  pane,
	}
	return gfx.EventResult{Handled: true, Repaint: true, Focus: event.Target}
}

func (state *model) tabContextRevealLabel() string {
	switch runtime.GOOS {
	case "darwin":
		return state.tr("Reveal in Finder", "在访达中显示")
	case "windows":
		return state.tr("Reveal in Explorer", "在资源管理器中显示")
	default:
		return state.tr("Reveal in Folder", "在文件管理器中显示")
	}
}

func (state *model) tabContextRightTargets(doc *document.Document, pane int) []closeTarget {
	docs := state.space.Documents
	targetPane := -1
	if state.splitEnabled && pane >= 0 {
		docs = state.paneTabs(pane)
		targetPane = pane
	}
	idx := -1
	for i, candidate := range docs {
		if candidate == doc {
			idx = i
			break
		}
	}
	if idx < 0 || idx >= len(docs)-1 {
		return nil
	}
	targets := make([]closeTarget, 0, len(docs)-1-idx)
	for i := len(docs) - 1; i > idx; i-- {
		if !state.isPinned(docs[i]) {
			targets = append(targets, closeTarget{doc: docs[i], pane: targetPane})
		}
	}
	return targets
}

func (state *model) hasClosableOtherTabs(keep *document.Document) bool {
	for _, candidate := range state.space.Documents {
		if candidate != keep && !state.isPinned(candidate) {
			return true
		}
	}
	return false
}

func (state *model) paintTabContextMenu(canvas *gfx.Canvas, size gfx.Size) {
	ctx := &state.tabContext
	if !ctx.state.IsOpen() {
		return
	}
	if ctx.doc == nil || state.documentIndex(ctx.doc) < 0 || state.editorDialogOpen() {
		ctx.state = ctx.state.Close()
		return
	}
	active := state.space.Current()
	hasPath := ctx.doc.Path != ""
	pinned := state.isPinned(ctx.doc)
	canCompare := ctx.doc != active && canCompareDocument(ctx.doc) && canCompareDocument(active)
	canTearOff := state.canTearOffTab(ctx.doc)
	canCloseOthers := state.hasClosableOtherTabs(ctx.doc)
	rightTargets := state.tabContextRightTargets(ctx.doc, ctx.pane)
	canCloseRight := len(rightTargets) > 0

	const itemCount = 17
	const swatchRowH = float32(28)
	const chromePad = float32(42) + swatchRowH // separators + padding + inline swatch row
	rowHeight := float32(23)
	if maxH := max(180, size.Height-16); float32(itemCount)*rowHeight+chromePad > maxH {
		rowHeight = max(17, (maxH-chromePad)/float32(itemCount))
	}
	menuWidth := min(float32(252), max(192, size.Width-16))
	menuHeight := float32(itemCount)*rowHeight + chromePad
	menu := components.BeginContextMenu(canvas, state.uiTheme(), gfx.Rect{
		X: ctx.point.X, Y: ctx.point.Y,
		Width: menuWidth, Height: menuHeight,
	}, components.ContextMenuOptions{
		Layer: 8, Scope: tabContextScope, DismissID: tabContextDismissID,
		Viewport: gfx.Rect{Width: size.Width, Height: size.Height}, RowHeight: rowHeight,
	})

	// Preserve indices 0..9 for existing test compatibility.
	compareItemID := tabContextItems.At(0)
	closeItemID := tabContextItems.At(1)
	closeOthersID := tabContextItems.At(2)
	moveNewWinID := tabContextItems.At(3)
	copyFullPathID := tabContextItems.At(4)
	copyFilenameID := tabContextItems.At(5)
	revealFolderID := tabContextItems.At(6)
	reloadDiskID := tabContextItems.At(7)
	pinTabID := tabContextItems.At(8)
	closeRightID := tabContextItems.At(9)
	moveOtherID := tabContextItems.At(10)
	cloneOtherID := tabContextItems.At(11)
	localHistID := tabContextItems.At(12)
	readOnlyID := tabContextItems.At(13)
	renameID := tabContextItems.At(14)
	closeUnmodID := tabContextItems.At(15)
	renameDraftID := tabContextItems.At(16)

	// Group 1: Path & Disk operations
	menu.AddItem(components.ContextMenuItem{
		ID:       copyFullPathID,
		Label:    state.tr("Copy Full Path", "复制完整路径"),
		Icon:     copyIcon,
		Disabled: !hasPath,
	})
	menu.AddItem(components.ContextMenuItem{
		ID:    copyFilenameID,
		Label: state.tr("Copy Filename", "复制文件名"),
		Icon:  fileIcon,
	})
	menu.AddItem(components.ContextMenuItem{
		ID:       revealFolderID,
		Label:    state.tabContextRevealLabel(),
		Icon:     folderIcon,
		Disabled: !hasPath,
	})
	menu.AddItem(components.ContextMenuItem{
		ID:       reloadDiskID,
		Label:    state.preferenceText("Reload from Disk"),
		Icon:     refreshIcon,
		Disabled: !hasPath,
	})
	menu.AddItem(components.ContextMenuItem{
		ID:       localHistID,
		Label:    state.tr("Local History…", "本地历史记录…"),
		Icon:     historyIcon,
		Disabled: !hasPath,
	})
	menu.AddItem(components.ContextMenuItem{
		ID:       renameID,
		Label:    state.preferenceText("Rename..."),
		Icon:     replaceIcon,
		Disabled: !hasPath,
	})
	menu.AddSeparator()

	// Group 2: Tab state & windowing
	pinLabel := state.tr("Pin Tab", "固定标签页")
	if pinned {
		pinLabel = state.tr("Unpin Tab", "取消固定标签页")
	}
	menu.AddItem(components.ContextMenuItem{
		ID:    pinTabID,
		Label: pinLabel,
		Icon:  pinIcon,
	})
	roLabel := state.tr("Mark Read-Only", "设为只读")
	if state.isReadOnly(ctx.doc) {
		roLabel = state.tr("Clear Read-Only", "取消只读")
	}
	menu.AddItem(components.ContextMenuItem{
		ID:       readOnlyID,
		Label:    roLabel,
		Disabled: ctx.doc.LargeFile() != nil,
	})
	menu.AddItem(components.ContextMenuItem{
		ID:       compareItemID,
		Label:    state.tr("Compare with Active Tab", "与当前标签页对比"),
		Icon:     diffIcon,
		Disabled: !canCompare,
	})
	menu.AddItem(components.ContextMenuItem{
		ID:    moveOtherID,
		Label: state.preferenceText("Move to Other View"),
		Icon:  splitIcon,
	})
	menu.AddItem(components.ContextMenuItem{
		ID:    cloneOtherID,
		Label: state.preferenceText("Clone to Other View"),
		Icon:  splitIcon,
	})
	menu.AddItem(components.ContextMenuItem{
		ID:       moveNewWinID,
		Label:    state.preferenceText(moveTabNewWindowCommand),
		Icon:     windowIcon,
		Disabled: !canTearOff,
	})
	menu.AddSeparator()

	// Group 3: Close operations
	menu.AddItem(components.ContextMenuItem{
		ID:    closeItemID,
		Label: state.preferenceText("Close"),
		Icon:  closeIcon,
	})
	menu.AddItem(components.ContextMenuItem{
		ID:       closeOthersID,
		Label:    state.preferenceText("Close Other Tabs"),
		Disabled: !canCloseOthers,
	})
	menu.AddItem(components.ContextMenuItem{
		ID:       closeRightID,
		Label:    state.tr("Close Tabs to the Right", "关闭右侧全部"),
		Disabled: !canCloseRight,
	})
	menu.AddItem(components.ContextMenuItem{
		ID:    closeUnmodID,
		Label: state.preferenceText("Close All Unchanged"),
	})
	menu.AddSeparator()
	menu.AddItem(components.ContextMenuItem{
		ID:       renameDraftID,
		Label:    state.tr("Rename Draft (Temporary Alias)", "重命名草稿（临时别名）"),
		Icon:     replaceIcon,
		Disabled: hasPath || ctx.doc.LargeFile() != nil,
	})
	menu.AddSeparator()
	swatchBar := menu.AddContent(swatchRowH)
	if swatchBar.Height > 0 {
		palette := state.palette()
		menu.BeginContent()
		lbl := state.tr("Tab Color", "标签色")
		lblW := canvas.TextWidth(lbl, 10.5) + 12
		smallLabel(canvas, lbl, gfx.Rect{X: swatchBar.X + 8, Y: swatchBar.Y, Width: lblW, Height: swatchBar.Height}, palette.muted, 10.5)
		dotSize := float32(16)
		gap := float32(5)
		sx := swatchBar.X + swatchBar.Width - 8 - float32(6)*dotSize - float32(5)*gap
		activeColor := state.tabColors[ctx.doc]
		for ci := 0; ci < 6; ci++ {
			r := gfx.Rect{X: sx + float32(ci)*(dotSize+gap), Y: swatchBar.Y + (swatchBar.Height-dotSize)/2, Width: dotSize, Height: dotSize}
			cid := tabContextColorScope.At(ci)
			if ci < 5 {
				border := palette.border
				if activeColor == uint8(ci+1) {
					border = palette.text
				}
				canvas.RoundedBorder(r, dotSize/2, 1.5, border, tabColorAccents[ci])
				if hitButton(canvas, cid, r, state.preferenceText(tabColorCommands[ci])) {
					state.tabColors[ctx.doc] = uint8(ci + 1)
					ctx.state = ctx.state.Dismiss()
				}
			} else {
				bg := palette.toolbar
				if canvas.Hovered() == cid {
					bg = palette.hover
				}
				canvas.RoundedBorder(r, dotSize/2, 1, palette.border, bg)
				canvas.LabelCenter("×", r, gfx.TextStyle{Size: 10.5, Color: palette.muted})
				if hitButton(canvas, cid, r, state.preferenceText(tabColorCommands[5])) {
					delete(state.tabColors, ctx.doc)
					ctx.state = ctx.state.Dismiss()
				}
			}
		}
		menu.EndContent()
	}
	menu.End()

	selectCtxDoc := func(target *document.Document, pane int) {
		if idx := state.documentIndex(target); idx >= 0 {
			if state.splitEnabled && pane >= 0 {
				state.activatePane(pane)
			}
			state.space.Select(idx)
			state.showInActivePane(target)
		}
	}

	switch {
	case hasPath && canvas.Clicked(copyFullPathID):
		target := ctx.doc
		ctx.state = ctx.state.Dismiss()
		if err := app.SetClipboardText(target.Path); err != nil {
			state.notice = state.tr("Copy failed: ", "复制失败：") + err.Error()
		} else {
			msg := state.tr("Copied full path", "已复制完整路径")
			state.notice = msg
			state.showToast(msg)
		}
	case canvas.Clicked(copyFilenameID):
		target := ctx.doc
		ctx.state = ctx.state.Dismiss()
		if err := app.SetClipboardText(target.Name); err != nil {
			state.notice = state.tr("Copy failed: ", "复制失败：") + err.Error()
		} else {
			msg := state.tr("Copied filename", "已复制文件名")
			state.notice = msg
			state.showToast(msg)
		}
	case hasPath && canvas.Clicked(revealFolderID):
		target := ctx.doc
		ctx.state = ctx.state.Dismiss()
		if state.revealPath == nil {
			state.notice = state.tr("Containing folder is unavailable", "无法打开所在文件夹")
		} else if err := state.revealPath(target.Path); err != nil {
			state.notice = state.tr("Containing folder: ", "打开所在文件夹失败：") + err.Error()
		} else {
			state.notice = state.tr("Opened containing folder", "已打开所在文件夹")
		}
	case hasPath && canvas.Clicked(reloadDiskID):
		target := ctx.doc
		pane := ctx.pane
		ctx.state = ctx.state.Dismiss()
		if idx := state.documentIndex(target); idx >= 0 {
			if state.splitEnabled && pane >= 0 {
				state.activatePane(pane)
			}
			state.space.Select(idx)
			state.showInActivePane(target)
			state.command("Reload from Disk")
		}
	case canvas.Clicked(pinTabID):
		target := ctx.doc
		pane := ctx.pane
		if pane < 0 {
			pane = 0
		}
		ctx.state = ctx.state.Dismiss()
		state.togglePinned(target, pane)
	case canCompare && canvas.Clicked(compareItemID):
		target := ctx.doc
		ctx.state = ctx.state.Dismiss()
		state.compareWithTab(target)
	case canTearOff && canvas.Clicked(moveNewWinID):
		target := ctx.doc
		ctx.state = ctx.state.Dismiss()
		state.cancelMacroForCommand()
		state.moveTabToNewWindow(target)
	case canvas.Clicked(closeItemID):
		target := ctx.doc
		pane := ctx.pane
		ctx.state = ctx.state.Dismiss()
		state.cancelMacroForCommand()
		if pane < 0 {
			if idx := state.documentIndex(target); idx >= 0 {
				state.closeTab(idx)
			}
		} else {
			state.closePaneTab(pane, target)
		}
	case canCloseOthers && canvas.Clicked(closeOthersID):
		target := ctx.doc
		pane := ctx.pane
		ctx.state = ctx.state.Dismiss()
		if idx := state.documentIndex(target); idx >= 0 {
			if state.splitEnabled && pane >= 0 {
				state.activatePane(pane)
			}
			state.space.Select(idx)
			state.showInActivePane(target)
			state.command("Close Other Tabs")
		}
	case canCloseRight && canvas.Clicked(closeRightID):
		target := ctx.doc
		ctx.state = ctx.state.Dismiss()
		state.cancelMacroForCommand()
		state.startBatchTargets(rightTargets, target)
	case hasPath && canvas.Clicked(localHistID):
		target, pane := ctx.doc, ctx.pane
		ctx.state = ctx.state.Dismiss()
		selectCtxDoc(target, pane)
		state.command(localHistoryCommand)
	case hasPath && canvas.Clicked(renameID):
		target, pane := ctx.doc, ctx.pane
		ctx.state = ctx.state.Dismiss()
		selectCtxDoc(target, pane)
		state.command("Rename...")
	case !hasPath && ctx.doc.LargeFile() == nil && canvas.Clicked(renameDraftID):
		target, pane := ctx.doc, ctx.pane
		ctx.state = ctx.state.Dismiss()
		selectCtxDoc(target, pane)
		state.requestRename()
	case ctx.doc.LargeFile() == nil && canvas.Clicked(readOnlyID):
		target, pane := ctx.doc, ctx.pane
		ctx.state = ctx.state.Dismiss()
		selectCtxDoc(target, pane)
		state.command("Read-Only on Current Document")
	case canvas.Clicked(moveOtherID):
		target, pane := ctx.doc, ctx.pane
		ctx.state = ctx.state.Dismiss()
		selectCtxDoc(target, pane)
		state.command("Move to Other View")
	case canvas.Clicked(cloneOtherID):
		target, pane := ctx.doc, ctx.pane
		ctx.state = ctx.state.Dismiss()
		selectCtxDoc(target, pane)
		state.command("Clone to Other View")
	case canvas.Clicked(closeUnmodID):
		ctx.state = ctx.state.Dismiss()
		state.command("Close All Unchanged")
	case canvas.Clicked(tabContextDismissID):
		ctx.state = ctx.state.OutsidePress()
	}
}
