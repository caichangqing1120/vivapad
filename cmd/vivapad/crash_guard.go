package main

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"vivapad/internal/buildinfo"
	"vivapad/internal/crashguard"
	"vivapad/internal/external"
	"vivapad/internal/recovery"
)

const crashBannerHeight float32 = 34

var (
	crashBannerCopyID    = tree.ID(page, "crash-banner-copy")
	crashBannerFolderID  = tree.ID(page, "crash-banner-folder")
	crashBannerDismissID = tree.ID(page, "crash-banner-dismiss")

	crashSnapshotHookMu    sync.Mutex
	crashSnapshotHookID    uint64
	crashSnapshotHookUnreg func()
)

type crashBannerState struct {
	visible        bool
	recoveredCount int
	reportDir      string
	latestReport   crashguard.Report
	reportCount    int
}

func currentBuildCrashMeta() crashguard.Meta {
	return crashguard.Meta{
		Version: buildinfo.Version,
		Commit:  buildinfo.Commit,
		Channel: buildinfo.Channel,
	}
}

func (state *model) crashDir() string {
	if state == nil {
		return ""
	}
	if state.crashDirOverride != "" {
		return state.crashDirOverride
	}
	if state.sessionPath != "" {
		return filepath.Join(filepath.Dir(state.sessionPath), "crashes")
	}
	return ""
}

func (state *model) initCrashGuard() {
	if state == nil {
		return
	}
	dir := state.crashDir()
	if dir == "" {
		return
	}
	crashguard.Install(dir, currentBuildCrashMeta())
	if state.unregisterCrashHook != nil {
		state.unregisterCrashHook()
	}
	// Each process owns a single active crash-guard session (mirroring
	// crashguard.Install and SetWorkerPanicHandler). Replacing any prior
	// emergency-snapshot hook prevents abandoned test/session models from
	// leaking memory or exhausting the 2s panic flush budget ahead of the
	// active window.
	crashSnapshotHookMu.Lock()
	if crashSnapshotHookUnreg != nil {
		crashSnapshotHookUnreg()
		crashSnapshotHookUnreg = nil
	}
	unregHook := crashguard.RegisterEmergencyHook("emergency-snapshot", state.emergencySnapshot)
	crashSnapshotHookID++
	myHookID := crashSnapshotHookID
	crashSnapshotHookUnreg = unregHook
	crashSnapshotHookMu.Unlock()

	inv := &state.invalidator
	prevWorker := crashguard.SetWorkerPanicHandler(func(summary, reportPath string) {
		if reportPath != "" {
			_ = crashguard.MarkAllRead(filepath.Dir(reportPath))
		}
		msg := summary
		if msg == "" {
			msg = "background task failed"
		}
		state.workerPanicNotice.Store(&msg)
		inv.Invalidate()
	})
	state.unregisterCrashHook = func() {
		unregHook()
		crashSnapshotHookMu.Lock()
		if crashSnapshotHookID == myHookID {
			crashSnapshotHookUnreg = nil
		}
		crashSnapshotHookMu.Unlock()
		crashguard.SetWorkerPanicHandler(prevWorker)
	}
	state.refreshCrashBanner()
}

func (state *model) consumeWorkerPanicNotice() {
	if state == nil {
		return
	}
	msg := state.workerPanicNotice.Swap(nil)
	if msg == nil {
		return
	}
	text := state.tr("Background task recovered from error: ", "后台任务发生异常并已隔离恢复：") + *msg
	state.notice = text
	state.showToast(text)
}

func (state *model) refreshCrashBanner() {
	dir := state.crashDir()
	if dir == "" {
		return
	}
	reports, err := crashguard.UnreadReports(dir)
	if err != nil || len(reports) == 0 {
		state.crashBanner = crashBannerState{}
		return
	}
	recovered := state.recoveredDocCount
	if recovered == 0 {
		for _, doc := range state.space.Documents {
			if doc.Recovered() {
				recovered++
			}
		}
	}
	state.crashBanner = crashBannerState{
		visible:        true,
		recoveredCount: recovered,
		reportDir:      dir,
		latestReport:   reports[0],
		reportCount:    len(reports),
	}
}

