package main

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"vivapad/internal/document"
	"vivapad/internal/logfilter"
)

func (state *model) statusSelectionSummary(doc *document.Document) string {
	if doc == nil || doc.LargeFile() != nil || doc.Editor == nil {
		return ""
	}
	count := doc.Editor.SelectionCount()
	if count > 1 {
		return fmt.Sprintf(state.tr("%d cursors", "%d 个光标"), count)
	}
	sel := doc.Editor.Selection()
	if sel.Start == sel.End {
		return ""
	}
	rev := doc.Editor.TrackEdits()
	if s := state.docSession(doc); s != nil && s.statusSel.valid && s.statusSel.revision == rev &&
		s.statusSel.start == sel.Start && s.statusSel.end == sel.End && s.statusSel.chineseUI == state.chineseUI {
		return s.statusSel.summary
	}
	start, end := doc.Editor.ByteOffset(sel.Start), doc.Editor.ByteOffset(sel.End)
	raw := state.cachedDocText(doc)
	if start < 0 || start >= end || end > len(raw) {
		return ""
	}
	selected := raw[start:end]
	chars := utf8.RuneCountInString(selected)
	lines := strings.Count(selected, "\n") + 1
	summary := fmt.Sprintf(state.tr("Sel: %d (%dL)", "选中：%d字 (%d行)"), chars, lines)
	s := state.ensureDocSession(doc)
	s.statusSel = statusSelectionCache{revision: rev, start: sel.Start, end: sel.End, chineseUI: state.chineseUI, summary: summary, valid: true}
	return summary
}

