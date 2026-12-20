package main

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/outline"
)

const (
	outlinePanelCommand     = "Outline Panel"
	structureOutlineCommand = "Structure Outline"
)

var (
	outlineCopySubtreeID  = tree.ID(page, "outline-copy-subtree")
	outlineExpandAllID    = tree.ID(page, "outline-expand-all")
	outlineCollapseAllID  = tree.ID(page, "outline-collapse-all")
	outlineQueryExtractID = tree.ID(page, "outline-query-extract")
	outlineQueryPreviewID = tree.ID(page, "outline-query-preview")
	outlineRowCopyScope   = tree.Sub(page, tree.Name("outline-row-copy"))
)

func outlineExpandedSignature(m map[string]bool) uint64 {
	if len(m) == 0 {
		return 0
	}
	var acc uint64 = uint64(len(m)) * 0x9e3779b97f4a7c15
	for k, v := range m {
		var h uint64 = 14695981039346656037
		for i := 0; i < len(k); i++ {
			h ^= uint64(k[i])
			h *= 1099511628211
		}
		if v {
			h = (h ^ 0x5555555555555555) * 0x9e3779b97f4a7c15
		} else {
			h = (h ^ 0xaaaaaaaaaaaaaaaa) * 0xbf58476d1ce4e5b9
		}
		acc += h
	}
	return acc
}

func (state *model) ensureOutlineFilter() *text.Editor {
	if state.outlineFilter == nil {
		state.outlineFilter = text.NewEditor("")
	}
	return state.outlineFilter
}

func (state *model) toggleOutlinePanel() {
	state.toggleLeftDock("outline")
	state.invalidator.Invalidate()
}

// toggleStructureOutline opens the unified structure outline: structured
// JSON/XML/YAML/Markdown documents use the outline tree, while code documents
// fall back to the syntax symbol list. Legacy Function List / Outline Panel
// command IDs remain valid for direct compatibility jumps.
func (state *model) toggleStructureOutline(doc *document.Document) {
	if doc == nil {
		doc = state.space.Current()
	}
	mode := state.languageFor(doc)
	useOutline := outline.Supports(mode, "")
	if !useOutline && doc != nil && doc.Editor != nil && doc.LargeFile() == nil && !doc.Lightweight() {
		useOutline = outline.Supports(mode, state.cachedDocText(doc))
	}
	if useOutline {
		state.toggleLeftDock("outline")
	} else {
		state.toggleLeftDock("functions")
	}
	state.invalidator.Invalidate()
}

func (state *model) outlineForDoc(doc *document.Document) ([]outline.Node, error, bool) {
	if doc == nil {
		return nil, nil, false
	}
	mode := state.languageFor(doc)
	s := state.ensureDocSession(doc)
	if doc.LargeFile() != nil {
		if !strings.EqualFold(mode, ".json") {
			return nil, nil, false
		}
		snap := captureDocumentSnapshot(doc)
		if s.hasOutline && s.outline.size == snap.size && s.outline.revision == snap.revision &&
			s.outline.baseRev == snap.baseRevision && s.outline.mode == mode {
			state.outlineCacheDoc, state.outlineNodes, state.outlineErr = doc, s.outline.nodes, s.outline.err
			return s.outline.nodes, s.outline.err, true
		}
		scanCap := min(snap.size, int64(32<<20))
		nodes, _, err := outline.ParseJSONStream(io.NewSectionReader(snap.reader(), 0, scanCap), 2000, 6)
		totalNodes, maxDepth := 0, 0
		if err == nil {
			totalNodes, maxDepth = outline.CountStats(nodes)
		}
		s.outline = outlineSessionCache{
			revision: snap.revision, baseRev: snap.baseRevision, size: snap.size, mode: mode,
			nodes: nodes, err: err, totalNodes: totalNodes, maxDepth: maxDepth, hasStats: err == nil,
		}
		s.hasOutline = true
		state.outlineCacheDoc, state.outlineCacheLen, state.outlineCacheHash, state.outlineCacheMode = doc, int(snap.size), snap.revision, mode
		state.outlineNodes, state.outlineErr = nodes, err
		return nodes, err, true
	}
	if doc.Editor == nil {
		return nil, nil, false
	}
	rev := doc.Editor.TrackEdits()
	if s.hasOutline && s.outline.revision == rev && s.outline.mode == mode {
		state.outlineCacheDoc, state.outlineNodes, state.outlineErr = doc, s.outline.nodes, s.outline.err
		return s.outline.nodes, s.outline.err, true
	}
	value := state.cachedDocText(doc)
	var nodes []outline.Node
	var err error
	if doc.Lightweight() {
		if !strings.EqualFold(mode, ".json") {
			return nil, nil, false
		}
		nodes, _, err = outline.ParseJSONStreamString(value, 2000, 6)
	} else {
		if !outline.Supports(mode, value) {
			return nil, nil, false
		}
		nodes, err = outline.Parse(mode, value)
	}
	totalNodes, maxDepth := 0, 0
	if err == nil {
		totalNodes, maxDepth = outline.CountStats(nodes)
	}
	s.outline = outlineSessionCache{
		revision: rev, size: int64(len(value)), mode: mode,
		nodes: nodes, err: err, totalNodes: totalNodes, maxDepth: maxDepth, hasStats: err == nil,
	}
	s.hasOutline = true
	state.outlineCacheDoc, state.outlineCacheLen, state.outlineCacheHash, state.outlineCacheMode = doc, len(value), rev, mode
	state.outlineNodes, state.outlineErr = nodes, err
	return nodes, err, true
}

