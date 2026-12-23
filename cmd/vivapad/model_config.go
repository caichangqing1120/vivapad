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
		Delivery:       &state.delivery,
		Icon:           assets.WindowIcon(),
	}
	config.Paint = func(canvas *gfx.Canvas, size gfx.Size) {
		// Numbered tabs, tab cycling and split-tab clicks can update paneDocs
		// directly. Settle whole-document selection before painting the new owner.
		state.leaveLargeDocument(state.paneDocument(state.activePane))
		state.beginThemeFrame()
		completed := false
		state.beginPaintFrame()
		defer func() {
			if !completed {
				state.abortPaintFrame()
			}
		}()
		state.paint(canvas, size)
		completed = true
		// Tab hit handling can select the new owner during paint itself.
		state.leaveLargeDocument(state.paneDocument(state.activePane))
		state.endPaintFrame(canvas)
	}
	config.OnShow = state.removeNoteTray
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
	if state.blocksFileDrop() {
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
	if state.handleModalCloseRequest() {
		return
	}
	state.closingDocs = append(state.closingDocs[:0], state.space.Documents...)
	state.closingTabSettings = nil
	state.closingActive = state.space.Current()
	state.closingPaneDocs, state.closingSplit, state.closingSplitHorizontal = state.paneDocs, state.splitEnabled, state.splitHorizontal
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
	state.consumeOpenSearch()
	state.consumeLogMergeResult()
	state.consumeCSVStatsResult()
	state.consumeLargeSearch()
	state.consumeLogFilter()
	state.consumeLogJSONTrack()
	state.consumePipelineResult()
	state.consumeTimeSlice()
	state.consumeLargeExtract()
	state.consumeArchiveMerge()
	state.consumeExtensionResult()
	state.consumeLargeEnd()
	state.consumeLargeCopy()
	state.consumeLargeReplace()
	state.consumeFolderChanges()
	state.consumeMonitorChanges()
	state.consumeExternalChanges()
	state.observeRecoveryError()
	state.consumeUpdate()
	state.runMaintenancePassFromWake()
}

func (state *model) handleClosed() {
	state.removeNoteTray()
	state.fireAllLaunchWaiters()
	if state.launchServer != nil {
		_ = state.launchServer.Close()
		state.launchServer = nil
	}
	if state.globalHotkeyHandle != nil {
		_ = state.globalHotkeyHandle.Close()
		state.globalHotkeyHandle = nil
	}
	if state.unregisterCrashHook != nil {
		state.unregisterCrashHook()
		state.unregisterCrashHook = nil
	}
	state.cancelOpenSearch()
	state.cancelLogMerge()
	state.cancelCSVStats()
	state.cancelLogFilterJob()
	state.cancelLogJSONTrack()
	state.cancelPipelineJob()
	state.cancelTimeSliceJob()
	state.cancelLargeExtract()
	state.cancelArchiveMerge()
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
	state.nativeAppearanceMode = ""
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
	state.shutdownLightRecovery(false)
	state.releaseActionQueue()
}
