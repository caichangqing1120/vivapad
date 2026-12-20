package main

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/csvtable"
	"vivapad/internal/document"
	"vivapad/internal/largefile"
)

const csvTableCommand = "CSV Table View"

var (
	csvTablePanelID      = tree.ID(page, "csv-table-panel")
	csvTableFilterID     = tree.ID(page, "csv-table-filter")
	csvFilterClearID     = tree.ID(page, "csv-filter-clear")
	csvFreezeColID       = tree.ID(page, "csv-freeze-col")
	csvInspectorToggleID = tree.ID(page, "csv-inspector-toggle")
	csvStatsBtnID        = tree.ID(page, "csv-stats-btn")
	csvColPrevID         = tree.ID(page, "csv-col-prev")
	csvColNextID         = tree.ID(page, "csv-col-next")
	csvExportCSVID       = tree.ID(page, "csv-export-csv")
	csvExportJSONID      = tree.ID(page, "csv-export-json")
	csvExportMDID        = tree.ID(page, "csv-export-markdown")
	csvExportSQLID       = tree.ID(page, "csv-export-sql")
	csvExportMenuID      = tree.ID(page, "csv-export-menu")
	csvColMenuCopyID     = tree.ID(page, "csv-col-menu-copy")
	csvColMenuSortID     = tree.ID(page, "csv-col-menu-sort")
	csvColMenuStatsID    = tree.ID(page, "csv-col-menu-stats")
	csvColMenuPanelID    = tree.ID(page, "csv-col-menu-panel")
	csvCloseTableID      = tree.ID(page, "csv-close-table")
	csvCellInputID       = tree.ID(page, "csv-cell-input")
	csvCellApplyID       = tree.ID(page, "csv-cell-apply")
	csvCopyRowJSONID     = tree.ID(page, "csv-copy-row-json")
	csvColScope          = tree.Sub(page, tree.Name("csv-table-cols"))
	csvColResizeScope    = tree.Sub(page, tree.Name("csv-table-col-resize"))
	csvRowScope          = tree.Sub(page, tree.Name("csv-table-rows"))
	csvCellScope         = tree.Sub(page, tree.Name("csv-table-cells"))
)

type csvRenderedCol struct {
	colIdx int
	x      float32
	width  float32
	pinned bool
}

type csvTableState struct {
	open            bool
	freezeFirstCol  bool
	inspectorOpen   bool
	inspectorScroll int
	inspectorVis    int
	filter          *text.Editor
	cellEditor      *text.Editor
	sortCol         int
	sortAsc         bool
	selectedCol     int
	selectedRow     int
	editRow         int
	editCol         int
	editOriginal    string
	scrollRow       int
	scrollCol       int
	visibleRows     int
	sourceEditor    *text.Editor
	sourceRevision  uint64
	sourceDelimiter rune
	sourceNDJSON    bool
	parsedAsNDJSON  bool
	ndjsonTruncated bool
	sourceLight     bool
	largeSource     io.ReaderAt
	largeRev        uint64
	largeLines      int
	lastFilter      string
	table           *csvtable.Table
	virtual         *csvtable.VirtualTable
	parseErr        error
	filtered        []int
	colWidths       map[int]float32
	renderedWidths  map[int]float32
	statsRev        uint64
	statsFilter     string
	statsCol        int
	statsValid      bool
	cachedStats     csvtable.Stats
	exportMenuOpen  bool
	exportMenuRect  gfx.Rect
	colMenuOpen     bool
	colMenuCol      int
	colMenuPoint    gfx.Point
}

func (st *csvTableState) isVirtual() bool {
	return st != nil && st.virtual != nil && st.table == nil
}

func (st *csvTableState) headers() []string {
	if st == nil {
		return nil
	}
	if st.virtual != nil {
		return st.virtual.Headers
	}
	if st.table != nil {
		return st.table.Headers
	}
	return nil
}

func (st *csvTableState) activeRowCount() int {
	if st == nil {
		return 0
	}
	if st.virtual != nil {
		return st.virtual.ActiveRows()
	}
	return len(st.filtered)
}

func (st *csvTableState) totalRowCount() int {
	if st == nil {
		return 0
	}
	if st.virtual != nil {
		return st.virtual.TotalRows()
	}
	if st.table != nil {
		return len(st.table.Rows)
	}
	return 0
}

func (state *model) ensureCSVTable(doc *document.Document) *csvTableState {
	if state.csvTables == nil {
		state.csvTables = make(map[*document.Document]*csvTableState)
	}
	st := state.csvTables[doc]
	if st == nil {
		st = &csvTableState{
			filter:         text.NewEditor(""),
			cellEditor:     text.NewEditor(""),
			sortCol:        -1,
			sortAsc:        true,
			selectedCol:    -1,
			selectedRow:    -1,
			editRow:        -1,
			editCol:        -1,
			colWidths:      make(map[int]float32),
			renderedWidths: make(map[int]float32),
		}
		state.csvTables[doc] = st
	}
	if st.cellEditor == nil {
		st.cellEditor = text.NewEditor("")
	}
	if st.colWidths == nil {
		st.colWidths = make(map[int]float32)
	}
	if st.renderedWidths == nil {
		st.renderedWidths = make(map[int]float32)
	}
	return st
}

func (state *model) activeCSVTableDoc() *document.Document {
	doc := state.space.Current()
	if state.splitEnabled {
		doc = state.paneDocument(state.activePane)
	}
	return doc
}