func (state *model) scrollOutlinePanel(event gfx.ScrollEvent) gfx.EventResult {
	step := 1
	if event.StepY(22) < 0 {
		step = -1
	}
	state.outlineOffset = min(max(0, state.outlineOffset+step), max(0, len(state.outlineFlat)-state.outlinePageRows))
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (state *model) outlineFilterKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if event.Key == gfx.KeyEscape {
		if event.Release {
			return gfx.EventResult{Handled: true}, true
		}
		state.requestEditorCommandFocus()
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}, true
	}
	if event.Key == gfx.KeyUp || event.Key == gfx.KeyDown || event.Key == gfx.KeyEnter {
		return state.outlinePanelKey(event)
	}
	return gfx.EventResult{}, false
}

func (state *model) outlinePanelKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if !state.outlineVisible || state.activeDock() != "outline" || len(state.outlineFlat) == 0 {
		return gfx.EventResult{}, false
	}
	isOutlineTarget := event.Target == outlinePanelID || event.Target == outlineFilterID || event.Target.Scope() == outlineRowScope
	if !isOutlineTarget {
		return gfx.EventResult{}, false
	}
	if event.Target == outlineFilterID && (event.Key == gfx.KeyLeft || event.Key == gfx.KeyRight) {
		return gfx.EventResult{}, false
	}
	switch event.Key {
	case gfx.KeyUp, gfx.KeyDown, gfx.KeyLeft, gfx.KeyRight, gfx.KeyEnter:
		if event.Release {
			return gfx.EventResult{Handled: true}, true
		}
	default:
		return gfx.EventResult{}, false
	}
	selIdx := -1
	for i, fn := range state.outlineFlat {
		if fn.Node.Path == state.outlineSelectedPath && state.outlineSelectedPath != "" {
			selIdx = i
			break
		}
	}
	switch event.Key {
	case gfx.KeyUp, gfx.KeyDown:
		if selIdx < 0 {
			selIdx = 0
		} else if event.Key == gfx.KeyDown {
			selIdx = min(len(state.outlineFlat)-1, selIdx+1)
		} else {
			selIdx = max(0, selIdx-1)
		}
		item := state.outlineFlat[selIdx]
		state.outlineSelectedPath = item.Node.Path
		state.outlineSelectedLine = item.Node.Line
		if selIdx < state.outlineOffset {
			state.outlineOffset = selIdx
		} else if state.outlinePageRows > 0 && selIdx >= state.outlineOffset+state.outlinePageRows {
			state.outlineOffset = selIdx - state.outlinePageRows + 1
		}
		return gfx.EventResult{Handled: true, Repaint: true}, true
	case gfx.KeyRight:
		if selIdx >= 0 && state.outlineFlat[selIdx].HasChildren && !state.outlineFlat[selIdx].Expanded {
			if state.outlineExpanded == nil {
				state.outlineExpanded = make(map[string]bool)
			}
			state.outlineExpanded[state.outlineFlat[selIdx].Node.Path] = true
			state.outlineExpandedGen++
			return gfx.EventResult{Handled: true, Repaint: true}, true
		}
		return gfx.EventResult{Handled: true}, true
	case gfx.KeyLeft:
		if selIdx >= 0 && state.outlineFlat[selIdx].HasChildren && state.outlineFlat[selIdx].Expanded {
			if state.outlineExpanded == nil {
				state.outlineExpanded = make(map[string]bool)
			}
			state.outlineExpanded[state.outlineFlat[selIdx].Node.Path] = false
			state.outlineExpandedGen++
			return gfx.EventResult{Handled: true, Repaint: true}, true
		}
		return gfx.EventResult{Handled: true}, true
	case gfx.KeyEnter:
		if selIdx < 0 {
			selIdx = 0
		}
		item := state.outlineFlat[selIdx]
		doc := state.space.Current()
		if state.splitEnabled {
			doc = state.paneDocument(state.activePane)
		}
		if doc != nil {
			state.outlineSelectedPath = item.Node.Path
			state.outlineSelectedLine = item.Node.Line
			if lf := doc.LargeFile(); lf != nil {
				v := state.largeView(doc, state.activePane)
				v.top = max(1, item.Node.Line)
				v.fraction = 0
			} else if doc.Editor != nil {
				val := state.cachedDocText(doc)
				off := min(max(0, item.Node.Offset), len(val))
				doc.Editor.MoveTo(doc.Editor.RuneIndex(off), false)
				state.codeEditor().Reveal(off)
			}
		}
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}, true
	}
	return gfx.EventResult{}, false
}

