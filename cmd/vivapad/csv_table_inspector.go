package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/csvtable"
	"vivapad/internal/document"
	"vivapad/internal/texttools"
)

var (
	csvInspectorPanelID   = tree.ID(page, "csv-inspector-panel")
	csvInspectorCopyRowID = tree.ID(page, "csv-inspector-copy-row")
	csvInspectorCopyScope = tree.Sub(page, tree.Name("csv-inspector-copy-field"))
)

func (state *model) sortCSVColumn(st *csvTableState, colIdx int) {
	if st == nil {
		return
	}
	if st.sortCol == colIdx {
		if st.sortAsc {
			st.sortAsc = false
		} else {
			// 3rd click restores original unsorted order.
			st.sortCol = -1
			st.sortAsc = true
		}
	} else {
		st.sortCol, st.sortAsc = colIdx, true
	}
	st.selectedCol = colIdx
	st.statsValid = false
	if st.isVirtual() {
		if st.sortCol < 0 {
			st.virtual.SetSort(-1, true)
		} else if !st.virtual.SetSort(colIdx, st.sortAsc) {
			msg := state.tr("Filter rows first (< 50k) before sorting huge streaming tables", "超大流式表格（> 5 万行）请先输入筛选词缩小范围后再排序")
			state.notice = msg
			state.showToast(msg)
		}
	} else if st.table != nil {
		if st.sortCol < 0 {
			st.filtered = st.table.FilterRows(st.filter.String())
		} else {
			st.table.SortRows(st.filtered, colIdx, st.sortAsc)
		}
	}
	state.invalidator.Invalidate()
}

func (st *csvTableState) selectedRowCells() (srcRow int, cells []string, ok bool) {
	if st == nil || st.activeRowCount() == 0 {
		return 0, nil, false
	}
	pos := st.selectedRow
	if pos < 0 || pos >= st.activeRowCount() {
		pos = st.scrollRow
	}
	if pos < 0 || pos >= st.activeRowCount() {
		return 0, nil, false
	}
	if st.isVirtual() {
		vr, found := st.virtual.RowAt(pos)
		if !found {
			return 0, nil, false
		}
		return vr.RowIndex, vr.Cells, true
	}
	if st.table == nil || pos >= len(st.filtered) {
		return 0, nil, false
	}
	idx := st.filtered[pos]
	if idx < 0 || idx >= len(st.table.Rows) {
		return 0, nil, false
	}
	return idx, st.table.Rows[idx], true
}

func (state *model) copyCSVColumn(st *csvTableState, colIdx int) {
	if st == nil {
		return
	}
	cols := st.headers()
	if colIdx < 0 || colIdx >= len(cols) {
		return
	}
	var values []string
	if st.isVirtual() {
		if tbl, _, err := st.virtual.ExportSampleTable(csvtable.MaxVirtualExportRows); err == nil && tbl != nil {
			for _, row := range tbl.Rows {
				if colIdx < len(row) {
					values = append(values, row[colIdx])
				}
			}
		}
	} else if st.table != nil {
		for _, rowIdx := range st.filtered {
			if rowIdx < 0 || rowIdx >= len(st.table.Rows) {
				continue
			}
			row := st.table.Rows[rowIdx]
			if colIdx < len(row) {
				values = append(values, row[colIdx])
			}
		}
	}
	if err := app.SetClipboardText(strings.Join(values, "\n")); err != nil {
		state.notice = err.Error()
		return
	}
	msg := state.tr("Copied column to clipboard", "已复制整列内容")
	state.notice = msg
	state.showToast(msg)
}

func (state *model) copySelectedCSVRowJSON(st *csvTableState) {
	cols := st.headers()
	_, cells, ok := st.selectedRowCells()
	if !ok || len(cols) == 0 {
		return
	}
	tmp := &csvtable.Table{
		Headers: cols,
		Rows:    [][]string{cells},
	}
	if out, err := tmp.ExportJSON([]int{0}); err == nil {
		_ = app.SetClipboardText(out)
		msg := state.tr("Copied row JSON to clipboard", "已复制当前行 JSON")
		state.notice = msg
		state.showToast(msg)
	}
}

