package main

import (
	"context"
	"fmt"
	"strings"
	"time"
	"vivapad/internal/crashguard"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/logfilter"
)

const timeSliceCommand = "Slice Log by Time Window..."

var (
	timeSlicePanelID       = tree.ID(page, "time-slice-panel")
	timeSliceHeaderCloseID = tree.ID(page, "time-slice-header-close")
	timeSliceCloseID       = tree.ID(page, "time-slice-close")
	timeSliceExtractID     = tree.ID(page, "time-slice-extract")
	timeSliceStartID       = tree.ID(page, "time-slice-start")
	timeSliceEndID         = tree.ID(page, "time-slice-end")
	timeSlicePresetScope   = tree.Sub(page, tree.Name("time-slice-presets"))
	logFilterTimeSliceID   = tree.ID(page, "log-filter-time-slice")
)

type timeSliceJob struct {
	doc    *document.Document
	cancel context.CancelFunc
	reply  chan timeSliceReply
}

type timeSliceReply struct {
	result logfilter.TimeSliceResult
	err    error
}

type timeSliceUIState struct {
	open       bool
	doc        *document.Document
	startField *text.Editor
	endField   *text.Editor
	bounds     logfilter.TimeBounds
	hasBounds  bool
	caretTime  time.Time
	hasCaret   bool
	focusPend  bool
	running    bool
	errText    string
	job        *timeSliceJob
}

func (state *model) ensureTimeSliceUI() *timeSliceUIState {
	if state.timeSliceUI == nil {
		state.timeSliceUI = &timeSliceUIState{
			startField: text.NewEditor(""),
			endField:   text.NewEditor(""),
		}
	}
	return state.timeSliceUI
}

func (state *model) timeSliceField(target gfx.ID) *text.Editor {
	if state.timeSliceUI == nil || !state.timeSliceUI.open {
		return nil
	}
	switch target {
	case timeSliceStartID:
		return state.timeSliceUI.startField
	case timeSliceEndID:
		return state.timeSliceUI.endField
	}
	return nil
}

func (state *model) detectDocumentTimeBounds(doc *document.Document) (logfilter.TimeBounds, bool) {
	if doc == nil {
		return logfilter.TimeBounds{}, false
	}
	if ov := doc.Overlay(); ov != nil {
		return logfilter.DetectTimeRange(ov, ov.Len())
	}
	if lf := doc.LargeFile(); lf != nil {
		return logfilter.DetectTimeRange(lf, doc.LargeContentLen())
	}
	if doc.Editor != nil {
		return logfilter.DetectTimeRangeString(doc.Editor.String())
	}
	return logfilter.TimeBounds{}, false
}

func (state *model) detectCaretTimestamp(doc *document.Document, ref time.Time) (time.Time, bool) {
	if doc == nil {
		return time.Time{}, false
	}
	var lineText string
	if doc.LargeFile() != nil {
		view := state.largeView(doc, state.activePane)
		lineNo, _, _ := view.position()
		if idx := lineNo - view.loadedTop; idx >= 0 && idx < len(view.lines) {
			lineText = view.lines[idx].Text
		}
	} else if doc.Editor != nil {
		lineNo, _ := doc.Position()
		lines := strings.Split(doc.Editor.String(), "\n")
		if lineNo >= 1 && lineNo <= len(lines) {
			lineText = lines[lineNo-1]
		}
	}
	if ts, ok := logfilter.ExtractTimestamp(lineText); ok {
		return logfilter.NormalizeTimestamp(ts, ref), true
	}
	return time.Time{}, false
}

func (state *model) openTimeSliceDialog() {
	state.closeAllMenus()
	ui := state.ensureTimeSliceUI()
	state.cancelTimeSliceJob()
	doc := state.space.Current()
	bounds, hasBounds := state.detectDocumentTimeBounds(doc)
	var ref time.Time
	if hasBounds {
		ref = bounds.First
	}
	caretTs, hasCaret := state.detectCaretTimestamp(doc, ref)

	startStr, endStr := "", ""
	if hasBounds {
		startStr = bounds.FormatEndpoint(bounds.First)
		endStr = bounds.FormatEndpoint(bounds.Last)
	}
	ui.open = true
	ui.doc = doc
	ui.bounds = bounds
	ui.hasBounds = hasBounds
	ui.caretTime = caretTs
	ui.hasCaret = hasCaret
	ui.startField = text.NewEditor(startStr)
	ui.endField = text.NewEditor(endStr)
	ui.errText = ""
	ui.focusPend = true
	state.invalidator.Invalidate()
}

