package main

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"vivapad/internal/crashguard"
	"vivapad/internal/external"
)

const (
	feedbackHelpCommand = "Feedback..."
	feedbackIssueURL    = "https://github.com/caichangqing1120/vivapad/issues/new"
)

var (
	feedbackPanelID  = tree.ID(page, "feedback-dialog-panel")
	feedbackCloseID  = tree.ID(page, "feedback-dialog-close")
	feedbackCopyID   = tree.ID(page, "feedback-dialog-copy")
	feedbackIssueID  = tree.ID(page, "feedback-dialog-issue")
	feedbackCrashID  = tree.ID(page, "feedback-dialog-crashes")
	feedbackCancelID = tree.ID(page, "feedback-dialog-cancel")
)

type feedbackDialogState struct {
	open        bool
	diagnostics string
	copied      bool
}

func (state *model) openFeedbackDialog() {
	state.closeMenusAndPopups()
	state.feedback = feedbackDialogState{
		open:        true,
		diagnostics: crashguard.DiagnosticSummary(currentBuildCrashMeta()),
	}
	state.invalidator.Invalidate()
}

func (state *model) closeFeedbackDialog() {
	state.feedback.open = false
	state.feedback.copied = false
	state.invalidator.Invalidate()
}

func (state *model) closeMenusAndPopups() {
	state.menuOpen, state.menuOverflowOpen, state.winAppMenuOpen, state.winAppMenuHadChild = -1, false, false, false
	state.closeAllMenuSubmenus()
	state.statusPopup = statusPopup{}
}

func (state *model) copyFeedbackDiagnostics() {
	if state.feedback.diagnostics == "" {
		state.feedback.diagnostics = crashguard.DiagnosticSummary(currentBuildCrashMeta())
	}
	if err := app.SetClipboardText(state.feedback.diagnostics); err != nil {
		state.notice = state.tr("Copy failed: ", "复制失败：") + err.Error()
		return
	}
	state.feedback.copied = true
	state.showToast(state.tr("Diagnostics copied (no files or paths included)", "诊断信息已复制，可直接贴到群里（不含任何文件内容和路径）"))
}

func (state *model) feedbackPrefilledIssueURL() string {
	body := fmt.Sprintf("### 问题描述 / Problem\n\n（请描述操作步骤与预期结果）\n\n### 诊断信息 / Diagnostics\n\n```\n%s```\n", state.feedback.diagnostics)
	return feedbackIssueURL + "?title=" + url.QueryEscape("[Feedback] ") + "&body=" + url.QueryEscape(body)
}

func (state *model) paintFeedbackDialog(canvas *gfx.Canvas, size gfx.Size) {
	if !state.feedback.open {
		return
	}
	palette := state.palette()
	surface := state.settingsColors()
	w := min(float32(560), max(320, size.Width-40))
	h := min(float32(390), max(260, size.Height-40))
	box, closeShell, closed := state.beginModalShell(canvas, size, modalShellSpec{
		PanelID:       feedbackPanelID,
		EscapeID:      feedbackCloseID,
		HeaderCloseID: feedbackCloseID,
		BackdropLabel: state.tr("Feedback", "反馈"),
		Title:         state.tr("Send Feedback & Diagnostics", "反馈问题与诊断信息"),
		Subtitle: state.tr(
			"Privacy-safe diagnostics: excludes all document contents, filenames, and paths. Paste directly in chat or GitHub Issues.",
			"不含任何文件内容、文件名和本地路径，一键复制后可直接发到交流群或提交 GitHub Issue。",
		),
		Width:     w,
		Height:    h,
		BaseLayer: 4,
		TrapFocus: true,
		OnClose:   state.closeFeedbackDialog,
	})
	if closed {
		return
	}
	defer closeShell()

	// Diagnostics preview box
	codeBox := gfx.Rect{X: box.X + 20, Y: box.Y + 74, Width: w - 40, Height: h - 140}
	canvas.RoundedBorder(codeBox, 8, 1, surface.border, surface.tile)
	inner := codeBox.Inset(gfx.Insets{Left: 12, Top: 10, Right: 12, Bottom: 10})
	canvas.PushOverlayClip(inner)
	y := inner.Y
	lineH := float32(16)
	remaining := state.feedback.diagnostics
	for len(remaining) > 0 && y+lineH <= inner.Y+inner.Height+2 {
		line := remaining
		if idx := strings.IndexByte(remaining, '\n'); idx >= 0 {
			line = remaining[:idx]
			remaining = remaining[idx+1:]
		} else {
			remaining = ""
		}
		fitted := canvas.FitLine(line, 11, gfx.WeightRegular, inner.Width)
		canvas.Label(fitted, gfx.Rect{X: inner.X, Y: y, Width: inner.Width, Height: lineH}, gfx.TextStyle{
			Size: 11, Mono: true, Color: palette.text,
		})
		y += lineH
	}
	canvas.PopOverlayClip()

	// Footer actions
	footerY := box.Y + h - 48
	btnH := float32(30)
	copyLabel := state.tr("Copy Diagnostics", "复制诊断信息")
	if state.feedback.copied {
		copyLabel = state.tr("Copied ✓", "已复制 ✓")
	}
	copyW := max(112, canvas.TextWidthWeight(copyLabel, state.interfaceSize(12), gfx.WeightMedium)+22)
	issueLabel := state.tr("GitHub Issue", "提交 Issue")
	issueW := max(90, canvas.TextWidthWeight(issueLabel, state.interfaceSize(12), gfx.WeightMedium)+20)
	crashLabel := state.tr("Crash Logs", "崩溃日志目录")
	crashW := max(86, canvas.TextWidthWeight(crashLabel, state.interfaceSize(12), gfx.WeightMedium)+18)
	doneLabel := state.tr("Close", "关闭")
	doneW := float32(64)

	if w >= 500 && state.crashDir() != "" {
		if state.paintDialogButton(canvas, feedbackCrashID, gfx.Rect{X: box.X + 20, Y: footerY, Width: crashW, Height: btnH}, crashLabel, false, false) {
			if state.openFolderFn != nil {
				_ = state.openFolderFn(state.crashDir())
			} else {
				_ = external.OpenFolder(state.crashDir())
			}
		}
	}

	rx := box.X + w - 20
	rx -= copyW
	if state.paintDialogButton(canvas, feedbackCopyID, gfx.Rect{X: rx, Y: footerY, Width: copyW, Height: btnH}, copyLabel, true, false) {
		state.copyFeedbackDiagnostics()
	}
	rx -= issueW + 8
	if state.paintDialogButton(canvas, feedbackIssueID, gfx.Rect{X: rx, Y: footerY, Width: issueW, Height: btnH}, issueLabel, false, false) {
		u := state.feedbackPrefilledIssueURL()
		if state.openURLFn != nil {
			_ = state.openURLFn(u)
		} else if err := app.OpenURL(u); err != nil {
			state.notice = state.tr("Open link failed: ", "打开链接失败：") + err.Error()
		}
	}
	if rx-doneW-8 >= box.X+20 {
		rx -= doneW + 8
		if state.paintDialogButton(canvas, feedbackCancelID, gfx.Rect{X: rx, Y: footerY, Width: doneW, Height: btnH}, doneLabel, false, false) {
			state.closeFeedbackDialog()
		}
	}
}
