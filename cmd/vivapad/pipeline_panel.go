package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/crashguard"
	"vivapad/internal/document"
	"vivapad/internal/pipeline"
)

const textPipelineCommand = "Text Pipeline..."

var (
	pipelinePaneID      = tree.ID(page, "text-pipeline-pane")
	pipelineQueryID     = tree.ID(page, "text-pipeline-query")
	pipelineApplyID     = tree.ID(page, "text-pipeline-apply")
	pipelineNewTabID    = tree.ID(page, "text-pipeline-new-tab")
	pipelineCopyID      = tree.ID(page, "text-pipeline-copy")
	pipelineHelpBtnID   = tree.ID(page, "text-pipeline-help")
	pipelineDiffBtnID   = tree.ID(page, "text-pipeline-diff")
	pipelineFullLargeID = tree.ID(page, "text-pipeline-full-large")
	pipelineCloseID     = tree.ID(page, "text-pipeline-close")
	pipelineRecipeScope = tree.Sub(page, tree.Name("text-pipeline-recipes"))
)

var pipelineRecipes = [...]struct {
	labelEn, labelZh string
	spec             string
}{
	{"ERROR Freq", "ERROR 频次", `grep -i error | uniq -c`},
	{"JSONL .msg", "JSONL 提取", `jq .msg | nonempty`},
	{"Dedup & Sort", "去重排序", `trim | nonempty | uniq | sort`},
	{"Unescape JSON", "解转义美化", `unescape`},
	{"Redact Secrets", "脱敏敏感信息", `redact`},
}

type pipelineScopeKind uint8

const (
	pipelineScopeNone pipelineScopeKind = iota
	pipelineScopeFull
	pipelineScopeSelection
	pipelineScopeViewport
)

const (
	pipelineMaxFullBytes   = 8 << 20
	pipelineAsyncThreshold = 64 << 10
	pipelineDebounceDelay  = 120 * time.Millisecond
)

type pipelineAsyncJob struct {
	gen      uint64
	doc      *document.Document
	editor   *text.Editor
	srcRev   uint64
	baseRev  uint64
	largeTop int
	spec     string
	selA     int
	selB     int
	scope    pipelineScopeKind
	full     bool
	cancel   context.CancelFunc
	reply    chan pipelineAsyncReply
}

type pipelineAsyncReply struct {
	gen    uint64
	result pipeline.Result
	err    error
	full   bool
	capped bool
}

type pipelineUIState struct {
	open         bool
	query        *text.Editor
	focusPend    bool
	offset       int
	visible      int
	lastDoc      *document.Document
	lastEditor   *text.Editor
	lastSrcRev   uint64
	lastBaseRev  uint64
	lastLargeTop int
	lastSigLen   int
	lastSigH     uint64
	lastSpec     string
	lastRedact   string
	lastSelA     int
	lastSelB     int
	scope        pipelineScopeKind
	scopeLines   int
	result       pipeline.Result
	errText      string
	lines        []string
	srcLines     []string
	diffRows     []historyDiffRow
	diffPreview  bool
	helpOpen     bool
	history      []string
	historyIdx   int
	generation   uint64
	resultValid  bool
	resultGen    uint64
	running      bool
	job          *pipelineAsyncJob
	fullJob      *pipelineAsyncJob
}

func (state *model) pipelineSourceIdentity(doc *document.Document) (*text.Editor, uint64, uint64, int) {
	if doc == nil {
		return nil, 0, 0, 0
	}
	if doc.LargeFile() != nil {
		snap := captureDocumentSnapshot(doc)
		top := 0
		if lv := state.largeView(doc, state.activePane); lv != nil {
			top = lv.top
		}
		return nil, snap.revision, snap.baseRevision, top
	}
	if doc.Editor == nil {
		return nil, 0, 0, 0
	}
	return doc.Editor, doc.Editor.TrackEdits(), 0, 0
}

func (state *model) ensurePipelineUI() *pipelineUIState {
	if state.pipelineUI == nil {
		state.pipelineUI = &pipelineUIState{
			query:      text.NewEditor(""),
			lastSpec:   "\x00",
			lastRedact: "\x00",
			historyIdx: -1,
			history:    append([]string(nil), state.pipelineHistory...),
		}
	}
	return state.pipelineUI
}

func (state *model) pipelineRedactSignature() string {
	opts := state.pipelineRedactOptions()
	if !opts.Enabled {
		return "off"
	}
	return fmt.Sprintf("%t/%t/%t/%t/%t", opts.Rules.BearerJWT, opts.Rules.CredentialAssignments, opts.Rules.IP, opts.Rules.Email, opts.Rules.Phone)
}

func (state *model) cancelPipelineJob() {
	ui := state.pipelineUI
	if ui == nil {
		return
	}
	if ui.job != nil {
		if ui.job.cancel != nil {
			ui.job.cancel()
		}
		ui.job = nil
	}
	if ui.fullJob != nil {
		if ui.fullJob.cancel != nil {
			ui.fullJob.cancel()
		}
		ui.fullJob = nil
	}
	ui.generation++
	ui.running = false
	ui.resultValid = false
	ui.lastDoc = nil
	ui.lastSpec = "\x00"
	ui.lastRedact = "\x00"
}

