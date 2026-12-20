package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
	"vivapad/internal/crashguard"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/largefile"
	"vivapad/internal/logfilter"
	"vivapad/internal/syntax"
)

type largeView struct {
	preedit                                       *largePreedit
	imeOwner                                      *text.Editor
	textArea                                      gfx.Rect
	cellWidth, fontSize, scrollX                  float32
	monoFace                                      gfx.MonoFace
	tabWidth                                      int
	placement                                     *components.CodeEditor
	top, rows, loadedTop, loadedRows, loadedLines int
	loadedRevision                                uint64
	contentAnchor                                 largefile.LineAnchor
	loadedBytes                                   int64
	fraction, rowHeight                           float32
	bar, thumb                                    gfx.Rect
	grab                                          float32
	value                                         string
	lines                                         []largefile.Line
	starts                                        []int
	wrapOffsets                                   []int
	lineRowCounts                                 []int
	gutterY                                       []float32
	anchor, caret                                 int
	selectAll                                     bool
	rangeActive                                   bool
	rangeAnchor, rangeCaret                       int64
	viewportMultiline                             *syntax.MultilineHighlighter
	columnBase                                    int
	clipped                                       bool
	targetLine                                    int
	targetColumn                                  int
	jump                                          bool
	preserveTop                                   bool
	end                                           bool
	hit                                           largefile.Match
	hitQuery                                      string
	hitOptions                                    document.SearchOptions
	hitOverlayVersion                             uint64
	hitHasIdentity                                bool
	windowFocus                                   largefile.Match
	selectHit                                     bool
	searchMarkValid                               bool
	searchMarkValue                               string
	searchMarkQuery                               string
	searchMarkOptions                             document.SearchOptions
	searchMarkSpans                               []text.Span
}

type largeEndJob struct {
	doc                *document.Document
	view               *largeView
	pane, line, column int
	caret, anchor, top int
	start, end         int64
	cancel             context.CancelFunc
	reply              chan largeEndReply
	selectionEnd       bool
}

type largeEndReply struct {
	count int
	err   error
}

func (state *model) cancelLargeEnd() {
	if job := state.largeEnd; job != nil {
		state.largeEnd = nil
		job.cancel()
		if state.notice == "Calculating large-file line end..." {
			state.notice = ""
		}
	}
}

func (state *model) startLargeEnd(doc *document.Document, view *largeView, pane, line, column int, start, end int64) {
	ctx, cancel := context.WithCancel(context.Background())
	job := &largeEndJob{doc: doc, view: view, pane: pane, line: line, column: column,
		caret: view.caret, anchor: view.anchor, top: view.top, start: start, end: end,
		cancel: cancel, reply: make(chan largeEndReply, 1)}
	state.largeEnd = job
	state.notice = "Calculating large-file line end..."
	wake := state.invalidator.Invalidate
	// Keep this worker bound to its original base if an overlay save swaps
	// Document.large before the canceled worker gets scheduled.
	file := doc.LargeFile()
	overlay := doc.Overlay()
	var version uint64
	if overlay != nil {
		version = overlay.Version()
	}
	crashguard.Go(func() {
		var count int
		var err error
		if overlay == nil {
			count, err = file.CountRunesContext(ctx, start, end)
		} else {
			reader := bufio.NewReaderSize(io.NewSectionReader(overlay, start, end-start), 1<<20)
			for {
				if count%4096 == 0 {
					if err = ctx.Err(); err != nil {
						break
					}
				}
				if _, _, err = reader.ReadRune(); err != nil {
					if err == io.EOF {
						err = nil
					}
					break
				}
				count++
			}
			if overlay.Version() != version {
				err = largefile.ErrChanged
			}
		}
		job.reply <- largeEndReply{count: count, err: err}
		wake()
	})
}

