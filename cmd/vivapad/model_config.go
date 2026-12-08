package main

import (
	"runtime"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/assets"
	"vivapad/internal/crashguard"
	"vivapad/internal/document"
)

func primary() gfx.Modifiers {
	if runtime.GOOS == "darwin" {
		return gfx.ModifierMeta
	}
	return gfx.ModifierControl
}

func newConfig(state *model) app.Config {
	if state != nil {
		state.customTitlebar = true
	}
	clearColor := classicPalette.editorBackground
	var controls func() app.WindowControlsStyle
	if state != nil {
		clearColor = state.effectivePalette().editorBackground
		controls = state.windowControlsStyle
	}
	config := app.Config{
		Tree: &tree, Title: "VivaPad", Width: 1280, Height: 800,
		MinWidth: 640, MinHeight: 400,
		WindowMode:     app.WindowCustomTitlebar,
		TitlebarHeight: customTitlebarHeightFor(state, false),
		ClearColor: app.Color{
			Red: float64(clearColor.Red), Green: float64(clearColor.Green),
			Blue: float64(clearColor.Blue), Alpha: float64(clearColor.Alpha),
		},
		WindowControls: controls,
		Invalidator:    &state.invalidator,
		Icon:           assets.WindowIcon(),
	}
	config.Paint = func(canvas *gfx.Canvas, size gfx.Size) {
		// Numbered tabs, tab cycling and split-tab clicks can update paneDocs
		// directly. Settle whole-document selection before painting the new owner.
		state.leaveLargeDocument(state.paneDocument(state.activePane))
		state.beginThemeFrame()
		state.paint(canvas, size)
		// Tab hit handling can select the new owner during paint itself.
		state.leaveLargeDocument(state.paneDocument(state.activePane))
	}
	config.OnActivate = func() {
		state.gitStatus.invalidate()
		state.refreshHexView()
		if state.recoveryWriter != nil {
			if err, _ := state.recoveryWriter.Status(); err != nil {
				state.queueRecovery(true)
			}
		}
		state.invalidator.Invalidate()
	}
	config.OnFullscreen = state.observeFullscreen
	config.OnDeactivate = func() gfx.EventResult {
		state.autoSaveOnDeactivate()
		state.cancelLargeCompositionsExcept(nil, -1)
		return gfx.EventResult{Repaint: true}
	}
	config.TextInput = func(context app.TextInputContext) *app.TextInput {
		input := state.resolveTextInput(context)
		state.reconcileTextOwner(context.ID, input)
		if input == nil || input.DisableIME || input.OnEvent == nil || context.ID != editorID && context.ID != rightEditorID {
			return input
		}
		editor, generation := state.compositionOwner.editor, state.compositionGeneration
		// Large inputs own an opaque identity and stale-callback guard themselves;
		// there is deliberately no document Editor to snapshot here.
		if editor == nil {
			return input
		}
		onEvent := input.OnEvent
		input.OnEvent = func(event app.TextEvent) (app.TextState, error) {
			if event.CompositionPhase != text.CompositionNone &&
				(state.compositionOwner.target != context.ID || state.compositionOwner.editor != editor || state.compositionGeneration != generation) {
				return app.TextStateOf(editor), nil
			}
			return onEvent(event)
		}
		return input
	}
	config.OnPointer = state.handlePointer
	config.OnScroll = state.handleScroll
	config.OnFileDrop = state.handleFileDrop
	config.OnShortcut = state.handleShortcut
	config.OnKey = state.handleKey
	config.OnCloseRequest = state.handleCloseRequest
	config.OnWake = state.handleWake
	config.OnClosed = state.handleClosed
	return config
}