func (state *model) applyCSVCellEdit(doc *document.Document, st *csvTableState) {
	if doc == nil || st == nil || st.table == nil || st.isVirtual() || doc.LargeFile() != nil || state.isReadOnly(doc) {
		return
	}
	if st.parsedAsNDJSON {
		if st.ndjsonTruncated {
			msg := state.tr("Truncated NDJSON table (>50k rows) is read-only to prevent data loss", "超长 NDJSON 表格（>5 万行）为只读检视以防数据截断")
			state.notice = msg
			state.showToastKind(msg, toastWarning)
			state.invalidator.Invalidate()
			return
		}
		if !st.matchesEditor(doc) {
			msg := state.tr("The source changed. Select the cell again.", "源码已修改，请重新选择单元格。")
			state.notice = msg
			state.showToast(msg)
			state.invalidator.Invalidate()
			return
		}
		cols := st.headers()
		if st.editRow < 0 || st.editCol < 0 || st.editCol >= len(cols) {
			return
		}
		newVal := st.cellEditor.String()
		if newVal == st.editOriginal {
			return
		}
		updated, err := csvtable.UpdateNDJSONLine(doc.Editor.String(), st.editRow, cols[st.editCol], newVal)
		if err != nil {
			msg := state.tr("NDJSON edit refused: ", "NDJSON 写回被拒绝：") + err.Error()
			state.notice = msg
			state.showToastKind(msg, toastWarning)
			state.invalidator.Invalidate()
			return
		}
		state.recordLocalHistory(doc, "format")
		if err := replaceDocumentText(doc, updated); err != nil {
			state.notice = err.Error()
			return
		}
		st.table.SetCell(st.editRow, st.editCol, st.cellEditor.String())
		st.sourceRevision = doc.Editor.TrackEdits()
		st.statsValid = false
		st.lastFilter = "\x00"
		msg := state.tr("Updated NDJSON field losslessly (Ctrl/Cmd+Z to undo)", "已无损更新 NDJSON 字段并写回源码（支持 Ctrl/Cmd+Z 撤销）")
		state.notice = msg
		state.showToast(msg)
		state.invalidator.Invalidate()
		return
	}
	if !st.matchesEditor(doc) {
		msg := state.tr("The source changed. Select the cell again.", "源码已修改，请重新选择单元格。")
		state.notice = msg
		state.showToast(msg)
		state.invalidator.Invalidate()
		return
	}
	old := st.table.Cell(st.editRow, st.editCol)
	if !st.table.SetCell(st.editRow, st.editCol, st.cellEditor.String()) {
		return
	}
	serialized, err := st.table.Serialize()
	if err == nil {
		state.recordLocalHistory(doc, "format")
		err = replaceDocumentText(doc, serialized)
	}
	if err != nil {
		st.table.SetCell(st.editRow, st.editCol, old)
		state.notice = err.Error()
		return
	}
	st.sourceRevision = doc.Editor.TrackEdits()
	st.lastFilter = "\x00"

	msg := state.tr("Updated CSV cell (Ctrl/Cmd+Z to undo)", "已更新单元格并写回源码（支持 Ctrl/Cmd+Z 撤销）")
	state.notice = msg
	state.showToast(msg)
	state.invalidator.Invalidate()
}

func formatInspectorFieldPreview(raw string) (lines []string, prettyCopy string, isJSON bool) {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) >= 2 && ((trimmed[0] == '{' && trimmed[len(trimmed)-1] == '}') || (trimmed[0] == '[' && trimmed[len(trimmed)-1] == ']')) && json.Valid([]byte(trimmed)) {
		var indented bytes.Buffer
		if err := json.Indent(&indented, []byte(trimmed), "", "  "); err == nil {
			prettyCopy = indented.String()
			split := strings.Split(prettyCopy, "\n")
			if len(split) > 5 {
				split = append(split[:5], "  …")
			}
			return split, prettyCopy, true
		}
	}
	if raw == "" {
		return []string{"—"}, "", false
	}
	flat := strings.ReplaceAll(raw, "\r\n", "\n")
	split := strings.Split(flat, "\n")
	if len(split) == 1 && utf8.RuneCountInString(flat) > 34 {
		runes := []rune(flat)
		var wrapped []string
		for len(runes) > 0 && len(wrapped) < 3 {
			take := min(34, len(runes))
			chunk := string(runes[:take])
			runes = runes[take:]
			if len(wrapped) == 2 && len(runes) > 0 {
				chunk += "…"
			}
			wrapped = append(wrapped, chunk)
		}
		return wrapped, raw, false
	}
	if len(split) > 3 {
		split = append(split[:3], "…")
	}
	return split, raw, false
}

