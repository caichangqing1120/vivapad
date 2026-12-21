package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"vivapad/internal/crashguard"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/largefile"
	"vivapad/internal/logfilter"
)

const filterLinesCommand = "Filter Lines..."

var (
	logFilterPaneID           = tree.ID(page, "log-filter-pane")
	logFilterQueryID          = tree.ID(page, "log-filter-query")
	logFilterExcludeID        = tree.ID(page, "log-filter-exclude")
	logFilterRunID            = tree.ID(page, "log-filter-run")
	logFilterInvertID         = tree.ID(page, "log-filter-invert")
	logFilterCaseID           = tree.ID(page, "log-filter-case")
	logFilterRegexID          = tree.ID(page, "log-filter-regex")
	logFilterExportID         = tree.ID(page, "log-filter-export")
	logFilterCloseID          = tree.ID(page, "log-filter-close")
	logJSONPanelID            = tree.ID(page, "log-jsonl-panel")
	logJSONCopyID             = tree.ID(page, "log-jsonl-copy")
	logJSONTabID              = tree.ID(page, "log-jsonl-tab")
	logJSONFilterID           = tree.ID(page, "log-jsonl-filter-field")
	logJSONHighlightID        = tree.ID(page, "log-jsonl-highlight-field")
	logJSONCopyValID          = tree.ID(page, "log-jsonl-copy-field")
	logJSONFieldScope         = tree.Sub(page, tree.Name("log-jsonl-fields"))
	logFilterPresetScope      = tree.Sub(page, tree.Name("log-filter-presets"))
	logFilterRowScope         = tree.Sub(page, tree.Name("log-filter-rows"))
	logFilterRuleSetBtnID     = tree.ID(page, "log-filter-ruleset-btn")
	logFilterRuleSetDismissID = tree.ID(page, "log-filter-ruleset-dismiss")
	logFilterTimelineID       = tree.ID(page, "log-filter-timeline")
	logFilterToPipelineID     = tree.ID(page, "log-filter-to-pipeline")
	logFilterToNDJSONID       = tree.ID(page, "log-filter-to-ndjson")
	logJSONTrackID            = tree.ID(page, "log-jsonl-track")
	logJSONDiffID             = tree.ID(page, "log-jsonl-diff")
	logJSONDiffBackID         = tree.ID(page, "log-jsonl-diff-back")
)

var logFilterPresets = [...]struct {
	label   string
	bit     uint8
	pattern string
}{
	{"ERROR", logfilter.LevelBitError, `\b(ERROR|FATAL|PANIC|CRITICAL|SEVERE)\b|\[ERR\]`},
	{"WARN", logfilter.LevelBitWarn, `\b(WARN|WARNING)\b|\[WRN\]`},
	{"INFO", logfilter.LevelBitInfo, `\bINFO\b|\[INF\]`},
	{"DEBUG", logfilter.LevelBitDebug, `\b(DEBUG|TRACE)\b|\[DBG\]`},
}

type logExportTarget uint8

const (
	logExportTab logExportTarget = iota
	logExportPipeline
	logExportNDJSON
)

type logFilterJob struct {
	doc    *document.Document
	source documentSnapshot
	export bool
	target logExportTarget
	cancel context.CancelFunc
	reply  chan logFilterReply
}

type logFilterReply struct {
	result  logfilter.Result
	value   string
	skipped int
	err     error
}

// Captured before the worker starts so tests can hold a disk read deterministically.
var logFilterExportLines = logfilter.ExportLines

type logFilterState struct {
	open              bool
	doc               *document.Document
	query             *text.Editor
	excludeQuery      *text.Editor
	levelMask         uint8
	invert            bool
	matchCase         bool
	regex             bool
	running           bool
	errText           string
	result            logfilter.Result
	source            documentSnapshot
	offset            int
	selected          int
	visible           int
	jsonScroll        int
	jsonVisible       int
	jsonSelectedField int
	inspectCacheValid bool
	inspectCacheLine  string
	inspectFields     []logfilter.JSONField
	inspectPretty     string
	inspectHasJSON    bool
	jsonFieldCount    int
	focusPend         bool
	ruleSetMenuOpen   bool
	job               *logFilterJob
	trackJob          *logJSONTrackJob
	trackRunning      bool
	trackValue        string
	jsonDiffOpen      bool
	jsonDiffRows      []historyDiffRow
	jsonDiffOffset    int
	jsonDiffVisible   int
}

func (state *model) ensureLogFilter() *logFilterState {
	if state.logFilter == nil {
		state.logFilter = &logFilterState{
			query:             text.NewEditor(""),
			excludeQuery:      text.NewEditor(""),
			selected:          -1,
			jsonSelectedField: -1,
		}
	}
	if state.logFilter.excludeQuery == nil {
		state.logFilter.excludeQuery = text.NewEditor("")
	}
	return state.logFilter
}

func (state *model) logFilterVisible() bool {
	return state.logFilter != nil && state.logFilter.open && !state.distractionFree && !state.postIt.active
}

func (state *model) logFilterPanelHeight(viewportH float32) float32 {
	return min(float32(240), max(float32(160), viewportH*0.38))
}

func (state *model) isLogDocument(doc *document.Document) bool {
	if doc == nil {
		return false
	}
	if logfilter.IsLogFileName(doc.Name) {
		return true
	}
	if meta := state.compressedArchives[doc]; meta != nil && logfilter.IsLogFileName(meta.innerName) {
		return true
	}
	return strings.Contains(strings.ToLower(state.languages[doc]), "log")
}

