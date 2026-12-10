package main

import (
	"context"
	"errors"
	"sync"
	"vivapad/internal/crashguard"

	"github.com/vivaui/viva/gfx"
	"vivapad/internal/document"
	"vivapad/internal/largefile"
)

const enableLargeEditCommand = "Enable Large File Editing"

var (
	overlayPanelID         = tree.ID(page, "large-overlay-panel")
	overlayHeaderCloseID   = tree.ID(page, "large-overlay-header-close")
	overlayDetailsToggleID = tree.ID(page, "large-overlay-details-toggle")
	overlayEnableID        = tree.ID(page, "large-overlay-enable")
	overlayCancelID        = tree.ID(page, "large-overlay-cancel")
	overlayBackdrop        = tree.ID(page, "large-overlay-backdrop")

	overlayDetailsMu    sync.Mutex
	overlayDetailsState = map[*model]bool{}
)

func (state *model) overlayDetailsExpanded() bool {
	overlayDetailsMu.Lock()
	defer overlayDetailsMu.Unlock()
	return overlayDetailsState[state]
}

func (state *model) setOverlayDetailsExpanded(expanded bool) {
	overlayDetailsMu.Lock()
	defer overlayDetailsMu.Unlock()
	if expanded {
		overlayDetailsState[state] = true
	} else {
		delete(overlayDetailsState, state)
	}
}

type overlaySaveJob struct {
	doc         *document.Document
	work        *document.OverlaySave
	cancel      context.CancelFunc
	done        chan struct{}
	closeAfter  bool
	saveAll     bool
	recoveryErr error
}

func (state *model) overlayModal() bool {
	return state.overlayEnableDoc != nil || state.largeSave != nil || len(state.largeRecovery) > 0
}

func (state *model) canEnableOverlay(doc *document.Document) bool {
	return doc != nil && doc.LargeFile() != nil && !doc.OverlayEditing() &&
		!doc.OverlaySaving() && !state.readOnly[doc] && state.monitors[doc] == nil &&
		state.largeSave == nil && state.largeReplace == nil
}

func (state *model) requestOverlayEdit() {
	doc := state.space.Current()
	var progress largefile.Progress
	if doc.LargeFile() != nil {
		progress = doc.LargeFile().Progress()
	}
	state.requestOverlayEditIndexed(doc, progress)
}

// Accept a single index snapshot so the transition can be checked without
// racing the index worker. Confirmation takes a fresh snapshot independently.
func (state *model) requestOverlayEditIndexed(doc *document.Document, progress largefile.Progress) {
	if !state.canEnableOverlay(doc) {
		state.notice = state.tr("Large-file editing unavailable; stop monitoring and finish other operations first", "大文件编辑不可用；请先停止监控并完成其他操作")
		return
	}
	if !progress.Done {
		state.notice = state.tr("Index not complete; please try again later", "索引尚未完成，请稍候再试")
		return
	}
	state.overlayEnableDoc = doc
	state.setOverlayDetailsExpanded(false)
	state.invalidator.Invalidate()
}

func (state *model) confirmOverlayEdit() {
	var progress largefile.Progress
	if doc := state.overlayEnableDoc; doc != nil && doc.LargeFile() != nil {
		progress = doc.LargeFile().Progress()
	}
	state.confirmOverlayEditIndexed(progress)
}
func (state *model) confirmOverlayEditIndexed(progress largefile.Progress) {
	doc := state.overlayEnableDoc
	state.overlayEnableDoc = nil
	state.setOverlayDetailsExpanded(false)
	if state.documentIndex(doc) < 0 || !state.canEnableOverlay(doc) {
		state.notice = document.ErrLargeFileReadOnly.Error()
		return
	}
	if !progress.Done {
		state.notice = state.tr("Index not complete; please try again later", "索引尚未完成，请稍候再试")
		return
	}
	if err := state.enableOverlayJournal(doc); err != nil {
		state.notice = state.tr("Cannot enable editing: recovery unavailable: ", "无法启用编辑：恢复不可用：") + err.Error()
	} else {
		state.notice = "Large File (Overlay Edit)"
	}
	state.requestEditorCommandFocus()
}