func (state *model) handleFileDrop(event gfx.FileDropEvent) gfx.EventResult {
	if state.overlayModal() {
		return gfx.EventResult{}
	}
	if state.hexView != nil || state.mapper != nil || state.m5 != nil || state.batchConvert != nil || state.nppImport != nil || state.commandPalette != nil {
		return gfx.EventResult{}
	}
	if state.saveSessionOptionsOpen || state.columnDialogOpen || state.preferencesOpen || state.runDialogOpen || state.summaryOpen || state.helpMode != noHelp || state.feedback.open || state.onboarding.open || state.sharePackUI.open || (state.logMergeUI != nil && state.logMergeUI.open) || (state.extensions != nil && state.extensions.open) || (state.snippetsUI != nil && state.snippetsUI.open) || (state.localHistoryUI != nil && state.localHistoryUI.open) || (state.draftTrashUI != nil && state.draftTrashUI.open) || (state.timeSliceUI != nil && state.timeSliceUI.open) || (state.clipboardRingUI != nil && state.clipboardRingUI.open) || state.byteRangeOpen || state.webSearchOpen || state.pendingClose >= 0 || state.pendingReload >= 0 || state.filesDialogOpen || state.replaceConfirmOpen || state.largeReplaceConfirmOpen || state.renameDoc != nil || state.renamePlan != nil || state.pendingTrash != nil || state.dateTimeDialogOpen || state.hashDialogOpen || state.windowsDialogOpen {
		return gfx.EventResult{}
	}
	if event.Phase == gfx.FileDropDrop {
		if pane := paneForTarget(event.Target); pane >= 0 {
			state.activatePane(pane)
		}
		if state.openDocumentPaths(event.Paths) {
			if state.recentOpen {
				// Opening files can replace the row under a held menu click.
				state.menuOpen, state.recentOpen = -1, false
			}
			return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}
		}
	}
	return gfx.EventResult{Handled: true, Repaint: event.Phase == gfx.FileDropDrop}
}

func (state *model) handleCloseRequest(allow func()) {
	if state.overlayModal() {
		state.notice = state.tr("Finish or cancel the large-file operation before closing", "请先完成或取消大文件操作，再关闭窗口")
		state.invalidator.Invalidate()
		return
	}
	if state.hexView != nil {
		state.closeHexView()
		state.invalidator.Invalidate()
		return
	}
	if state.commandPalette != nil {
		state.closeCommandPalette()
		state.requestEditorCommandFocus()
		return
	}
	if state.nppImport != nil {
		state.closeNPPImportDialog()
		return
	}
	if state.batchConvert != nil {
		state.closeBatchConvertDialog()
		return
	}
	if state.m5 != nil {
		state.closeM5Dialog()
		return
	}
	if state.mapper != nil {
		state.closeShortcutMapper()
		return
	}
	if state.allowClose != nil {
		return
	}
	if state.saveSessionOptionsOpen {
		state.notice = "Finish or cancel Save Session before closing"
		state.invalidator.Invalidate()
		return
	}
	if state.columnDialogOpen {
		state.notice = "Finish or cancel Column Editor before closing"
		state.invalidator.Invalidate()
		return
	}
	if state.preferencesOpen {
		state.notice = "Close Preferences before exiting"
		state.invalidator.Invalidate()
		return
	}
	if state.localHistoryUI != nil && state.localHistoryUI.open {
		state.notice = state.tr("Close Local History before exiting", "请先关闭本地历史记录窗口后再退出")
		state.invalidator.Invalidate()
		return
	}
	if state.draftTrashUI != nil && state.draftTrashUI.open {
		state.notice = state.tr("Close Closed Drafts before exiting", "请先关闭草稿回收站窗口后再退出")
		state.invalidator.Invalidate()
		return
	}
	if state.timeSliceUI != nil && state.timeSliceUI.open {
		state.notice = state.tr("Close Slice Log by Time Window before exiting", "请先关闭按时间窗截取日志窗口后再退出")
		state.invalidator.Invalidate()
		return
	}
	if state.clipboardRingUI != nil && state.clipboardRingUI.open {
		state.notice = state.tr("Close Clipboard History before exiting", "请先关闭剪贴板历史窗口后再退出")
		state.invalidator.Invalidate()
		return
	}
	if state.snippetsUI != nil && state.snippetsUI.open {
		state.notice = state.tr("Close Code Snippets before exiting", "请先关闭代码片段库后再退出")
		state.invalidator.Invalidate()
		return
	}
	if state.extensions != nil && state.extensions.open {
		state.notice = state.tr("Close Extensions before exiting", "请先关闭扩展管理窗口后再退出")
		state.invalidator.Invalidate()
		return
	}
	if state.sharePackUI.open {
		state.notice = state.tr("Close Share Pack & Sync before exiting", "请先关闭团队配置分享窗口后再退出")
		state.invalidator.Invalidate()
		return
	}
	if state.logMergeUI != nil && state.logMergeUI.open {
		state.notice = state.tr("Close Merge Logs before exiting", "请先关闭多日志合并窗口后再退出")
		state.invalidator.Invalidate()
		return
	}
	if state.runDialogOpen {
		state.notice = "Finish or cancel Run before closing"
		state.invalidator.Invalidate()
		return
	}
	if state.renameDoc != nil || state.renamePlan != nil {
		state.notice = "Finish or cancel Rename before closing"
		state.invalidator.Invalidate()
		return
	}
	if state.pendingTrash != nil {
		state.notice = "Finish or cancel Move to Recycle Bin before closing"
		state.invalidator.Invalidate()
		return
	}
	if state.batchActive {
		state.notice = "Finish or cancel the batch close before exiting"
		state.invalidator.Invalidate()
		return
	}
	if state.pendingReload >= 0 {
		state.notice = "Finish or cancel Reload from Disk before closing"
		state.invalidator.Invalidate()
		return
	}
	if state.replaceConfirmOpen {
		state.notice = "Finish or cancel Replace in Files before closing"
		state.invalidator.Invalidate()
		return
	}
	if state.largeReplaceConfirmOpen {
		state.notice = "Finish or cancel large file replacement before closing"
		state.invalidator.Invalidate()
		return
	}
	state.closingDocs = append(state.closingDocs[:0], state.space.Documents...)
	state.closingTabSettings = nil
	state.closingActive = state.space.Current()
	state.closingPaneDocs, state.closingSplit = state.paneDocs, state.splitEnabled
	state.closingActivePane, state.closingDivider = state.activePane, state.splitRatio
	state.closingOwners = make(map[*document.Document]int, len(state.paneOwner))
	for doc, pane := range state.paneOwner {
		state.closingOwners[doc] = pane
	}
	state.continueWindowClose(allow)
}