func (state *model) logLevelColor(lvl logfilter.Level, palette *themePalette) gfx.Color {
	switch lvl {
	case logfilter.LevelError:
		return palette.danger
	case logfilter.LevelWarn:
		return palette.warning
	case logfilter.LevelInfo:
		return palette.accent
	case logfilter.LevelDebug:
		return palette.muted
	default:
		return gfx.Color{}
	}
}

func (state *model) openLogFilter() {
	lf := state.ensureLogFilter()
	lf.open = true
	lf.focusPend = true
	state.activeBottomDock = "logfilter"
	state.closeIncrementalSearch()
	state.invalidator.Invalidate()
}

func (state *model) closeLogFilter() {
	if state.logFilter == nil {
		return
	}
	state.cancelLogFilterJob()
	state.logFilter.open = false
	state.logFilter.focusPend = false
	state.logFilter.ruleSetMenuOpen = false
	state.requestEditorCommandFocus()
	state.invalidator.Invalidate()
}

func (state *model) cancelLogFilterJob() {
	if state.logFilter == nil {
		return
	}
	if job := state.logFilter.job; job != nil {
		state.logFilter.job = nil
		state.logFilter.running = false
		job.cancel()
	}
}

func (state *model) runLogFilter() {
	lf := state.ensureLogFilter()
	state.cancelLogFilterJob()
	query := lf.query.String()
	exclude := ""
	if lf.excludeQuery != nil {
		exclude = lf.excludeQuery.String()
	}
	doc := state.space.Current()
	lf.doc = doc
	lf.result = logfilter.Result{}
	lf.offset, lf.selected = 0, -1
	lf.jsonScroll, lf.jsonSelectedField = 0, -1
	lf.source = captureDocumentSnapshot(doc)
	if query == "" && exclude == "" && lf.levelMask == 0 {
		lf.result = logfilter.Result{}
		lf.offset, lf.selected = 0, -1
		lf.errText = state.tr("Enter a filter pattern or toggle a severity level", "请输入过滤关键词或点击上方级别标签")
		state.invalidator.Invalidate()
		return
	}
	lf.errText = ""
	lf.running = true

	opts := logfilter.Options{
		Pattern:        query,
		ExcludePattern: exclude,
		LevelMask:      lf.levelMask,
		Regex:          lf.regex,
		MatchCase:      lf.matchCase,
		Invert:         lf.invert,
		MaxLines:       logfilter.DefaultMaxLines,
	}

	ctx, cancel := context.WithCancel(context.Background())
	job := &logFilterJob{doc: doc, source: lf.source, cancel: cancel, reply: make(chan logFilterReply, 1)}
	lf.job = job
	wake := state.invalidator.Invalidate

	crashguard.Go(func() {
		var reply logFilterReply
		reply.result, reply.err = logfilter.FilterReadAt(ctx, job.source.reader(), job.source.size, opts)
		job.reply <- reply
		wake()
	})
	state.invalidator.Invalidate()
}

func (state *model) consumeLogFilter() {
	lf := state.logFilter
	if lf == nil || lf.job == nil {
		return
	}
	job := lf.job
	select {
	case reply := <-job.reply:
		lf.job = nil
		lf.running = false
		job.cancel()
		current := job.source.currentDocument()
		if !job.export {
			current = current && job.source.currentFile()
		}
		if state.documentIndex(job.doc) < 0 || !current {
			lf.result = logfilter.Result{}
			lf.errText = staleSearchResultNotice
			state.notice = lf.errText
			state.invalidator.Invalidate()
			return
		}
		if job.export {
			if reply.err != nil {
				lf.errText = reply.err.Error()
				state.notice = lf.errText
			} else if job.target == logExportPipeline {
				state.openFilteredPipeline(job.doc, reply.value)
			} else if job.target == logExportNDJSON {
				state.openFilteredNDJSON(reply.value, reply.skipped)
			} else {
				lf.errText = ""
				created := state.space.NewDocument()
				if reply.value != "" {
					created.Editor.Insert(reply.value)
					created.Editor.ClearHistory()
				}
				state.showInActivePane(created)
				state.notice = state.tr("Exported filtered lines to new tab", "已将过滤结果导出至新标签页")
				state.showToast(state.notice)
			}
			state.invalidator.Invalidate()
			return
		}
		if reply.err != nil {
			lf.errText = reply.err.Error()
			lf.result = logfilter.Result{}
			lf.offset, lf.selected = 0, -1
		} else {
			lf.errText = ""
			lf.result = reply.result
			lf.offset = 0
			if len(reply.result.Matches) > 0 {
				lf.selected = 0
			} else {
				lf.selected = -1
			}
		}
		state.invalidator.Invalidate()
	default:
	}
}

func (state *model) applyLogFilterPreset(index int) {
	if index < 0 || index >= len(logFilterPresets) {
		return
	}
	lf := state.ensureLogFilter()
	lf.levelMask ^= logFilterPresets[index].bit
	if lf.levelMask == 0 && lf.query.String() == "" && (lf.excludeQuery == nil || lf.excludeQuery.String() == "") {
		lf.result = logfilter.Result{}
		lf.offset, lf.selected = 0, -1
		lf.errText = ""
		state.invalidator.Invalidate()
		return
	}
	state.runLogFilter()
}

func (state *model) jumpToLogFilterMatch(index int) {
	lf := state.logFilter
	if lf == nil || index < 0 || index >= len(lf.result.Matches) {
		return
	}
	lf.selected = index
	doc := lf.doc
	if !lf.source.current() {
		state.notice = staleSearchResultNotice
		return
	}
	docIdx := state.documentIndex(doc)
	if docIdx < 0 {
		state.notice = state.tr("Source document is closed", "源文档已关闭")
		return
	}
	state.space.Select(docIdx)
	state.showInActivePane(doc)
	match := lf.result.Matches[index]
	if doc.LargeFile() != nil {
		state.jumpLarge(doc, match.Line, largefile.Match{})
	} else {
		doc.GoToLine(match.Line)
		state.codeEditorForPane(state.activePane).Reveal(doc.Editor.ByteOffset(doc.Editor.Caret()))
	}
	state.invalidator.Invalidate()
}

