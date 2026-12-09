package main

import (
	"fmt"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/nppimport"
)

var (
	nppPanelID         = tree.ID(page, "npp-import")
	nppRootID          = tree.ID(page, "npp-import-root")
	nppBrowseID        = tree.ID(page, "npp-import-browse")
	nppLoadID          = tree.ID(page, "npp-import-load")
	nppApplyID         = tree.ID(page, "npp-import-apply")
	nppCloseID         = tree.ID(page, "npp-import-close")
	nppHeaderCloseID   = tree.ID(page, "npp-import-header-close")
	nppListID          = tree.ID(page, "npp-import-list")
	nppPrevID          = tree.ID(page, "npp-import-previous")
	nppNextID          = tree.ID(page, "npp-import-next")
	nppThemePrevID     = tree.ID(page, "npp-import-theme-previous")
	nppThemeNextID     = tree.ID(page, "npp-import-theme-next")
	nppPolicyChoices   = tree.Sub(page, tree.Name("npp-import-policy"))
	nppDetectedChoices = tree.Sub(page, tree.Name("npp-import-detected"))
	nppRows            = tree.Sub(page, tree.Name("npp-import-rows"))
)

func (state *model) paintNPPImport(canvas *gfx.Canvas, size gfx.Size) {
	dialog := state.nppImport
	dialog.readFields()
	palette := state.palette()
	busy := dialog.job != nil
	closeID := nppHeaderCloseID
	if busy && dialog.job.applying {
		closeID = gfx.ID{}
	}
	panel, closeShell, closed := state.beginModalShell(canvas, size, modalShellSpec{
		PanelID:       nppPanelID,
		EscapeID:      nppCloseID,
		HeaderCloseID: closeID,
		BackdropLabel: state.preferenceText(nppImportCommand),
		Title:         state.preferenceText(nppImportCommand),
		Width:         min(float32(820), size.Width-20),
		Height:        min(float32(580), size.Height-20),
		BaseLayer:     5,
		TrapFocus:     true,
		OnClose:       func() { state.closeNPPImportDialog() },
	})
	if closed {
		return
	}
	defer closeShell()
	inner := panel.Inset(gfx.All(14))
	left, top, right := inner.X, inner.Y, inner.X+inner.Width
	row := func(y, h float32) gfx.Rect { return gfx.Rect{X: left, Y: y, Width: inner.Width, Height: h} }
	line := top + 31
	state.paintBatchField(canvas, gfx.Rect{X: left, Y: line, Width: inner.Width - 100, Height: 25}, nppRootID, state.tr("Notepad++ configuration directory", "Notepad++ 配置目录"), state.tr("Paste or type a directory path", "粘贴或输入目录路径"), nppImportText(dialog.root.String()), busy)
	if palette.m5Button(canvas, nppBrowseID, gfx.Rect{X: right - 92, Y: line, Width: 92, Height: 25}, state.tr("Browse…", "选择目录…"), busy) {
		canvas.AfterPaint(state.browseNPPImport)
	}
	if dialog.focus {
		canvas.RequestFocusOnce(nppRootID)
		dialog.focus = false
	}
	line += 30
	for i, path := range dialog.detected {
		if palette.m5Button(canvas, nppDetectedChoices.At(i), row(line, 23), state.tr("Detected: ", "检测到：")+nppImportText(path), busy) {
			dialog.root = text.NewEditor(path)
			dialog.readFields()
		}
		line += 27
	}
	policy := state.paintBatchChoices(canvas, inner, line, state.tr("Conflicts", "冲突策略"), nppPolicyChoices, []string{state.tr("Skip", "跳过"), state.tr("Overwrite", "覆盖"), state.tr("Rename", "重命名")}, int(dialog.policy), busy || dialog.result != nil)
	dialog.policy = nppimport.ConflictPolicy(policy)
	line += 29
	if dialog.plan != nil && len(dialog.plan.Themes) > 0 {
		count := len(dialog.plan.Themes)
		state.interfaceLabel(canvas, state.tr("Theme", "主题"), gfx.Rect{X: left, Y: line, Width: 92, Height: 24}, palette.muted, 12)
		if palette.m5Button(canvas, nppThemePrevID, gfx.Rect{X: left + 96, Y: line, Width: 26, Height: 24}, "<", busy || dialog.result != nil || count < 2) {
			dialog.theme = (dialog.theme + count - 1) % count
		}
		label := fmt.Sprintf("%d / %d · %s", dialog.theme+1, count, nppImportText(dialog.plan.Themes[dialog.theme].Name))
		state.interfaceLabel(canvas, label, gfx.Rect{X: left + 130, Y: line, Width: inner.Width - 164, Height: 24}, palette.text, 12)
		if palette.m5Button(canvas, nppThemeNextID, gfx.Rect{X: right - 26, Y: line, Width: 26, Height: 24}, ">", busy || dialog.result != nil || count < 2) {
			dialog.theme = (dialog.theme + 1) % count
		}
		line += 29
	}
	state.interfaceLabel(canvas, state.nppImportSummary(dialog), row(line, 24), palette.accent, 12)
	line += 27
	footer := inner.Y + inner.Height - 27
	msgGap, msgOff, bkpOff := float32(96), float32(64), float32(39)
	if inner.Height < 360 {
		msgGap, msgOff, bkpOff = 70, 48, 26
	}
	list := row(line, max(0, footer-line-msgGap))
	state.paintNPPImportList(canvas, list, dialog)
	messageColor := palette.muted
	if dialog.err != nil {
		messageColor = palette.diff[0]
	}
	state.interfaceLabel(canvas, dialog.message, row(footer-msgOff, 22), messageColor, 11)
	if dialog.backupDir != "" {
		state.interfaceLabel(canvas, state.tr("Backup: ", "备份目录：")+nppImportText(dialog.backupDir), row(footer-bkpOff, 22), palette.text, 11)
	}
	if state.paintDialogButton(canvas, nppLoadID, gfx.Rect{X: left, Y: footer, Width: 145, Height: 27}, state.tr("Load Preview (Dry Run)", "加载预览（不修改）"), false, busy || dialog.directory == "") {
		state.loadNPPImport()
	}
	// Secondary action (Close) on left, primary action (Import) on right.
	if state.paintDialogButton(canvas, nppCloseID, gfx.Rect{X: right - 190, Y: footer, Width: 72, Height: 27}, state.tr("Close", "关闭"), false, busy && dialog.job.applying) {
		state.closeNPPImportDialog()
	}
	if state.paintDialogButton(canvas, nppApplyID, gfx.Rect{X: right - 110, Y: footer, Width: 110, Height: 27}, state.tr("Import", "导入"), true, !dialog.canApply()) {
		state.applyNPPImport()
	}
}