func (state *model) recordPipelineHistory(spec string) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return
	}
	ui := state.ensurePipelineUI()
	updated, changed := recordMRUHistory(ui.history, spec)
	if changed {
		ui.history = updated
		state.pipelineHistory = append([]string(nil), ui.history...)
		if state.preferencesPath != "" {
			_ = state.savePreferences()
		}
	}
	ui.historyIdx = -1
}

func (ui *pipelineUIState) applyPipelineResult(src string, res pipeline.Result, err error) {
	if err != nil {
		ui.errText = err.Error()
		ui.resultValid = false
		ui.diffRows = nil
		return
	}
	ui.errText = ""
	ui.result = res
	ui.resultValid = true
	ui.resultGen = ui.generation
	trimmed := strings.TrimSuffix(res.Output, "\n")
	if trimmed == "" && res.OutputLines == 0 {
		ui.lines = nil
	} else {
		ui.lines = strings.Split(trimmed, "\n")
	}
	srcTrimmed := strings.TrimSuffix(strings.ReplaceAll(strings.ReplaceAll(src, "\r\n", "\n"), "\r", "\n"), "\n")
	if srcTrimmed == "" {
		ui.srcLines = nil
	} else {
		ui.srcLines = strings.Split(srcTrimmed, "\n")
	}
	if ui.diffPreview {
		ui.diffRows, _, _ = buildLocalHistoryDiffRows(srcTrimmed, trimmed)
	} else {
		ui.diffRows = nil
	}
}

func (state *model) consumePipelineResult() {
	ui := state.pipelineUI
	if ui == nil {
		return
	}
	if job := ui.job; job != nil {
		select {
		case reply := <-job.reply:
			if ui.job == job {
				ui.job = nil
				ui.running = false
			}
			if job.cancel != nil {
				job.cancel()
			}
			if reply.gen != ui.generation || errors.Is(reply.err, context.Canceled) {
				return
			}
			curEd, curRev, curBaseRev, curTop := state.pipelineSourceIdentity(job.doc)
			if curEd != job.editor || curRev != job.srcRev || curBaseRev != job.baseRev || curTop != job.largeTop ||
				ui.query.String() != job.spec {
				ui.resultValid = false
				ui.lastSpec = "\x00"
				ui.lastRedact = "\x00"
				state.invalidator.Invalidate()
				return
			}
			src, selA, selB, scope, ok := state.pipelineSource(job.doc)
			if !ok || selA != job.selA || selB != job.selB || scope != job.scope {
				ui.resultValid = false
				ui.lastSpec = "\x00"
				ui.lastRedact = "\x00"
				state.invalidator.Invalidate()
				return
			}
			ui.applyPipelineResult(src, reply.result, reply.err)
			state.invalidator.Invalidate()
		default:
		}
	}
	if fjob := ui.fullJob; fjob != nil {
		select {
		case reply := <-fjob.reply:
			ui.fullJob = nil
			if fjob.cancel != nil {
				fjob.cancel()
			}
			if errors.Is(reply.err, context.Canceled) {
				state.notice = state.tr("Full-file pipeline canceled", "已取消大文件管道执行")
				state.invalidator.Invalidate()
				return
			}
			if reply.err != nil {
				ui.errText = reply.err.Error()
				state.notice = reply.err.Error()
				state.invalidator.Invalidate()
				return
			}
			created := state.space.NewDocument()
			created.Editor.Insert(reply.result.Output)
			created.Editor.ClearHistory()
			state.showInActivePane(created)
			msg := fmt.Sprintf(state.tr("Full-file pipeline output (%d lines)", "大文件管道执行完成（%d 行）"), reply.result.OutputLines)
			if reply.capped {
				msg += state.tr(" (capped at 16 MiB input)", "（输入已截断至 16 MiB）")
			}
			state.notice = msg
			state.showToast(msg)
			state.invalidator.Invalidate()
		default:
		}
	}
}

func (state *model) runPipelineOnFullLargeFile(doc *document.Document) {
	ui := state.ensurePipelineUI()
	if ui.fullJob != nil {
		if ui.fullJob.cancel != nil {
			ui.fullJob.cancel()
		}
		ui.fullJob = nil
		state.notice = state.tr("Full-file pipeline canceled", "已取消大文件管道执行")
		state.invalidator.Invalidate()
		return
	}
	if doc == nil || doc.LargeFile() == nil {
		return
	}
	spec := strings.TrimSpace(ui.query.String())
	if spec == "" {
		ui.errText = state.tr("Enter pipeline stages first", "请先输入管道阶段")
		return
	}
	state.recordPipelineHistory(spec)
	snap := captureDocumentSnapshot(doc)
	totalLen := snap.size
	readLen := min(totalLen, int64(pipeline.MaxOutputBytes))
	capped := totalLen > int64(pipeline.MaxOutputBytes)
	srcReader := io.NewSectionReader(snap.reader(), 0, readLen)
	redactOpts := state.pipelineRedactOptions()
	ctx, cancel := context.WithCancel(context.Background())
	job := &pipelineAsyncJob{doc: doc, full: true, cancel: cancel, reply: make(chan pipelineAsyncReply, 1)}
	ui.fullJob = job
	wake := state.invalidator.Invalidate
	crashguard.Go(func() {
		const maxLines = 200_000
		br := bufio.NewReaderSize(srcReader, 128<<10)
		var b strings.Builder
		lines := 0
		for lines < maxLines {
			if lines&255 == 0 {
				if err := ctx.Err(); err != nil {
					job.reply <- pipelineAsyncReply{err: err, full: true}
					wake()
					return
				}
			}
			chunk, err := br.ReadString('\n')
			if len(chunk) > 0 {
				b.WriteString(chunk)
				lines++
			}
			if err != nil {
				if errors.Is(err, io.EOF) {
					break
				}
				job.reply <- pipelineAsyncReply{err: err, full: true}
				wake()
				return
			}
		}
		if lines >= maxLines {
			capped = true
		}
		if !snap.currentFile() {
			job.reply <- pipelineAsyncReply{err: errors.New("document changed while running pipeline; run again"), full: true}
			wake()
			return
		}
		res, err := pipeline.ExecuteContextWithRedact(ctx, b.String(), spec, redactOpts)
		job.reply <- pipelineAsyncReply{result: res, err: err, full: true, capped: capped}
		wake()
	})
	state.notice = state.tr("Running pipeline on large file…", "正在后台对大文件运行管道…")
	state.invalidator.Invalidate()
}

