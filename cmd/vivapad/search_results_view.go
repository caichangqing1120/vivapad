package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/searchfiles"
)

var (
	resultsPrevPageID       = tree.ID(page, "results-prev-page")
	resultsNextPageID       = tree.ID(page, "results-next-page")
	resultsScrollbarID      = tree.ID(page, "results-scrollbar")
	resultsFilterID         = tree.ID(page, "results-filter-input")
	resultsGroupToggleID    = tree.ID(page, "results-group-toggle")
	resultsCopyLinesID      = tree.ID(page, "results-copy-lines")
	resultsCopyPathsID      = tree.ID(page, "results-copy-paths")
	resultsGroupHeaderScope = tree.Sub(page, tree.Name("results-group-headers"))
)

type resultDisplayRow struct {
	isHeader   bool
	groupIdx   int
	groupKey   string
	groupLabel string
	groupCount int
	collapsed  bool
	matchIdx   int
}

func (state *model) ensureResultsFilter() *text.Editor {
	if state.resultFilter == nil {
		state.resultFilter = text.NewEditor("")
	}
	return state.resultFilter
}

func (state *model) resultMatchDisplayName(index int, match searchfiles.Match) string {
	if state.resultDocument != nil {
		return state.localizedUntitledName(state.resultDocument)
	}
	if state.resultOpenDocuments && index < len(state.resultDocuments) && state.resultDocuments[index] != nil {
		return state.localizedUntitledName(state.resultDocuments[index])
	}
	if match.Path != "" {
		return filepath.Base(match.Path)
	}
	return ""
}

func (state *model) resultMatchGroupKey(index int, match searchfiles.Match) (key, label string) {
	if state.resultDocument != nil {
		name := state.localizedUntitledName(state.resultDocument)
		if state.resultDocument.Path != "" {
			return state.resultDocument.Path, name
		}
		return "doc:" + state.resultDocument.Name, name
	}
	if state.resultOpenDocuments && index < len(state.resultDocuments) && state.resultDocuments[index] != nil {
		doc := state.resultDocuments[index]
		name := state.localizedUntitledName(doc)
		if doc.Path != "" {
			return doc.Path, doc.Path
		}
		return fmt.Sprintf("doc:%p", doc), name
	}
	return match.Path, filepath.Base(match.Path)
}

func (state *model) resultFilteredIndices() []int {
	filterText := ""
	if state.resultFilter != nil {
		filterText = strings.ToLower(strings.TrimSpace(state.resultFilter.String()))
	}
	n := len(state.fileResults.Matches)
	if filterText == "" {
		idx := make([]int, n)
		for i := range n {
			idx[i] = i
		}
		return idx
	}
	out := make([]int, 0, n)
	for i, m := range state.fileResults.Matches {
		name := state.resultMatchDisplayName(i, m)
		if strings.Contains(strings.ToLower(m.Preview), filterText) ||
			strings.Contains(strings.ToLower(name), filterText) ||
			strings.Contains(strings.ToLower(m.Path), filterText) {
			out = append(out, i)
		}
	}
	return out
}

func (state *model) buildResultDisplayRows() []resultDisplayRow {
	indices := state.resultFilteredIndices()
	if !state.resultGroupByFile {
		rows := make([]resultDisplayRow, len(indices))
		for i, mIdx := range indices {
			rows[i] = resultDisplayRow{matchIdx: mIdx}
		}
		return rows
	}
	type fileGroup struct {
		key     string
		label   string
		matches []int
	}
	var groups []fileGroup
	groupPos := make(map[string]int)
	var previous *document.Document
	previousPos := 0
	for _, mIdx := range indices {
		// Open search emits contiguous hits per document. Resolve its label once.
		if state.resultOpenDocuments && mIdx < len(state.resultDocuments) {
			doc := state.resultDocuments[mIdx]
			if doc != nil && doc == previous {
				last := &groups[previousPos]
				last.matches = append(last.matches, mIdx)
				continue
			}
			previous = doc
		}
		k, lbl := state.resultMatchGroupKey(mIdx, state.fileResults.Matches[mIdx])
		pos, exists := groupPos[k]
		if !exists {
			pos = len(groups)
			groupPos[k] = pos
			groups = append(groups, fileGroup{key: k, label: lbl})
		}
		previousPos = pos
		groups[pos].matches = append(groups[pos].matches, mIdx)
	}
	rows := make([]resultDisplayRow, 0, len(groups)+len(indices))
	for gIdx, g := range groups {
		collapsed := state.resultCollapsedGroups != nil && state.resultCollapsedGroups[g.key]
		count := len(g.matches)
		if page := state.openResults; page != nil && page.total > openPageSize && (state.resultFilter == nil || strings.TrimSpace(state.resultFilter.String()) == "") {
			count = page.counts[state.resultDocuments[g.matches[0]]]
		}
		rows = append(rows, resultDisplayRow{
			isHeader:   true,
			groupIdx:   gIdx,
			groupKey:   g.key,
			groupLabel: g.label,
			groupCount: count,
			collapsed:  collapsed,
		})
		if !collapsed {
			for _, mIdx := range g.matches {
				rows = append(rows, resultDisplayRow{matchIdx: mIdx})
			}
		}
	}
	return rows
}