func (state *model) startOverlaySave(doc *document.Document) {
	state.cancelLargeComposition(doc)
	if state.largeSave != nil {
		state.notice = document.ErrOverlaySaveInProgress.Error()
		return
	}
	if state.monitors[doc] != nil || state.readOnly[doc] || state.largeReplace != nil {
		state.notice = document.ErrLargeFileReadOnly.Error()
		return
	}
	work, err := doc.BeginOverlaySave()
	if err != nil {
		state.notice = err.Error()
		return
	}
	state.cancelLargeSearch()
	state.cancelLargeEnd()
	state.cancelLargeCopy()
	ctx, cancel := context.WithCancel(context.Background())
	job := &overlaySaveJob{doc: doc, work: work, cancel: cancel, done: make(chan struct{})}
	state.largeSave = job
	state.notice = state.tr("Saving large file...", "正在保存大文件…")
	wake := state.invalidator.Invalidate
	crashguard.Go(func() {
		work.Run(ctx)
		close(job.done)
		wake()
	})
	state.invalidator.Invalidate()
}

func (state *model) startOverlaySaveAs(doc *document.Document, targetPath string) {
	state.cancelLargeComposition(doc)
	if state.largeSave != nil {
		state.notice = document.ErrOverlaySaveInProgress.Error()
		return
	}
	if state.monitors[doc] != nil || state.readOnly[doc] || state.largeReplace != nil {
		state.notice = document.ErrLargeFileReadOnly.Error()
		return
	}
	absolute, ok := state.saveDestination(doc, targetPath, true)
	if !ok {
		return
	}
	work, err := doc.BeginOverlaySaveAs(absolute)
	if err != nil {
		state.notice = err.Error()
		return
	}
	state.cancelLargeSearch()
	state.cancelLargeEnd()
	state.cancelLargeCopy()
	ctx, cancel := context.WithCancel(context.Background())
	job := &overlaySaveJob{doc: doc, work: work, cancel: cancel, done: make(chan struct{})}
	state.largeSave = job
	state.notice = state.tr("Saving large file as...", "正在另存为大文件…")
	wake := state.invalidator.Invalidate
	journal := state.overlayJournals[doc]
	pathChanged := absolute != doc.Path
	crashguard.Go(func() {
		if err := work.Run(ctx); err == nil && pathChanged && journal != nil {
			// A committed save must finish even if recovery storage is stuck.
			recoveryCtx, recoveryCancel := context.WithTimeout(ctx, overlayShutdownTimeout)
			defer recoveryCancel()
			if job.recoveryErr = journal.flush(recoveryCtx); job.recoveryErr != nil {
				journal.stop()
				select {
				case <-journal.done:
				case <-recoveryCtx.Done():
				}
			}
		}
		close(job.done)
		wake()
	})
	state.invalidator.Invalidate()
}

func (state *model) cancelOverlayDialog() {
	if len(state.largeRecovery) > 0 {
		state.keepLargeRecovery()
		return
	}
	state.overlayEnableDoc = nil
	state.setOverlayDetailsExpanded(false)
	if job := state.largeSave; job != nil {
		job.closeAfter, job.saveAll = false, false
		job.cancel()
		state.notice = state.tr("Canceling large-file save...", "正在取消大文件保存…")
	}
	state.requestEditorCommandFocus()
}

func (state *model) overlaySaveError(err error) string {
	switch {
	case errors.Is(err, largefile.ErrChanged):
		return state.tr("File changed on disk; save refused", "文件已在磁盘上变化，保存被拒绝")
	case errors.Is(err, largefile.ErrInsufficientSpace):
		// The engine includes the exact needed/available byte counts.
		return state.tr("Not enough disk space (needed/available): ", "磁盘空间不足（需要/可用）：") + err.Error()
	case errors.Is(err, context.Canceled):
		return state.tr("Save canceled; changes remain unsaved", "已取消保存；修改仍未保存")
	default:
		return state.tr("Save failed: ", "保存失败：") + err.Error()
	}
}