func (state *model) isCSVTableActive(doc *document.Document) bool {
	if doc == nil || state.csvTables == nil {
		return false
	}
	st := state.csvTables[doc]
	return st != nil && st.open
}

func (state *model) toggleCSVTable() {
	doc := state.activeCSVTableDoc()
	if doc == nil {
		return
	}
	st := state.ensureCSVTable(doc)
	st.open = !st.open
	st.scrollRow = 0
	if !st.open {
		state.requestEditorCommandFocus()
	}
	state.invalidator.Invalidate()
}

func (state *model) syncCSVTable(doc *document.Document, st *csvTableState, lang string) {
	if doc == nil || st == nil {
		return
	}
	ext := strings.ToLower(filepath.Ext(doc.Name))
	var delim rune
	if strings.Contains(strings.ToLower(lang), "tsv") || ext == ".tsv" {
		delim = '\t'
	}
	forceNDJSON := ext == ".ndjson" || ext == ".jsonl"

	// Streaming VirtualTable path for >64 MiB LargeFile and 16-64 MiB Lightweight documents.
	if doc.LargeFile() != nil || doc.Lightweight() {
		st.table = nil
		if doc.LargeFile() != nil {
			doc.LargeFile().SetWake(state.invalidator.Invalidate)
			prog := doc.LargeProgress()
			var source io.ReaderAt = doc.LargeFile()
			if overlay := doc.Overlay(); overlay != nil {
				source = overlay
			}
			if st.largeSource != source || st.largeRev != prog.Revision ||
				st.sourceDelimiter != delim || st.sourceNDJSON != forceNDJSON ||
				(len(st.headers()) == 0 && st.largeLines != prog.Lines) {
				st.virtual, st.parseErr = csvtable.NewVirtualTable(largeTableLineSource(doc, source), delim, forceNDJSON)
				st.largeSource, st.largeRev, st.largeLines = source, prog.Revision, prog.Lines
				st.sourceDelimiter, st.sourceNDJSON = delim, forceNDJSON
				st.parsedAsNDJSON = forceNDJSON || (st.virtual != nil && st.virtual.IsNDJSON)
				st.lastFilter = "\x00"
			} else if st.virtual != nil {
				st.virtual.RefreshTotal()
			}
		} else if !st.matchesEditor(doc) || !st.sourceLight || st.sourceDelimiter != delim || st.sourceNDJSON != forceNDJSON {
			src := state.cachedDocText(doc)
			st.virtual, st.parseErr = csvtable.NewVirtualTable(csvtable.NewStringLineSource(src), delim, forceNDJSON)
			st.sourceEditor, st.sourceRevision = doc.Editor, doc.Editor.TrackEdits()
			st.sourceDelimiter, st.sourceNDJSON, st.sourceLight = delim, forceNDJSON, true
			st.parsedAsNDJSON = forceNDJSON || (st.virtual != nil && st.virtual.IsNDJSON)
			st.largeSource = nil
			st.lastFilter = "\x00"
		}
		q := ""
		if st.filter != nil {
			q = st.filter.String()
		}
		if q != st.lastFilter && st.virtual != nil {
			st.virtual.SetFilter(q)
			st.lastFilter = q
			st.scrollRow = 0
		}
		return
	}

	// Standard in-memory Table path (< 16 MiB) with full cell write-back & column stats.
	st.virtual = nil
	if doc.Editor == nil {
		return
	}
	if !st.matchesEditor(doc) || st.sourceLight || st.sourceDelimiter != delim || st.sourceNDJSON != forceNDJSON {
		src := state.cachedDocText(doc)
		st.parsedAsNDJSON = false
		st.ndjsonTruncated = false
		if forceNDJSON || csvtable.LooksLikeNDJSON(src) {
			tbl, trunc := csvtable.ParseNDJSON(src, 50_000)
			if tbl != nil {
				st.table, st.parseErr = tbl, nil
				st.parsedAsNDJSON = true
				st.ndjsonTruncated = trunc
			} else {
				st.table, st.parseErr = csvtable.Parse(src, 0)
			}
		} else {
			st.table, st.parseErr = csvtable.Parse(src, delim)
		}
		st.statsValid = false
		st.sourceEditor, st.sourceRevision = doc.Editor, doc.Editor.TrackEdits()
		st.sourceDelimiter, st.sourceNDJSON, st.sourceLight = delim, forceNDJSON, false
		st.editRow, st.editCol = -1, -1
		st.cellEditor = text.NewEditor("")
		st.lastFilter = "\x00"
	}
	q := ""
	if st.filter != nil {
		q = st.filter.String()
	}
	if q != st.lastFilter {
		if st.table != nil && st.parseErr == nil {
			st.filtered = st.table.FilterRows(q)
			if st.sortCol >= 0 && st.sortCol < len(st.table.Headers) {
				st.table.SortRows(st.filtered, st.sortCol, st.sortAsc)
			}
		} else {
			st.filtered = nil
		}
		st.lastFilter = q
		st.scrollRow = 0
	}
}

func (st *csvTableState) matchesEditor(doc *document.Document) bool {
	return doc.Editor != nil && st.sourceEditor == doc.Editor && st.sourceRevision == doc.Editor.TrackEdits()
}