func (state *model) pipelineVisible() bool {
	return state.pipelineUI != nil && state.pipelineUI.open && !state.distractionFree && !state.postIt.active
}

func (state *model) pipelinePanelHeight(viewportH float32) float32 {
	return min(float32(252), max(float32(176), viewportH*0.38))
}

func (state *model) toggleTextPipeline() {
	ui := state.ensurePipelineUI()
	if ui.open && state.activeBottomDock == "pipeline" {
		ui.open = false
		state.activeBottomDock = ""
		state.requestEditorCommandFocus()
		state.invalidator.Invalidate()
		return
	}
	ui.open = true
	ui.focusPend = true
	state.activeBottomDock = "pipeline"
	state.invalidator.Invalidate()
}

func (state *model) activeBottomDocks() []string {
	var docks []string
	if state.fileResultsVisible() {
		docks = append(docks, "results")
	}
	if state.logFilterVisible() {
		docks = append(docks, "logfilter")
	}
	if state.pipelineVisible() {
		docks = append(docks, "pipeline")
	}
	return docks
}

func (state *model) resolvedBottomDock() string {
	docks := state.activeBottomDocks()
	if len(docks) == 0 {
		return ""
	}
	for _, d := range docks {
		if d == state.activeBottomDock {
			return d
		}
	}
	return docks[len(docks)-1]
}

func (state *model) paintBottomDockSwitcher(canvas *gfx.Canvas, width, y float32, docks []string, active string) {
	palette := state.palette()
	surface := state.settingsColors()
	bar := gfx.Rect{Y: y, Width: width, Height: 26}
	canvas.Fill(bar, surface.sidebar)
	canvas.Fill(gfx.Rect{Y: y, Width: width, Height: 1}, surface.border)

	x := float32(10)
	for idx, kind := range docks {
		var label string
		switch kind {
		case "results":
			label = fmt.Sprintf(state.tr("Search Results (%d)", "查找结果 (%d)"), len(state.fileResults.Matches))
		case "logfilter":
			cnt := 0
			if state.logFilter != nil {
				cnt = len(state.logFilter.result.Matches)
			}
			label = fmt.Sprintf(state.tr("Log Filter (%d)", "日志过滤 (%d)"), cnt)
		case "pipeline":
			label = state.tr("Text Pipeline", "流式文本管道")
		}
		tabW := canvas.TextWidthWeight(label, 11, gfx.WeightMedium) + 20
		pill := gfx.Rect{X: x, Y: y + 3, Width: tabW, Height: 20}
		id := bottomDockTabScope.At(idx)
		isSelected := kind == active
		bg, fg, border := palette.toolbar, palette.muted, surface.border
		if isSelected {
			bg, fg, border = surface.accentSoft, surface.accent, surface.accentBorder
		} else if canvas.Hovered() == id {
			bg, fg = palette.hover, palette.text
		}
		canvas.RoundedBorder(pill, 5, 1, border, bg)
		canvas.LabelCenter(label, pill, gfx.TextStyle{Size: 10.5, Weight: gfx.WeightMedium, Color: fg})
		canvas.HitWithOptions(id, pill, label, gfx.HitOptions{Role: gfx.RoleTab, Selected: isSelected, SkipFocus: true})
		if canvas.Clicked(id) {
			state.activeBottomDock = kind
			state.invalidator.Invalidate()
		}
		x += tabW + 6
	}
}

func pipelineInputLineCount(src string) int {
	if src == "" {
		return 0
	}
	normalized := strings.ReplaceAll(strings.ReplaceAll(src, "\r\n", "\n"), "\r", "\n")
	trimmed := strings.TrimSuffix(normalized, "\n")
	if trimmed == "" {
		return 1
	}
	return strings.Count(trimmed, "\n") + 1
}

func (state *model) pipelineScopeBadgeText() string {
	ui := state.pipelineUI
	if ui == nil {
		return ""
	}
	switch ui.scope {
	case pipelineScopeFull:
		return state.tr("Scope: Full file", "范围：全文")
	case pipelineScopeSelection:
		return fmt.Sprintf(state.tr("Scope: Selection (%d lines)", "范围：选区（%d 行）"), ui.scopeLines)
	case pipelineScopeViewport:
		return fmt.Sprintf(state.tr("Scope: Visible viewport only (%d lines)", "范围：仅当前可见视口（%d 行，大文件）"), ui.scopeLines)
	default:
		return ""
	}
}