// emergencySnapshot synchronously flushes dirty in-memory recovery buffers and
// active large-file overlay journals inside the panic handler's timeout budget.
func (state *model) emergencySnapshot() {
	if state == nil || state.closingAccepted {
		return
	}
	if state.recoveryPath != "" {
		snap := state.currentRecovery()
		if len(snap.Tabs) > 0 {
			_ = recovery.Save(state.recoveryPath, snap)
		}
	}
	if len(state.overlayJournals) > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 350*time.Millisecond)
		defer cancel()
		for _, j := range state.overlayJournals {
			if j != nil {
				_ = j.flush(ctx)
			}
		}
	}
}

func (state *model) dismissCrashBanner() {
	if state.crashBanner.reportDir != "" {
		_ = crashguard.MarkAllRead(state.crashBanner.reportDir)
	}
	state.crashBanner.visible = false
	state.invalidator.Invalidate()
}

func (state *model) copyLatestCrashReport() {
	if state.crashBanner.latestReport.Content == "" {
		return
	}
	if err := app.SetClipboardText(state.crashBanner.latestReport.Content); err != nil {
		state.notice = state.tr("Copy failed: ", "复制失败：") + err.Error()
		return
	}
	state.showToast(state.tr("Crash report copied to clipboard", "崩溃报告已复制到剪贴板，可直接粘贴到群里"))
}

func (state *model) openCrashReportFolder() {
	dir := state.crashBanner.reportDir
	if dir == "" {
		return
	}
	if state.openFolderFn != nil {
		_ = state.openFolderFn(dir)
		return
	}
	if err := external.OpenFolder(dir); err != nil {
		state.notice = state.tr("Open folder failed: ", "打开目录失败：") + err.Error()
	}
}

func (state *model) crashBannerActive(postIt bool) bool {
	return state != nil && state.crashBanner.visible && !state.distractionFree && !postIt
}

func (state *model) paintCrashBanner(canvas *gfx.Canvas, width, y float32) {
	palette := state.palette()
	bounds := gfx.Rect{X: 0, Y: y, Width: width, Height: crashBannerHeight}
	bg := gfx.RGB24(0xfffbeb)
	border := gfx.RGB24(0xf59e0b)
	ink := gfx.RGB24(0x78350f)
	if state.isDarkTheme() {
		bg = gfx.RGB24(0x2c2210)
		border = gfx.RGB24(0xb45309)
		ink = gfx.RGB24(0xfde68a)
	}
	canvas.Fill(bounds, bg)
	canvas.Fill(gfx.Rect{X: 0, Y: y, Width: width, Height: 1}, border)

	var msg string
	if state.crashBanner.recoveredCount > 0 {
		msg = fmt.Sprintf(
			state.tr(
				"VivaPad exited unexpectedly last time · recovered %d document(s)",
				"VivaPad 上次意外退出，已恢复 %d 个文档",
			),
			state.crashBanner.recoveredCount,
		)
	} else {
		msg = state.tr(
			"VivaPad exited unexpectedly last time · crash report saved",
			"VivaPad 上次意外退出，已保存崩溃报告",
		)
	}

	closeW := float32(24)
	folderLabel := state.tr("Open Folder", "打开所在目录")
	copyLabel := state.tr("Copy Report", "复制崩溃报告")
	compact := width < 720
	if compact {
		folderLabel = state.tr("Folder", "目录")
		copyLabel = state.tr("Copy", "复制")
	}
	folderW := max(64, canvas.TextWidthWeight(folderLabel, state.interfaceSize(11.5), gfx.WeightMedium)+18)
	copyW := max(68, canvas.TextWidthWeight(copyLabel, state.interfaceSize(11.5), gfx.WeightMedium)+18)
	rightX := width - 10

	closeRect := gfx.Rect{X: rightX - closeW, Y: y + (crashBannerHeight-24)/2, Width: closeW, Height: 24}
	rightX -= closeW + 6
	folderRect := gfx.Rect{X: rightX - folderW, Y: y + (crashBannerHeight-24)/2, Width: folderW, Height: 24}
	rightX -= folderW + 6
	copyRect := gfx.Rect{X: rightX - copyW, Y: y + (crashBannerHeight-24)/2, Width: copyW, Height: 24}
	rightX -= copyW + 10

	dot := gfx.Rect{X: 12, Y: y + (crashBannerHeight-8)/2, Width: 8, Height: 8}
	canvas.Rounded(dot, 4, border)
	textBounds := gfx.Rect{X: 28, Y: y, Width: max(0, rightX-28), Height: crashBannerHeight}
	fitted := canvas.FitLine(msg, state.interfaceSize(12), gfx.WeightMedium, textBounds.Width)
	canvas.Label(fitted, textBounds, gfx.TextStyle{Size: state.interfaceSize(12), Weight: gfx.WeightMedium, Color: ink})

	if state.paintDialogButton(canvas, crashBannerCopyID, copyRect, copyLabel, true, false) {
		state.copyLatestCrashReport()
	}
	if state.paintDialogButton(canvas, crashBannerFolderID, folderRect, folderLabel, false, false) {
		state.openCrashReportFolder()
	}
	closeBg := bg
	if canvas.Hovered() == crashBannerDismissID {
		closeBg = palette.hover
	}
	canvas.RoundedBorder(closeRect, 6, 1, border, closeBg)
	canvas.DrawIcon(closeIcon, centeredIconBounds(closeRect, 11), ink)
	if hitButton(canvas, crashBannerDismissID, closeRect, state.tr("Dismiss crash notice", "关闭崩溃提示")) {
		state.dismissCrashBanner()
	}
}