func largeTableLineSource(doc *document.Document, source io.ReaderAt) csvtable.LineWindowFunc {
	return func(first, count, budget int) ([]string, int, error) {
		p := doc.LargeProgress()
		total := p.Lines
		if !p.Done {
			// The index may still be growing the last physical line.
			total = max(0, total-1)
		}
		if p.Err != nil || first > total || count <= 0 {
			return nil, total, p.Err
		}
		lines, err := doc.LargeWindow(first, min(count, total-first+1), 0, 0)
		if err != nil {
			return nil, total, err
		}
		out := make([]string, 0, len(lines))
		for _, line := range lines {
			size := line.EndOffset - line.Offset
			if size > csvtable.MaxVirtualRecordBytes {
				return out, total, fmt.Errorf("line %d exceeds the 1 MiB table record limit", line.Number)
			}
			if size+1 > int64(budget) {
				return out, total, csvtable.ErrTableByteLimit
			}
			record := line.Text
			if line.Clipped {
				raw := make([]byte, size)
				if _, err := io.ReadFull(io.NewSectionReader(source, line.Offset, size), raw); err != nil {
					return out, total, fmt.Errorf("read line %d: %w", line.Number, err)
				}
				record = string(raw)
			}
			out = append(out, record)
			budget -= int(size) + 1
		}
		return out, total, nil
	}
}

func (st *csvTableState) computeVisibleCols(cols []string, startX, availW float32) []csvRenderedCol {
	if len(cols) == 0 {
		return nil
	}
	if len(st.colWidths) == 0 && !st.freezeFirstCol {
		minColW := float32(108)
		visibleCols := min(len(cols), max(1, int(availW/minColW)))
		if st.scrollCol >= len(cols) {
			st.scrollCol = 0
		}
		if st.scrollCol+visibleCols > len(cols) {
			st.scrollCol = max(0, len(cols)-visibleCols)
		}
		colW := availW / float32(visibleCols)
		out := make([]csvRenderedCol, visibleCols)
		for ci := 0; ci < visibleCols; ci++ {
			colIdx := st.scrollCol + ci
			out[ci] = csvRenderedCol{colIdx: colIdx, x: startX + float32(ci)*colW, width: colW}
			st.renderedWidths[colIdx] = colW
		}
		return out
	}

	baseW := max(float32(116), availW/float32(min(len(cols), max(1, int(availW/136)))))
	widthOf := func(c int) float32 {
		if w, ok := st.colWidths[c]; ok && w >= 56 {
			return w
		}
		return baseW
	}
	var out []csvRenderedCol
	curX := startX
	remW := availW
	firstScroll := st.scrollCol
	if st.freezeFirstCol && len(cols) > 1 {
		w0 := min(widthOf(0), max(64, availW*0.55))
		out = append(out, csvRenderedCol{colIdx: 0, x: curX, width: w0, pinned: true})
		st.renderedWidths[0] = w0
		curX += w0
		remW -= w0
		firstScroll = max(1, min(firstScroll, len(cols)-1))
		st.scrollCol = firstScroll
	} else {
		firstScroll = max(0, min(firstScroll, len(cols)-1))
		st.scrollCol = firstScroll
	}

	for c := firstScroll; c < len(cols) && remW >= 52; c++ {
		cw := widthOf(c)
		if cw > remW {
			if len(out) == 0 || (len(out) == 1 && out[0].pinned) || remW >= 72 {
				cw = remW
			} else {
				break
			}
		}
		out = append(out, csvRenderedCol{colIdx: c, x: curX, width: cw})
		st.renderedWidths[c] = cw
		curX += cw
		remW -= cw
	}
	if remW > 0.5 && len(out) > 0 {
		last := &out[len(out)-1]
		if _, custom := st.colWidths[last.colIdx]; !custom {
			last.width += remW
			st.renderedWidths[last.colIdx] = last.width
		}
	}
	return out
}