func (state *model) consumeLargeEnd() {
	job := state.largeEnd
	if job == nil {
		return
	}
	select {
	case reply := <-job.reply:
		state.cancelLargeEnd()
		if state.space.Current() != job.doc || state.paneDocument(job.pane) != job.doc ||
			state.activePane != job.pane || state.largeView(job.doc, job.pane) != job.view ||
			job.view.caret != job.caret || job.view.anchor != job.anchor || job.view.top != job.top || job.view.jump {
			return
		}
		if reply.err != nil {
			state.notice = reply.err.Error()
			return
		}
		state.focusLargePosition(job.doc, job.pane, job.line, job.end, job.column+reply.count)
		if job.selectionEnd {
			state.refreshLargeWindow(job.doc, job.pane)
			state.revealLargeSelectionTail(job.doc, job.column+reply.count)
		}
	default:
	}
}

func (state *model) largeView(doc *document.Document, pane int) *largeView {
	views := state.largeViews[doc]
	if views[pane] == nil {
		views[pane] = &largeView{top: 1, rows: 1, columnBase: 1}
		if state.largeViews == nil {
			state.largeViews = make(map[*document.Document][2]*largeView)
		}
		state.largeViews[doc] = views
		doc.LargeFile().SetWake(state.invalidator.Invalidate)
	}
	return views[pane]
}

func (view *largeView) selectedText() string {
	// Whole-document operations must use the logical source, never this window.
	if view.selectAll {
		return ""
	}
	return view.value[min(view.anchor, view.caret):max(view.anchor, view.caret)]
}

func (view *largeView) selection() (int, int) {
	if view.selectAll {
		return 0, len(view.value)
	}
	if view.rangeActive && view.rangeAnchor != view.rangeCaret {
		lo, hi := min(view.rangeAnchor, view.rangeCaret), max(view.rangeAnchor, view.rangeCaret)
		return view.fileOffsetToWindow(lo), view.fileOffsetToWindow(hi)
	}
	return min(view.anchor, view.caret), max(view.anchor, view.caret)
}

func (view *largeView) fileOffsetToWindow(fileOff int64) int {
	if len(view.lines) == 0 {
		return 0
	}
	if fileOff <= view.lines[0].DisplayOffset {
		return 0
	}
	for i, line := range view.lines {
		lineEnd := line.DisplayOffset + int64(len(line.Text))
		if fileOff <= lineEnd {
			return view.starts[i] + int(max(0, fileOff-line.DisplayOffset))
		}
		if i+1 < len(view.lines) && fileOff < view.lines[i+1].DisplayOffset {
			return view.starts[i] + len(line.Text)
		}
	}
	return len(view.value)
}

func (view *largeView) position() (int, int, int64) {
	if len(view.starts) == 0 || view.loadedTop != view.top {
		return view.top, 1, 0
	}
	index := strings.Count(view.value[:view.caret], "\n")
	start := view.starts[index]
	column := utf8.RuneCountInString(view.value[start:view.caret]) + 1
	if view.lines[index].DisplayOffset > view.lines[index].Offset && view.windowFocus.Line == view.lines[index].Number {
		column += view.columnBase - 1
	}
	return view.lines[index].Number, column, view.lines[index].DisplayOffset + int64(view.caret-start)
}

func (view *largeView) bottom(lines int) int { return max(1, lines-view.rows+1) }

func (view *largeView) topVisualRows() int {
	if len(view.lineRowCounts) > 0 && view.lineRowCounts[0] > 1 {
		return view.lineRowCounts[0]
	}
	return 1
}

func (view *largeView) updateWrapRowCounts(code *components.CodeEditor, wrap bool) {
	view.lineRowCounts = view.lineRowCounts[:0]
	if len(view.lines) == 0 {
		return
	}
	if !wrap || code == nil {
		for range view.lines {
			view.lineRowCounts = append(view.lineRowCounts, 1)
		}
		return
	}
	view.wrapOffsets = code.SoftWrapOffsets(view.wrapOffsets[:0])
	wIdx := 0
	for i, line := range view.lines {
		start := view.starts[i]
		end := start + len(line.Text)
		for wIdx < len(view.wrapOffsets) && view.wrapOffsets[wIdx] <= start {
			wIdx++
		}
		wraps := 0
		for wIdx < len(view.wrapOffsets) && view.wrapOffsets[wIdx] < end {
			wraps++
			wIdx++
		}
		view.lineRowCounts = append(view.lineRowCounts, 1+wraps)
	}
}