func (state *model) paintNPPImportList(canvas *gfx.Canvas, bounds gfx.Rect, dialog *nppImportDialog) {
	palette := state.palette()
	const rowHeight = 23
	rows := dialog.rows
	if dialog.result != nil {
		rows = nil
		for _, kind := range dialog.result.Completed {
			rows = append(rows, nppimport.Item{Kind: kind, Name: state.nppKindLabel(kind), Reason: state.tr("Completed", "已完成"), Status: nppimport.Importable})
		}
		for _, kind := range dialog.result.Pending {
			reason := state.tr("Pending", "待处理")
			if kind == dialog.result.Failed {
				reason = state.tr("Failed; step may be partially written", "失败，此步骤可能部分写入")
			}
			rows = append(rows, nppimport.Item{Kind: kind, Name: state.nppKindLabel(kind), Reason: reason, Status: nppimport.Skipped})
		}
		rows = append(rows, dialog.result.Resolutions...)
	}
	dialog.visible = max(1, int((bounds.Height-rowHeight)/rowHeight))
	total := len(rows)
	dialog.offset = min(max(0, dialog.offset), max(0, total-dialog.visible))
	canvas.Border(bounds, 1, palette.border, palette.inputBackground)
	canvas.HitWithOptions(nppListID, bounds, state.tr("Import preview", "导入预览"), gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})
	canvas.Clip(bounds)
	header := gfx.Rect{X: bounds.X + 1, Y: bounds.Y + 1, Width: bounds.Width - 2, Height: rowHeight}
	canvas.Fill(header, palette.toolbar)
	nameWidth := bounds.Width * .40
	state.interfaceLabel(canvas, state.tr("Status / Name", "状态 / 名称"), gfx.Rect{X: header.X + 5, Y: header.Y, Width: nameWidth - 10, Height: rowHeight}, palette.muted, 11)
	state.interfaceLabel(canvas, state.tr("Reason", "原因"), gfx.Rect{X: header.X + nameWidth, Y: header.Y, Width: header.Width - nameWidth - 5, Height: rowHeight}, palette.muted, 11)
	for i := dialog.offset; i < min(total, dialog.offset+dialog.visible); i++ {
		item := rows[i]
		id := nppRows.At(i)
		area := gfx.Rect{X: bounds.X + 1, Y: bounds.Y + rowHeight*float32(i-dialog.offset+1), Width: bounds.Width - 2, Height: rowHeight}
		if canvas.Hovered() == id || dialog.selected == i {
			canvas.Fill(area, palette.hover)
		}
		name, reason := nppImportText(item.Name), state.nppImportReason(item.Reason)
		status := state.nppStatusLabel(item.Status)
		if dialog.result != nil {
			if i < len(dialog.result.Completed) {
				status = state.tr("Completed", "已完成")
			} else if i < len(dialog.result.Completed)+len(dialog.result.Pending) {
				status = state.tr("Pending", "待处理")
				if item.Kind == dialog.result.Failed {
					status = state.tr("Failed", "失败")
				}
			}
		}
		title := status + " · " + name
		state.interfaceLabel(canvas, canvas.FitLine(title, state.interfaceSize(11), gfx.WeightRegular, nameWidth-10), gfx.Rect{X: area.X + 5, Y: area.Y, Width: nameWidth - 10, Height: rowHeight}, palette.text, 11)
		state.interfaceLabel(canvas, canvas.FitLine(reason, state.interfaceSize(11), gfx.WeightRegular, area.Width-nameWidth-8), gfx.Rect{X: area.X + nameWidth, Y: area.Y, Width: area.Width - nameWidth - 8, Height: rowHeight}, palette.muted, 11)
		canvas.HitWithOptions(id, area, title, gfx.HitOptions{Role: gfx.RoleButton, Hint: nppImportText(name + " · " + reason)})
		if canvas.Clicked(id) {
			dialog.selected = i
		}
	}
	canvas.Unclip()
	bottom := bounds.Y + bounds.Height + 3
	if dialog.selected >= 0 && dialog.selected < total {
		item := rows[dialog.selected]
		state.interfaceLabel(canvas, nppImportText(item.Name+": "+state.nppImportReason(item.Reason)), gfx.Rect{X: bounds.X, Y: bottom, Width: bounds.Width - 70, Height: 22}, palette.text, 11)
	}
	if state.paintBatchPager(canvas, nppPrevID, gfx.Rect{X: bounds.X + bounds.Width - 58, Y: bottom, Width: 26, Height: 22}, upIcon, state.tr("Previous page", "上一页"), dialog.offset == 0) {
		dialog.offset = max(0, dialog.offset-dialog.visible)
	}
	if state.paintBatchPager(canvas, nppNextID, gfx.Rect{X: bounds.X + bounds.Width - 29, Y: bottom, Width: 26, Height: 22}, downIcon, state.tr("Next page", "下一页"), dialog.offset+dialog.visible >= total) {
		dialog.offset = min(max(0, total-dialog.visible), dialog.offset+dialog.visible)
	}
}