func outlineCaretHighlightPath(flat []outline.FlatNode, caretLine int) string {
	best := ""
	bestLine := -1
	for _, item := range flat {
		if item.Node.Line <= caretLine && item.Node.Line >= bestLine {
			bestLine = item.Node.Line
			best = item.Node.Path
		}
	}
	return best
}

func (state *model) paintOutlinePanel(canvas *gfx.Canvas, bounds gfx.Rect) {
	palette := state.palette()
	doc := state.space.Current()
	if state.splitEnabled {
		doc = state.paneDocument(state.activePane)
	}
	copyBtnW := float32(60)
	state.paintLeftDockChrome(canvas, bounds, state.tr("Outline", "结构大纲"), copyBtnW*2+4, outlineCloseID, state.tr("Close Outline Panel", "关闭大纲面板"), "outline")

	var selectedNode outline.Node
	hasSelectedNode := false
	for _, fn := range state.outlineFlat {
		if fn.Node.Path == state.outlineSelectedPath && state.outlineSelectedPath != "" {
			selectedNode = fn.Node
			hasSelectedNode = true
			break
		}
	}

	subBtn := gfx.Rect{X: bounds.Width - 28 - copyBtnW*2 - 4, Y: bounds.Y + 5, Width: copyBtnW, Height: 22}
	subEnabled := hasSelectedNode && doc != nil && (doc.Editor != nil || doc.LargeFile() != nil)
	subBg, subFg := palette.toolbar, palette.text
	if !subEnabled {
		subFg = palette.muted
	} else if canvas.Hovered() == outlineCopySubtreeID {
		subBg = palette.hover
	}
	canvas.RoundedBorder(subBtn, 5, 1, palette.border, subBg)
	subLabel := state.tr("Subtree", "复制子树")
	canvas.LabelCenter(canvas.FitLine(subLabel, 10, gfx.WeightRegular, subBtn.Width-6), subBtn, gfx.TextStyle{Size: 10, Color: subFg})
	canvas.HitWithOptions(outlineCopySubtreeID, subBtn, state.tr("Copy Subtree", "复制子树"), gfx.HitOptions{Role: gfx.RoleButton, Disabled: !subEnabled, SkipFocus: true})
	if subEnabled && canvas.Clicked(outlineCopySubtreeID) {
		sub := ""
		if doc.LargeFile() != nil {
			snap := captureDocumentSnapshot(doc)
			sub = outline.ExtractSubtreeReaderAt(snap.reader(), snap.size, selectedNode, 4<<20)
		} else if doc.Editor != nil {
			sub = outline.ExtractSubtree(state.cachedDocText(doc), selectedNode)
		}
		if sub != "" {
			fn := state.outlineCopyFn
			if fn == nil {
				fn = app.SetClipboardText
			}
			if err := fn(sub); err == nil {
				msg := state.tr("Copied subtree: ", "已复制子树：") + selectedNode.Path
				state.notice = msg
				state.showToast(msg)
			}
		}
	}

	copyBtn := gfx.Rect{X: bounds.Width - 28 - copyBtnW, Y: bounds.Y + 5, Width: copyBtnW, Height: 22}
	copyEnabled := state.outlineSelectedPath != ""
	copyBg, copyFg := palette.toolbar, palette.text
	if !copyEnabled {
		copyFg = palette.muted
	} else if canvas.Hovered() == outlineCopyPathID {
		copyBg = palette.hover
	}
	canvas.RoundedBorder(copyBtn, 5, 1, palette.border, copyBg)
	canvas.LabelCenter(state.tr("Copy Path", "复制路径"), copyBtn, gfx.TextStyle{Size: 10.5, Color: copyFg})
	canvas.HitWithOptions(outlineCopyPathID, copyBtn, state.tr("Copy Path", "复制路径"), gfx.HitOptions{Role: gfx.RoleButton, Disabled: !copyEnabled, SkipFocus: true})
	if copyEnabled && canvas.Clicked(outlineCopyPathID) {
		fn := state.outlineCopyFn
		if fn == nil {
			fn = app.SetClipboardText
		}
		if err := fn(state.outlineSelectedPath); err == nil {
			msg := state.tr("Copied path: ", "已复制路径：") + state.outlineSelectedPath
			state.notice = msg
			state.showToast(msg)
		} else {
			state.notice = err.Error()
		}
	}

	filterEd := state.ensureOutlineFilter()
	state.paintLeftDockFilter(canvas, gfx.Rect{X: 8, Y: bounds.Y + 39, Width: max(40, bounds.Width-62), Height: 26},
		outlineFilterID, state.tr("Filter outline or $.path", "筛选大纲或 $.路径"), state.tr("Filter keys or $.path", "筛选键名或 $.路径"), filterEd.String(), &state.outlineFilterFocus)

	nodes, err, supported := state.outlineForDoc(doc)
	if state.outlineExpanded == nil {
		state.outlineExpanded = make(map[string]bool)
	}
	expAllBtn := gfx.Rect{X: bounds.Width - 50, Y: bounds.Y + 41, Width: 20, Height: 22}
	colAllBtn := gfx.Rect{X: bounds.Width - 28, Y: bounds.Y + 41, Width: 20, Height: 22}
	expHint := state.tr("Expand all", "全部展开")
	colHint := state.tr("Collapse all", "全部折叠")
	if canvas.Hovered() == outlineExpandAllID {
		canvas.Rounded(expAllBtn, 4, palette.hover)
	}
	canvas.DrawIcon(expandAllIcon, expAllBtn.Inset(gfx.All(3)), palette.muted)
	canvas.HoverHint(page, expAllBtn, expHint, outlineExpandAllID)
	if hitButton(canvas, outlineExpandAllID, expAllBtn, expHint) && supported && err == nil {
		state.outlineExpanded = outline.ExpandMap(nodes, true)
		state.outlineExpandedGen++
	}
	if canvas.Hovered() == outlineCollapseAllID {
		canvas.Rounded(colAllBtn, 4, palette.hover)
	}
	canvas.DrawIcon(collapseAllIcon, colAllBtn.Inset(gfx.All(3)), palette.muted)
	canvas.HoverHint(page, colAllBtn, colHint, outlineCollapseAllID)
	if hitButton(canvas, outlineCollapseAllID, colAllBtn, colHint) && supported && err == nil {
		state.outlineExpanded = outline.ExpandMap(nodes, false)
		state.outlineExpandedGen++
	}

	footerH := float32(22)
	query := strings.TrimSpace(filterEd.String())
	surface := state.settingsColors()
	treeTop := bounds.Y + 72
	if outline.IsPathQuery(query) && supported && err == nil && doc != nil && doc.Editor != nil {
		qRev := doc.Editor.TrackEdits()
		qMode := state.languageFor(doc)
		os := state.ensureDocSession(doc)
		var qRes outline.QueryResult
		var qErr error
		if os.outline.hasPath && os.outline.pathRev == qRev && os.outline.pathMode == qMode && os.outline.pathExpr == query {
			qRes, qErr = os.outline.pathRes, os.outline.pathErr
		} else {
			qRes, qErr = outline.Query(state.cachedDocText(doc), qMode, query)
			os.outline.pathRev = qRev
			os.outline.pathMode = qMode
			os.outline.pathExpr = query
			os.outline.pathRes = qRes
			os.outline.pathErr = qErr
			os.outline.hasPath = true
		}
		qH := float32(118)
		if qErr != nil {
			qH = 52
		}
		qBox := gfx.Rect{X: 8, Y: treeTop, Width: max(40, bounds.Width-16), Height: qH}
		canvas.RoundedBorder(qBox, 8, 1, surface.accentBorder, surface.card)
		if qErr != nil {
			state.interfaceLabel(canvas, state.tr("Query error: ", "路径表达式错误：")+qErr.Error(), qBox.Inset(gfx.All(10)), palette.danger, 10.5)
		} else {
			matchText := fmt.Sprintf(state.tr("%d matches", "匹配 %d 项"), qRes.Count)
			extLabel := state.tr("Extract Tab", "提取到新标签")
			extW := state.settingsButtonWidth(canvas, extLabel)
			extBtn := gfx.Rect{X: qBox.X + qBox.Width - extW - 8, Y: qBox.Y + 6, Width: extW, Height: 22}
			badgeW := min(max(36, extBtn.X-qBox.X-14), canvas.TextWidthWeight(matchText, 10, gfx.WeightSemibold)+14)
			badge := gfx.Rect{X: qBox.X + 8, Y: qBox.Y + 7, Width: badgeW, Height: 20}
			canvas.RoundedBorder(badge, 6, 1, surface.accentBorder, surface.accentSoft)
			canvas.LabelCenter(canvas.FitLine(matchText, 10, gfx.WeightSemibold, badge.Width-6), badge, gfx.TextStyle{Size: 10, Color: surface.accent, Weight: gfx.WeightSemibold})
			if state.settingsButton(canvas, outlineQueryExtractID, extBtn, extLabel, true) {
				created := state.space.NewDocument()
				created.Name = "query-result.json"
				created.Editor.Insert(qRes.Formatted)
				created.Editor.ClearHistory()
				state.languages[created] = ".json"
				state.showInActivePane(created)
				msg := state.tr("Extracted query result to new tab", "已将路径查询结果提取到新标签页")
				state.notice = msg
				state.showToast(msg)
				state.invalidator.Invalidate()
			}
			previewLines := strings.Split(strings.TrimRight(qRes.Formatted, "\n"), "\n")
			state.outlineQueryTotal = len(previewLines)
			state.outlineQueryVisible = 5
			state.outlineQueryScroll = min(max(0, state.outlineQueryScroll), max(0, len(previewLines)-state.outlineQueryVisible))
			previewRect := gfx.Rect{X: qBox.X + 4, Y: qBox.Y + 32, Width: qBox.Width - 8, Height: max(16, qBox.Height-36)}
			canvas.HitWithOptions(outlineQueryPreviewID, previewRect, state.tr("JSONPath query preview", "路径查询结果预览"), gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})
			canvas.Clip(previewRect)
			py := qBox.Y + 34
			for i := 0; i < state.outlineQueryVisible && state.outlineQueryScroll+i < len(previewLines); i++ {
				lr := gfx.Rect{X: qBox.X + 9, Y: py + float32(i)*15.5, Width: qBox.Width - 18, Height: 15}
				canvas.Label(canvas.FitLine(previewLines[state.outlineQueryScroll+i], 10.5, gfx.WeightRegular, lr.Width), lr, gfx.TextStyle{Size: 10.5, Color: palette.text, Mono: true})
			}
			canvas.Unclip()
		}
		treeTop += qH + 6
	}

	rowArea := gfx.Rect{X: 1, Y: treeTop, Width: bounds.Width - 2, Height: max(0, bounds.Y+bounds.Height-treeTop-footerH)}
	canvas.HitWithOptions(outlinePanelID, rowArea, state.tr("Document outline tree", "文档结构大纲"), gfx.HitOptions{Role: gfx.RoleGroup})

	treeQuery := query
	if outline.IsPathQuery(query) {
		treeQuery = ""
	}
	if supported && err == nil {
		s := state.ensureDocSession(doc)
		expSig := outlineExpandedSignature(state.outlineExpanded)
		if s != nil && s.hasOutline && s.outline.hasFlat && s.outline.flatQuery == treeQuery && s.outline.flatGen == expSig {
			state.outlineFlat = s.outline.flat
		} else {
			flat := outline.Flatten(nodes, state.outlineExpanded, treeQuery)
			state.outlineFlat = flat
			if s != nil && s.hasOutline {
				s.outline.flat = flat
				s.outline.flatQuery = treeQuery
				s.outline.flatGen = expSig
				s.outline.hasFlat = true
			}
		}
	} else {
		state.outlineFlat = nil
	}
	if supported && err == nil {
		totalNodes, maxDepth := 0, 0
		if s := state.docSession(doc); s != nil && s.hasOutline && s.outline.hasStats {
			totalNodes, maxDepth = s.outline.totalNodes, s.outline.maxDepth
		} else {
			totalNodes, maxDepth = outline.CountStats(nodes)
		}
		statsRect := gfx.Rect{X: 9, Y: bounds.Y + bounds.Height - footerH, Width: max(20, bounds.Width-18), Height: footerH}
		canvas.Fill(gfx.Rect{X: 0, Y: statsRect.Y, Width: bounds.Width, Height: 1}, palette.border)
		statsText := fmt.Sprintf(state.tr("%d nodes · depth %d", "%d 节点 · %d 层"), totalNodes, maxDepth)
		smallLabel(canvas, canvas.FitLine(statsText, 10.5, gfx.WeightRegular, statsRect.Width), statsRect, palette.muted, 10.5)
	}
	state.outlinePageRows = max(1, int(rowArea.Height/23))
	state.outlineOffset = min(max(0, state.outlineOffset), max(0, len(state.outlineFlat)-state.outlinePageRows))

	canvas.Clip(rowArea)
	jumpOffset := -1
	jumpPath := ""
	jumpLine := 0
	togglePath := ""
	toggleCur := false
	copiedRowPath := ""

	caretOutlinePath := ""
	if doc != nil && doc.LargeFile() == nil && doc.Editor != nil && len(state.outlineFlat) > 0 {
		caretLine, _ := doc.Position()
		caretOutlinePath = outlineCaretHighlightPath(state.outlineFlat, caretLine)
	}
	for pos := state.outlineOffset; pos < len(state.outlineFlat) && pos-state.outlineOffset < state.outlinePageRows; pos++ {
		item := state.outlineFlat[pos]
		row := gfx.Rect{X: 4, Y: rowArea.Y + float32(pos-state.outlineOffset)*23, Width: rowArea.Width - 7, Height: 23}
		rowID := outlineRowScope.At(pos & functionRowIndexMask)
		copyRowID := outlineRowCopyScope.At(pos & functionRowIndexMask)
		selected := item.Node.Path == state.outlineSelectedPath && state.outlineSelectedPath != ""
		followActive := !selected && caretOutlinePath != "" && item.Node.Path == caretOutlinePath
		rowHovered := canvas.Hovered() == rowID || canvas.Hovered() == copyRowID
		if selected {
			canvas.Rounded(row, 5, palette.selectedRow)
			canvas.Rounded(gfx.Rect{X: row.X + 2, Y: row.Y + 4, Width: 2, Height: row.Height - 8}, 1, palette.accent)
		} else if followActive {
			tint := palette.accent
			tint.Alpha = 0.12
			canvas.Rounded(row, 5, tint)
			canvas.Rounded(gfx.Rect{X: row.X + 2, Y: row.Y + 6, Width: 2, Height: row.Height - 12}, 1, palette.accent)
		} else if rowHovered {
			canvas.Rounded(row, 5, palette.hover)
		}

		indent := float32(min(6, item.Node.Depth)) * 12
		if item.HasChildren {
			togRect := gfx.Rect{X: row.X + 4 + indent, Y: row.Y + 3, Width: 16, Height: 17}
			togID := outlineToggleScope.At(pos & functionRowIndexMask)
			if canvas.Hovered() == togID {
				canvas.Rounded(togRect, 4, palette.hover)
			}
			glyph := "▸"
			if item.Expanded {
				glyph = "▾"
			}
			canvas.LabelCenter(glyph, togRect, gfx.TextStyle{Size: 10.5, Color: palette.muted})
			canvas.HitWithOptions(togID, togRect, state.tr("Toggle node", "展开/折叠"), gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
			if canvas.Clicked(togID) {
				togglePath = item.Node.Path
				toggleCur = item.Expanded
			}
		}

		labelX := row.X + 22 + indent
		lineHint := ":" + strconv.Itoa(item.Node.Line)
		hintW := canvas.TextWidth(lineHint, 10) + 6
		actionReserve := hintW
		showInlineCopy := item.Node.Path != "" && (rowHovered || selected)
		copyPill := gfx.Rect{X: row.X + row.Width - 22, Y: row.Y + 3, Width: 18, Height: 17}
		if showInlineCopy {
			actionReserve = 24
		}
		labelW := max(16, row.X+row.Width-labelX-actionReserve-6)
		labelText := canvas.FitLine(item.Node.Label, 11, gfx.WeightRegular, labelW)
		state.interfaceLabel(canvas, labelText, gfx.Rect{X: labelX, Y: row.Y, Width: labelW, Height: row.Height}, palette.text, 11)
		if !showInlineCopy {
			canvas.Label(lineHint, gfx.Rect{X: row.X + row.Width - hintW, Y: row.Y, Width: hintW, Height: row.Height}, gfx.TextStyle{Size: 10, Color: palette.muted})
		}

		hitRight := row.X + row.Width
		if showInlineCopy {
			hitRight = copyPill.X - 2
		}
		hitRect := gfx.Rect{X: labelX - 2, Y: row.Y, Width: max(12, hitRight-(labelX-2)), Height: row.Height}
		if !item.HasChildren {
			hitRect = gfx.Rect{X: row.X, Y: row.Y, Width: max(12, hitRight-row.X), Height: row.Height}
		}
		canvas.HitWithOptions(rowID, hitRect, item.Node.Label, gfx.HitOptions{
			Role: gfx.RoleButton,
			Hint: fmt.Sprintf("%s (line %d)", item.Node.Path, item.Node.Line),
		})
		if canvas.Clicked(rowID) {
			jumpOffset = item.Node.Offset
			jumpPath = item.Node.Path
			jumpLine = item.Node.Line
		}
		if showInlineCopy {
			if canvas.Hovered() == copyRowID {
				canvas.Rounded(copyPill, 4, palette.toolbarHover)
			}
			canvas.DrawIcon(copyIcon, copyPill.Inset(gfx.All(2.5)), palette.muted)
			copyRowLabel := state.tr("Copy path ", "复制路径 ") + item.Node.Path
			if hitButton(canvas, copyRowID, copyPill, copyRowLabel) {
				copiedRowPath = item.Node.Path
			}
		}
	}

	if len(state.outlineFlat) == 0 {
		msg := state.tr("Open a JSON, YAML, or XML document", "打开 JSON、YAML 或 XML 文档即可查看大纲")
		if supported {
			if err != nil {
				msg = state.tr("Parse error: ", "解析失败：") + err.Error()
			} else if query != "" {
				msg = state.tr("No matching nodes", "无匹配节点")
			} else {
				msg = state.tr("Empty structure", "暂无结构节点")
			}
		}
		smallLabel(canvas, canvas.FitLine(msg, 11, gfx.WeightRegular, rowArea.Width-20), gfx.Rect{X: 12, Y: rowArea.Y + 8, Width: rowArea.Width - 20, Height: 24}, palette.muted, 11)
	}
	canvas.Unclip()

	if togglePath != "" {
		state.outlineExpanded[togglePath] = !toggleCur
		state.outlineExpandedGen++
		state.invalidator.Invalidate()
	}
	if copiedRowPath != "" {
		state.outlineSelectedPath = copiedRowPath
		fn := state.outlineCopyFn
		if fn == nil {
			fn = app.SetClipboardText
		}
		if err := fn(copiedRowPath); err == nil {
			msg := state.tr("Copied path: ", "已复制路径：") + copiedRowPath
			state.notice = msg
			state.showToast(msg)
		}
	}
	if jumpPath != "" && doc != nil {
		state.outlineSelectedPath = jumpPath
		state.outlineSelectedLine = jumpLine
		if lf := doc.LargeFile(); lf != nil {
			v := state.largeView(doc, state.activePane)
			target := max(1, jumpLine)
			if prog := lf.Progress(); target <= 1 && jumpOffset > 0 && prog.Size > 0 && prog.Lines > 1 {
				ratio := float64(jumpOffset) / float64(prog.Size)
				target = max(1, min(prog.Lines, int(ratio*float64(prog.Lines))+1))
			}
			v.top = target
			v.fraction = 0
			state.focusEditorOnTabClick(canvas)
			state.invalidator.Invalidate()
		} else if doc.Editor != nil {
			val := state.cachedDocText(doc)
			off := min(max(0, jumpOffset), len(val))
			doc.Editor.MoveTo(doc.Editor.RuneIndex(off), false)
			state.codeEditor().Reveal(off)
			state.focusEditorOnTabClick(canvas)
			state.invalidator.Invalidate()
		}
	}
}