func (view *largeView) move(top int) {
	view.top, view.fraction, view.jump, view.end, view.preserveTop = top, 0, false, false, false
	view.contentAnchor = largefile.LineAnchor{}
	view.selectHit = false
	view.hit = largefile.Match{}
	view.hitHasIdentity = false
	view.windowFocus = largefile.Match{}
}

func (state *model) jumpLarge(doc *document.Document, line int, hit largefile.Match) {
	state.jumpLargeCol(doc, line, 1, hit)
}

func (state *model) jumpLargeCol(doc *document.Document, line, col int, hit largefile.Match) {
	state.cancelLargeEnd()
	view := state.largeView(doc, state.activePane)
	view.targetLine, view.targetColumn, view.jump, view.end = line, max(1, col), true, false
	view.preserveTop = false
	view.hit, view.selectHit = hit, hit.Line != 0
	view.hitHasIdentity = false
	view.windowFocus = hit
	state.invalidator.Invalidate()
}

func (state *model) clearLargeSearchHit(doc *document.Document) {
	if doc == nil || doc.LargeFile() == nil {
		return
	}
	if views, ok := state.largeViews[doc]; ok {
		for _, view := range views {
			if view != nil {
				view.hit = largefile.Match{}
				view.hitHasIdentity = false
				view.selectHit = false
			}
		}
	}
}

func (state *model) focusLargePosition(doc *document.Document, pane, line int, offset int64, column int) {
	state.cancelLargeEnd()
	view := state.largeView(doc, pane)
	view.targetLine, view.jump, view.end = line, true, false
	view.preserveTop = true
	view.hit, view.selectHit = largefile.Match{}, false
	view.windowFocus = largefile.Match{Line: line, Offset: offset, End: offset, Column: column}
	state.invalidator.Invalidate()
}

// refreshLargeWindow also runs synchronously after edits, before another key can
// observe stale window-relative caret positions. Read-only painting uses the same path.
func (state *model) refreshLargeWindow(doc *document.Document, pane int) largefile.Progress {
	view := state.largeView(doc, pane)
	progress := doc.LargeViewProgress(&view.top, &view.contentAnchor)
	lastTop := view.bottom(progress.Lines)
	if view.end {
		view.top, view.fraction = lastTop, 0
		if progress.Done {
			view.end = false
		}
	}
	if view.jump && (progress.Lines >= view.targetLine || progress.Done || progress.Err != nil) {
		if view.targetLine > progress.Lines {
			state.notice = fmt.Sprintf("Enter a line from 1 to %d", progress.Lines)
		} else if strings.HasPrefix(state.notice, "Indexing to line ") {
			state.notice = ""
		}
		view.targetLine = min(view.targetLine, progress.Lines)
		if !view.preserveTop || view.targetLine < view.top || view.targetLine >= view.top+view.rows {
			view.top = min(lastTop, max(1, view.targetLine-view.rows/3))
			view.fraction = 0
		}
	}
	view.top = min(max(1, view.top), lastTop)
	rows := view.rows + 3
	lineCount := min(rows, progress.Lines-view.top+1)
	firstLoaded := view.loadedTop != view.top || view.loadedRows != rows || view.loadedLines != lineCount
	updatedTail := view.loadedRevision != progress.Revision || view.loadedLines+view.loadedTop-1 >= progress.Lines && view.loadedBytes != progress.IndexedBytes
	jumpReady := view.jump && view.targetLine <= progress.Lines
	if firstLoaded || updatedTail || jumpReady {
		lines, err := doc.LargeViewportWindow(&view.contentAnchor, view.top, rows, view.windowFocus.Line, view.windowFocus.Offset, view.windowFocus.End)
		if err != nil {
			state.notice = "Large file read failed: " + err.Error()
		} else {
			old, oldTop := view.value, view.loadedTop
			var value strings.Builder
			view.starts = view.starts[:0]
			view.clipped = false
			for index, line := range lines {
				if index != 0 {
					value.WriteByte('\n')
				}
				view.starts = append(view.starts, value.Len())
				value.WriteString(line.Text)
				view.clipped = view.clipped || line.Clipped
			}
			view.lines, view.value = lines, value.String()
			view.loadedTop, view.loadedRows, view.loadedLines = view.top, rows, len(lines)
			view.loadedRevision, view.loadedBytes = progress.Revision, progress.IndexedBytes
			if oldTop != view.top || old != view.value {
				view.anchor, view.caret = 0, 0
			}
		}
	}
	code := state.codeEditorForPane(pane)
	if jumpReady {
		index := view.targetLine - view.loadedTop
		if index >= 0 && index < len(view.lines) {
			view.anchor, view.caret = view.starts[index], view.starts[index]
			view.columnBase = 1
			if view.windowFocus.Line != 0 {
				line := view.lines[index]
				offset := min(len(line.Text), int(max(0, view.windowFocus.Offset-line.DisplayOffset)))
				end := offset
				if view.selectHit {
					end = min(len(line.Text), int(max(0, view.windowFocus.End-line.DisplayOffset)))
				}
				view.anchor, view.caret = view.starts[index]+offset, view.starts[index]+end
				view.columnBase = view.windowFocus.Column - utf8.RuneCountInString(line.Text[:offset])
				code.Reveal(view.caret)
			} else if view.targetColumn > 1 {
				line := view.lines[index]
				targetRune := view.targetColumn - 1
				offset := 0
				for rIdx := 0; rIdx < targetRune && offset < len(line.Text); rIdx++ {
					_, sz := utf8.DecodeRuneInString(line.Text[offset:])
					offset += sz
				}
				view.anchor, view.caret = view.starts[index]+offset, view.starts[index]+offset
				code.Reveal(view.caret)
			} else {
				code.SetScrollX(0)
			}
			view.targetColumn = 0
			view.jump, view.selectHit, view.preserveTop = false, false, false
		}
	}
	if view.jump && (progress.Done || progress.Err != nil) && view.targetLine > progress.Lines {
		view.jump = false
	}
	return progress
}