func (state *model) resultDisplayRowCount() int {
	filterActive := state.resultFilter != nil && strings.TrimSpace(state.resultFilter.String()) != ""
	if !state.resultGroupByFile && !filterActive {
		return len(state.fileResults.Matches)
	}
	return len(state.buildResultDisplayRows())
}

func (state *model) copyFilteredResultLines() {
	indices := state.resultFilteredIndices()
	if len(indices) == 0 {
		return
	}
	var b strings.Builder
	for i, mIdx := range indices {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(state.fileResults.Matches[mIdx].Preview)
	}
	fn := state.resultCopyFn
	if fn == nil {
		fn = app.SetClipboardText
	}
	if err := fn(b.String()); err == nil {
		msg := fmt.Sprintf(state.tr("Copied %d matched lines", "已复制 %d 条命中行"), len(indices))
		state.notice = msg
		state.showToast(msg)
	}
}

func (state *model) copyFilteredResultPaths() {
	indices := state.resultFilteredIndices()
	if len(indices) == 0 {
		return
	}
	seen := make(map[string]bool)
	var paths []string
	for _, mIdx := range indices {
		m := state.fileResults.Matches[mIdx]
		p := m.Path
		if p == "" {
			p = state.resultMatchDisplayName(mIdx, m)
		}
		if p != "" && !seen[p] {
			seen[p] = true
			paths = append(paths, p)
		}
	}
	if len(paths) == 0 {
		return
	}
	fn := state.resultCopyFn
	if fn == nil {
		fn = app.SetClipboardText
	}
	if err := fn(strings.Join(paths, "\n")); err == nil {
		msg := fmt.Sprintf(state.tr("Copied %d file paths", "已复制 %d 个文件路径"), len(paths))
		state.notice = msg
		state.showToast(msg)
	}
}