func (state *model) paintCSVRecordInspector(canvas *gfx.Canvas, bounds gfx.Rect, st *csvTableState, cols []string) {
	palette := state.palette()
	surface := state.settingsColors()

	canvas.Fill(bounds, surface.sidebar)
	canvas.Fill(gfx.Rect{X: bounds.X, Y: bounds.Y, Width: 1, Height: bounds.Height}, surface.border)

	headerH := float32(28)
	hdr := gfx.Rect{X: bounds.X + 1, Y: bounds.Y, Width: bounds.Width - 1, Height: headerH}
	canvas.Fill(hdr, surface.tile)
	canvas.Fill(gfx.Rect{X: hdr.X, Y: hdr.Y + headerH - 1, Width: hdr.Width, Height: 1}, surface.border)

	srcRow, cells, ok := st.selectedRowCells()
	title := state.tr("Record Inspector", "行字段详情")
	if ok {
		title = fmt.Sprintf(state.tr("Row #%d · %d fields", "第 #%d 行 · %d 列"), srcRow+1, len(cols))
	}
	copyLbl := state.tr("Copy JSON", "复制 JSON")
	copyW := state.settingsButtonWidth(canvas, copyLbl)
	copyBtn := gfx.Rect{X: hdr.X + hdr.Width - copyW - 8, Y: hdr.Y + 3, Width: copyW, Height: 22}

	canvas.Label(canvas.FitLine(title, 11, gfx.WeightSemibold, max(40, copyBtn.X-hdr.X-12)), hdr.Inset(gfx.Insets{Left: 10, Right: copyW + 14}), gfx.TextStyle{Size: 11, Weight: gfx.WeightSemibold, Color: palette.text})
	if ok && state.settingsButton(canvas, csvInspectorCopyRowID, copyBtn, copyLbl, false) {
		state.copySelectedCSVRowJSON(st)
	}

	body := gfx.Rect{X: bounds.X + 1, Y: bounds.Y + headerH, Width: bounds.Width - 1, Height: max(0, bounds.Height-headerH)}
	canvas.HitWithOptions(csvInspectorPanelID, body, state.tr("Record Inspector", "行字段详情"), gfx.HitOptions{Role: gfx.RoleGroup})

	if !ok {
		state.interfaceLabel(canvas, state.tr("Select any row to inspect fields", "点击左侧任意行查看全部字段详情"), body.Inset(gfx.All(14)), palette.muted, 11)
		return
	}

	st.inspectorVis = max(1, int(body.Height/62))
	st.inspectorScroll = min(max(0, st.inspectorScroll), max(0, len(cols)-st.inspectorVis))

	canvas.Clip(body)
	y := body.Y + 8
	for c := st.inspectorScroll; c < len(cols) && y < body.Y+body.Height; c++ {
		val := ""
		if c < len(cells) {
			val = cells[c]
		}
		previewLines, copyPayload, isJSON := formatInspectorFieldPreview(val)
		lineH := float32(15)
		cardH := 24 + float32(len(previewLines))*lineH + 8
		card := gfx.Rect{X: body.X + 8, Y: y, Width: body.Width - 16, Height: cardH}
		cardBg := surface.card
		if st.selectedCol == c {
			cardBg = surface.accentSoft
		}
		canvas.RoundedBorder(card, 6, 1, surface.border, cardBg)

		cpID := csvInspectorCopyScope.At(c)
		cpLabel := state.tr("Copy", "复制")
		cpW := canvas.TextWidthWeight(cpLabel, 9.5, gfx.WeightMedium) + 12
		cpRect := gfx.Rect{X: card.X + card.Width - cpW - 6, Y: card.Y + 4, Width: cpW, Height: 18}
		if canvas.Hovered() == cpID {
			canvas.Rounded(cpRect, 4, surface.navHover)
		}
		canvas.LabelCenter(cpLabel, cpRect, gfx.TextStyle{Size: 9.5, Weight: gfx.WeightMedium, Color: palette.accent})
		canvas.HitWithOptions(cpID, cpRect, cpLabel+" "+cols[c], gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
		if canvas.Clicked(cpID) && copyPayload != "" {
			_ = app.SetClipboardText(copyPayload)
			msg := fmt.Sprintf(state.tr("Copied %q", "已复制字段 %q"), cols[c])
			state.notice = msg
			state.showToast(msg)
		}

		hdrBadge := cols[c]
		if isJSON {
			hdrBadge += "  {JSON}"
		}
		canvas.Label(canvas.FitLine(hdrBadge, 10.5, gfx.WeightSemibold, max(30, cpRect.X-card.X-10)), gfx.Rect{X: card.X + 8, Y: card.Y + 4, Width: max(30, cpRect.X-card.X-10), Height: 18}, gfx.TextStyle{Size: 10.5, Weight: gfx.WeightSemibold, Color: palette.muted})

		valColor := palette.text
		if val == "" {
			valColor = palette.muted
		}
		for li, pl := range previewLines {
			ly := card.Y + 24 + float32(li)*lineH
			canvas.Label(canvas.FitLine(pl, 10.5, gfx.WeightRegular, card.Width-16), gfx.Rect{X: card.X + 8, Y: ly, Width: card.Width - 16, Height: lineH}, gfx.TextStyle{Size: 10.5, Color: valColor, Mono: true})
		}
		y += cardH + 6
	}
	canvas.Unclip()
}

func (state *model) autoFitCSVColumnWidth(st *csvTableState, colIdx int) {
	cols := st.headers()
	if st == nil || colIdx < 0 || colIdx >= len(cols) {
		return
	}
	maxCells := texttools.DisplayWidth(cols[colIdx]) + 4
	if st.isVirtual() {
		rows, _ := st.virtual.Window(st.scrollRow, max(20, st.visibleRows))
		for _, r := range rows {
			if colIdx < len(r.Cells) {
				maxCells = max(maxCells, min(64, texttools.DisplayWidth(r.Cells[colIdx])+2))
			}
		}
	} else if st.table != nil {
		end := min(len(st.filtered), st.scrollRow+max(30, st.visibleRows))
		for pos := st.scrollRow; pos < end; pos++ {
			row := st.table.Rows[st.filtered[pos]]
			if colIdx < len(row) {
				maxCells = max(maxCells, min(64, texttools.DisplayWidth(row[colIdx])+2))
			}
		}
	}
	st.colWidths[colIdx] = min(520, max(64, float32(maxCells)*7.4+20))
}

func (state *model) handleCSVColResizePointer(event gfx.PointerEvent) (gfx.EventResult, bool) {
	if state.csvResizeDoc != nil {
		if event.Kind == gfx.PointerMove || event.Kind == gfx.PointerUp {
			if st := state.csvTables[state.csvResizeDoc]; st != nil && state.csvResizeCol >= 0 {
				nextW := min(float32(720), max(float32(56), state.csvResizeStartW+(event.X-state.csvResizeStartX)))
				st.colWidths[state.csvResizeCol] = nextW
			}
			if event.Kind == gfx.PointerUp {
				state.csvResizeDoc = nil
				state.csvResizeCol = -1
			}
			return gfx.EventResult{Handled: true, Repaint: true}, true
		}
	}
	if event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonPrimary && event.Target.Scope() == csvColResizeScope {
		doc := state.activeCSVTableDoc()
		if !state.isCSVTableActive(doc) {
			return gfx.EventResult{}, false
		}
		st := state.ensureCSVTable(doc)
		cols := st.headers()
		for c := range cols {
			if event.Target == csvColResizeScope.At(c) {
				if event.ClickCount >= 2 {
					state.autoFitCSVColumnWidth(st, c)
					return gfx.EventResult{Handled: true, Repaint: true}, true
				}
				startW := st.renderedWidths[c]
				if startW < 56 {
					startW = 140
				}
				state.csvResizeDoc = doc
				state.csvResizeCol = c
				state.csvResizeStartX = event.X
				state.csvResizeStartW = startW
				return gfx.EventResult{Handled: true, Repaint: true}, true
			}
		}
	}
	if event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonPrimary && event.ClickCount >= 2 && event.Target.Scope() == csvCellScope {
		doc := state.activeCSVTableDoc()
		if state.isCSVTableActive(doc) {
			st := state.ensureCSVTable(doc)
			cols := st.headers()
			if len(cols) > 0 && st.selectedRow >= 0 && st.selectedCol >= 0 {
				return gfx.EventResult{Handled: true, Repaint: true, Focus: csvCellInputID}, true
			}
		}
	}
	return gfx.EventResult{}, false
}

func (state *model) selectCSVTableCell(st *csvTableState, rowPos, colIdx int) {
	cols := st.headers()
	rows := st.activeRowCount()
	if len(cols) == 0 || rows == 0 {
		return
	}
	rowPos = min(max(0, rowPos), rows-1)
	colIdx = min(max(0, colIdx), len(cols)-1)
	st.selectedRow = rowPos
	st.selectedCol = colIdx
	if rowPos < st.scrollRow {
		st.scrollRow = rowPos
	} else if st.visibleRows > 0 && rowPos >= st.scrollRow+st.visibleRows {
		st.scrollRow = rowPos - st.visibleRows + 1
	}
	if !st.freezeFirstCol || colIdx > 0 {
		if colIdx < st.scrollCol {
			st.scrollCol = colIdx
		}
	}
	srcRow, cells, ok := st.selectedRowCells()
	if ok {
		st.editRow = srcRow
		st.editCol = colIdx
		val := ""
		if colIdx < len(cells) {
			val = cells[colIdx]
		}
		st.cellEditor = text.NewEditor(val)
		st.editOriginal = val
	}
}

func (state *model) handleCSVTableKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	doc := state.activeCSVTableDoc()
	if !state.isCSVTableActive(doc) {
		return gfx.EventResult{}, false
	}
	if event.Target != csvTablePanelID && event.Target.Scope() != csvRowScope && event.Target.Scope() != csvColScope && event.Target.Scope() != csvCellScope {
		return gfx.EventResult{}, false
	}
	if event.Release {
		return gfx.EventResult{Handled: true}, true
	}
	st := state.ensureCSVTable(doc)
	cols := st.headers()
	rows := st.activeRowCount()
	if len(cols) == 0 || rows == 0 {
		return gfx.EventResult{}, false
	}
	row := max(0, st.selectedRow)
	col := max(0, st.selectedCol)
	if event.Modifiers == primary() && (strings.EqualFold(event.Text, "c") || event.Key == gfx.KeyUnknown && strings.EqualFold(event.Text, "c")) {
		_, cells, ok := st.selectedRowCells()
		if ok && col < len(cells) {
			_ = app.SetClipboardText(cells[col])
			msg := state.tr("Copied cell value", "已复制单元格内容")
			state.notice = msg
			state.showToast(msg)
			return gfx.EventResult{Handled: true, Repaint: true}, true
		}
	}
	switch event.Key {
	case gfx.KeyUp:
		state.selectCSVTableCell(st, row-1, col)
		return gfx.EventResult{Handled: true, Repaint: true, Focus: csvTablePanelID}, true
	case gfx.KeyDown:
		state.selectCSVTableCell(st, row+1, col)
		return gfx.EventResult{Handled: true, Repaint: true, Focus: csvTablePanelID}, true
	case gfx.KeyLeft:
		state.selectCSVTableCell(st, row, col-1)
		return gfx.EventResult{Handled: true, Repaint: true, Focus: csvTablePanelID}, true
	case gfx.KeyRight:
		state.selectCSVTableCell(st, row, col+1)
		return gfx.EventResult{Handled: true, Repaint: true, Focus: csvTablePanelID}, true
	case gfx.KeyTab:
		if event.Modifiers&gfx.ModifierShift != 0 {
			if col > 0 {
				state.selectCSVTableCell(st, row, col-1)
			} else if row > 0 {
				state.selectCSVTableCell(st, row-1, len(cols)-1)
			}
		} else {
			if col+1 < len(cols) {
				state.selectCSVTableCell(st, row, col+1)
			} else if row+1 < rows {
				state.selectCSVTableCell(st, row+1, 0)
			}
		}
		return gfx.EventResult{Handled: true, Repaint: true, Focus: csvTablePanelID}, true
	case gfx.KeyEnter, gfx.KeyF2:
		state.selectCSVTableCell(st, row, col)
		return gfx.EventResult{Handled: true, Repaint: true, Focus: csvCellInputID}, true
	}
	return gfx.EventResult{}, false
}