func (state *model) exportLogFilterToNewTab() { state.startLogExport(logExportTab) }

func (state *model) startLogExport(target logExportTarget) {
	lf := state.logFilter
	if lf == nil || lf.running || len(lf.result.Matches) == 0 {
		return
	}
	if state.documentIndex(lf.doc) < 0 || !lf.source.currentDocument() {
		state.notice = staleSearchResultNotice
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	job := &logFilterJob{doc: lf.doc, source: lf.source, export: true, target: target, cancel: cancel, reply: make(chan logFilterReply, 1)}
	matches := append([]logfilter.Match(nil), lf.result.Matches...)
	exportLines, wake := logFilterExportLines, state.invalidator.Invalidate
	lf.job, lf.running, lf.errText = job, true, ""
	crashguard.Go(func() {
		var reply logFilterReply
		if reply.err = ctx.Err(); reply.err != nil {
			// Canceled jobs never need to touch storage.
		} else if !job.source.currentFile() {
			reply.err = errors.New(staleSearchResultNotice)
		} else {
			reply.value, reply.err = exportLines(ctx, job.source.reader(), matches)
			if reply.err == nil && job.target == logExportNDJSON {
				reply.value, reply.skipped, reply.err = filteredJSONObjects(ctx, reply.value)
			}
			if reply.err == nil {
				reply.err = ctx.Err()
			}
			if reply.err == nil && !job.source.currentFile() {
				reply.value = ""
				reply.err = errors.New(staleSearchResultNotice)
			}
		}
		job.reply <- reply
		wake()
	})
	state.invalidator.Invalidate()
}

func (state *model) paintLogFilterPanel(canvas *gfx.Canvas, width, y, height float32) {
	lf := state.ensureLogFilter()
	if lf.focusPend {
		lf.focusPend = false
		canvas.RequestFocusOnce(logFilterQueryID)
	}
	palette := state.palette()
	canvas.Fill(gfx.Rect{Y: y, Width: width, Height: height}, palette.popup)
	canvas.Fill(gfx.Rect{Y: y, Width: width, Height: 1}, palette.border)
	canvas.Fill(gfx.Rect{Y: y + 1, Width: width, Height: 35}, palette.menuBar)

	right := width - 8
	closeBounds := gfx.Rect{X: right - 24, Y: y + 6, Width: 24, Height: 24}
	right = closeBounds.X - 6

	timelineLabel := state.tr("Timeline", "时间轴")
	timelineW := min(float32(88), max(float32(54), canvas.TextWidth(timelineLabel, 11)+16))
	timelineBounds := gfx.Rect{}
	if width >= 620 {
		timelineBounds = gfx.Rect{X: right - timelineW, Y: y + 6, Width: timelineW, Height: 24}
		right = timelineBounds.X - 6
	}

	sliceLabel := state.tr("Time Slice", "时间窗")
	sliceW := min(float32(94), max(float32(52), canvas.TextWidth(sliceLabel, 11)+16))
	sliceBounds := gfx.Rect{}
	if width >= 540 {
		sliceBounds = gfx.Rect{X: right - sliceW, Y: y + 6, Width: sliceW, Height: 24}
		right = sliceBounds.X - 6
	}

	exporting := lf.job != nil && lf.job.export
	exportLabel := state.tr("Export", "导出")
	if exporting {
		exportLabel = state.tr("Cancel", "取消")
	}
	exportW := min(float32(92), max(float32(48), canvas.TextWidth(exportLabel, 11)+18))
	exportBounds := gfx.Rect{X: right - exportW, Y: y + 6, Width: exportW, Height: 24}
	right = exportBounds.X - 6

	runLabel := state.tr("Filter", "过滤")
	runW := min(float32(72), max(float32(44), canvas.TextWidth(runLabel, 11)+18))
	runBounds := gfx.Rect{X: right - runW, Y: y + 6, Width: runW, Height: 24}
	right = runBounds.X - 6

	regexBounds := gfx.Rect{X: right - 26, Y: y + 6, Width: 26, Height: 24}
	right = regexBounds.X - 4
	caseBounds := gfx.Rect{X: right - 26, Y: y + 6, Width: 26, Height: 24}
	right = caseBounds.X - 4

	invertLabel := state.tr("Include", "仅匹配")
	if lf.invert {
		invertLabel = state.tr("Exclude", "排除")
	}
	invertW := max(float32(52), canvas.TextWidth(invertLabel, 11)+16)
	invertBounds := gfx.Rect{X: right - invertW, Y: y + 6, Width: invertW, Height: 24}
	right = invertBounds.X - 6

	showPresets := right-(8+140) >= 216
	var presetRects [len(logFilterPresets)]gfx.Rect
	if showPresets {
		for i := len(logFilterPresets) - 1; i >= 0; i-- {
			w := max(float32(42), canvas.TextWidth(logFilterPresets[i].label, 10)+14)
			presetRects[i] = gfx.Rect{X: right - w, Y: y + 7, Width: w, Height: 22}
			right = presetRects[i].X - 4
		}
		right -= 2
	}

	queryAreaW := max(80, right-8)
	showExcludeField := width >= 760 && queryAreaW >= 240
	includeW := queryAreaW
	var excludeBounds gfx.Rect
	if showExcludeField {
		exW := min(float32(160), max(float32(96), queryAreaW*0.36))
		includeW = queryAreaW - exW - 6
		excludeBounds = gfx.Rect{X: 8 + includeW + 6, Y: y + 6, Width: exW, Height: 24}
	}
	queryBounds := gfx.Rect{X: 8, Y: y + 6, Width: includeW, Height: 24}
	fieldTheme := state.uiTheme()
	fieldTheme.Metrics.ControlHeight, fieldTheme.Metrics.FontSizeM, fieldTheme.Metrics.RadiusControl = 24, 11, 5
	fieldTheme.Border, fieldTheme.Ring = palette.border, palette.accent
	fieldTheme.Background, fieldTheme.Foreground = palette.inputBackground, palette.text
	if lf.errText != "" {
		fieldTheme.Background = palette.invalidInput
	}
	components.PaintInput(canvas, fieldTheme, queryBounds, components.InputSnapshot{
		ID: logFilterQueryID, Label: state.tr("Filter lines", "过滤日志行"),
		Placeholder: state.tr("Include pattern or regex…", "包含关键词或正则…"),
		Value:       lf.query.String(), PlatformEditing: canvas.Focused() == logFilterQueryID,
	})
	if showExcludeField {
		exTheme := fieldTheme
		exTheme.Background = palette.inputBackground
		components.PaintInput(canvas, exTheme, excludeBounds, components.InputSnapshot{
			ID: logFilterExcludeID, Label: state.tr("Exclude lines", "排除日志行"),
			Placeholder: state.tr("Exclude…", "同时排除…"),
			Value:       lf.excludeQuery.String(), PlatformEditing: canvas.Focused() == logFilterExcludeID,
		})
	}

	if showPresets {
		for i, preset := range logFilterPresets {
			id := logFilterPresetScope.At(i)
			bounds := presetRects[i]
			bg, border, ink := palette.toolbar, palette.border, palette.text
			if lf.levelMask&preset.bit != 0 {
				bg, border, ink = palette.selectedRow, palette.accent, palette.accent
			} else if canvas.Hovered() == id {
				bg = palette.hover
			}
			canvas.RoundedBorder(bounds, 11, 1, border, bg)
			canvas.LabelCenter(preset.label, bounds, gfx.TextStyle{Size: 10, Weight: gfx.WeightSemibold, Color: ink})
			canvas.HitWithOptions(id, bounds, preset.label, gfx.HitOptions{Role: gfx.RoleButton, Checked: lf.levelMask&preset.bit != 0, SkipFocus: true})
			if canvas.Clicked(id) {
				state.applyLogFilterPreset(i)
			}
		}
	}

	paintFilterToggle := func(id gfx.ID, bounds gfx.Rect, label, hint string, active bool) bool {
		bg, border, ink := palette.toolbar, palette.border, palette.text
		if active {
			bg, border, ink = palette.selectedRow, palette.accent, palette.accent
		} else if canvas.Hovered() == id {
			bg = palette.hover
		}
		canvas.RoundedBorder(bounds, 5, 1, border, bg)
		canvas.LabelCenter(canvas.FitLine(label, 11, gfx.WeightMedium, bounds.Width-6), bounds, gfx.TextStyle{Size: 11, Weight: gfx.WeightMedium, Color: ink})
		canvas.HitWithOptions(id, bounds, hint, gfx.HitOptions{Role: gfx.RoleButton, Checked: active})
		return canvas.Clicked(id)
	}

	if paintFilterToggle(logFilterInvertID, invertBounds, invertLabel, state.tr("Toggle include or exclude mode", "切换仅匹配或排除模式"), lf.invert) {
		lf.invert = !lf.invert
		if lf.query.String() != "" || lf.levelMask != 0 || lf.excludeQuery.String() != "" {
			state.runLogFilter()
		}
	}
	if paintFilterToggle(logFilterCaseID, caseBounds, "Aa", state.preferenceText("Match case"), lf.matchCase) {
		lf.matchCase = !lf.matchCase
		if lf.query.String() != "" || lf.levelMask != 0 || lf.excludeQuery.String() != "" {
			state.runLogFilter()
		}
	}
	if paintFilterToggle(logFilterRegexID, regexBounds, ".*", state.preferenceText("Regular expression"), lf.regex) {
		lf.regex = !lf.regex
		if lf.query.String() != "" || lf.levelMask != 0 || lf.excludeQuery.String() != "" {
			state.runLogFilter()
		}
	}

	if state.settingsButton(canvas, logFilterRunID, runBounds, runLabel, true) {
		state.runLogFilter()
	}

	canExport := exporting || len(lf.result.Matches) > 0 && !lf.running
	exportBg, exportBorder, exportInk := palette.toolbar, palette.border, palette.muted
	if canExport {
		exportInk = palette.text
		if canvas.Hovered() == logFilterExportID {
			exportBg, exportBorder = palette.hover, palette.accent
		}
	}
	canvas.RoundedBorder(exportBounds, 5, 1, exportBorder, exportBg)
	canvas.LabelCenter(canvas.FitLine(exportLabel, 11, gfx.WeightMedium, exportBounds.Width-8), exportBounds, gfx.TextStyle{Size: 11, Weight: gfx.WeightMedium, Color: exportInk})
	exportHint := state.tr("Export filtered lines to new tab", "导出过滤结果到新标签页")
	if exporting {
		exportHint = state.tr("Cancel export", "取消导出")
	}
	canvas.HitWithOptions(logFilterExportID, exportBounds, exportHint, gfx.HitOptions{Role: gfx.RoleButton, Disabled: !canExport})
	if canExport && canvas.Clicked(logFilterExportID) {
		if exporting {
			state.cancelLogFilterJob()
			state.notice = state.tr("Export canceled", "已取消导出")
		} else {
			state.exportLogFilterToNewTab()
		}
	}

	if timelineBounds.Width > 0 {
		tBg, tBorder, tInk := palette.toolbar, palette.border, palette.text
		if state.logTimelineVisible {
			tBg, tBorder, tInk = palette.selectedRow, palette.accent, palette.accent
		} else if canvas.Hovered() == logFilterTimelineID {
			tBg, tBorder = palette.hover, palette.accent
		}
		canvas.RoundedBorder(timelineBounds, 5, 1, tBorder, tBg)
		canvas.LabelCenter(canvas.FitLine(timelineLabel, 11, gfx.WeightMedium, timelineBounds.Width-8), timelineBounds, gfx.TextStyle{Size: 11, Weight: gfx.WeightMedium, Color: tInk})
		if hitButton(canvas, logFilterTimelineID, timelineBounds, state.tr("Open Log Timeline", "打开日志时间轴")) {
			state.toggleLogTimeline()
		}
	}
	if sliceBounds.Width > 0 {
		sBg, sBorder := palette.toolbar, palette.border
		if canvas.Hovered() == logFilterTimeSliceID {
			sBg, sBorder = palette.hover, palette.accent
		}
		canvas.RoundedBorder(sliceBounds, 5, 1, sBorder, sBg)
		canvas.LabelCenter(canvas.FitLine(sliceLabel, 11, gfx.WeightMedium, sliceBounds.Width-8), sliceBounds, gfx.TextStyle{Size: 11, Weight: gfx.WeightMedium, Color: palette.text})
		if hitButton(canvas, logFilterTimeSliceID, sliceBounds, state.tr("Slice log by time window", "按时间窗截取日志")) {
			state.openTimeSliceDialog()
		}
	}

	canvas.DrawIcon(closeIcon, controlIconBounds(closeBounds), palette.muted)
	if hitButton(canvas, logFilterCloseID, closeBounds, state.tr("Close log filter", "关闭日志过滤")) {
		state.closeLogFilter()
		return
	}

	statusY := y + 36
	statusText := state.tr("Ready — enter a pattern or click ERROR / WARN", "就绪 — 输入关键词或点击上方级别快速过滤")
	statusColor := palette.muted
	switch {
	case exporting:
		statusText = state.tr("Exporting filtered lines...", "正在导出过滤结果…")
		statusColor = palette.accent
	case lf.running:
		statusText = state.tr("Filtering lines...", "正在流式过滤…")
		statusColor = palette.accent
	case lf.errText != "":
		statusText = lf.errText
		statusColor = palette.danger
	case lf.result.TotalScanned > 0 || len(lf.result.Matches) > 0:
		statusText = fmt.Sprintf(state.tr("%d matched / %d scanned", "匹配 %d 行 / 共扫描 %d 行"), len(lf.result.Matches), lf.result.TotalScanned)
		if lf.result.Truncated {
			statusText += state.tr(" (capped at 5000)", "（已达 5000 行上限）")
		}
	}
	ruleRight := width - 8
	if width >= 560 {
		canRelay := !lf.running && len(lf.result.Matches) > 0
		ndLabel := state.tr("→ NDJSON", "→ 表格")
		ndW := max(float32(64), canvas.TextWidth(ndLabel, 10.5)+14)
		ndBounds := gfx.Rect{X: ruleRight - ndW, Y: statusY + 1, Width: ndW, Height: 19}
		ruleRight = ndBounds.X - 6
		plLabel := state.tr("→ Pipeline", "→ 管道")
		plW := max(float32(64), canvas.TextWidth(plLabel, 10.5)+14)
		plBounds := gfx.Rect{X: ruleRight - plW, Y: statusY + 1, Width: plW, Height: 19}
		ruleRight = plBounds.X - 6
		paintRelay := func(id gfx.ID, bounds gfx.Rect, label, hint string, run func()) {
			bg, border, ink := palette.toolbar, palette.border, palette.muted
			if canRelay {
				ink = palette.text
				if canvas.Hovered() == id {
					bg, border = palette.hover, palette.accent
				}
			}
			canvas.RoundedBorder(bounds, 4, 1, border, bg)
			canvas.LabelCenter(canvas.FitLine(label, 10.5, gfx.WeightMedium, bounds.Width-6), bounds, gfx.TextStyle{Size: 10.5, Weight: gfx.WeightMedium, Color: ink})
			canvas.HitWithOptions(id, bounds, hint, gfx.HitOptions{Role: gfx.RoleButton, Disabled: !canRelay, SkipFocus: true})
			if canRelay && canvas.Clicked(id) {
				run()
			}
		}
		paintRelay(logFilterToPipelineID, plBounds, plLabel, state.tr("Send filtered lines to Text Pipeline", "将过滤结果送入流式文本管道"), state.relayLogFilterToPipeline)
		paintRelay(logFilterToNDJSONID, ndBounds, ndLabel, state.tr("Open filtered lines in NDJSON Table view", "将过滤结果打开为 NDJSON 表格视图"), state.relayLogFilterToNDJSON)
	}
	var ruleSetBtnBounds gfx.Rect
	if width >= 460 {
		rsLabel := state.tr("Rule Sets ▾", "规则集 ▾")
		rsW := max(float32(72), canvas.TextWidth(rsLabel, 10.5)+16)
		ruleSetBtnBounds = gfx.Rect{X: ruleRight - rsW, Y: statusY + 1, Width: rsW, Height: 19}
		ruleRight = ruleSetBtnBounds.X - 6
		rsBg, rsBorder, rsInk := palette.toolbar, palette.border, palette.text
		if lf.ruleSetMenuOpen {
			rsBg, rsBorder, rsInk = palette.selectedRow, palette.accent, palette.accent
		} else if canvas.Hovered() == logFilterRuleSetBtnID {
			rsBg = palette.hover
		}
		canvas.RoundedBorder(ruleSetBtnBounds, 4, 1, rsBorder, rsBg)
		canvas.LabelCenter(canvas.FitLine(rsLabel, 10.5, gfx.WeightMedium, ruleSetBtnBounds.Width-6), ruleSetBtnBounds, gfx.TextStyle{Size: 10.5, Weight: gfx.WeightMedium, Color: rsInk})
		canvas.HitWithOptions(logFilterRuleSetBtnID, ruleSetBtnBounds, state.tr("Apply or manage log filter rule sets", "选择、导入或导出日志过滤规则集"), gfx.HitOptions{Role: gfx.RoleButton, Expanded: lf.ruleSetMenuOpen, SkipFocus: true})
		if canvas.Clicked(logFilterRuleSetBtnID) {
			lf.ruleSetMenuOpen = !lf.ruleSetMenuOpen
		}

		canSaveRule := strings.TrimSpace(lf.query.String()) != "" || (lf.excludeQuery != nil && strings.TrimSpace(lf.excludeQuery.String()) != "") || lf.levelMask != 0
		saveLabel := state.tr("Save Rule", "存为规则")
		saveW := max(float32(62), canvas.TextWidth(saveLabel, 10.5)+14)
		saveBounds := gfx.Rect{X: ruleRight - saveW, Y: statusY + 1, Width: saveW, Height: 19}
		ruleRight = saveBounds.X - 8
		svBg, svBorder, svInk := palette.toolbar, palette.border, palette.muted
		if canSaveRule {
			svInk = palette.text
			if canvas.Hovered() == ruleSetSaveID {
				svBg, svBorder = palette.hover, palette.accent
			}
		}
		canvas.RoundedBorder(saveBounds, 4, 1, svBorder, svBg)
		canvas.LabelCenter(canvas.FitLine(saveLabel, 10.5, gfx.WeightRegular, saveBounds.Width-6), saveBounds, gfx.TextStyle{Size: 10.5, Color: svInk})
		canvas.HitWithOptions(ruleSetSaveID, saveBounds, state.tr("Save current filter as rule set", "保存当前过滤条件为规则集"), gfx.HitOptions{Role: gfx.RoleButton, Disabled: !canSaveRule, SkipFocus: true})
		if canSaveRule && canvas.Clicked(ruleSetSaveID) {
			state.saveCurrentLogRuleSet("")
		}
	}
	statusW := max(40, ruleRight-10)
	smallLabel(canvas, canvas.FitLine(statusText, 11, gfx.WeightRegular, statusW), gfx.Rect{X: 10, Y: statusY, Width: statusW, Height: 20}, statusColor, 11)
	if lf.ruleSetMenuOpen && ruleSetBtnBounds.Width > 0 {
		state.paintLogRuleSetPopup(canvas, width, ruleSetBtnBounds)
	}

	listY := y + 58
	listH := max(22, height-62)
	inspectLine := state.logFilterInspectLine(lf)
	var jsonFields []logfilter.JSONField
	var prettyJSON string
	var hasJSON bool
	const maxInspectJSONBytes = 256 << 10
	if len(inspectLine) <= maxInspectJSONBytes {
		if lf.inspectCacheValid && lf.inspectCacheLine == inspectLine {
			jsonFields, prettyJSON, hasJSON = lf.inspectFields, lf.inspectPretty, lf.inspectHasJSON
		} else {
			jsonFields, prettyJSON, hasJSON = logfilter.ParseJSONLine(inspectLine)
			lf.inspectCacheValid = true
			lf.inspectCacheLine = inspectLine
			lf.inspectFields = jsonFields
			lf.inspectPretty = prettyJSON
			lf.inspectHasJSON = hasJSON
		}
	}
	listWidth := width
	var drawerBounds gfx.Rect
	if hasJSON && width >= 560 && listH >= 64 {
		drawerW := min(float32(340), width*0.38)
		listWidth = width - drawerW - 6
		drawerBounds = gfx.Rect{X: listWidth + 4, Y: listY, Width: drawerW - 6, Height: listH}
	}
	canvas.HitWithOptions(logFilterPaneID, gfx.Rect{Y: listY, Width: listWidth, Height: listH}, state.tr("Log filter results", "日志过滤结果"), gfx.HitOptions{Role: gfx.RoleGroup})
	visible := max(1, int(listH/22))
	lf.visible = visible
	lf.offset = min(lf.offset, max(0, len(lf.result.Matches)-visible))
	for row := 0; row < visible && lf.offset+row < len(lf.result.Matches); row++ {
		index := lf.offset + row
		match := lf.result.Matches[index]
		id := logFilterRowScope.At(index)
		bounds := gfx.Rect{X: 6, Y: listY + float32(row)*22, Width: listWidth - 12, Height: 22}
		if index == lf.selected {
			canvas.Rounded(bounds, 5, palette.selectedRow)
			canvas.Rounded(gfx.Rect{X: bounds.X + 2, Y: bounds.Y + 4, Width: 2, Height: bounds.Height - 8}, 1, palette.accent)
		} else if canvas.Hovered() == id {
			canvas.Rounded(bounds, 5, palette.hover)
		}
		rx := bounds.X + 8
		if lvlColor := state.logLevelColor(match.Level, palette); lvlColor != (gfx.Color{}) {
			canvas.Rounded(gfx.Rect{X: rx, Y: bounds.Y + 7, Width: 7, Height: 7}, 3.5, lvlColor)
		}
		rx += 12
		lineTag := fmt.Sprintf("L%d", match.Line)
		lineW := max(42, canvas.TextWidth(lineTag, 11)+8)
		canvas.Label(lineTag, gfx.Rect{X: rx, Y: bounds.Y, Width: lineW, Height: 22}, gfx.TextStyle{Size: 11, Color: palette.accent, Mono: true})
		rx += lineW + 6
		previewW := bounds.X + bounds.Width - rx - 8
		if previewW > 20 {
			canvas.Label(canvas.FitLine(match.Text, 11, gfx.WeightRegular, previewW), gfx.Rect{X: rx, Y: bounds.Y, Width: previewW, Height: 22}, gfx.TextStyle{Size: 11, Color: palette.text, Mono: true})
		}
		canvas.HitWithOptions(id, bounds, lineTag+" "+match.Text, gfx.HitOptions{Role: gfx.RoleButton, Selected: index == lf.selected})
		if canvas.Clicked(id) {
			state.jumpToLogFilterMatch(index)
		}
	}
	if drawerBounds.Width > 0 {
		surface := state.settingsColors()
		canvas.RoundedBorder(drawerBounds, 8, 1, surface.border, surface.card)
		dHead := gfx.Rect{X: drawerBounds.X + 10, Y: drawerBounds.Y + 4, Width: drawerBounds.Width - 20, Height: 24}
		tabBtnW := state.settingsButtonWidth(canvas, state.tr("Open Tab", "新标签打开"))
		tabBtn := gfx.Rect{X: drawerBounds.X + drawerBounds.Width - tabBtnW - 8, Y: drawerBounds.Y + 4, Width: tabBtnW, Height: 22}
		copyBtnW := state.settingsButtonWidth(canvas, state.tr("Copy JSON", "复制 JSON"))
		copyBtn := gfx.Rect{X: tabBtn.X - copyBtnW - 4, Y: drawerBounds.Y + 4, Width: copyBtnW, Height: 22}
		titleW := max(20, copyBtn.X-dHead.X-6)
		state.settingsLabel(canvas, state.tr("JSON Inspector", "JSONL 结构展开"), gfx.Rect{X: dHead.X, Y: dHead.Y, Width: titleW, Height: 22}, palette.text, 11.5, gfx.WeightSemibold)
		if state.settingsButton(canvas, logJSONCopyID, copyBtn, state.tr("Copy JSON", "复制 JSON"), false) {
			if err := app.SetClipboardText(prettyJSON); err == nil {
				msg := state.tr("Copied formatted JSON line", "已复制格式化 JSON 日志")
				state.notice = msg
				state.showToast(msg)
			}
		}
		if state.settingsButton(canvas, logJSONTabID, tabBtn, state.tr("Open Tab", "新标签打开"), true) {
			created := state.space.NewDocument()
			created.Name = "log-entry.json"
			created.Editor.Insert(prettyJSON + "\n")
			created.Editor.ClearHistory()
			state.languages[created] = ".json"
			state.showInActivePane(created)
			state.invalidator.Invalidate()
		}
		actionY := drawerBounds.Y + 30
		if lf.jsonDiffOpen {
			backLabel := state.tr("Back", "返回")
			backW := state.settingsButtonWidth(canvas, backLabel)
			backBtn := gfx.Rect{X: drawerBounds.X + 8, Y: actionY, Width: backW, Height: 22}
			if state.settingsButton(canvas, logJSONDiffBackID, backBtn, backLabel, false) {
				lf.jsonDiffOpen = false
				lf.jsonDiffRows = nil
			}
			state.settingsLabel(canvas, state.tr("Diff with previous line", "与上一条对比"), gfx.Rect{X: backBtn.X + backBtn.Width + 8, Y: actionY, Width: max(20, drawerBounds.Width-backBtn.Width-24), Height: 22}, palette.text, 11, gfx.WeightSemibold)
		} else {
			trackLabel := state.tr("Track in Tabs", "跨标签追踪")
			trackW := state.settingsButtonWidth(canvas, trackLabel)
			trackBtn := gfx.Rect{X: drawerBounds.X + 8, Y: actionY, Width: trackW, Height: 22}
			diffLabel := state.tr("Diff Previous", "与上一条对比")
			diffW := state.settingsButtonWidth(canvas, diffLabel)
			diffBtn := gfx.Rect{X: trackBtn.X + trackBtn.Width + 4, Y: actionY, Width: diffW, Height: 22}
			if state.settingsButton(canvas, logJSONTrackID, trackBtn, trackLabel, false) {
				state.startLogJSONTrack(state.logJSONTrackValue(lf))
			}
			if state.settingsButton(canvas, logJSONDiffID, diffBtn, diffLabel, false) {
				state.diffLogJSONWithPrevious()
			}
		}
		canvas.Fill(gfx.Rect{X: drawerBounds.X + 8, Y: drawerBounds.Y + 56, Width: drawerBounds.Width - 16, Height: 1}, surface.divider)
		bodyRect := gfx.Rect{X: drawerBounds.X + 2, Y: drawerBounds.Y + 58, Width: drawerBounds.Width - 4, Height: max(18, drawerBounds.Height-60)}
		canvas.HitWithOptions(logJSONPanelID, bodyRect, state.tr("JSON Inspector fields", "JSON 字段列表"), gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})
		if lf.jsonDiffOpen {
			rowH := float32(18)
			visible := max(1, int(bodyRect.Height/rowH))
			lf.jsonDiffVisible = visible
			lf.jsonDiffOffset = min(max(0, lf.jsonDiffOffset), max(0, len(lf.jsonDiffRows)-visible))
			canvas.Clip(bodyRect)
			dy := bodyRect.Y + 2
			for di := 0; di < visible && lf.jsonDiffOffset+di < len(lf.jsonDiffRows); di++ {
				row := lf.jsonDiffRows[lf.jsonDiffOffset+di]
				prefix := " "
				ink := palette.text
				if row.kind < 0 {
					prefix = "-"
					ink = palette.diff[0]
				} else if row.kind > 0 {
					prefix = "+"
					ink = palette.diff[1]
				}
				line := prefix + " " + row.lineNo + " " + row.text
				canvas.Label(canvas.FitLine(line, 10.5, gfx.WeightRegular, bodyRect.Width-12), gfx.Rect{X: bodyRect.X + 6, Y: dy, Width: bodyRect.Width - 12, Height: rowH}, gfx.TextStyle{Size: 10.5, Color: ink, Mono: true})
				dy += rowH
			}
			canvas.Unclip()
		} else {
			rowH := float32(20)
			lf.jsonFieldCount = len(jsonFields)
			lf.jsonVisible = max(1, int(bodyRect.Height/rowH))
			lf.jsonScroll = min(max(0, lf.jsonScroll), max(0, len(jsonFields)-lf.jsonVisible))
			if lf.jsonSelectedField >= len(jsonFields) {
				lf.jsonSelectedField = -1
			}
			canvas.Clip(bodyRect)
			fy := bodyRect.Y + 2
			for rIdx := 0; rIdx < lf.jsonVisible && lf.jsonScroll+rIdx < len(jsonFields); rIdx++ {
				idx := lf.jsonScroll + rIdx
				f := jsonFields[idx]
				fid := logJSONFieldScope.At(idx)
				rowRect := gfx.Rect{X: drawerBounds.X + 6, Y: fy, Width: drawerBounds.Width - 12, Height: rowH}
				selected := lf.jsonSelectedField == idx
				if selected {
					canvas.Rounded(rowRect, 4, palette.selectedRow)
				} else if canvas.Hovered() == fid {
					canvas.Rounded(rowRect, 4, palette.hover)
				}
				keyW := min(drawerBounds.Width*0.34, canvas.TextWidth(f.Key, 10.5)+10)
				canvas.Label(canvas.FitLine(f.Key, 10.5, gfx.WeightMedium, keyW), gfx.Rect{X: rowRect.X + 4, Y: fy, Width: keyW, Height: rowH}, gfx.TextStyle{Size: 10.5, Weight: gfx.WeightMedium, Color: palette.accent, Mono: true})
				rightLimit := rowRect.X + rowRect.Width - 4
				if selected && rowRect.Width >= 200 {
					// Inline quick action pills: Filter / Highlight / Copy
					pillBtn := func(id gfx.ID, label string) bool {
						pw := canvas.TextWidthWeight(label, 9.5, gfx.WeightMedium) + 10
						pr := gfx.Rect{X: rightLimit - pw, Y: fy + 2, Width: pw, Height: rowH - 4}
						rightLimit = pr.X - 3
						pbg := surface.btnBg
						if canvas.Hovered() == id {
							pbg = surface.accentSoft
						}
						canvas.RoundedBorder(pr, 4, 1, surface.border, pbg)
						canvas.LabelCenter(label, pr, gfx.TextStyle{Size: 9.5, Weight: gfx.WeightMedium, Color: palette.accent})
						return hitButton(canvas, id, pr, label+" "+f.Key)
					}
					valToken := strings.Trim(f.Value, `"`)
					if pillBtn(logJSONCopyValID, state.tr("Copy", "复制")) {
						_ = app.SetClipboardText(valToken)
						msg := fmt.Sprintf(state.tr("Copied %s", "已复制字段值 %s"), f.Key)
						state.notice = msg
						state.showToast(msg)
					}
					if pillBtn(logJSONHighlightID, state.tr("Mark", "高亮")) && valToken != "" {
						if targetDoc := state.space.Current(); targetDoc != nil {
							if targetDoc.LargeFile() != nil {
								if state.largeStyledTokens == nil {
									state.largeStyledTokens = make(map[*document.Document][tokenStyleCount]string)
								}
								arr := state.largeStyledTokens[targetDoc]
								arr[state.nextAutoTokenStyle%tokenStyleCount] = valToken
								state.largeStyledTokens[targetDoc] = arr
							} else {
								state.styleTokenText(targetDoc, state.nextAutoTokenStyle%tokenStyleCount, valToken)
							}
							state.nextAutoTokenStyle = (state.nextAutoTokenStyle + 1) % tokenStyleCount
							state.invalidator.Invalidate()
						}
					}
					if pillBtn(logJSONFilterID, state.tr("Filter", "过滤")) && valToken != "" {
						lf.regex = false
						lf.invert = false
						setSearchFieldText(lf.query, valToken)
						state.runLogFilter()
					}
				}
				valX := rowRect.X + 8 + keyW
				valW := max(16, rightLimit-valX)
				canvas.Label(canvas.FitLine(f.Value, 10.5, gfx.WeightRegular, valW), gfx.Rect{X: valX, Y: fy, Width: valW, Height: rowH}, gfx.TextStyle{Size: 10.5, Color: palette.text, Mono: true})
				hitW := max(20, rightLimit-rowRect.X)
				canvas.HitWithOptions(fid, gfx.Rect{X: rowRect.X, Y: rowRect.Y, Width: hitW, Height: rowRect.Height}, f.Key+": "+f.Value, gfx.HitOptions{Role: gfx.RoleButton, Selected: selected, SkipFocus: true})
				if canvas.Clicked(fid) {
					if lf.jsonSelectedField == idx {
						lf.jsonSelectedField = -1
					} else {
						lf.jsonSelectedField = idx
					}
				}
				fy += rowH
			}
			canvas.Unclip()
		}
	}
}