func (state *model) paintCSVTable(canvas *gfx.Canvas, bounds gfx.Rect, pane int, doc *document.Document) {
	st := state.ensureCSVTable(doc)
	state.syncCSVTable(doc, st, state.languageFor(doc))

	palette := state.palette()
	surface := state.settingsColors()
	canvas.Fill(bounds, palette.editorBackground)

	barH := float32(36)
	bar := gfx.Rect{X: bounds.X, Y: bounds.Y, Width: bounds.Width, Height: barH}
	canvas.Fill(bar, surface.sidebar)
	canvas.Fill(gfx.Rect{X: bar.X, Y: bar.Y + barH - 1, Width: bar.Width, Height: 1}, surface.border)

	// Top controls (right to left)
	rx := bar.X + bar.Width - 10
	backLabel := state.tr("Source", "返回源码")
	backW := state.settingsButtonWidth(canvas, backLabel)
	backRect := gfx.Rect{X: rx - backW, Y: bar.Y + 5, Width: backW, Height: 26}
	rx = backRect.X - 6

	activeDelim := ','
	if st.table != nil && st.table.Delimiter != 0 {
		activeDelim = st.table.Delimiter
	} else if st.virtual != nil && st.virtual.Delimiter != 0 {
		activeDelim = st.virtual.Delimiter
	}
	exportLabel := state.tr("Export", "导出") + " ▾"
	exportW := state.settingsButtonWidth(canvas, exportLabel)
	csvExpMenuRect := gfx.Rect{X: rx - exportW, Y: bar.Y + 5, Width: exportW, Height: 26}
	rx = csvExpMenuRect.X - 6
	st.exportMenuRect = csvExpMenuRect

	statsLabel := state.tr("Stats", "列统计")
	var statsRect gfx.Rect
	if bounds.Width >= 880 {
		statsW := state.settingsButtonWidth(canvas, statsLabel)
		statsRect = gfx.Rect{X: rx - statsW, Y: bar.Y + 5, Width: statsW, Height: 26}
		rx = statsRect.X - 4
	}

	inspectorLabel := state.tr("Inspector", "行详情")
	inspectorW := state.settingsButtonWidth(canvas, inspectorLabel)
	inspectorBtnRect := gfx.Rect{X: rx - inspectorW, Y: bar.Y + 5, Width: inspectorW, Height: 26}
	rx = inspectorBtnRect.X - 4

	freezeLabel := state.tr("Freeze 1st", "冻结首列")
	freezeW := state.settingsButtonWidth(canvas, freezeLabel)
	freezeBtnRect := gfx.Rect{X: rx - freezeW, Y: bar.Y + 5, Width: freezeW, Height: 26}
	rx = freezeBtnRect.X - 6

	cols := st.headers()
	var colPrevRect, colNextRect gfx.Rect
	if len(cols) > 2 && rx-(bar.X+120) >= 62 {
		colNextRect = gfx.Rect{X: rx - 26, Y: bar.Y + 5, Width: 26, Height: 26}
		colPrevRect = gfx.Rect{X: colNextRect.X - 3 - 26, Y: bar.Y + 5, Width: 26, Height: 26}
		rx = colPrevRect.X - 6
	}

	hasFilterText := st.filter.String() != ""
	clearW := float32(0)
	if hasFilterText {
		clearW = 24
	}
	filterW := max(80, min(230, rx-(bar.X+12)-clearW))
	filterRect := gfx.Rect{X: bar.X + 10, Y: bar.Y + 5, Width: filterW, Height: 26}
	theme := state.uiTheme()
	theme.Metrics.ControlHeight, theme.Metrics.FontSizeM, theme.Metrics.RadiusControl = 26, 11, 6
	theme.Border, theme.Ring = surface.btnBorder, palette.accent
	theme.Background, theme.Foreground = surface.card, palette.text
	components.PaintInput(canvas, theme, filterRect, components.InputSnapshot{
		ID:              csvTableFilterID,
		Label:           state.tr("Filter CSV rows", "筛选表格行"),
		Placeholder:     state.tr("Filter rows…", "筛选行…"),
		Value:           st.filter.String(),
		PlatformEditing: canvas.Focused() == csvTableFilterID,
	})
	if hasFilterText {
		clrRect := gfx.Rect{X: filterRect.X + filterRect.Width + 2, Y: bar.Y + 5, Width: 22, Height: 26}
		if state.settingsButton(canvas, csvFilterClearID, clrRect, "×", false) {
			st.filter = text.NewEditor("")
			st.lastFilter = "\x00"
			state.invalidator.Invalidate()
		}
	}

	if colPrevRect.Width > 0 {
		if state.settingsButton(canvas, csvColPrevID, colPrevRect, "‹", false) {
			minCol := 0
			if st.freezeFirstCol && len(cols) > 1 {
				minCol = 1
			}
			st.scrollCol = max(minCol, st.scrollCol-1)
			state.invalidator.Invalidate()
		}
		if state.settingsButton(canvas, csvColNextID, colNextRect, "›", false) {
			st.scrollCol = min(max(0, len(cols)-1), st.scrollCol+1)
			state.invalidator.Invalidate()
		}
	}
	if state.settingsButton(canvas, csvFreezeColID, freezeBtnRect, freezeLabel, st.freezeFirstCol) {
		st.freezeFirstCol = !st.freezeFirstCol
		if st.freezeFirstCol && st.scrollCol == 0 && len(cols) > 1 {
			st.scrollCol = 1
		}
		state.invalidator.Invalidate()
	}
	if state.settingsButton(canvas, csvInspectorToggleID, inspectorBtnRect, inspectorLabel, st.inspectorOpen) {
		st.inspectorOpen = !st.inspectorOpen
		st.inspectorScroll = 0
		if st.inspectorOpen && st.selectedRow < 0 && st.activeRowCount() > 0 {
			st.selectedRow = st.scrollRow
		}
		state.invalidator.Invalidate()
	}

	export := func(title, ext string, format func(*csvtable.Table, []int) (string, error)) {
		tbl, idx, truncated := st.table, st.filtered, false
		var err error
		if st.virtual != nil {
			tbl, truncated, err = st.virtual.ExportSampleTable(csvtable.MaxVirtualExportRows)
			if err == nil {
				idx = make([]int, len(tbl.Rows))
				for i := range idx {
					idx[i] = i
				}
			}
		}

		var body string
		if err == nil {
			body, err = format(tbl, idx)
		}
		if err != nil {
			msg := state.tr("Export failed: ", "导出失败：") + err.Error()
			state.notice = msg
			state.showToast(msg)
			state.invalidator.Invalidate()
			return
		}

		created := state.space.NewDocument()
		created.Name = title
		if body != "" {
			created.Editor.Insert(body)
			created.Editor.ClearHistory()
		}
		state.languages[created] = ext
		state.showInActivePane(created)
		msg := state.tr("Exported table to new tab", "已将表格数据导出至新标签页")
		if truncated {
			msg = fmt.Sprintf(state.tr("Exported first %d streaming rows to new tab (partial export)", "已将前 %d 行流式数据导出至新标签页（部分导出）"), len(idx))
		}
		state.notice = msg
		state.showToast(msg)
		state.invalidator.Invalidate()
	}

	if statsRect.Width > 0 && state.settingsButton(canvas, csvStatsBtnID, statsRect, statsLabel, false) {
		state.command(csvStreamStatsCommand)
	}
	if state.settingsButton(canvas, csvExportMenuID, csvExpMenuRect, exportLabel, st.exportMenuOpen) {
		st.exportMenuOpen = !st.exportMenuOpen
		st.colMenuOpen = false
	}
	if st.exportMenuOpen && len(cols) > 0 {
		items := []struct {
			id         gfx.ID
			label      string
			format     func(*csvtable.Table, []int) (string, error)
			title, ext string
		}{
			{csvExportCSVID, "CSV", func(tbl *csvtable.Table, idx []int) (string, error) {
				delim := ','
				if activeDelim == '\t' {
					delim = '\t'
				}
				return tbl.ExportDelimited(idx, delim)
			}, "", ""},
			{csvExportJSONID, "JSON", (*csvtable.Table).ExportJSON, "export.json", ".json"},
			{csvExportMDID, "Markdown", (*csvtable.Table).ExportMarkdown, "export.md", ".md"},
			{csvExportSQLID, "SQL", func(tbl *csvtable.Table, idx []int) (string, error) {
				base := strings.TrimSuffix(filepath.Base(doc.Name), filepath.Ext(doc.Name))
				return tbl.ExportSQL(base, idx)
			}, "export.sql", ".sql"},
		}
		if activeDelim == '\t' {
			items[0].label = "TSV"
		}
		items[0].title, items[0].ext = "filtered.csv", ".csv"
		if activeDelim == '\t' {
			items[0].title, items[0].ext = "filtered.tsv", ".tsv"
		}
		canvas.PushLayer(5)
		panelH := float32(len(items)*26 + 8)
		panel := gfx.Rect{X: csvExpMenuRect.X, Y: csvExpMenuRect.Y + csvExpMenuRect.Height + 2, Width: max(float32(132), csvExpMenuRect.Width), Height: panelH}
		if panel.X+panel.Width > bounds.X+bounds.Width-4 {
			panel.X = bounds.X + bounds.Width - panel.Width - 4
		}
		state.paintElevatedSurface(canvas, panel, 8)
		for index, item := range items {
			row := gfx.Rect{X: panel.X + 4, Y: panel.Y + 4 + float32(index)*26, Width: panel.Width - 8, Height: 26}
			id := item.id
			if canvas.Hovered() == id {
				canvas.Rounded(row, 5, palette.hover)
			}
			label := item.label
			if index == 0 {
				label = state.tr("Delimited (", "分隔文本 (") + item.label + ")"
			}
			canvas.Label(canvas.FitLine(label, 11, gfx.WeightRegular, row.Width-12), row.Inset(gfx.Insets{Left: 8, Right: 8}), gfx.TextStyle{Size: 11, Color: palette.text})
			canvas.HitWithOptions(id, row, label, gfx.HitOptions{Role: gfx.RoleMenuItem})
			if canvas.Clicked(id) {
				st.exportMenuOpen = false
				export(item.title, item.ext, item.format)
			}
		}
		canvas.PopLayer()
	}
	if state.settingsButton(canvas, csvCloseTableID, backRect, backLabel, false) {
		st.open = false
		state.requestEditorCommandFocus()
		state.invalidator.Invalidate()
		return
	}

	footerH := float32(26)
	formulaH := float32(34)
	formulaRect := gfx.Rect{X: bounds.X, Y: bounds.Y + barH, Width: bounds.Width, Height: formulaH}
	canvas.Fill(formulaRect, surface.card)
	canvas.Fill(gfx.Rect{X: formulaRect.X, Y: formulaRect.Y + formulaH - 1, Width: formulaRect.Width, Height: 1}, surface.border)

	isVirt := st.isVirtual()
	canEditCell := !isVirt && (!st.parsedAsNDJSON || !st.ndjsonTruncated) && st.table != nil && !state.isReadOnly(doc) &&
		st.editRow >= 0 && st.editRow < len(st.table.Rows) && st.editCol >= 0 && st.editCol < len(cols)
	hasSelectedCell := canEditCell || ((isVirt || st.parsedAsNDJSON) && st.selectedRow >= 0 && st.selectedRow < st.activeRowCount() && st.selectedCol >= 0 && st.selectedCol < len(cols))

	coordLabel := "fx"
	if canEditCell {
		coordLabel = fmt.Sprintf("R%d C%d", st.editRow+1, st.editCol+1)
	} else if (isVirt || st.parsedAsNDJSON) && hasSelectedCell {
		coordLabel = fmt.Sprintf("R%d C%d", st.selectedRow+1, st.selectedCol+1)
	}
	if st.parsedAsNDJSON && st.ndjsonTruncated && !isVirt {
		coordLabel += " · RO"
	} else if st.parsedAsNDJSON && !isVirt {
		coordLabel += " · JSON"
	}
	coordW := max(float32(38), canvas.TextWidthWeight(coordLabel, 10.5, gfx.WeightSemibold)+16)
	coordBox := gfx.Rect{X: formulaRect.X + 10, Y: formulaRect.Y + 5, Width: coordW, Height: 24}
	canvas.RoundedBorder(coordBox, 6, 1, surface.accentBorder, surface.accentSoft)
	canvas.LabelCenter(coordLabel, coordBox, gfx.TextStyle{Size: 10.5, Color: surface.accent, Weight: gfx.WeightSemibold, Mono: true})

	copyRowLabel := state.tr("Copy Row", "复制行 JSON")
	copyRowW := state.settingsButtonWidth(canvas, copyRowLabel)
	copyRowRect := gfx.Rect{X: formulaRect.X + formulaRect.Width - 10 - copyRowW, Y: formulaRect.Y + 4, Width: copyRowW, Height: 26}
	applyLabel := state.tr("Apply Cell", "应用修改")
	applyW := state.settingsButtonWidth(canvas, applyLabel)
	applyRect := gfx.Rect{X: copyRowRect.X - 6 - applyW, Y: formulaRect.Y + 4, Width: applyW, Height: 26}

	placeholder := state.tr("Click any cell to inspect or edit (Enter/F2 to edit)…", "点击单元格查看或编辑（Enter/F2 聚焦修改）…")
	if isVirt {
		placeholder = state.tr("Streaming Virtual Table: click any cell to inspect or copy…", "流式虚拟表格模式：点击任意单元格查看详情或复制…")
	} else if st.parsedAsNDJSON && st.ndjsonTruncated {
		placeholder = state.tr("Truncated NDJSON (>50k rows, Read-Only): inspect or copy…", "超长 NDJSON 表格（>5 万行，只读检视）：点击查看或复制…")
	} else if st.parsedAsNDJSON {
		placeholder = state.tr("NDJSON Lossless Edit: click cell to update JSON field in-place…", "NDJSON 无损单行编辑：点击单元格即可就地更新 JSON 字段…")
	}
	cellInW := max(60, applyRect.X-(coordBox.X+coordBox.Width+8)-8)
	cellInRect := gfx.Rect{X: coordBox.X + coordBox.Width + 8, Y: formulaRect.Y + 4, Width: cellInW, Height: 26}
	cellValue := st.cellEditor.String()
	cellDisplay := ""
	if canvas.Focused() != csvCellInputID {
		cellDisplay = canvas.FitLine(cellValue, theme.Metrics.FontSizeM, gfx.WeightRegular, max(0, cellInW-2*theme.Metrics.TextInsetX()))
	}
	components.PaintInput(canvas, theme, cellInRect, components.InputSnapshot{
		ID:              csvCellInputID,
		Label:           state.tr("Cell value", "单元格内容"),
		Placeholder:     placeholder,
		Value:           cellValue,
		DisplayValue:    cellDisplay,
		PlatformEditing: canvas.Focused() == csvCellInputID,
	})
	if state.settingsButton(canvas, csvCellApplyID, applyRect, applyLabel, canEditCell) && canEditCell {
		state.applyCSVCellEdit(doc, st)
	}
	if state.settingsButton(canvas, csvCopyRowJSONID, copyRowRect, copyRowLabel, false) {
		state.copySelectedCSVRowJSON(st)
	}

	contentH := max(40, bounds.Height-barH-formulaH-footerH)
	gridBounds := gfx.Rect{X: bounds.X, Y: bounds.Y + barH + formulaH, Width: bounds.Width, Height: contentH}
	var inspectorBounds gfx.Rect
	showInspector := st.inspectorOpen && bounds.Width >= 560 && len(cols) > 0
	if showInspector {
		inspW := min(float32(310), max(float32(236), bounds.Width*0.30))
		gridBounds.Width = max(200, bounds.Width-inspW)
		inspectorBounds = gfx.Rect{X: gridBounds.X + gridBounds.Width, Y: gridBounds.Y, Width: inspW, Height: contentH}
	}
	canvas.HitWithOptions(csvTablePanelID, gridBounds, state.tr("CSV Table", "CSV 表格"), gfx.HitOptions{Role: gfx.RoleGroup})

	if st.parseErr != nil || len(cols) == 0 {
		msg := state.tr("No tabular rows found", "未检测到有效的表格数据")
		if st.parseErr != nil {
			msg = state.tr("CSV parse error: ", "CSV 解析错误：") + st.parseErr.Error()
		}
		state.interfaceLabel(canvas, msg, gridBounds.Inset(gfx.All(16)), palette.muted, 12)
		return
	}

	rowNumW := float32(52)
	availColW := max(80, gridBounds.Width-rowNumW)
	renderedCols := st.computeVisibleCols(cols, gridBounds.X+rowNumW, availColW)

	headerH := float32(28)
	headerRect := gfx.Rect{X: gridBounds.X, Y: gridBounds.Y, Width: gridBounds.Width, Height: headerH}
	canvas.Fill(headerRect, surface.tile)
	canvas.Fill(gfx.Rect{X: headerRect.X, Y: headerRect.Y + headerH - 1, Width: headerRect.Width, Height: 1}, surface.border)
	canvas.LabelCenter("#", gfx.Rect{X: headerRect.X, Y: headerRect.Y, Width: rowNumW, Height: headerH}, gfx.TextStyle{Size: 11, Color: palette.muted, Weight: gfx.WeightSemibold})
	canvas.Fill(gfx.Rect{X: headerRect.X + rowNumW - 1, Y: headerRect.Y, Width: 1, Height: headerH}, surface.border)

	for _, rc := range renderedCols {
		colIdx := rc.colIdx
		cell := gfx.Rect{X: rc.x, Y: headerRect.Y, Width: rc.width, Height: headerH}
		id := csvColScope.At(colIdx)
		resizeID := csvColResizeScope.At(colIdx)
		if st.selectedCol == colIdx {
			canvas.Fill(cell, palette.selectedRow)
		} else if canvas.Hovered() == id {
			canvas.Fill(cell, surface.navHover)
		}
		title := cols[colIdx]
		if rc.pinned {
			title = "📌 " + title
		}
		if st.sortCol == colIdx {
			if st.sortAsc {
				title += " ↑"
			} else {
				title += " ↓"
			}
		}
		canvas.Label(canvas.FitLine(title, 11.5, gfx.WeightSemibold, cell.Width-16), cell.Inset(gfx.Insets{Left: 8, Right: 8}), gfx.TextStyle{Size: 11.5, Weight: gfx.WeightSemibold, Color: palette.text})
		divColor := surface.border
		divW := float32(1)
		if rc.pinned || canvas.Hovered() == resizeID || (state.csvResizeDoc == doc && state.csvResizeCol == colIdx) {
			divColor = palette.accent
			divW = 2
		}
		canvas.Fill(gfx.Rect{X: rc.x + rc.width - divW, Y: headerRect.Y, Width: divW, Height: headerH}, divColor)

		sortHit := gfx.Rect{X: cell.X, Y: cell.Y, Width: max(18, cell.Width-6), Height: cell.Height}
		canvas.HitWithOptions(id, sortHit, cols[colIdx], gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
		if canvas.Clicked(id) {
			state.sortCSVColumn(st, colIdx)
		}
		resizeHit := gfx.Rect{X: rc.x + rc.width - 5, Y: headerRect.Y, Width: 9, Height: headerH}
		canvas.HitWithOptions(resizeID, resizeHit, state.tr("Resize column", "拖拽调整列宽"), gfx.HitOptions{Role: gfx.RoleSeparator, Cursor: gfx.PointerCursorResizeHorizontal, SkipFocus: true})
	}
	if st.colMenuOpen && st.colMenuCol >= 0 && st.colMenuCol < len(cols) {
		canvas.PushLayer(5)
		menuItems := []struct {
			id      gfx.ID
			label   string
			command int
		}{
			{csvColMenuCopyID, state.tr("Copy Column", "复制列"), 0},
			{csvColMenuSortID, state.tr("Sort Column", "按列排序"), 1},
			{csvColMenuStatsID, state.tr("Column Stats", "列统计"), 2},
		}
		panelH := float32(len(menuItems)*26 + 8)
		panel := gfx.Rect{X: st.colMenuPoint.X, Y: st.colMenuPoint.Y, Width: 168, Height: panelH}
		panel.X = min(max(gridBounds.X+4, panel.X), max(gridBounds.X+4, gridBounds.X+gridBounds.Width-panel.Width-4))
		panel.Y = min(max(gridBounds.Y+4, panel.Y), max(gridBounds.Y+4, gridBounds.Y+gridBounds.Height-panelH-4))
		state.paintElevatedSurface(canvas, panel, 8)
		canvas.HitWithOptions(csvColMenuPanelID, panel, state.tr("Column actions", "列操作"), gfx.HitOptions{Role: gfx.RoleMenu})
		for index, item := range menuItems {
			row := gfx.Rect{X: panel.X + 4, Y: panel.Y + 4 + float32(index)*26, Width: panel.Width - 8, Height: 26}
			if canvas.Hovered() == item.id {
				canvas.Rounded(row, 5, palette.hover)
			}
			canvas.Label(canvas.FitLine(item.label, 11, gfx.WeightRegular, row.Width-12), row.Inset(gfx.Insets{Left: 8, Right: 8}), gfx.TextStyle{Size: 11, Color: palette.text})
			canvas.HitWithOptions(item.id, row, item.label, gfx.HitOptions{Role: gfx.RoleMenuItem})
			if canvas.Clicked(item.id) {
				st.colMenuOpen = false
				switch item.command {
				case 0:
					state.copyCSVColumn(st, st.colMenuCol)
				case 1:
					state.sortCSVColumn(st, st.colMenuCol)
				case 2:
					st.selectedCol = st.colMenuCol
					state.command(csvStreamStatsCommand)
				}
			}
		}
		canvas.PopLayer()
	}

	rowH := float32(24)
	bodyRect := gfx.Rect{X: gridBounds.X, Y: gridBounds.Y + headerH, Width: gridBounds.Width, Height: max(0, gridBounds.Height-headerH)}
	activeRows := st.activeRowCount()
	st.visibleRows = max(1, int(bodyRect.Height/rowH))
	st.scrollRow = min(st.scrollRow, max(0, activeRows-st.visibleRows))

	var virtWindow []csvtable.VirtualRow
	var windowErr error
	if isVirt {
		virtWindow, windowErr = st.virtual.Window(st.scrollRow, st.visibleRows)
	}

	canvas.Clip(bodyRect)
	for r := 0; r < st.visibleRows && st.scrollRow+r < activeRows; r++ {
		rowPos := st.scrollRow + r
		srcRow := rowPos
		var rowData []string
		if isVirt {
			if r >= len(virtWindow) {
				break
			}
			srcRow = virtWindow[r].RowIndex
			rowData = virtWindow[r].Cells
		} else {
			srcRow = st.filtered[rowPos]
			rowData = st.table.Rows[srcRow]
		}

		ry := bodyRect.Y + float32(r)*rowH
		rowRect := gfx.Rect{X: bodyRect.X, Y: ry, Width: bodyRect.Width, Height: rowH}
		rowID := csvRowScope.At(rowPos)
		if st.selectedRow == rowPos {
			canvas.Fill(rowRect, palette.selectedRow)
		} else if canvas.Hovered() == rowID {
			canvas.Fill(rowRect, surface.navHover)
		} else if r%2 == 1 {
			canvas.Fill(rowRect, surface.sidebar)
		}
		canvas.Fill(gfx.Rect{X: rowRect.X, Y: rowRect.Y + rowH - 1, Width: rowRect.Width, Height: 1}, surface.divider)
		rowNumRect := gfx.Rect{X: rowRect.X, Y: rowRect.Y, Width: rowNumW, Height: rowH}
		canvas.LabelCenter(fmt.Sprintf("%d", srcRow+1), rowNumRect, gfx.TextStyle{Size: 10.5, Color: palette.muted, Mono: true})
		canvas.HitWithOptions(rowID, rowNumRect, fmt.Sprintf("Row %d", srcRow+1), gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
		if canvas.Clicked(rowID) {
			st.selectedRow = rowPos
		}
		canvas.Fill(gfx.Rect{X: rowRect.X + rowNumW - 1, Y: rowRect.Y, Width: 1, Height: rowH}, surface.divider)

		for _, rc := range renderedCols {
			colIdx := rc.colIdx
			val := ""
			if colIdx < len(rowData) {
				val = rowData[colIdx]
			}
			cellRect := gfx.Rect{X: rc.x, Y: rowRect.Y, Width: rc.width, Height: rowH}
			isActiveCell := (!isVirt && st.editRow == srcRow && st.editCol == colIdx) ||
				(isVirt && st.selectedRow == rowPos && st.selectedCol == colIdx)
			if isActiveCell {
				canvas.RoundedBorder(cellRect.Inset(gfx.All(1)), 4, 1.5, surface.accent, surface.accentSoft)
			} else if st.selectedCol == colIdx {
				tint := palette.selectedRow
				tint.Alpha *= 0.35
				canvas.Fill(cellRect, tint)
			}
			preview := val
			if isVirt && len(preview) > largefile.MaxLineBytes {
				end := largefile.MaxLineBytes
				for end > 0 && !utf8.RuneStart(preview[end]) {
					end--
				}
				preview = preview[:end] + "…"
			}
			canvas.Label(canvas.FitLine(preview, 11, gfx.WeightRegular, cellRect.Width-14), cellRect.Inset(gfx.Insets{Left: 8, Right: 6}), gfx.TextStyle{Size: 11, Color: palette.text, Mono: true})
			divCol := surface.divider
			divW := float32(1)
			if rc.pinned {
				divCol = palette.accent
				divW = 2
			}
			canvas.Fill(gfx.Rect{X: rc.x + rc.width - divW, Y: rowRect.Y, Width: divW, Height: rowH}, divCol)
			cellHitID := csvCellScope.At(rowPos*max(1, len(cols)) + colIdx)
			canvas.HitWithOptions(cellHitID, cellRect, fmt.Sprintf("R%dC%d %s", srcRow+1, colIdx+1, preview), gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
			if canvas.Clicked(cellHitID) {
				st.selectedRow = rowPos
				st.selectedCol = colIdx
				st.editRow = srcRow
				st.editCol = colIdx
				st.editOriginal = val
				st.cellEditor = text.NewEditor(val)
			}
		}
	}
	canvas.Unclip()

	if showInspector {
		state.paintCSVRecordInspector(canvas, inspectorBounds, st, cols)
	}

	footer := gfx.Rect{X: bounds.X, Y: bounds.Y + bounds.Height - footerH, Width: bounds.Width, Height: footerH}
	canvas.Fill(footer, surface.sidebar)
	canvas.Fill(gfx.Rect{X: footer.X, Y: footer.Y, Width: footer.Width, Height: 1}, surface.border)
	summary := fmt.Sprintf(state.tr("%d / %d rows · %d columns", "共 %d / %d 行 · %d 列"), activeRows, st.totalRowCount(), len(cols))
	if isVirt {
		summary += state.tr(" · Streaming Virtual Mode", " · 流式虚拟引擎")
		if windowErr != nil {
			summary = state.tr("Cannot show all rows: ", "无法显示全部行：") + windowErr.Error()
		} else if st.virtual.FilterPartial {
			summary += state.tr(" (partial filter results)", "（筛选结果不完整）")
		}
	} else if st.selectedCol >= 0 && st.selectedCol < len(cols) {
		if !st.statsValid || st.statsRev != st.sourceRevision || st.statsFilter != st.lastFilter || st.statsCol != st.selectedCol {
			st.cachedStats = st.table.ColumnStats(st.filtered, st.selectedCol)
			st.statsRev, st.statsFilter, st.statsCol, st.statsValid = st.sourceRevision, st.lastFilter, st.selectedCol, true
		}
		cs := st.cachedStats
		summary += fmt.Sprintf(state.tr("   |   Col %q: %d non-empty · %d distinct", "   |   列 %q：非空 %d · 唯一 %d"), cols[st.selectedCol], cs.NonEmpty, cs.Distinct)
		if cs.HasNumeric {
			summary += fmt.Sprintf(state.tr(" · Min %.4g · Max %.4g · Sum %.4g · Avg %.4g", " · 最小 %.4g · 最大 %.4g · 求和 %.4g · 均值 %.4g"), cs.Min, cs.Max, cs.Sum, cs.Avg)
		}
	}
	state.interfaceLabel(canvas, summary, footer.Inset(gfx.Insets{Left: 10, Right: 10}), palette.muted, 11)
}