func (state *model) consumeOverlaySave() {
	job := state.largeSave
	if job == nil {
		return
	}
	select {
	case <-job.done:
		job.cancel()
		err := job.doc.FinishOverlaySave(job.work)
		state.largeSave = nil
		if err != nil {
			state.notice = state.overlaySaveError(err)
			state.invalidator.Invalidate()
			return
		}
		// Both panes must invalidate their windows even when the new index has
		// the same revision/size as the old one.
		delete(state.largeViews, job.doc)
		job.doc.LargeFile().SetWake(state.invalidator.Invalidate)
		state.discardFileResults()
		if job.recoveryErr != nil {
			journal := state.overlayJournals[job.doc]
			if journal != nil {
				select {
				case <-journal.done:
					delete(state.overlayJournals, job.doc)
				default:
					// Retain shutdown ownership until the blocked write releases its locks.
				}
			}
			if overlay := job.doc.Overlay(); overlay != nil {
				overlay.SetObserver(nil)
				overlay.SetSavedObserver(nil)
			}
			job.doc.DisableCleanOverlay()
			state.notice = state.tr("File saved; editing disabled because recovery is unavailable: ", "文件已保存；恢复不可用，已停用编辑：") + job.recoveryErr.Error()
			state.showToast(state.notice)
			state.rememberRecent(job.doc)
			state.requestEditorCommandFocus()
			state.invalidator.Invalidate()
			return
		}
		state.notice = state.tr("Saved ", "已保存 ") + job.doc.Name + state.tr("; save cannot be undone", "；无法撤销保存")
		state.showToast(state.notice)
		state.rememberRecent(job.doc)
		if job.closeAfter && state.pendingClose >= 0 && state.pendingClose < len(state.space.Documents) && state.space.Documents[state.pendingClose] == job.doc {
			state.finishClose(true) // clean and rebased; continue the original gate
		} else if job.saveAll {
			state.command("Save All")
		} else {
			state.requestEditorCommandFocus()
		}
		state.invalidator.Invalidate()
	default:
	}
}