func (state *model) isDarkTheme() bool {
	return state.renderTheme != 0
}

// wrapConfigWithCrashGuard wraps every UI callback on cfg with crashguard.Protect
// so an unhandled panic flushes recovery state and persists a crash report.
func wrapConfigWithCrashGuard(cfg app.Config) app.Config {
	if orig := cfg.Paint; orig != nil {
		cfg.Paint = func(canvas *gfx.Canvas, size gfx.Size) {
			crashguard.Protect(func() { orig(canvas, size) })
		}
	}
	if orig := cfg.OnActivate; orig != nil {
		cfg.OnActivate = func() {
			crashguard.Protect(orig)
		}
	}
	if orig := cfg.OnDeactivate; orig != nil {
		cfg.OnDeactivate = func() gfx.EventResult {
			return crashguard.ProtectResult(orig, gfx.EventResult{})
		}
	}
	if orig := cfg.TextInput; orig != nil {
		cfg.TextInput = func(ctx app.TextInputContext) *app.TextInput {
			return crashguard.ProtectResult(func() *app.TextInput { return orig(ctx) }, nil)
		}
	}
	if orig := cfg.OnPointer; orig != nil {
		cfg.OnPointer = func(ev gfx.PointerEvent) gfx.EventResult {
			return crashguard.ProtectResult(func() gfx.EventResult { return orig(ev) }, gfx.EventResult{})
		}
	}
	if orig := cfg.OnScroll; orig != nil {
		cfg.OnScroll = func(ev gfx.ScrollEvent) gfx.EventResult {
			return crashguard.ProtectResult(func() gfx.EventResult { return orig(ev) }, gfx.EventResult{})
		}
	}
	if orig := cfg.OnFileDrop; orig != nil {
		cfg.OnFileDrop = func(ev gfx.FileDropEvent) gfx.EventResult {
			return crashguard.ProtectResult(func() gfx.EventResult { return orig(ev) }, gfx.EventResult{})
		}
	}
	if orig := cfg.OnShortcut; orig != nil {
		cfg.OnShortcut = func(ev gfx.KeyEvent) gfx.EventResult {
			return crashguard.ProtectResult(func() gfx.EventResult { return orig(ev) }, gfx.EventResult{})
		}
	}
	if orig := cfg.OnKey; orig != nil {
		cfg.OnKey = func(ev gfx.KeyEvent) gfx.EventResult {
			return crashguard.ProtectResult(func() gfx.EventResult { return orig(ev) }, gfx.EventResult{})
		}
	}
	if orig := cfg.OnCloseRequest; orig != nil {
		cfg.OnCloseRequest = func(allow func()) {
			crashguard.Protect(func() { orig(allow) })
		}
	}
	if orig := cfg.OnWake; orig != nil {
		cfg.OnWake = func() {
			crashguard.Protect(orig)
		}
	}
	if orig := cfg.OnClosed; orig != nil {
		cfg.OnClosed = func() {
			crashguard.Protect(orig)
		}
	}
	return cfg
}
