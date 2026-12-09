package main

import (
	"os"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
	"vivapad/internal/document"
)

type documentSummary struct {
	path                                      string
	created, modified                         string
	characters, words, lines, bytes           int
	selectedCharacters, selectedBytes, ranges int
}

func summaryFor(doc *document.Document) documentSummary {
	return summarizeSelections(doc, []text.Range{doc.Editor.Selection()}, false)
}

func (state *model) summaryForPane(doc *document.Document, pane int) documentSummary {
	value := doc.Editor.String()
	if rect := state.rectangles[pane]; rect.active && rect.doc == doc && rect.value == value {
		rows := doc.RectangleRows(state.rectangleForPane(pane))
		if len(rows) > 0 {
			ranges := make([]text.Range, 0, len(rows))
			for _, row := range rows {
				ranges = append(ranges, row.Range)
			}
			return summarizeSelections(doc, ranges, true)
		}
	}
	if multi := state.multiSelections[pane]; multi.active && multi.doc == doc && multi.value == value &&
		len(multi.ranges) > 0 && multi.ranges[len(multi.ranges)-1] == doc.Editor.Selection() {
		return summarizeSelections(doc, multi.ranges, false)
	}
	return summaryFor(doc)
}

func summarizeSelections(doc *document.Document, ranges []text.Range, rectangle bool) documentSummary {
	counts := doc.SummaryCountsForRanges(ranges)
	characters := 0
	for _, r := range ranges {
		characters += max(r.Start, r.End) - min(r.Start, r.End)
	}
	areas := len(ranges)
	if areas == 1 && characters == 0 {
		areas = 0
	} else if rectangle && areas > 1 {
		areas = 1
	}
	summary := documentSummary{
		path:               doc.Path,
		characters:         counts.Characters,
		words:              counts.Words,
		lines:              counts.Lines,
		bytes:              counts.Bytes,
		selectedCharacters: characters,
		selectedBytes:      counts.SelectedBytes,
		ranges:             areas,
	}
	if doc.Path != "" {
		if info, err := os.Stat(doc.Path); err == nil {
			summary.modified = info.ModTime().Local().Format("2006-01-02 15:04:05")
			if created, ok := creationTime(doc.Path, info); ok {
				summary.created = created.Local().Format("2006-01-02 15:04:05")
			}
		}
	}
	return summary
}

var summaryHeaderCloseID = tree.ID(page, "summary-header-close")

func (state *model) paintSummary(canvas *gfx.Canvas, size gfx.Size) {
	palette := state.palette()
	width := min(float32(580), size.Width-24)
	height := min(float32(340), size.Height-24)
	shell, closeShell, closed := state.beginModalShell(canvas, size, modalShellSpec{
		EscapeID:      summaryCloseID,
		HeaderCloseID: summaryHeaderCloseID,
		BackdropLabel: state.tr("Summary dialog", "文档摘要对话框"),
		Title:         state.tr("Summary", "文档摘要"),
		Width:         width,
		Height:        height,
		OnClose: func() {
			state.summaryOpen = false
			canvas.RequestFocus(state.commandEditorFocusID())
		},
	})
	if closed {
		return
	}
	defer closeShell()
	x, y := shell.X, shell.Y
	width, height = shell.Width, shell.Height
	canvas.Fill(gfx.Rect{X: x + 18, Y: y + 46, Width: width - 36, Height: 1}, palette.border)
	printer := message.NewPrinter(language.English)
	rows := make([]string, 0, 8)
	unavailable := state.tr("Unavailable", "不可用")
	if state.summary.path != "" {
		created, modified := state.summary.created, state.summary.modified
		if created == "" {
			created = unavailable
		}
		if modified == "" {
			modified = unavailable
		}
		rows = append(rows,
			state.tr("Full file path: ", "完整文件路径：")+state.summary.path,
			state.tr("Created: ", "创建时间：")+created,
			state.tr("Modified: ", "修改时间：")+modified,
		)
	}
	rows = append(rows,
		state.tr("Characters (without line endings): ", "字符数（不含换行符）：")+printer.Sprint(state.summary.characters),
		state.tr("Words: ", "单词数：")+printer.Sprint(state.summary.words),
		state.tr("Lines: ", "行数：")+printer.Sprint(state.summary.lines),
		state.tr("Document length: ", "文档字节数：")+printer.Sprint(state.summary.bytes),
		printer.Sprintf(state.tr("%d selected characters (%d bytes) in %d ranges", "已选 %d 个字符（%d 字节），共 %d 个选区"), state.summary.selectedCharacters, state.summary.selectedBytes, state.summary.ranges),
	)
	rowHeight := min(float32(27), (height-104)/float32(len(rows)))
	for index, row := range rows {
		bounds := gfx.Rect{X: x + 18, Y: y + 54 + float32(index)*rowHeight, Width: width - 36, Height: rowHeight}
		smallLabel(canvas, canvas.FitLine(row, 11, gfx.WeightRegular, bounds.Width), bounds, palette.text, 11)
		canvas.HitWithOptions(summaryRowScope.At(index), bounds, row, gfx.HitOptions{Role: gfx.RoleGroup, Hint: row})
	}
	closeBounds := gfx.Rect{X: x + width - 100, Y: y + height - 43, Width: 80, Height: 28}
	if state.paintDialogButton(canvas, summaryCloseID, closeBounds, state.tr("OK", "确定"), true, false) {
		state.summaryOpen = false
		canvas.RequestFocus(state.commandEditorFocusID())
	}
}