func (state *model) paintLargePane(canvas *gfx.Canvas, bounds gfx.Rect, pane int, doc *document.Document) {
	view := state.largeView(doc, pane)
	if view.preedit != nil {
		state.largeInputAllowed(doc) // gate changes cancel before painting/native sync
	}
	palette, theme := state.palette(), state.editorTheme()
	font := float32(state.paneFontSize(pane))
	monoFace := state.editorMonoFace()
	cell, height := canvas.MonoCellSize(font, monoFace)
	rowH := max(height, float32(int(font*1.5+0.5)), 1)
	if state.editorLineHeight >= 1.1 && state.editorLineHeight <= 2.4 {
		rowH = max(height, float32(int(font*state.editorLineHeight+0.5)), 1)
	}
	view.rowHeight = rowH
	availEditorH := bounds.Height
	if bounds.Height >= 140 && bounds.Width >= 240 && state.hasActiveTokenStyles(doc) {
		availEditorH -= 28
	}
	if state.shouldShowLargeBanner(doc, bounds) {
		availEditorH -= 32
	}
	view.rows = min(396, max(1, int((availEditorH-28)/view.rowHeight)))
	progress := state.refreshLargeWindow(doc, pane)
	bounds = state.paintLargeActionBanner(canvas, bounds, doc)
	bounds = state.paintTokenMarkerBar(canvas, bounds, pane, doc, view.value, view.preedit != nil)
	lastTop := view.bottom(progress.Lines)
	code := state.codeEditorForPane(pane)
	id, barID, horizontalID := editorID, scrollbarID, horizontalBarID
	if pane == 1 {
		id, barID, horizontalID = rightEditorID, rightScrollbarID, rightHorizontalID
	}
	const scrollbarWidth = 12
	const pad = 6
	numberWidth := float32(0)
	if state.showLineNumbers {
		numberWidth = float32(max(4, len(strconv.Itoa(progress.Lines))+1))*cell + pad
	}
	body := gfx.Rect{X: bounds.X + numberWidth, Y: bounds.Y, Width: max(1, bounds.Width-numberWidth-scrollbarWidth), Height: bounds.Height}
	if !state.wrap && view.fraction >= view.rowHeight {
		view.fraction = 0
	}
	code.SetScrollY(view.fraction)
	selectionStart, selectionEnd := view.selection()
	var markLayers []components.CodeEditorMarkLayer
	if tokens, ok := state.largeStyledTokens[doc]; ok {
		for style, tok := range tokens {
			if tok == "" {
				continue
			}
			spans := findLargeViewportTokenSpans(view.value, tok)
			if len(spans) == 0 {
				continue
			}
			col := palette.tokenMarks[style]
			if state.renderTheme == syntax.ClassicLight {
				col.Alpha = 100.0 / 255
			}
			markLayers = append(markLayers, components.CodeEditorMarkLayer{Spans: spans, Color: col})
		}
	}
	if state.searchOpen && doc == state.space.Current() && state.query.String() != "" {
		if spans := view.cachedSearchSpans(state.query.String(), state.searchOptions); len(spans) > 0 {
			col := palette.findMatch
			if state.renderTheme == syntax.ClassicLight {
				col = gfx.RGBA(245, 158, 11, 0.28)
			}
			markLayers = append(markLayers, components.CodeEditorMarkLayer{Spans: spans, Color: col})
		}
	} else if state.incrementOpen && state.incrementHighlight && doc == state.space.Current() && state.incrementQuery.String() != "" {
		if spans := view.cachedSearchSpans(state.incrementQuery.String(), document.SearchOptions{MatchCase: state.incrementMatchCase}); len(spans) > 0 {
			col := palette.findMatch
			if state.renderTheme == syntax.ClassicLight {
				col = gfx.RGBA(245, 158, 11, 0.28)
			}
			markLayers = append(markLayers, components.CodeEditorMarkLayer{Spans: spans, Color: col})
		}
	}
	// This pane owns native placement below. Paint without CodeEditor's own hit
	// so there is exactly one editor target and a stable, clamped caret rectangle.
	largeLang := state.languageFor(doc)
	var largeHighlight func(string, string, []components.CodeEditorRun) []components.CodeEditorRun
	var largeHighlightLine func(string, int, string, []components.CodeEditorRun) []components.CodeEditorRun
	if largeLang != "" && largeLang != ".nfo" {
		if state.rainbowCSV && (strings.EqualFold(largeLang, ".csv") || strings.EqualFold(largeLang, ".tsv")) {
			suffix := ":rainbow-light"
			if state.renderTheme != syntax.ClassicLight {
				suffix = ":rainbow-dark"
			}
			largeLang = strings.ToLower(largeLang) + suffix
		}
		largeHighlight = state.syntax.Highlight
		if syntax.SupportsMultilineContext(largeLang) {
			if view.viewportMultiline == nil || view.viewportMultiline.Mode() != strings.ToLower(largeLang) {
				view.viewportMultiline = syntax.NewMultilineHighlighter(largeLang, &state.syntax)
			}
			largeHighlightLine = view.viewportMultiline.ForText(view.value)
		} else {
			view.viewportMultiline = nil
		}
	} else {
		view.viewportMultiline = nil
	}
	largeSnap := components.CodeEditorSnapshot{
		Focused: canvas.Focused() == id, Label: state.largeViewLabel(doc), Value: view.value, ReadOnly: state.isReadOnly(doc),
		ShowCaret: !view.rangeActive || view.rangeAnchor == view.rangeCaret, Caret: view.caret, SelectionStart: selectionStart, SelectionEnd: selectionEnd,
		FontSize: font, MonoFace: monoFace, TabWidth: state.tabWidth, Wrap: state.wrap, HorizontalScrollbarID: horizontalID,
		CurrentLine: true, MatchBrackets: true,
		ShowIndentGuides: state.showIndentGuides, ShowWhitespace: state.showWhitespace, ShowEOL: state.showEOL, InvisibleColor: palette.invisible,
		MarkLayers: markLayers, Language: largeLang, Highlight: largeHighlight, HighlightLine: largeHighlightLine,
	}
	if largeHighlight != nil {
		var styleTokens map[gfx.Color]gfx.Color
		if state.editorStyle != nil {
			styleTokens = state.editorStyle.tokens
		}
		state.renderTheme.ApplyColors(largeLang, &largeSnap, styleTokens)
	}
	code.Paint(canvas, theme, body, largeSnap)
	view.fraction = code.ScrollY()
	view.updateWrapRowCounts(code, state.wrap)
	view.cellWidth, view.fontSize, view.scrollX, view.monoFace = cell, font, code.ScrollX(), monoFace
	view.tabWidth = state.tabWidth
	if view.tabWidth <= 0 {
		view.tabWidth = 4
	}
	view.tabWidth = min(16, view.tabWidth)
	view.placement = code
	inset := theme.Metrics.TextInsetX()
	view.textArea = gfx.Rect{X: body.X + inset, Y: body.Y + 8, Width: max(1, body.Width-2*inset), Height: max(1, body.Height-28)}
	// Override only the native placement, keeping CodeEditor's byte hit testing.
	// Viva's self-placed native path prefers CaretBounds over TextInput.Bounds.
	canvas.HitWithOptions(id, view.textArea, state.largeViewLabel(doc), gfx.HitOptions{
		Role: gfx.RoleTextField, Cursor: gfx.PointerCursorText, Value: view.value, Multiline: true, ReadOnly: state.isReadOnly(doc),
		HideNativeOverlays: true, NavigationKeys: true, Placement: view,
		TextBounds: view.textArea, TextSize: font, TextColor: palette.editorForeground,
	})
	state.paintLargePreedit(canvas, view)
	if numberWidth > 0 {
		caretLine, _, _ := view.position()
		isLog := state.isLogDocument(doc)
		gutter := gfx.Rect{X: bounds.X, Y: bounds.Y, Width: numberWidth, Height: bounds.Height}
		canvas.Fill(gutter, palette.gutter)
		canvas.Clip(gfx.Rect{X: gutter.X, Y: gutter.Y + 8, Width: gutter.Width, Height: max(0, gutter.Height-28)})
		view.gutterY = view.gutterY[:0]
		visualRow := 0
		for index, line := range view.lines {
			spanRows := 1
			if index < len(view.lineRowCounts) && view.lineRowCounts[index] > 1 {
				spanRows = view.lineRowCounts[index]
			}
			y := bounds.Y + 8 + float32(visualRow)*view.rowHeight - view.fraction
			view.gutterY = append(view.gutterY, y)
			blockH := float32(spanRows) * view.rowHeight
			visualRow += spanRows
			if y+blockH < bounds.Y || y >= bounds.Y+bounds.Height-12 {
				continue
			}
			label := strconv.Itoa(line.Number)
			if line.Clipped {
				label += "*"
			}
			color, weight := palette.muted, gfx.WeightRegular
			if isLog {
				if lvlColor := state.logLevelColor(logfilter.DetectLevel(line.Text), palette); lvlColor != (gfx.Color{}) {
					canvas.Rounded(gfx.Rect{X: gutter.X + 1, Y: y + 2, Width: 3, Height: max(4, blockH-4)}, 1.5, lvlColor)
					if lvlColor == palette.danger || lvlColor == palette.warning {
						color = lvlColor
					}
				}
			}
			if line.Number == caretLine {
				color, weight = palette.editorForeground, gfx.WeightSemibold
			}
			canvas.Label(label, gfx.Rect{X: gutter.X + pad, Y: y, Width: numberWidth - pad, Height: view.rowHeight}, gfx.TextStyle{Size: font - 1, Color: color, Weight: weight})
		}
		canvas.Unclip()
	}
	view.bar = gfx.Rect{X: bounds.X + bounds.Width - scrollbarWidth, Y: bounds.Y, Width: scrollbarWidth, Height: max(1, bounds.Height-12)}
	thumbHeight := min(view.bar.Height, max(18, view.bar.Height*float32(float64(view.rows)/float64(max(1, progress.Lines)))))
	fraction := float64(view.top-1) / float64(max(1, lastTop-1))
	view.thumb = gfx.Rect{X: view.bar.X + 2, Y: view.bar.Y + float32(fraction*float64(view.bar.Height-thumbHeight)), Width: scrollbarWidth - 4, Height: thumbHeight}
	canvas.Fill(view.bar, palette.gutter)
	canvas.Rounded(view.thumb, 3, palette.muted)
	canvas.HitWithOptions(barID, view.bar, "Large file scrollbar", gfx.HitOptions{Role: gfx.RoleSlider, SkipFocus: true})
	if state.monitors[doc] != nil && state.monitorPaused[doc] && body.Width >= 220 && body.Height >= 80 {
		pillText := state.tr("↓ Resume Follow", "↓ 恢复跟随最新日志")
		pillW := min(body.Width-24, canvas.TextWidth(pillText, 11)+24)
		pill := gfx.Rect{X: body.X + body.Width - pillW - 14, Y: body.Y + body.Height - 40, Width: pillW, Height: 28}
		canvas.Rounded(gfx.Rect{X: pill.X, Y: pill.Y + 2, Width: pill.Width, Height: pill.Height + 1}, 14, gfx.RGBA(0, 0, 0, 0.16))
		bg := palette.accent
		if canvas.Hovered() == largeFollowResumeID {
			bg = palette.pin
		}
		fg := palette.activeTab
		if state.renderTheme != syntax.ClassicLight {
			fg = palette.editorBackground
		}
		canvas.Rounded(pill, 14, bg)
		canvas.LabelCenter(pillText, pill, gfx.TextStyle{Size: 11, Weight: gfx.WeightSemibold, Color: fg})
		if hitButton(canvas, largeFollowResumeID, pill, pillText) {
			delete(state.monitorPaused, doc)
			state.followLargeTail(doc)
		}
	} else if largeLang == ".csv" || largeLang == ".tsv" || strings.HasSuffix(strings.ToLower(doc.Name), ".jsonl") || strings.HasSuffix(strings.ToLower(doc.Name), ".ndjson") || state.isLogDocument(doc) {
		state.paintSmartOverlays(canvas, body, pane, doc, view.value)
	}
}