func (state *model) paintOverlayDialog(canvas *gfx.Canvas, size gfx.Size) {
	if len(state.largeRecovery) > 0 {
		state.paintLargeRecovery(canvas, size)
		return
	}
	if !state.overlayModal() {
		state.setOverlayDetailsExpanded(false)
		return
	}
	colors := state.palette()
	surface := state.settingsColors()
	canvas.PushFocusScope(overlayPanelID)
	canvas.TrapFocus(overlayPanelID)
	canvas.SetEscapeTarget(overlayCancelID)
	canvas.PushLayer(9)
	canvas.Fill(gfx.Rect{Width: size.Width, Height: size.Height}, gfx.RGBA(0, 0, 0, .28))
	canvas.HitWithOptions(overlayBackdrop, gfx.Rect{Width: size.Width, Height: size.Height}, state.tr("Large file operation", "大文件操作"), gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})
	canvas.PushLayer(10)

	saving := state.largeSave != nil
	expanded := !saving && state.overlayDetailsExpanded()
	width := min(float32(540), size.Width-24)
	summaryWidth := max(180, width-40)
	title := state.tr("Enable Large File Editing", "启用大文件编辑")
	var summaryLines []string
	var detailItems []string
	if job := state.largeSave; job != nil {
		title = state.tr("Saving large file", "正在保存大文件")
		summaryLines = []string{
			job.doc.Name,
			state.tr("Writing and verifying the whole file in the background...", "正在后台流式写入并校验整个文件…"),
			state.tr("Cancel keeps your edits. A completed save cannot be undone.", "取消将保留修改；已经完成的保存无法撤销。"),
		}
	} else {
		summaryLines = []string{
			state.tr("Edit this large file directly without loading it all into memory. Unsaved edits stay protected by crash recovery.", "可直接编辑此大文件，无需全部载入内存；未保存的修改会安全暂存并支持异常恢复。"),
			state.tr("Saving rewrites the file in the background and clears undo history. Cancel to stay in read-only mode.", "保存时会在后台流式重写文件并清空撤销历史；点击取消可继续以只读模式安全浏览。"),
		}
		detailItems = []string{
			state.tr("• Up to 64 MiB of added edits/undo history and 256 MiB crash recovery journal.", "• 覆盖层支持最多 64 MiB 新增修改（含撤销历史），崩溃恢复日志上限 256 MiB。"),
			state.tr("• Refuses to overwrite if the file changed externally on disk.", "• 若文件在磁盘上被外部程序修改，保存时将自动拦截以防数据丢失。"),
			state.tr("• Save or discard overlay edits before running streaming Replace All or Save As.", "• 执行全文件流式替换或另存为前，请先保存或放弃当前覆盖层修改。"),
			state.tr("• Supports direct typing, CJK/Unicode IME preedit, cut/paste, and atomic undo/redo.", "• 支持视口直接键入、多语种输入法预编辑、剪切粘贴及原子撤销重做。"),
		}
	}

	summaryFont := state.interfaceSize(12)
	wrappedSummary := make([]string, 0, 6)
	for _, para := range summaryLines {
		wrappedSummary = append(wrappedSummary, canvas.WrapLines(nil, para, summaryFont, gfx.WeightRegular, summaryWidth, 3)...)
	}
	const summaryLineH = float32(19)
	const toggleRowH = float32(26)
	const detailLineH = float32(17)
	detailFont := state.interfaceSize(10.5)
	wrappedDetails := make([]string, 0, 8)
	if expanded {
		for _, item := range detailItems {
			wrappedDetails = append(wrappedDetails, canvas.WrapLines(nil, item, detailFont, gfx.WeightRegular, max(160, summaryWidth-20), 2)...)
		}
	}
	contentH := float32(52) + float32(len(wrappedSummary))*summaryLineH + 10
	if !saving {
		contentH += toggleRowH
		if expanded {
			contentH += 14 + float32(len(wrappedDetails))*detailLineH
		}
	}
	height := min(max(float32(196), contentH+52), size.Height-24)
	x, y := (size.Width-width)/2, (size.Height-height)/2
	shell := gfx.Rect{X: x, Y: y, Width: width, Height: height}
	canvas.Elevate(shell, 12, gfx.ShadowLG)
	canvas.RoundedBorder(shell, 12, 1, surface.border, surface.canvas)
	canvas.Block(shell)
	if !saving && canvas.Clicked(overlayBackdrop) {
		state.cancelOverlayDialog()
		canvas.PopLayer()
		canvas.PopLayer()
		canvas.PopFocusScope()
		return
	}

	state.settingsLabel(canvas, title, gfx.Rect{X: x + 20, Y: y + 14, Width: width - 72, Height: 26}, colors.text, 15.5, gfx.WeightSemibold)
	if state.paintDialogHeaderClose(canvas, overlayHeaderCloseID, gfx.Rect{X: x + width - 44, Y: y + 13, Width: 26, Height: 26}, state.tr("Close", "关闭")) {
		state.cancelOverlayDialog()
		canvas.PopLayer()
		canvas.PopLayer()
		canvas.PopFocusScope()
		return
	}

	curY := y + 50
	for _, line := range wrappedSummary {
		if curY+summaryLineH > y+height-50 {
			break
		}
		state.interfaceLabel(canvas, line, gfx.Rect{X: x + 20, Y: curY, Width: summaryWidth, Height: summaryLineH}, colors.text, 12)
		curY += summaryLineH
	}

	if !saving {
		curY += 6
		toggleLabel := state.tr("Technical details", "查看技术细节")
		toggleIcon := rightIcon
		if expanded {
			toggleLabel = state.tr("Hide technical details", "收起技术细节")
			toggleIcon = downIcon
		}
		toggleW := min(summaryWidth, canvas.TextWidth(toggleLabel, state.interfaceSize(11))+28)
		toggleRect := gfx.Rect{X: x + 20, Y: curY, Width: toggleW, Height: 22}
		if canvas.Hovered() == overlayDetailsToggleID {
			canvas.Rounded(toggleRect, 5, surface.btnHoverBg)
		}
		canvas.DrawIcon(toggleIcon, gfx.Rect{X: toggleRect.X + 4, Y: toggleRect.Y + 5, Width: 12, Height: 12}, colors.muted)
		state.interfaceLabel(canvas, toggleLabel, gfx.Rect{X: toggleRect.X + 18, Y: toggleRect.Y, Width: toggleW - 20, Height: 22}, colors.muted, 11)
		canvas.HitWithOptions(overlayDetailsToggleID, toggleRect, toggleLabel, gfx.HitOptions{Role: gfx.RoleButton, Expanded: expanded, Cursor: gfx.PointerCursorHand, SkipFocus: true})
		if canvas.Clicked(overlayDetailsToggleID) {
			state.setOverlayDetailsExpanded(!expanded)
			state.invalidator.Invalidate()
		}
		curY += toggleRowH
		if expanded && len(wrappedDetails) > 0 {
			maxDetailBottom := y + height - 50
			boxH := min(maxDetailBottom-curY, float32(len(wrappedDetails))*detailLineH+12)
			if boxH >= detailLineH+8 {
				detailBox := gfx.Rect{X: x + 20, Y: curY, Width: summaryWidth, Height: boxH}
				canvas.RoundedBorder(detailBox, 8, 1, surface.border, surface.tile)
				dy := detailBox.Y + 6
				for _, line := range wrappedDetails {
					if dy+detailLineH > detailBox.Y+detailBox.Height-4 {
						break
					}
					state.interfaceLabel(canvas, line, gfx.Rect{X: detailBox.X + 10, Y: dy, Width: detailBox.Width - 20, Height: detailLineH}, colors.muted, 10.5)
					dy += detailLineH
				}
			}
		}
	}

	cancelLabel := state.tr("Cancel", "取消")
	enableLabel := state.tr("Enable Editing", "启用编辑")
	cancelW := state.settingsButtonWidth(canvas, cancelLabel)
	enableW := state.settingsButtonWidth(canvas, enableLabel)
	footerY := y + height - 42
	if !saving {
		// Secondary (Cancel) on the left, Primary (Enable Editing) on the right.
		enableRect := gfx.Rect{X: x + width - 20 - enableW, Y: footerY, Width: enableW, Height: 28}
		cancelRect := gfx.Rect{X: enableRect.X - 8 - cancelW, Y: footerY, Width: cancelW, Height: 28}
		if state.settingsButton(canvas, overlayCancelID, cancelRect, cancelLabel, false) {
			state.cancelOverlayDialog()
			canvas.PopLayer()
			canvas.PopLayer()
			canvas.PopFocusScope()
			return
		}
		if state.settingsButton(canvas, overlayEnableID, enableRect, enableLabel, true) {
			state.confirmOverlayEdit()
			canvas.PopLayer()
			canvas.PopLayer()
			canvas.PopFocusScope()
			return
		}
	} else {
		cancelRect := gfx.Rect{X: x + width - 20 - cancelW, Y: footerY, Width: cancelW, Height: 28}
		if state.settingsButton(canvas, overlayCancelID, cancelRect, cancelLabel, false) {
			state.cancelOverlayDialog()
			canvas.PopLayer()
			canvas.PopLayer()
			canvas.PopFocusScope()
			return
		}
	}
	canvas.PopLayer()
	canvas.PopLayer()
	canvas.PopFocusScope()
}