func (state *model) pipelineSource(doc *document.Document) (src string, selStart, selEnd int, scope pipelineScopeKind, ok bool) {
	if doc == nil {
		return "", 0, 0, pipelineScopeNone, false
	}
	if doc.LargeFile() != nil {
		lv := state.largeView(doc, state.activePane)
		if lv == nil {
			return "", 0, 0, pipelineScopeNone, false
		}
		if lv.selectAll {
			return "", 0, 0, pipelineScopeNone, false
		}
		if lv.rangeActive && lv.rangeAnchor != lv.rangeCaret {
			lo, hi := min(lv.rangeAnchor, lv.rangeCaret), max(lv.rangeAnchor, lv.rangeCaret)
			span := hi - lo
			if span <= 0 || span > int64(pipelineMaxFullBytes) {
				return "", 0, 0, pipelineScopeNone, false
			}
			snap := captureDocumentSnapshot(doc)
			buf := make([]byte, int(span))
			n, err := io.ReadFull(io.NewSectionReader(snap.reader(), lo, span), buf)
			if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
				return "", 0, 0, pipelineScopeNone, false
			}
			sel := string(buf[:n])
			return sel, 0, len(sel), pipelineScopeSelection, true
		}
		if sel := lv.selectedText(); sel != "" {
			return sel, 0, len(sel), pipelineScopeSelection, true
		}
		return lv.value, 0, len(lv.value), pipelineScopeViewport, true
	}
	if doc.Editor == nil {
		return "", 0, 0, pipelineScopeNone, false
	}
	sel := doc.Editor.Selection()
	r0, r1 := min(sel.Start, sel.End), max(sel.Start, sel.End)
	if r0 < r1 {
		b0, b1 := doc.Editor.ByteOffset(r0), doc.Editor.ByteOffset(r1)
		if b0 >= 0 && b0 < b1 {
			if b1-b0 > pipelineMaxFullBytes {
				return "", 0, 0, pipelineScopeNone, false
			}
			val := doc.Editor.String()
			if b1 <= len(val) {
				return val[b0:b1], b0, b1, pipelineScopeSelection, true
			}
		}
	}
	val := doc.Editor.String()
	if len(val) > pipelineMaxFullBytes {
		return "", 0, 0, pipelineScopeNone, false
	}
	return val, 0, len(val), pipelineScopeFull, true
}

func (state *model) syncPipelinePreview(doc *document.Document) {
	state.syncPipelinePreviewMode(doc, false)
}

func (state *model) syncPipelinePreviewNow(doc *document.Document) {
	state.syncPipelinePreviewMode(doc, true)
}