func (state *model) paintStatus(canvas *gfx.Canvas, width, y float32) {
	palette := state.palette()
	canvas.Fill(gfx.Rect{Y: y, Width: width, Height: statusHeight}, palette.statusBar)
	canvas.Fill(gfx.Rect{Y: y, Width: width, Height: 1}, palette.chromeLine)
	doc := state.space.Current()
	large := doc.LargeFile() != nil
	if state.noChangeNoticeDoc != nil {
		if state.notice != noChangeNavigationNotice || doc != state.noChangeNoticeDoc {
			state.retireNoChangeNotice("")
		} else if consumer, err := doc.ChangeHistory(); err != nil {
			state.retireNoChangeNotice(err.Error())
		} else if consumer.Revision() != state.noChangeNoticeRevision {
			state.retireNoChangeNotice("")
		}
	}
	line, column := 0, 0
	if large {
		line, column, _ = state.largeView(doc, state.activePane).position()
	} else {
		line, column = doc.Position()
	}
	message := state.notice
	if state.largeNoticeDoc != nil && message == state.largeNoticeText && state.largeNoticeDoc != doc {
		message = ""
	}
	if message == "Searching large file..." && (state.largeSearch == nil || state.largeSearch.doc != doc) {
		message = ""
	}
	if large {
		status := state.largeStatus(doc)
		if state.largeView(doc, state.activePane).clipped {
			status += "   Long line clipped"
		}
		if err := doc.LargeFile().Progress().Err; err != nil {
			status += "   Index stopped: " + err.Error()
		}
		if message != "" && message != "Large File (Read-Only)" && message != "Large File (Overlay Edit)" {
			status = message + "   |   " + status
		}
		message = status
	} else if message == "" && state.macroRecording {
		message = fmt.Sprintf("Recording macro (%d steps)", len(state.macroSteps))
	} else if message == "" && !large && doc != nil && doc.Editor != nil {
		sel := doc.Editor.Selection()
		if sel.Start != sel.End {
			start, end := doc.Editor.ByteOffset(sel.Start), doc.Editor.ByteOffset(sel.End)
			raw := state.cachedDocText(doc)
			if start >= 0 && start < end && end <= len(raw) {
				if delta, ok := logfilter.SelectionTimestampDelta(raw[start:end]); ok {
					message = state.tr("Log Δt: ", "日志时间差：") + logfilter.FormatDelta(delta)
				}
			}
		}
	}
	encoding := doc.EncodingLabel()
	mode, modeWidth := "", float32(0)
	readOnly := state.isReadOnlyForPaint(doc)
	if readOnly {
		mode, modeWidth = "READ ONLY", 72
	}
	if doc.Lightweight() {
		mode, modeWidth = state.tr("Large Mode", "大文件模式"), 92
		if readOnly {
			mode, modeWidth = state.tr("Large · Read-Only", "大文件 · 只读"), 116
		}
	}
	if large {
		mode, modeWidth = state.tr("Large Mode", "大文件模式"), 92
		if state.canEnableOverlay(doc) {
			mode, modeWidth = state.tr("Enable Editing", "启用大文件编辑"), 116
		}
	}
	modeID := gfx.ID{}
	if large && state.canEnableOverlay(doc) {
		modeID = statusLargeEditID
	} else if doc.Lightweight() || large {
		modeID = statusLargeModeID
	}
	type statusCell struct {
		id    gfx.ID
		label string
		width float32
	}
	selSummary := state.statusSelectionSummary(doc)
	if message == "" && selSummary != "" && (large || width < 850) {
		message = selSummary
	}
	lnColWidth, encWidth, eolWidth, langWidth := float32(112), float32(85), float32(112), float32(105)
	if width < 850 {
		lnColWidth, encWidth, eolWidth, langWidth = 90, 68, 83, 68
	}
	shown := make([]statusCell, 0, 12)
	if !large && width >= 850 {
		shown = append(shown,
			statusCell{gfx.ID{}, fmt.Sprintf(state.tr("length: %d", "长度：%d"), doc.Editor.RuneCount()), 91},
			statusCell{gfx.ID{}, fmt.Sprintf(state.tr("lines: %d", "行数：%d"), doc.LineCount()), 78},
		)
		if selSummary != "" {
			selW := min(142, max(88, canvas.TextWidth(selSummary, 11)+18))
			shown = append(shown, statusCell{gfx.ID{}, selSummary, selW})
		}
	}
	if state.monitors[doc] != nil {
		liveLabel := state.tr("● LIVE", "● 实时跟随")
		if state.monitorPaused[doc] {
			liveLabel = state.tr("⏸ LIVE · Paused", "⏸ 跟随已暂停")
		}
		liveW := max(float32(64), canvas.TextWidth(liveLabel, 11)+18)
		shown = append(shown, statusCell{statusLiveTailID, liveLabel, liveW})
	}
	if large && state.canEnableOverlay(doc) && width >= 920 {
		shown = append(shown, statusCell{statusLargeModeID, state.tr("Large Mode", "大文件模式"), 86})
	}
	if !large && width >= 780 {
		indentLabel, indentW := state.statusIndentDisplay(doc)
		if indentW == 0 {
			indentW = max(float32(66), canvas.TextWidth(indentLabel, 11)+18)
		}
		shown = append(shown, statusCell{statusIndentID, indentLabel, indentW})
	}
	if fontSize := state.paneFontSize(state.activePane); fontSize != 13 && width >= 720 {
		pct := (fontSize*100 + 6) / 13
		zoomLabel := fmt.Sprintf("%d%%", pct)
		zoomW := max(float32(46), canvas.TextWidth(zoomLabel, 11)+16)
		shown = append(shown, statusCell{statusZoomID, zoomLabel, zoomW})
	}
	shown = append(shown,
		statusCell{statusGoToID, fmt.Sprintf(state.tr("Ln: %d  Col: %d", "行：%d 列：%d"), line, column), lnColWidth},
		statusCell{statusEncodingID, encoding, encWidth},
		statusCell{statusEOLID, doc.NewlineLabel(), eolWidth},
		statusCell{statusLanguageID, state.displayLanguageLabel(state.languageLabel(doc)), langWidth},
		statusCell{modeID, state.statusMessage(mode), modeWidth},
	)
	total := float32(0)
	for _, cell := range shown {
		total += cell.width
	}
	leftX := float32(8)
	if !large && width >= 720 {
		if branchLabel, branchW := state.statusGitCellWidth(canvas, doc, large, width); branchW > 0 && leftX+branchW < width-total-24 {
			state.paintStatusAction(canvas, statusGitBranchID, gfx.Rect{X: leftX, Y: y + 1, Width: branchW, Height: statusHeight - 1}, branchLabel)
			leftX += branchW + 6
		}
	} else {
		leftX = 10
	}
	messageWidth := max(0, width-total-leftX-10)
	state.interfaceLabel(canvas, state.statusMessage(message), gfx.Rect{X: leftX, Y: y + 1, Width: messageWidth, Height: statusHeight - 2}, palette.muted, 11)
	x := width - total
	for _, cell := range shown {
		if cell.width > 0 {
			state.paintStatusAction(canvas, cell.id, gfx.Rect{X: x, Y: y + 1, Width: cell.width, Height: statusHeight - 1}, cell.label)
		}
		x += cell.width
	}
}