func (state *model) closeTimeSliceDialog() {
	if state.timeSliceUI == nil {
		return
	}
	state.cancelTimeSliceJob()
	state.timeSliceUI.open = false
	state.timeSliceUI.focusPend = false
	state.requestEditorCommandFocus()
	state.invalidator.Invalidate()
}

func (state *model) cancelTimeSliceJob() {
	if state.timeSliceUI == nil {
		return
	}
	if job := state.timeSliceUI.job; job != nil {
		state.timeSliceUI.job = nil
		state.timeSliceUI.running = false
		job.cancel()
	}
}

func (state *model) applyTimeSlicePreset(index int) {
	ui := state.timeSliceUI
	if ui == nil || !ui.hasBounds {
		return
	}
	var from, to time.Time
	switch index {
	case 0: // Last 5m
		to = ui.bounds.Last
		from = to.Add(-5 * time.Minute)
	case 1: // Last 15m
		to = ui.bounds.Last
		from = to.Add(-15 * time.Minute)
	case 2: // Last 1h
		to = ui.bounds.Last
		from = to.Add(-time.Hour)
	case 3: // Caret ±2m
		if !ui.hasCaret {
			return
		}
		center := ui.caretTime
		from = center.Add(-2 * time.Minute)
		to = center.Add(2 * time.Minute)
	default: // Full Range
		from = ui.bounds.First
		to = ui.bounds.Last
	}
	if from.Before(ui.bounds.First) {
		from = ui.bounds.First
	}
	if to.After(ui.bounds.Last) {
		to = ui.bounds.Last
	}
	ui.startField = text.NewEditor(ui.bounds.FormatEndpoint(from))
	ui.endField = text.NewEditor(ui.bounds.FormatEndpoint(to))
	ui.errText = ""
	state.invalidator.Invalidate()
}

func (state *model) runTimeSliceExtract() {
	ui := state.timeSliceUI
	if ui == nil || ui.doc == nil {
		return
	}
	state.cancelTimeSliceJob()
	var ref time.Time
	if ui.hasBounds {
		ref = ui.bounds.First
	}
	from, err := logfilter.ParseUserTimestamp(ui.startField.String(), ref)
	if err != nil {
		ui.errText = state.tr("Invalid start time: ", "起始时间格式无效：") + err.Error()
		state.invalidator.Invalidate()
		return
	}
	to, err := logfilter.ParseUserTimestamp(ui.endField.String(), ref)
	if err != nil {
		ui.errText = state.tr("Invalid end time: ", "结束时间格式无效：") + err.Error()
		state.invalidator.Invalidate()
		return
	}
	if to.Before(from) {
		ui.errText = state.tr("End time must not be earlier than start time", "结束时间不能早于起始时间")
		state.invalidator.Invalidate()
		return
	}
	ui.errText = ""
	ui.running = true

	doc := ui.doc
	opts := logfilter.TimeSliceOptions{
		From:      from,
		To:        to,
		Reference: ref,
		MaxLines:  logfilter.DefaultSliceMaxLines,
		MaxBytes:  logfilter.DefaultSliceMaxBytes,
	}
	overlayReader := doc.Overlay()
	largeReader := doc.LargeFile()
	largeSize := doc.LargeContentLen()
	inMemText := ""
	if largeReader == nil && doc.Editor != nil {
		inMemText = doc.Editor.String()
	}

	ctx, cancel := context.WithCancel(context.Background())
	job := &timeSliceJob{doc: doc, cancel: cancel, reply: make(chan timeSliceReply, 1)}
	ui.job = job
	wake := state.invalidator.Invalidate

	crashguard.Go(func() {
		var reply timeSliceReply
		switch {
		case overlayReader != nil:
			reply.result, reply.err = logfilter.SliceTimeWindowReadAt(ctx, overlayReader, overlayReader.Len(), opts)
		case largeReader != nil:
			reply.result, reply.err = logfilter.SliceTimeWindowReadAt(ctx, largeReader, largeSize, opts)
		default:
			reply.result, reply.err = logfilter.SliceTimeWindow(ctx, strings.NewReader(inMemText), opts)
		}
		job.reply <- reply
		wake()
	})
	state.invalidator.Invalidate()
}