func (state *model) syncPipelinePreviewMode(doc *document.Document, forceSync bool) {
	ui := state.ensurePipelineUI()
	state.consumePipelineResult()
	src, selA, selB, scope, ok := state.pipelineSource(doc)
	if !ok {
		if ui.job != nil && ui.job.cancel != nil {
			ui.job.cancel()
		}
		ui.job, ui.running = nil, false
		ui.scope = pipelineScopeNone
		ui.scopeLines = 0
		ui.lastDoc = nil
		ui.errText = state.tr("Document is too large; select a region or use Large-File viewport", "文档过大，请先框选一段区域再执行流式管道")
		ui.lines = nil
		ui.diffRows = nil
		return
	}
	ed, srcRev, baseRev, largeTop := state.pipelineSourceIdentity(doc)
	sigLen, sigH := contentSignature(src)
	spec := ui.query.String()
	redactSig := state.pipelineRedactSignature()
	if ui.lastDoc == doc && ui.lastEditor == ed && ui.lastSrcRev == srcRev &&
		ui.lastBaseRev == baseRev && ui.lastLargeTop == largeTop &&
		ui.lastSigLen == sigLen && ui.lastSigH == sigH &&
		ui.lastSpec == spec && ui.lastRedact == redactSig && ui.lastSelA == selA && ui.lastSelB == selB && ui.scope == scope {
		if forceSync && (!ui.resultValid || ui.running || ui.resultGen != ui.generation) {
			if ui.job != nil && ui.job.cancel != nil {
				ui.job.cancel()
			}
			ui.job, ui.running = nil, false
			ui.generation++
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			res, err := pipeline.ExecuteContextWithRedact(ctx, src, spec, state.pipelineRedactOptions())
			ui.applyPipelineResult(src, res, err)
		}
		return
	}
	ui.lastDoc, ui.lastEditor, ui.lastSrcRev, ui.lastBaseRev, ui.lastLargeTop = doc, ed, srcRev, baseRev, largeTop
	ui.lastSigLen, ui.lastSigH = sigLen, sigH
	ui.lastSpec, ui.lastRedact, ui.lastSelA, ui.lastSelB = spec, redactSig, selA, selB
	ui.scope = scope
	ui.scopeLines = pipelineInputLineCount(src)
	ui.offset = 0
	ui.resultValid = false

	if ui.job != nil && ui.job.cancel != nil {
		ui.job.cancel()
	}
	ui.job = nil
	ui.generation++
	gen := ui.generation

	if forceSync || len(src) <= pipelineAsyncThreshold {
		ui.running = false
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		res, err := pipeline.ExecuteContextWithRedact(ctx, src, spec, state.pipelineRedactOptions())
		ui.applyPipelineResult(src, res, err)
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	redactOpts := state.pipelineRedactOptions()
	job := &pipelineAsyncJob{
		gen:      gen,
		doc:      doc,
		editor:   ed,
		srcRev:   srcRev,
		baseRev:  baseRev,
		largeTop: largeTop,
		spec:     spec,
		selA:     selA,
		selB:     selB,
		scope:    scope,
		cancel:   cancel,
		reply:    make(chan pipelineAsyncReply, 1),
	}
	ui.job = job
	ui.running = true
	wake := state.invalidator.Invalidate
	crashguard.Go(func() {
		timer := time.NewTimer(pipelineDebounceDelay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			job.reply <- pipelineAsyncReply{gen: gen, err: ctx.Err()}
			return
		case <-timer.C:
		}
		res, err := pipeline.ExecuteContextWithRedact(ctx, src, spec, redactOpts)
		job.reply <- pipelineAsyncReply{gen: gen, result: res, err: err}
		wake()
	})
}

func (state *model) applyPipelineToDocument() {
	ui := state.ensurePipelineUI()
	if strings.TrimSpace(ui.query.String()) == "" {
		return
	}
	doc := state.space.Current()
	if state.splitEnabled {
		doc = state.paneDocument(state.activePane)
	}
	state.syncPipelinePreviewNow(doc)
	if ui.errText != "" || !ui.resultValid || ui.running {
		if ui.errText != "" {
			state.notice = ui.errText
		}
		return
	}
	state.recordPipelineHistory(ui.query.String())
	if doc == nil || doc.LargeFile() != nil || doc.Lightweight() || state.isReadOnly(doc) {
		state.openPipelineInNewTab()
		return
	}
	val := doc.Editor.String()
	_, selA, selB, _, ok := state.pipelineSource(doc)
	if !ok {
		return
	}
	if _, err := applyToolReplacement(doc, "Apply Text Pipeline", val, selA, selB, ui.result.Output); err != nil {
		state.notice = err.Error()
		return
	}
	msg := fmt.Sprintf(state.tr("Applied pipeline (%d → %d lines)", "已应用文本管道（%d → %d 行）"), ui.result.InputLines, ui.result.OutputLines)
	state.notice = msg
	state.showToast(msg)
}

func (state *model) openPipelineInNewTab() {
	ui := state.ensurePipelineUI()
	if strings.TrimSpace(ui.query.String()) == "" {
		return
	}
	doc := state.space.Current()
	if state.splitEnabled {
		doc = state.paneDocument(state.activePane)
	}
	state.syncPipelinePreviewNow(doc)
	if ui.errText != "" || !ui.resultValid || ui.running {
		if ui.errText != "" {
			state.notice = ui.errText
		}
		return
	}
	state.recordPipelineHistory(ui.query.String())
	created := state.space.NewDocument()
	created.Editor.Insert(ui.result.Output)
	created.Editor.ClearHistory()
	state.showInActivePane(created)
	msg := fmt.Sprintf(state.tr("Opened pipeline output in new tab (%d lines)", "已在新标签页打开管道结果（%d 行）"), ui.result.OutputLines)
	state.notice = msg
	state.showToast(msg)
}

func (state *model) handlePipelineKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if !state.pipelineVisible() {
		return gfx.EventResult{}, false
	}
	if event.Target != pipelineQueryID && event.Target != pipelinePaneID {
		return gfx.EventResult{}, false
	}
	ui := state.ensurePipelineUI()
	switch event.Key {
	case gfx.KeyEscape:
		if event.Release {
			return gfx.EventResult{Handled: true}, true
		}
		if ui.helpOpen {
			ui.helpOpen = false
			return gfx.EventResult{Handled: true, Repaint: true}, true
		}
		state.cancelPipelineJob()
		state.pipelineUI.open = false
		state.activeBottomDock = ""
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}, true
	case gfx.KeyUp, gfx.KeyDown:
		if event.Target == pipelineQueryID && event.Modifiers == 0 && len(ui.history) > 0 {
			if event.Release {
				return gfx.EventResult{Handled: true}, true
			}
			if event.Key == gfx.KeyUp {
				if ui.historyIdx < len(ui.history)-1 {
					ui.historyIdx++
				}
			} else {
				if ui.historyIdx > 0 {
					ui.historyIdx--
				} else {
					ui.historyIdx = -1
				}
			}
			if ui.historyIdx >= 0 && ui.historyIdx < len(ui.history) {
				setSearchFieldText(ui.query, ui.history[ui.historyIdx])
			} else {
				setSearchFieldText(ui.query, "")
			}
			return gfx.EventResult{Handled: true, Repaint: true}, true
		}
	case gfx.KeyEnter:
		if event.Release {
			return gfx.EventResult{Handled: true}, true
		}
		if event.Modifiers&primary() != 0 {
			state.openPipelineInNewTab()
		} else {
			state.applyPipelineToDocument()
		}
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	return gfx.EventResult{}, false
}