func (state *model) paintResultsToolbarExtras(canvas *gfx.Canvas, width, y, exportReserved float32) float32 {
	if len(state.fileResults.Matches) == 0 {
		return exportReserved
	}
	surface := state.settingsColors()
	palette := state.palette()
	rightX := width - 34 - exportReserved

	drawPill := func(id gfx.ID, label string, active bool) (gfx.Rect, bool) {
		w := max(46, canvas.TextWidthWeight(label, 10.5, gfx.WeightMedium)+14)
		r := gfx.Rect{X: rightX - w, Y: y + 4, Width: w, Height: 21}
		rightX = r.X - 6
		bg, fg, border := surface.btnBg, palette.text, surface.btnBorder
		disabled := false
		if page := state.openResults; page != nil {
			switch id {
			case resultsPrevPageID:
				disabled = page.offset == 0 || state.openSearch != nil
			case resultsNextPageID:
				disabled = page.offset+openPageSize >= page.total || state.openSearch != nil
			}
		}
		if disabled {
			fg = palette.muted
		} else if active {
			bg, fg, border = surface.accentSoft, surface.accent, surface.accentBorder
		} else if canvas.Hovered() == id {
			bg = surface.btnHoverBg
		}
		canvas.RoundedBorder(r, 5, 1, border, bg)
		canvas.LabelCenter(label, r, gfx.TextStyle{Size: 10.5, Weight: gfx.WeightMedium, Color: fg})
		return r, !disabled && hitButton(canvas, id, r, label)
	}

	paged := state.openResults != nil && state.openResults.total > openPageSize
	if paged {
		page := state.openResults
		number, pages := page.offset/openPageSize+1, (page.total-1)/openPageSize+1
		if _, clicked := drawPill(resultsNextPageID, state.tr("Next ›", "下一页"), false); clicked {
			state.changeOpenPage(page.offset+openPageSize, 0)
		}
		label := fmt.Sprintf("%d / %d", number, pages)
		w := canvas.TextWidth(label, 11) + 10
		canvas.LabelCenter(label, gfx.Rect{X: rightX - w, Y: y + 4, Width: w, Height: 21}, gfx.TextStyle{Size: 11, Color: palette.text})
		rightX -= w + 6
		if _, clicked := drawPill(resultsPrevPageID, state.tr("‹ Prev", "上一页"), false); clicked {
			state.changeOpenPage(page.offset-openPageSize, 0)
		}
	}
	if width >= 780 && (!paged || width >= 980) {
		paths, lines := state.tr("Paths", "复制路径"), state.tr("Copy Lines", "复制命中行")
		if paged {
			paths, lines = state.tr("Page Paths", "复制本页路径"), state.tr("Page Lines", "复制本页命中行")
		}
		if _, clicked := drawPill(resultsCopyPathsID, paths, false); clicked {
			state.copyFilteredResultPaths()
		}
		if _, clicked := drawPill(resultsCopyLinesID, lines, false); clicked {
			state.copyFilteredResultLines()
		}
	}
	if width >= 780 || (state.openResults != nil && width >= 540 && !paged) {
		if _, clicked := drawPill(resultsGroupToggleID, state.tr("Group", "按文件分组"), state.resultGroupByFile); clicked {
			state.resultGroupByFile = !state.resultGroupByFile
			state.resultOffset = 0
			state.invalidator.Invalidate()
		}
	}
	if width >= 920 && (!paged || width >= 1160) {
		filterEd := state.ensureResultsFilter()
		curFilter := filterEd.String()
		if curFilter != state.resultLastFilter {
			state.resultLastFilter = curFilter
			state.resultOffset = 0
		}
		placeholder := state.tr("Filter results...", "筛选结果...")
		if paged {
			placeholder = state.tr("Filter this page...", "筛选本页...")
		}
		filterW := float32(138)
		filterRect := gfx.Rect{X: rightX - filterW, Y: y + 4, Width: filterW, Height: 21}
		rightX = filterRect.X - 8
		theme := state.uiTheme()
		theme.Metrics.ControlHeight, theme.Metrics.FontSizeM, theme.Metrics.RadiusControl = 21, 10.5, 5
		theme.Border, theme.Ring = palette.border, palette.accent
		components.PaintInput(canvas, theme, filterRect, components.InputSnapshot{
			ID:              resultsFilterID,
			Label:           state.tr("Filter results", "筛选结果"),
			Placeholder:     placeholder,
			Value:           curFilter,
			PlatformEditing: canvas.Focused() == resultsFilterID,
		})
	}
	return width - 34 - rightX
}

const resultRowHeight = 22