func (state *model) handleWake() {
	state.consumeOverlaySave()
	state.observeOverlayJournalErrors()
	if state.overlayModal() {
		return
	}
	state.consumeHexSearch()
	state.consumeNPPImportJob()
	if dialog := state.nppImport; dialog != nil && dialog.job != nil && dialog.job.applying {
		return
	}
	state.consumeScheduledUpdate()
	state.consumePaletteIndex()
	state.consumeBatchJob()
	state.consumeFileSearch()
	state.consumeLargeSearch()
	state.consumeLogFilter()
	state.consumeTimeSlice()
	state.consumeExtensionResult()
	state.consumeLargeEnd()
	state.consumeLargeCopy()
	state.consumeLargeReplace()
	state.consumeFolderChanges()
	state.consumeMonitorChanges()
	state.consumeExternalChanges()
	state.observeRecoveryError()
	state.consumeUpdate()
}

func (state *model) handleClosed() {
	if state.globalHotkeyHandle != nil {
		_ = state.globalHotkeyHandle.Close()
		state.globalHotkeyHandle = nil
	}
	if state.unregisterCrashHook != nil {
		state.unregisterCrashHook()
		state.unregisterCrashHook = nil
	}
	state.cancelLogFilterJob()
	state.cancelTimeSliceJob()
	state.closeExtensionsRuntime()
	state.shutdownOverlayJournals()
	closingSave := state.largeSave
	state.largeSave, state.overlayEnableDoc = nil, nil
	if closingSave != nil {
		closingSave.cancel()
		crashguard.Go(func() {
			<-closingSave.done
			_ = closingSave.doc.FinishOverlaySave(closingSave.work)
			_ = closingSave.doc.Close()
		})
	}
	if state.hexView != nil {
		state.hexView.dispose()
		state.hexView = nil
	}
	if dialog := state.nppImport; dialog != nil && dialog.job != nil {
		job := dialog.job
		state.nppImport = nil
		crashguard.Go(func() {
			<-job.done
			if job.reply.writer != nil {
				job.reply.writer.close()
			}
		})
	}
	state.closeCommandPalette()
	if dialog := state.batchConvert; dialog != nil && dialog.job != nil {
		dialog.job.cancel()
	}
	state.closeUpdates()
	state.cleanupAllCompressedArchives()
	state.cleanupMergedLogTemps()
	state.unwatchAppearance()
	state.nativeThemeChoice = ""
	state.cancelFileSearch()
	state.cancelLargeSearch()
	state.cancelLargeEnd()
	state.cancelLargeCopy()
	if state.largeReplace != nil && state.largeReplace.cancel != nil {
		state.largeReplace.cancel()
	}
	state.stopFolderWatching()
	state.stopAllMonitors()
	if watcher := state.externalWatcher; watcher != nil {
		state.externalWatcher = nil
		closeFileWatcher(watcher.close)
	}
	clear(state.externalBindings)
	clear(state.externalChanges)
	for _, doc := range state.space.Documents {
		if closingSave != nil && closingSave.doc == doc {
			continue
		}
		_ = doc.Close()
	}
	if state.recoveryWriter != nil {
		state.recoveryWriter.Wait()
	}
}