func (state *model) consumeTimeSlice() {
	ui := state.timeSliceUI
	if ui == nil || ui.job == nil {
		return
	}
	job := ui.job
	select {
	case reply := <-job.reply:
		ui.job = nil
		ui.running = false
		job.cancel()
		if reply.err != nil {
			ui.errText = reply.err.Error()
			state.invalidator.Invalidate()
			return
		}
		if reply.result.KeptLines == 0 {
			ui.errText = state.tr("No log entries matched this time window", "该时间范围内未匹配到任何日志行")
			state.invalidator.Invalidate()
			return
		}
		ui.open = false
		created := state.space.NewDocument()
		created.Editor.Insert(reply.result.Text)
		created.Editor.MoveTo(0, false)
		created.Editor.ClearHistory()
		if lang := state.languageFor(job.doc); lang != "" {
			state.assignKnownSyntaxLanguage(created, lang)
		}
		state.showInActivePane(created)
		msg := fmt.Sprintf(state.tr("Extracted %d log line(s) across %d entries", "已按时间窗截取 %d 行日志（%d 条记录）"), reply.result.KeptLines, reply.result.MatchedEntries)
		if reply.result.Truncated {
			msg += state.tr(" (capped)", "（已达单次导出上限）")
		}
		state.notice = msg
		state.showToast(msg)
		state.requestEditorCommandFocus()
		state.invalidator.Invalidate()
	default:
	}
}