var (
	largeUnlockEnableID      = tree.ID(page, "large-unlock-enable")
	largeUnlockDismissID     = tree.ID(page, "large-unlock-dismiss")
	largeOverlaySaveBtnID    = tree.ID(page, "large-overlay-save-btn")
	largeOverlayDiscardBtnID = tree.ID(page, "large-overlay-discard-btn")
	largeOverlayDismissID    = tree.ID(page, "large-overlay-dismiss")
)

func (state *model) shouldShowLargeBanner(doc *document.Document, bounds gfx.Rect) bool {
	if doc == nil || doc.LargeFile() == nil || bounds.Width < 300 || bounds.Height < 120 {
		return false
	}
	sess := state.docSession(doc)
	if sess == nil {
		return false
	}
	if !doc.OverlayEditing() && state.canEnableOverlay(doc) && sess.largeUnlockBannerShown && !sess.largeUnlockBannerDismissed {
		return true
	}
	if doc.OverlayEditing() && sess.largeOverlayReplacePrompt {
		return true
	}
	return false
}

func (state *model) paintLargeActionBanner(canvas *gfx.Canvas, bounds gfx.Rect, doc *document.Document) gfx.Rect {
	if !state.shouldShowLargeBanner(doc, bounds) {
		return bounds
	}
	sess := state.docSession(doc)
	palette := state.palette()
	surface := state.settingsColors()
	const barH = float32(32)
	bar := gfx.Rect{X: bounds.X, Y: bounds.Y, Width: bounds.Width, Height: barH}
	bg := surface.accentSoft
	if doc.OverlayEditing() {
		bg = palette.warning
		bg.Alpha = 0.14
	}
	canvas.Fill(bar, bg)
	canvas.Fill(gfx.Rect{X: bar.X, Y: bar.Y + barH - 1, Width: bar.Width, Height: 1}, surface.border)
	closeRect := gfx.Rect{X: bar.X + bar.Width - 28, Y: bar.Y + 5, Width: 22, Height: 22}
	rightX := closeRect.X - 8
	if !doc.OverlayEditing() {
		enableLabel := state.tr("Enable Large File Editing", "启用大文件编辑")
		btnW := max(float32(110), canvas.TextWidthWeight(enableLabel, 11, gfx.WeightMedium)+20)
		btnRect := gfx.Rect{X: rightX - btnW, Y: bar.Y + 5, Width: btnW, Height: 22}
		rightX = btnRect.X - 10
		msg := state.tr("Large file is currently read-only. Enable overlay editing to modify it directly.", "当前大文件为只读模式，启用覆盖层编辑即可直接修改。")
		msgW := max(40, rightX-(bar.X+12))
		state.interfaceLabel(canvas, canvas.FitLine(msg, state.interfaceSize(11.5), gfx.WeightRegular, msgW), gfx.Rect{X: bar.X + 12, Y: bar.Y, Width: msgW, Height: barH}, palette.text, 11.5)
		if state.settingsButton(canvas, largeUnlockEnableID, btnRect, enableLabel, true) {
			sess.largeUnlockBannerDismissed = true
			state.requestOverlayEdit()
		}
		canvas.DrawIcon(closeIcon, controlIconBounds(closeRect), palette.muted)
		if hitButton(canvas, largeUnlockDismissID, closeRect, state.tr("Dismiss", "关闭提示")) {
			sess.largeUnlockBannerDismissed = true
		}
	} else {
		discardLabel := state.tr("Discard Overlay", "放弃覆盖层")
		saveLabel := state.tr("Save Overlay", "保存覆盖层")
		discardW := max(float32(84), canvas.TextWidthWeight(discardLabel, 11, gfx.WeightMedium)+18)
		saveW := max(float32(84), canvas.TextWidthWeight(saveLabel, 11, gfx.WeightMedium)+18)
		discardRect := gfx.Rect{X: rightX - discardW, Y: bar.Y + 5, Width: discardW, Height: 22}
		saveRect := gfx.Rect{X: discardRect.X - 6 - saveW, Y: bar.Y + 5, Width: saveW, Height: 22}
		rightX = saveRect.X - 10
		msg := state.tr("Save or discard overlay edits before running streaming disk replace.", "执行磁盘流式替换前，请先保存或放弃当前覆盖层修改。")
		msgW := max(40, rightX-(bar.X+12))
		state.interfaceLabel(canvas, canvas.FitLine(msg, state.interfaceSize(11.5), gfx.WeightRegular, msgW), gfx.Rect{X: bar.X + 12, Y: bar.Y, Width: msgW, Height: barH}, palette.text, 11.5)
		if state.settingsButton(canvas, largeOverlaySaveBtnID, saveRect, saveLabel, true) {
			sess.largeOverlayReplacePrompt = false
			state.startOverlaySave(doc)
		}
		if state.settingsButton(canvas, largeOverlayDiscardBtnID, discardRect, discardLabel, false) {
			sess.largeOverlayReplacePrompt = false
			if idx := state.documentIndex(doc); idx >= 0 {
				state.reloadDocument(idx, false)
			}
		}
		canvas.DrawIcon(closeIcon, controlIconBounds(closeRect), palette.muted)
		if hitButton(canvas, largeOverlayDismissID, closeRect, state.tr("Dismiss", "关闭提示")) {
			sess.largeOverlayReplacePrompt = false
		}
	}
	return gfx.Rect{X: bounds.X, Y: bounds.Y + barH, Width: bounds.Width, Height: max(1, bounds.Height-barH)}
}

func (view *largeView) cachedSearchSpans(query string, options document.SearchOptions) []text.Span {
	if view == nil || view.value == "" || query == "" {
		return nil
	}
	if view.searchMarkValid && view.searchMarkValue == view.value && view.searchMarkQuery == query && view.searchMarkOptions == options {
		return view.searchMarkSpans
	}
	spans := findLargeViewportSearchSpans(view.value, query, options)
	view.searchMarkValid = true
	view.searchMarkValue = view.value
	view.searchMarkQuery = query
	view.searchMarkOptions = options
	view.searchMarkSpans = spans
	return spans
}

func findLargeViewportSearchSpans(value, query string, options document.SearchOptions) []text.Span {
	if value == "" || query == "" || len(value) > 512<<10 {
		return nil
	}
	const maxSpans = 400
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	spans, _, err := document.MatchesInTextWithLimit(ctx, value, query, options, maxSpans)
	if err != nil {
		return nil
	}
	return spans
}
