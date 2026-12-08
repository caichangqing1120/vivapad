package main

import (
	"fmt"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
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
}

type pipelineScopeKind uint8

const (
	pipelineScopeNone pipelineScopeKind = iota
	pipelineScopeFull
	pipelineScopeSelection
	pipelineScopeViewport
)

const pipelineMaxFullBytes = 8 << 20

type pipelineUIState struct {
	open       bool
	query      *text.Editor
	focusPend  bool
	offset     int
	visible    int
	lastDoc    *document.Document
	lastSigLen int
	lastSigH   uint64
	lastSpec   string
	lastSelA   int
	lastSelB   int
	scope      pipelineScopeKind
	scopeLines int
	result     pipeline.Result
	errText    string
	lines      []string
}

func (state *model) ensurePipelineUI() *pipelineUIState {
	if state.pipelineUI == nil {
		state.pipelineUI = &pipelineUIState{
			query:    text.NewEditor(""),
			lastSpec: "\x00",
		}
	}
	return state.pipelineUI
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
	ui := state.ensurePipelineUI()
	src, selA, selB, scope, ok := state.pipelineSource(doc)
	if !ok {
		ui.scope = pipelineScopeNone
		ui.scopeLines = 0
		ui.lastDoc = nil
		ui.errText = state.tr("Document is too large; select a region or use Large-File viewport", "文档过大，请先框选一段区域再执行流式管道")
		ui.lines = nil
		return
	}
	sigLen, sigH := contentSignature(src)
	spec := ui.query.String()
	if ui.lastDoc == doc && ui.lastSigLen == sigLen && ui.lastSigH == sigH &&
		ui.lastSpec == spec && ui.lastSelA == selA && ui.lastSelB == selB && ui.scope == scope {
		return
	}
	ui.lastDoc, ui.lastSigLen, ui.lastSigH = doc, sigLen, sigH
	ui.lastSpec, ui.lastSelA, ui.lastSelB = spec, selA, selB
	ui.scope = scope
	ui.scopeLines = pipelineInputLineCount(src)
	ui.offset = 0

	res, err := pipeline.Execute(src, spec)
	if err != nil {
		ui.errText = err.Error()
		return
	}
	ui.errText = ""
	ui.result = res
	trimmed := strings.TrimSuffix(res.Output, "\n")
	if trimmed == "" && res.OutputLines == 0 {
		ui.lines = nil
	} else {
		ui.lines = strings.Split(trimmed, "\n")
	}
}

func (state *model) applyPipelineToDocument() {
	ui := state.ensurePipelineUI()
	doc := state.space.Current()
	if state.splitEnabled {
		doc = state.paneDocument(state.activePane)
	}
	state.syncPipelinePreview(doc)
	if ui.errText != "" {
		state.notice = ui.errText
		return
	}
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
	doc := state.space.Current()
	if state.splitEnabled {
		doc = state.paneDocument(state.activePane)
	}
	state.syncPipelinePreview(doc)
	if ui.errText != "" {
		state.notice = ui.errText
		return
	}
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
	switch event.Key {
	case gfx.KeyEscape:
		if event.Release {
			return gfx.EventResult{Handled: true}, true
		}
		state.pipelineUI.open = false
		state.activeBottomDock = ""
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}, true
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
	ui.offset = min(max(0, ui.offset+step), max(0, len(ui.lines)-max(1, ui.visible)))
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
	if canApply {
		if actionBtn(pipelineApplyID, state.tr("Apply", "写回文档"), true) {
			state.applyPipelineToDocument()
		}
	}
	if actionBtn(pipelineNewTabID, state.tr("New Tab", "新标签"), !canApply) {
		state.openPipelineInNewTab()
	}
	if width >= 720 {
		if actionBtn(pipelineCopyID, state.tr("Copy", "复制"), false) {
			if ui.errText == "" {
				_ = app.SetClipboardText(ui.result.Output)
				state.recordClipboardHistory(ui.result.Output)
				msg := state.tr("Copied pipeline output", "已复制管道结果")
				state.notice = msg
				state.showToast(msg)
			}
		}
	}

	// Metrics badge
	if width >= 620 {
		us := max(50, ui.result.Elapsed.Microseconds())
		metric := fmt.Sprintf("%d → %dL · %.1fms", ui.result.InputLines, ui.result.OutputLines, float64(us)/1000.0)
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
		Placeholder:     state.tr("e.g. grep ERROR | jq .msg | uniq -c | sort -rn   (Enter apply, Cmd/Ctrl+Enter new tab)", "输入阶段，如：grep ERROR | jq .msg | uniq -c | sort -rn"),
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
	if ui.errText != "" {
		smallLabel(canvas, state.tr("Pipeline syntax: ", "管道语法提示：")+ui.errText, body.Inset(gfx.All(12)), palette.danger, 11.5)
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