func (state *model) resultScrollbarPointer(event gfx.PointerEvent) gfx.EventResult {
	bar := state.resultBar
	if bar.MaxOffsetY <= 0 {
		return gfx.EventResult{}
	}
	if event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonPrimary {
		state.resultBarDragging = true
		thumb := bar.VerticalThumb
		state.resultBarGrabY = event.Y - thumb.Y
		if state.resultBarGrabY >= 0 && state.resultBarGrabY < thumb.Height {
			return gfx.EventResult{Handled: true}
		}
		// A track click centers the thumb at the pointer, like the editor.
		state.resultBarGrabY = thumb.Height / 2
	} else if event.Kind != gfx.PointerMove || !event.Captured || !state.resultBarDragging {
		state.resultBarDragging = false
		return gfx.EventResult{}
	}
	offset := int(bar.VerticalOffsetForThumb(event.Y-state.resultBarGrabY)/resultRowHeight + 0.5)
	if offset != state.resultOffset {
		state.resultOffset = offset
		state.resultScrolled = true
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (state *model) paintFileResults(canvas *gfx.Canvas, width, y, height float32) {
	palette := state.palette()
	canvas.Fill(gfx.Rect{Y: y, Width: width, Height: height}, palette.popup)
	canvas.Fill(gfx.Rect{Y: y, Width: width, Height: 1}, palette.border)
	canvas.Fill(gfx.Rect{Y: y + 1, Width: width, Height: 28}, palette.menuBar)
	if canvas.Focused() == resultsPaneID || canvas.Focused() == resultsFilterID || canvas.Focused().Scope() == resultScope {
		canvas.Fill(gfx.Rect{Y: y + 1, Width: width, Height: 2}, palette.accent)
	}
	splitterRect := gfx.Rect{Y: y - 2, Width: width, Height: 6}
	if canvas.Hovered() == resultsSplitterID || state.resultResizing {
		canvas.Fill(gfx.Rect{Y: y, Width: width, Height: 2}, palette.accent)
	}
	canvas.HitWithOptions(resultsSplitterID, splitterRect, "Resize find results", gfx.HitOptions{Role: gfx.RoleSlider, Cursor: gfx.PointerCursorResizeVertical, SkipFocus: true})
	query := state.resultQuery
	if query == "" {
		query = state.query.String()
	}
	count := fmt.Sprintf(state.tr("%d matches", "%d 条匹配"), len(state.fileResults.Matches))
	if state.fileResults.Truncated {
		count = fmt.Sprintf(state.tr("first %d matches shown", "仅显示前 %d 条"), len(state.fileResults.Matches))
		query = canvas.FitLine(query, 12, gfx.WeightRegular, max(36, min(160, width*0.23)))
	}
	heading := fmt.Sprintf(state.tr("Find result: %s  (%s, %d files, %d skipped)", "查找结果：%s（%s，已搜索 %d 个文件，跳过 %d 个）"), query, count, state.fileResults.FilesSearched, state.fileResults.FilesSkipped)
	if state.resultDocument != nil {
		docName := state.localizedUntitledName(state.resultDocument)
		heading = fmt.Sprintf(state.tr("Find result: %s  (%s in %s)", "查找结果：%s（%s，%s）"), query, count, docName)
	} else if page := state.openResults; page != nil {
		stats := fmt.Sprintf(state.tr("%d matches in %d of %d files", "%d 条匹配，命中 %d 个文件，已搜索 %d 个"), page.total, len(page.counts), state.fileResults.FilesSearched)
		if state.fileResults.FilesSkipped > 0 {
			stats += fmt.Sprintf(state.tr(", %d large files skipped", "，跳过 %d 个大文件"), state.fileResults.FilesSkipped)
		}
		heading = stats + "  ·  " + state.resultQuery
	} else if state.resultOpenDocuments {
		heading = fmt.Sprintf(state.tr("Find result: %s  (%s in open documents)", "查找结果：%s（%s，已打开文档）"), query, count)
		if state.fileResults.FilesSkipped != 0 {
			query = canvas.FitLine(query, 12, gfx.WeightRegular, max(36, min(160, width*0.23)))
			heading = fmt.Sprintf(state.tr("Find result: %s  (%s in open documents, %d large files skipped)", "查找结果：%s（%s，已打开文档，跳过 %d 个大文件）"), query, count, state.fileResults.FilesSkipped)
		}
	}
	exportReserved := state.paintResultsExportButton(canvas, width, y)
	totalReserved := state.paintResultsToolbarExtras(canvas, width, y, exportReserved)
	heading = canvas.FitLine(heading, 12, gfx.WeightRegular, max(40, width-48-totalReserved))
	smallLabel(canvas, heading, gfx.Rect{X: 10, Y: y + 1, Width: max(40, width-48-totalReserved), Height: 27}, palette.text, 12)
	closeBounds := gfx.Rect{X: width - 29, Y: y + 4, Width: 22, Height: 22}
	canvas.DrawIcon(closeIcon, controlIconBounds(closeBounds), palette.muted)
	if hitButton(canvas, resultsCloseID, closeBounds, state.preferenceText("Close find results")) {
		if focus := state.dismissFileResults(canvas.Focused()); focus != (gfx.ID{}) {
			canvas.RequestFocusOnce(focus)
		}
		return
	}
	canvas.HitWithOptions(resultsPaneID, gfx.Rect{Y: y + 29, Width: width, Height: height - 29}, state.preferenceText("Find results"), gfx.HitOptions{Role: gfx.RoleGroup})
	body := gfx.Rect{Y: y + 30, Width: width, Height: height - 30}
	visible := max(1, int(body.Height/resultRowHeight))
	viewportMoved := visible != state.resultVisible || state.resultScrolled
	state.resultScrolled = false

	var displayRows []resultDisplayRow
	total := len(state.fileResults.Matches)
	if state.resultGroupByFile || (state.resultFilter != nil && strings.TrimSpace(state.resultFilter.String()) != "") {
		displayRows = state.buildResultDisplayRows()
		total = len(displayRows)
		if visible < state.resultVisible && state.resultSelected >= 0 {
			end := min(len(displayRows), state.resultOffset+state.resultVisible)
			for i := state.resultOffset + visible; i < end; i++ {
				if !displayRows[i].isHeader && displayRows[i].matchIdx == state.resultSelected {
					state.resultOffset = i - visible + 1
					break
				}
			}
		}
	} else if visible < state.resultVisible && state.resultSelected >= state.resultOffset+visible &&
		state.resultSelected < state.resultOffset+state.resultVisible {
		state.resultOffset = state.resultSelected - visible + 1
	}
	state.resultVisible = visible
	state.resultOffset = min(state.resultOffset, max(0, total-visible))

	// Only complete rows are drawn. Keep the unused fraction of a row out of the scroll range.
	theme := state.uiTheme()
	theme.Border = palette.muted
	content := gfx.Size{Height: body.Height + float32(max(0, total-visible)*resultRowHeight)}
	area := components.BeginScrollArea(canvas, theme, body, content).ReserveScrollbars().
		Offset(0, float32(state.resultOffset*resultRowHeight)).
		VerticalScrollbar(resultsScrollbarID, state.tr("Find results scrollbar", "查找结果滚动条"), "")
	state.resultBar = area.EndContent()
	width = state.resultBar.Viewport.Width

	focused := canvas.Focused()
	restoreFocus := viewportMoved && focused.Scope() == resultScope
	surface := state.settingsColors()
	var toggleKey string
	for row := 0; row < visible && state.resultOffset+row < total; row++ {
		index := state.resultOffset + row
		item := resultDisplayRow{matchIdx: index}
		if displayRows != nil {
			item = displayRows[index]
		}
		bounds := gfx.Rect{X: 6, Y: body.Y + float32(row)*resultRowHeight, Width: width - 12, Height: resultRowHeight}
		if item.isHeader {
			hdrID := resultsGroupHeaderScope.At(item.groupIdx & resultRowIndexMask)
			if canvas.Hovered() == hdrID {
				canvas.Rounded(bounds, 5, palette.hover)
			} else {
				canvas.Rounded(bounds, 5, surface.card)
			}
			glyph := "▾ "
			if item.collapsed {
				glyph = "▸ "
			}
			title := glyph + item.groupLabel
			badgeText := fmt.Sprintf("%d", item.groupCount)
			badgeW := max(24, canvas.TextWidthWeight(badgeText, 10, gfx.WeightSemibold)+12)
			titleMaxW := max(40, bounds.Width-badgeW-24)
			canvas.Label(canvas.FitLine(title, 11, gfx.WeightSemibold, titleMaxW),
				gfx.Rect{X: bounds.X + 8, Y: bounds.Y, Width: titleMaxW, Height: 22},
				gfx.TextStyle{Size: 11, Weight: gfx.WeightSemibold, Color: palette.text})
			badgeRect := gfx.Rect{X: bounds.X + bounds.Width - badgeW - 8, Y: bounds.Y + 3, Width: badgeW, Height: 16}
			canvas.RoundedBorder(badgeRect, 8, 1, surface.accentBorder, surface.accentSoft)
			canvas.LabelCenter(badgeText, badgeRect, gfx.TextStyle{Size: 9.5, Weight: gfx.WeightSemibold, Color: surface.accent})
			canvas.HitWithOptions(hdrID, bounds, item.groupLabel, gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
			if canvas.Clicked(hdrID) {
				toggleKey = item.groupKey
			}
			continue
		}
		if restoreFocus && state.resultRowID(item.matchIdx) == focused {
			restoreFocus = false
		}
		state.paintSingleMatchResultRow(canvas, item.matchIdx, query, bounds, width, state.resultGroupByFile, palette)
	}
	if restoreFocus {
		canvas.RequestFocusOnce(resultsPaneID)
	}
	if toggleKey != "" {
		if state.resultCollapsedGroups == nil {
			state.resultCollapsedGroups = make(map[string]bool)
		}
		state.resultCollapsedGroups[toggleKey] = !state.resultCollapsedGroups[toggleKey]
		state.invalidator.Invalidate()
	}
}

func (state *model) paintSingleMatchResultRow(canvas *gfx.Canvas, index int, query string, bounds gfx.Rect, width float32, grouped bool, palette *themePalette) {
	match := state.fileResults.Matches[index]
	id := state.resultRowID(index)
	if index == state.resultSelected {
		canvas.Rounded(bounds, 5, palette.selectedRow)
		canvas.Rounded(gfx.Rect{X: bounds.X + 2, Y: bounds.Y + 4, Width: 2, Height: bounds.Height - 8}, 1, palette.accent)
	} else if canvas.Hovered() == id {
		canvas.Rounded(bounds, 5, palette.hover)
	}
	rx := bounds.X + 10
	if grouped {
		rx = bounds.X + 22
	} else {
		name := state.resultMatchDisplayName(index, match)
		nameWidth := min(max(40, width*0.24), canvas.TextWidthStyle(name, gfx.TextStyle{Size: 11, Weight: gfx.WeightSemibold})+4)
		canvas.Label(canvas.FitLine(name, 11, gfx.WeightSemibold, nameWidth), gfx.Rect{X: rx, Y: bounds.Y, Width: nameWidth, Height: 22}, gfx.TextStyle{Size: 11, Weight: gfx.WeightSemibold, Color: palette.text})
		rx += nameWidth
	}
	location := fmt.Sprintf(":%d:%d", match.Line, match.Column)
	if grouped {
		location = fmt.Sprintf("L%d:%d", match.Line, match.Column)
	}
	locWidth := canvas.TextWidth(location, 11) + 4
	canvas.Label(location, gfx.Rect{X: rx, Y: bounds.Y, Width: locWidth, Height: 22}, gfx.TextStyle{Size: 11, Color: palette.accent})
	rx += locWidth + 8
	previewAvail := bounds.X + bounds.Width - rx - 8
	if previewAvail > 20 {
		state.paintResultPreviewHighlighted(canvas, match.Preview, query, gfx.Rect{X: rx, Y: bounds.Y, Width: previewAvail, Height: 22}, palette)
	}
	canvas.HitWithOptions(id, bounds, match.Path, gfx.HitOptions{Role: gfx.RoleButton, Hint: match.Preview, Selected: index == state.resultSelected})
	if canvas.Clicked(id) {
		if selected := state.openFileResult(index); selected && state.space.Current().LargeFile() != nil {
			state.resultFocusMode = false
			canvas.RequestFocusOnce(state.commandEditorFocusID())
		}
	}
}

func findResultHighlightSpan(preview, query string, options document.SearchOptions) (int, int, bool) {
	if preview == "" || query == "" {
		return 0, 0, false
	}
	if sp, ok := document.FirstMatchInText(preview, query, options); ok && sp.Start >= 0 && sp.End > sp.Start && sp.End <= len(preview) {
		return sp.Start, sp.End, true
	}
	if !options.Regex {
		if sp, ok := document.FirstMatchInText(preview, query, document.SearchOptions{MatchCase: false}); ok && sp.Start >= 0 && sp.End > sp.Start && sp.End <= len(preview) {
			return sp.Start, sp.End, true
		}
	}
	return 0, 0, false
}

func (state *model) paintResultPreviewHighlighted(canvas *gfx.Canvas, preview, query string, bounds gfx.Rect, palette *themePalette) {
	style := gfx.TextStyle{Size: 11, Color: palette.muted, Mono: true}
	if query == "" {
		canvas.Label(canvas.FitLine(preview, 11, gfx.WeightRegular, bounds.Width), bounds, style)
		return
	}
	start, end, ok := findResultHighlightSpan(preview, query, state.searchOptions)
	if !ok {
		canvas.Label(canvas.FitLine(preview, 11, gfx.WeightRegular, bounds.Width), bounds, style)
		return
	}
	prefix := preview[:start]
	matched := preview[start:end]
	suffix := preview[end:]
	canvas.Clip(bounds)
	x := bounds.X
	if prefix != "" {
		w := canvas.TextWidthStyle(prefix, style)
		canvas.Label(prefix, gfx.Rect{X: x, Y: bounds.Y, Width: w + 2, Height: bounds.Height}, style)
		x += w
	}
	hlStyle := gfx.TextStyle{Size: 11, Color: palette.accent, Weight: gfx.WeightSemibold, Mono: true}
	mw := canvas.TextWidthStyle(matched, hlStyle)
	if x < bounds.X+bounds.Width {
		canvas.Rounded(gfx.Rect{X: x - 1, Y: bounds.Y + 3, Width: mw + 2, Height: bounds.Height - 6}, 3, palette.toolbarSelected)
		canvas.Label(matched, gfx.Rect{X: x, Y: bounds.Y, Width: mw + 2, Height: bounds.Height}, hlStyle)
		x += mw
	}
	if suffix != "" && x < bounds.X+bounds.Width {
		rem := bounds.X + bounds.Width - x
		canvas.Label(canvas.FitLine(suffix, 11, gfx.WeightRegular, rem), gfx.Rect{X: x, Y: bounds.Y, Width: rem, Height: bounds.Height}, style)
	}
	canvas.Unclip()
}