func (state *model) scrollPipelinePanel(event gfx.ScrollEvent) gfx.EventResult {
	ui := state.ensurePipelineUI()
	step := 2
	if event.StepY(20) < 0 {
		step = -2
	}
	total := len(ui.lines)
	if ui.diffPreview {
		total = len(ui.diffRows)
	}
	ui.offset = min(max(0, ui.offset+step), max(0, total-max(1, ui.visible)))
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (state *model) paintPipelinePanel(canvas *gfx.Canvas, width, y, height float32) {
	ui := state.ensurePipelineUI()
	palette := state.palette()
	surface := state.settingsColors()
	doc := state.space.Current()
	if state.splitEnabled {
		doc = state.paneDocument(state.activePane)
	}
	state.syncPipelinePreview(doc)

	panel := gfx.Rect{Y: y, Width: width, Height: height}
	canvas.Fill(panel, surface.canvas)
	canvas.Fill(gfx.Rect{Y: y, Width: width, Height: 1}, surface.border)
	canvas.HitWithOptions(pipelinePaneID, panel, state.tr("Text Pipeline", "流式文本管道"), gfx.HitOptions{Role: gfx.RoleGroup})

	if ui.focusPend {
		ui.focusPend = false
		canvas.RequestFocus(pipelineQueryID)
	}

	barH := float32(36)
	bar := gfx.Rect{Y: y + 1, Width: width, Height: barH}
	canvas.Fill(bar, surface.sidebar)
	canvas.Fill(gfx.Rect{Y: y + barH, Width: width, Height: 1}, surface.border)

	// Right-aligned action buttons
	closeBtn := gfx.Rect{X: width - 30, Y: y + 7, Width: 22, Height: 22}
	if canvas.Hovered() == pipelineCloseID {
		canvas.Rounded(closeBtn, 5, palette.hover)
	}
	canvas.DrawIcon(closeIcon, closeBtn.Inset(gfx.All(4)), palette.muted)
	if hitButton(canvas, pipelineCloseID, closeBtn, state.tr("Close Text Pipeline", "关闭流式管道")) {
		state.cancelPipelineJob()
		ui.open = false
		state.activeBottomDock = ""
		canvas.RequestFocus(state.commandEditorFocusID())
		return
	}

	rx := closeBtn.X - 6
	actionBtn := func(id gfx.ID, label string, primary bool) bool {
		w := max(52, canvas.TextWidth(label, 11)+18)
		b := gfx.Rect{X: rx - w, Y: y + 6, Width: w, Height: 24}
		rx = b.X - 5
		return state.settingsButton(canvas, id, b, label, primary)
	}
	canApply := ui.errText == "" && ui.query.String() != "" && doc != nil && doc.LargeFile() == nil && !doc.Lightweight() && !state.isReadOnly(doc)
	{
		lbl := state.tr("Apply", "写回文档")
		w := max(float32(52), canvas.TextWidth(lbl, 11)+18)
		b := gfx.Rect{X: rx - w, Y: y + 6, Width: w, Height: 24}
		rx = b.X - 5
		if state.paintDialogButton(canvas, pipelineApplyID, b, lbl, canApply, !canApply) {
			state.applyPipelineToDocument()
		}
	}
	if actionBtn(pipelineNewTabID, state.tr("New Tab", "新标签"), !canApply) {
		state.openPipelineInNewTab()
	}
	if doc != nil && doc.LargeFile() != nil && width >= 660 {
		fullLbl := state.tr("Full File → Tab", "完整大文件 → 新标签")
		if ui.fullJob != nil {
			fullLbl = state.tr("Cancel Full", "取消大文件运行")
		}
		if actionBtn(pipelineFullLargeID, fullLbl, ui.fullJob != nil) {
			state.runPipelineOnFullLargeFile(doc)
		}
	}
	if width >= 720 {
		if actionBtn(pipelineCopyID, state.tr("Copy", "复制"), false) {
			if strings.TrimSpace(ui.query.String()) != "" {
				state.syncPipelinePreviewNow(doc)
				if ui.errText == "" && ui.resultValid && !ui.running {
					_ = app.SetClipboardText(ui.result.Output)
					state.recordClipboardHistory(ui.result.Output)
					msg := state.tr("Copied pipeline output", "已复制管道结果")
					state.notice = msg
					state.showToast(msg)
				}
			}
		}
	}
	if width >= 640 {
		if actionBtn(pipelineDiffBtnID, state.tr("Diff", "差异"), ui.diffPreview) {
			ui.diffPreview = !ui.diffPreview
			ui.offset = 0
			if ui.diffPreview && ui.errText == "" {
				ui.diffRows, _, _ = buildLocalHistoryDiffRows(strings.Join(ui.srcLines, "\n"), strings.TrimSuffix(ui.result.Output, "\n"))
			}
		}
	}
	helpBtnRect := gfx.Rect{X: rx - 24, Y: y + 6, Width: 24, Height: 24}
	rx = helpBtnRect.X - 5
	if state.settingsButton(canvas, pipelineHelpBtnID, helpBtnRect, "?", ui.helpOpen) {
		ui.helpOpen = !ui.helpOpen
	}

	// Metrics badge
	if width >= 620 {
		metric := state.tr("Running…", "计算中…")
		if !ui.running {
			us := max(50, ui.result.Elapsed.Microseconds())
			metric = fmt.Sprintf("%d → %dL · %.1fms", ui.result.InputLines, ui.result.OutputLines, float64(us)/1000.0)
		}
		mw := canvas.TextWidth(metric, 10.5) + 14
		mb := gfx.Rect{X: rx - mw, Y: y + 8, Width: mw, Height: 20}
		if mb.X > 220 {
			canvas.RoundedBorder(mb, 5, 1, surface.border, surface.card)
			canvas.LabelCenter(metric, mb, gfx.TextStyle{Size: 10.5, Color: palette.accent})
			rx = mb.X - 6
		}
	}

	// Pipe icon/prefix + Query input
	smallLabel(canvas, "Pipe ❯", gfx.Rect{X: 10, Y: y + 6, Width: 44, Height: 24}, palette.accent, 11.5)
	inputW := max(140, rx-58)
	inputTheme := state.uiTheme()
	inputTheme.Metrics.ControlHeight, inputTheme.Metrics.FontSizeM, inputTheme.Metrics.RadiusControl = 25, 11.5, 6
	inputTheme.Border, inputTheme.Ring = surface.border, palette.accent
	inputTheme.Background, inputTheme.Foreground = palette.inputBackground, palette.text
	components.PaintInput(canvas, inputTheme, gfx.Rect{X: 54, Y: y + 6, Width: inputW, Height: 25}, components.InputSnapshot{
		ID: pipelineQueryID, Label: state.tr("Pipeline stages", "流式变换管道"),
		Placeholder:     state.tr("e.g. grep ERROR | jq .msg | uniq -c   (↑↓ history · Enter apply · Cmd/Ctrl+Enter tab)", "如：grep ERROR | jq .msg | uniq -c（↑↓ 历史 · Enter 写回 · Cmd/Ctrl+Enter 新标签）"),
		Value:           ui.query.String(),
		PlatformEditing: canvas.Focused() == pipelineQueryID,
	})

	// Sub-bar with 1-click recipe chips + explicit scope badge
	chipBarY := y + barH + 1
	chipBarH := float32(26)
	canvas.Fill(gfx.Rect{Y: chipBarY, Width: width, Height: chipBarH}, palette.tabs)
	canvas.Fill(gfx.Rect{Y: chipBarY + chipBarH - 1, Width: width, Height: 1}, surface.border)
	chipMaxX := width - 12
	if scopeText := state.pipelineScopeBadgeText(); scopeText != "" {
		sw := canvas.TextWidthWeight(scopeText, 10.5, gfx.WeightMedium) + 16
		maxBadgeW := max(120, width-84)
		if sw > maxBadgeW {
			sw = maxBadgeW
		}
		sb := gfx.Rect{X: width - 10 - sw, Y: chipBarY + 3, Width: sw, Height: 19}
		sbg, sfg, sborder := surface.card, palette.muted, surface.border
		switch ui.scope {
		case pipelineScopeSelection:
			sbg, sfg, sborder = surface.accentSoft, surface.accent, surface.accentBorder
		case pipelineScopeViewport:
			sbg, sfg, sborder = surface.card, palette.warning, palette.warning
		}
		canvas.RoundedBorder(sb, 9.5, 1, sborder, sbg)
		canvas.LabelCenter(canvas.FitLine(scopeText, 10.5, gfx.WeightMedium, sw-10), sb, gfx.TextStyle{
			Size: 10.5, Weight: gfx.WeightMedium, Color: sfg,
		})
		chipMaxX = sb.X - 8
	}
	cx := float32(10)
	smallLabel(canvas, state.tr("Presets:", "快捷管道："), gfx.Rect{X: cx, Y: chipBarY + 2, Width: 60, Height: 22}, palette.muted, 10.5)
	cx += 62
	for rIdx, rec := range pipelineRecipes {
		lbl := state.tr(rec.labelEn, rec.labelZh)
		cw := canvas.TextWidth(lbl, 10.5) + 16
		if cx+cw > chipMaxX {
			break
		}
		chip := gfx.Rect{X: cx, Y: chipBarY + 3, Width: cw, Height: 19}
		cid := pipelineRecipeScope.At(rIdx)
		active := strings.TrimSpace(ui.query.String()) == rec.spec
		cbg, cfg, cborder := surface.card, palette.text, surface.border
		if active {
			cbg, cfg, cborder = surface.accentSoft, surface.accent, surface.accentBorder
		} else if canvas.Hovered() == cid {
			cbg = palette.hover
		}
		canvas.RoundedBorder(chip, 9.5, 1, cborder, cbg)
		canvas.LabelCenter(lbl, chip, gfx.TextStyle{Size: 10.5, Color: cfg})
		canvas.HitWithOptions(cid, chip, lbl, gfx.HitOptions{Role: gfx.RoleButton, Hint: rec.spec, SkipFocus: true})
		if canvas.Clicked(cid) {
			ui.query = text.NewEditor(rec.spec)
			canvas.RequestFocus(pipelineQueryID)
		}
		cx += cw + 6
	}

	// Output preview body
	bodyTop := chipBarY + chipBarH
	bodyH := max(24, y+height-bodyTop)
	body := gfx.Rect{Y: bodyTop, Width: width, Height: bodyH}
	canvas.Fill(body, palette.editorBackground)
	if ui.helpOpen {
		canvas.Clip(body)
		cheatLines := []string{
			state.tr("Stages (chain with |):  grep [-i] [-v] <regex>  ·  jq <.field.sub[]>", "可用阶段（用 | 串联）：grep [-i] [-v] <正则>  ·  jq <.field.sub[]>"),
			state.tr("Columns & regex:        col 1,3 / cut -d, -f2  ·  extract <regex>  ·  replace <re> <to>", "列与正则处理：          col 1,3 / cut -d, -f2  ·  extract <正则>  ·  replace <正则> <目标>"),
			state.tr("Order & dedup:          sort [-r] [-n]  ·  uniq [-c]  ·  head <N>  ·  tail <N>", "排序与去重：            sort [-r] [-n]  ·  uniq [-c]  ·  head <N>  ·  tail <N>"),
			state.tr("Cleanup & JSON:         trim  ·  nonempty  ·  upper  ·  lower  ·  unescape  ·  pretty", "清洗与格式化：          trim  ·  nonempty  ·  upper  ·  lower  ·  unescape  ·  pretty"),
		}
		for i, cl := range cheatLines {
			ry := bodyTop + 8 + float32(i)*20
			if ry+20 > bodyTop+bodyH {
				break
			}
			canvas.Label(canvas.FitLine(cl, 11.5, gfx.WeightRegular, max(40, width-24)),
				gfx.Rect{X: 12, Y: ry, Width: max(40, width-24), Height: 20},
				gfx.TextStyle{Size: 11.5, Color: palette.text, Mono: true, MonoFace: state.editorMonoFace()})
		}
		canvas.Unclip()
		return
	}
	if ui.errText != "" {
		smallLabel(canvas, state.tr("Pipeline syntax: ", "管道语法提示：")+ui.errText, body.Inset(gfx.All(12)), palette.danger, 11.5)
		return
	}
	if ui.diffPreview {
		rowH := float32(19)
		ui.visible = max(1, int((bodyH-6)/rowH))
		ui.offset = min(ui.offset, max(0, len(ui.diffRows)-ui.visible))
		monoFace := state.editorMonoFace()
		canvas.Clip(body)
		for i := 0; i < ui.visible && ui.offset+i < len(ui.diffRows); i++ {
			dr := ui.diffRows[ui.offset+i]
			ry := bodyTop + 3 + float32(i)*rowH
			rowRect := gfx.Rect{X: 0, Y: ry, Width: width, Height: rowH}
			fg := palette.editorForeground
			mark := " "
			switch dr.kind {
			case -1:
				canvas.Fill(rowRect, gfx.RGBA(239, 68, 68, 0.13))
				fg = palette.danger
				mark = "-"
			case 1:
				canvas.Fill(rowRect, gfx.RGBA(34, 197, 94, 0.13))
				fg = palette.changeSaved
				mark = "+"
			}
			canvas.Label(dr.lineNo, gfx.Rect{X: 4, Y: ry, Width: 38, Height: rowH}, gfx.TextStyle{Size: 10.5, Color: palette.muted, Mono: true, MonoFace: monoFace})
			lineTxt := strings.ReplaceAll(mark+" "+dr.text, "\t", "    ")
			canvas.Label(canvas.FitLine(lineTxt, 11.5, gfx.WeightRegular, max(40, width-52)),
				gfx.Rect{X: 46, Y: ry, Width: max(40, width-52), Height: rowH},
				gfx.TextStyle{Size: 11.5, Color: fg, Mono: true, MonoFace: monoFace})
		}
		canvas.Unclip()
		return
	}
	if len(ui.lines) == 0 {
		smallLabel(canvas, state.tr("(0 matching output lines)", "（无匹配输出行）"), body.Inset(gfx.All(12)), palette.muted, 11.5)
		return
	}
	rowH := float32(19)
	ui.visible = max(1, int((bodyH-6)/rowH))
	ui.offset = min(ui.offset, max(0, len(ui.lines)-ui.visible))
	monoFace := state.editorMonoFace()
	gutterW := float32(46)
	canvas.Fill(gfx.Rect{X: 0, Y: bodyTop, Width: gutterW, Height: bodyH}, palette.gutter)
	canvas.Clip(body)
	for i := 0; i < ui.visible && ui.offset+i < len(ui.lines); i++ {
		lnIdx := ui.offset + i
		ry := bodyTop + 3 + float32(i)*rowH
		numStr := fmt.Sprintf("%4d", lnIdx+1)
		canvas.Label(numStr, gfx.Rect{X: 4, Y: ry, Width: gutterW - 8, Height: rowH}, gfx.TextStyle{
			Size: 11, Color: palette.muted, Mono: true, MonoFace: monoFace,
		})
		lineTxt := strings.ReplaceAll(ui.lines[lnIdx], "\t", "    ")
		canvas.Label(canvas.FitLine(lineTxt, 12, gfx.WeightRegular, max(40, width-gutterW-16)),
			gfx.Rect{X: gutterW + 8, Y: ry, Width: max(40, width-gutterW-16), Height: rowH},
			gfx.TextStyle{Size: 12, Color: palette.editorForeground, Mono: true, MonoFace: monoFace})
	}
	canvas.Unclip()
}