func (state *model) paintTimeSliceDialog(canvas *gfx.Canvas, size gfx.Size) {
	ui := state.timeSliceUI
	if ui == nil || !ui.open {
		return
	}
	if ui.focusPend {
		ui.focusPend = false
		canvas.RequestFocusOnce(timeSliceStartID)
	}
	palette := state.palette()
	surface := state.settingsColors()
	width := min(float32(540), max(280, size.Width-28))
	height := min(float32(288), max(220, size.Height-32))
	shell, closeShell, closed := state.beginModalShell(canvas, size, modalShellSpec{
		PanelID:       timeSlicePanelID,
		EscapeID:      timeSliceCloseID,
		HeaderCloseID: timeSliceHeaderCloseID,
		BackdropLabel: state.tr("Slice Log by Time Window", "按时间窗截取日志"),
		Title:         state.tr("Slice Log by Time Window", "按时间窗截取日志"),
		Subtitle:      state.tr("Stream matching entries and multi-line stack traces into a new tab.", "流式提取区间内日志及跟随的多行堆栈到新标签页（支持 GB 级大文件）。"),
		Width:         width,
		Height:        height,
		TrapFocus:     true,
		OnClose:       state.closeTimeSliceDialog,
	})
	if closed {
		return
	}
	defer closeShell()
	x, y := shell.X, shell.Y

	curY := y + 58
	rangeInfo := state.tr("No recognizable timestamps detected in head/tail preview; enter range manually.", "首尾未检测到标准时间戳，可手动输入 YYYY-MM-DD HH:MM:SS 或 HH:MM:SS。")
	if ui.hasBounds {
		rangeInfo = fmt.Sprintf(state.tr("Detected span: %s  →  %s", "检测到日志跨度：%s  →  %s"),
			ui.bounds.FormatEndpoint(ui.bounds.First), ui.bounds.FormatEndpoint(ui.bounds.Last))
	}
	infoBox := gfx.Rect{X: x + 20, Y: curY, Width: width - 40, Height: 26}
	canvas.RoundedBorder(infoBox, 6, 1, surface.border, surface.tile)
	state.interfaceLabel(canvas, canvas.FitLine(rangeInfo, 11, gfx.WeightRegular, infoBox.Width-16), infoBox.Inset(gfx.Insets{Left: 8, Right: 8}), palette.accent, 11)
	curY += 34

	if ui.hasBounds && curY+26 <= y+height-96 {
		presets := []string{
			state.tr("Last 5m", "最后 5 分钟"),
			state.tr("Last 15m", "最后 15 分钟"),
			state.tr("Last 1h", "最后 1 小时"),
			state.tr("Caret ±2m", "光标前后 2 分钟"),
			state.tr("Full Range", "全部范围"),
		}
		px := x + 20
		for i, label := range presets {
			pw := canvas.TextWidthWeight(label, 10.5, gfx.WeightMedium) + 14
			if px+pw > x+width-20 {
				break
			}
			disabled := i == 3 && !ui.hasCaret
			id := timeSlicePresetScope.At(i)
			rect := gfx.Rect{X: px, Y: curY, Width: pw, Height: 22}
			bg, border, ink := surface.btnBg, surface.btnBorder, palette.text
			hint := label
			if disabled {
				ink = palette.muted
				hint = state.tr("Move caret onto a timestamped log line to use Caret ±2m", "请将光标移至含时间戳的日志行后使用")
			} else if canvas.Hovered() == id {
				bg, border = surface.accentSoft, surface.accentBorder
			}
			canvas.RoundedBorder(rect, 11, 1, border, bg)
			canvas.LabelCenter(label, rect, gfx.TextStyle{Size: 10.5, Weight: gfx.WeightMedium, Color: ink})
			canvas.HitWithOptions(id, rect, label, gfx.HitOptions{Role: gfx.RoleButton, Disabled: disabled, Hint: hint, SkipFocus: true})
			if !disabled && canvas.Clicked(id) {
				state.applyTimeSlicePreset(i)
			}
			px += pw + 6
		}
		curY += 30
	}

	colGap := float32(12)
	colW := (width - 40 - colGap) / 2
	startLabel := state.tr("Start Time", "起始时间")
	endLabel := state.tr("End Time", "结束时间")
	state.settingsLabel(canvas, startLabel, gfx.Rect{X: x + 20, Y: curY, Width: colW, Height: 16}, palette.text, 11, gfx.WeightMedium)
	state.settingsLabel(canvas, endLabel, gfx.Rect{X: x + 20 + colW + colGap, Y: curY, Width: colW, Height: 16}, palette.text, 11, gfx.WeightMedium)
	curY += 18

	fieldTheme := state.uiTheme()
	fieldTheme.Metrics.ControlHeight, fieldTheme.Metrics.FontSizeM, fieldTheme.Metrics.RadiusControl = 28, 11.5, 6
	fieldTheme.Border, fieldTheme.Ring = surface.border, surface.accent
	fieldTheme.Background, fieldTheme.Foreground = palette.inputBackground, palette.text

	startRect := gfx.Rect{X: x + 20, Y: curY, Width: colW, Height: 28}
	endRect := gfx.Rect{X: x + 20 + colW + colGap, Y: curY, Width: colW, Height: 28}
	components.PaintInput(canvas, fieldTheme, startRect, components.InputSnapshot{
		ID: timeSliceStartID, Label: startLabel,
		Placeholder:     "2026-12-05 14:00:00",
		Value:           ui.startField.String(),
		PlatformEditing: canvas.Focused() == timeSliceStartID,
	})
	components.PaintInput(canvas, fieldTheme, endRect, components.InputSnapshot{
		ID: timeSliceEndID, Label: endLabel,
		Placeholder:     "2026-12-05 14:05:00",
		Value:           ui.endField.String(),
		PlatformEditing: canvas.Focused() == timeSliceEndID,
	})

	footerY := y + height - 42
	closeLabel := state.tr("Cancel", "取消")
	extractLabel := state.tr("Extract to New Tab", "截取到新标签页")
	if ui.running {
		extractLabel = state.tr("Extracting…", "正在流式截取…")
	}
	closeW := state.settingsButtonWidth(canvas, closeLabel)
	extractW := state.settingsButtonWidth(canvas, extractLabel)
	extractRect := gfx.Rect{X: x + width - 20 - extractW, Y: footerY, Width: extractW, Height: 28}
	closeRect := gfx.Rect{X: extractRect.X - 8 - closeW, Y: footerY, Width: closeW, Height: 28}

	if ui.errText != "" && closeRect.X-(x+20) >= 80 {
		errBox := gfx.Rect{X: x + 20, Y: footerY + 2, Width: closeRect.X - (x + 20) - 10, Height: 24}
		state.interfaceLabel(canvas, canvas.FitLine(ui.errText, 11, gfx.WeightRegular, errBox.Width), errBox, palette.danger, 11)
	}

	if state.settingsButton(canvas, timeSliceCloseID, closeRect, closeLabel, false) {
		state.closeTimeSliceDialog()
		return
	}
	if state.paintDialogButton(canvas, timeSliceExtractID, extractRect, extractLabel, !ui.running, ui.running) {
		state.runTimeSliceExtract()
	}
}
