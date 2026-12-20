package main

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"vivapad/internal/document"
)

var (
	largeMapJumpScope = tree.Sub(page, tree.Name("large-map-jump"))
	largeMapGoToID    = tree.ID(page, "large-map-goto")
)

func (state *model) documentMapWidth(width float32) float32 {
	if !state.documentMapVisible && !state.logTimelineVisible {
		return 0
	}
	return min(160, max(110, width*0.16))
}

func documentMapViewport(bounds gfx.Rect, scroll, maxScroll, viewHeight float32) gfx.Rect {
	result := gfx.Rect{X: bounds.X + 1, Y: bounds.Y, Width: max(0, bounds.Width-2), Height: bounds.Height}
	if bounds.Height <= 0 || maxScroll <= 0 || viewHeight <= 0 {
		return result
	}
	result.Height = min(bounds.Height, max(18, bounds.Height*viewHeight/(maxScroll+viewHeight)))
	result.Y += min(max(0, scroll/maxScroll), 1) * (bounds.Height - result.Height)
	return result
}

func documentMapPreview(value string, offset int) string {
	if offset < 0 || offset >= len(value) {
		return ""
	}
	preview := value[offset:min(len(value), offset+256)]
	if newline := strings.IndexByte(preview, '\n'); newline >= 0 {
		preview = preview[:newline]
	}
	return preview
}

func (state *model) scrollFromDocumentMap(y float32) {
	content := state.documentMapContent
	editor := state.codeEditor()
	maxScroll := editor.MaxScrollY()
	if content.Height <= 0 || maxScroll <= 0 {
		return
	}
	viewport := documentMapViewport(content, editor.ScrollY(), maxScroll, state.documentMapViewHeight)
	track := content.Height - viewport.Height
	if track <= 0 {
		return
	}
	position := min(max(0, (y-content.Y-viewport.Height/2)/track), 1)
	editor.SetScrollY(position * maxScroll)
	state.invalidator.Invalidate()
}

func (state *model) paintDocumentMap(canvas *gfx.Canvas, bounds gfx.Rect, editorHeight float32) {
	palette := state.palette()
	canvas.Fill(bounds, palette.mapBackground)
	canvas.Fill(gfx.Rect{X: bounds.X, Y: bounds.Y, Width: 1, Height: bounds.Height}, palette.border)
	canvas.Fill(gfx.Rect{X: bounds.X, Y: bounds.Y + 30, Width: bounds.Width, Height: 1}, palette.border)
	doc := state.space.Current()
	if state.splitEnabled {
		doc = state.paneDocument(state.activePane)
	}
	isLog := state.isLogDocument(doc)
	showTimeline := isLog && (state.logTimelineMode || doc.LargeFile() != nil || state.logTimelineVisible)
	title := state.tr("Document Map", "文档结构图")
	if showTimeline {
		title = state.tr("Log Timeline", "日志时间轴")
	} else if bounds.Width < 130 {
		title = state.tr("Map", "结构图")
	}
	titleRight := float32(42)
	if isLog && doc.LargeFile() == nil && bounds.Width >= 120 {
		titleRight = 66
		togLabel := state.tr("TL", "轴")
		if showTimeline {
			togLabel = state.tr("Map", "图")
		}
		togRect := gfx.Rect{X: bounds.X + bounds.Width - 54, Y: bounds.Y + 6, Width: 24, Height: 18}
		togBg := palette.toolbar
		if canvas.Hovered() == timelineModeToggleID {
			togBg = palette.hover
		}
		canvas.RoundedBorder(togRect, 4, 1, palette.border, togBg)
		canvas.LabelCenter(togLabel, togRect, gfx.TextStyle{Size: 9.5, Weight: gfx.WeightMedium, Color: palette.accent})
		if hitButton(canvas, timelineModeToggleID, togRect, state.tr("Toggle timeline histogram / minimap", "切换日志时间轴 / 缩略图")) {
			state.logTimelineMode = !state.logTimelineMode
			state.invalidator.Invalidate()
		}
	}
	titleBounds := gfx.Rect{X: bounds.X + 10, Y: bounds.Y + 3, Width: max(0, bounds.Width-titleRight), Height: 26}
	smallLabel(canvas, canvas.FitLine(title, 11, gfx.WeightRegular, titleBounds.Width), titleBounds, palette.text, 11)
	closeBounds := gfx.Rect{X: bounds.X + bounds.Width - 26, Y: bounds.Y + 6, Width: 18, Height: 18}
	if canvas.Hovered() == documentMapCloseID {
		canvas.Fill(closeBounds, palette.hover)
	}
	canvas.DrawIcon(closeIcon, closeBounds.Inset(gfx.All(3)), palette.muted)
	if hitButton(canvas, documentMapCloseID, closeBounds, state.tr("Close Document Map", "关闭文档结构图")) {
		state.documentMapVisible = false
		state.logTimelineVisible = false
		state.documentMapDragging = false
	}
	content := gfx.Rect{X: bounds.X + 6, Y: bounds.Y + 35, Width: bounds.Width - 12, Height: max(0, bounds.Height-41)}
	state.documentMapContent, state.documentMapViewHeight = content, editorHeight
	if showTimeline {
		canvas.Clip(content)
		state.paintLogTimeline(canvas, content, doc)
		canvas.Unclip()
		return
	}
	if doc.LargeFile() != nil {
		state.paintLargeDocumentMapHelper(canvas, content, doc)
		return
	}
	editor := state.codeEditor()
	value := state.cachedDocText(doc)
	canvas.Clip(content)
	viewport := documentMapViewport(content, editor.ScrollY(), editor.MaxScrollY(), editorHeight)
	canvas.RoundedBorder(viewport, 2, 1, palette.accent, palette.mapViewport)
	if content.Height > 0 && len(value) != 0 {
		pane := 0
		if state.splitEnabled {
			pane = state.activePane
		}
		fontSize := float32(state.paneFontSize(pane))
		face := state.editorMonoFace()
		if state.languageFor(doc) == ".nfo" {
			face = gfx.MonoClassic
		}
		_, cellHeight := canvas.MonoCellSize(fontSize, face)
		lineHeight := max(cellHeight, float32(int(fontSize*1.5+0.5)))
		if lineHeight > 0 {
			samples := max(1, int(content.Height/3))
			step := content.Height / float32(samples)
			visualHeight := editor.MaxScrollY() + editorHeight
			previousRow := -1
			for index := 0; index < samples; index++ {
				rowIndex := int((float32(index) / float32(samples) * visualHeight) / lineHeight)
				if rowIndex == previousRow {
					continue
				}
				previousRow = rowIndex
				rowStart, ok := editor.OffsetAtY(float32(rowIndex) * lineHeight)
				if !ok || rowStart < 0 || rowStart >= len(value) {
					break
				}
				rowEnd, ok := editor.OffsetAtY(float32(rowIndex+1) * lineHeight)
				if !ok || rowEnd <= rowStart {
					continue
				}
				line := documentMapPreview(value[:min(len(value), rowEnd)], rowStart)
				if strings.TrimSpace(line) == "" {
					continue
				}
				indent := 0
				for _, character := range line {
					if character != ' ' && character != '\t' {
						break
					}
					indent++
				}
				x := content.X + 4 + min(float32(indent)*0.8, 18)
				width := min(max(3, float32(utf8.RuneCountInString(line))*0.85), max(3, content.X+content.Width-x-4))
				if doc.RTL {
					x = content.X + content.Width - (x - content.X) - width
				}
				canvas.Fill(gfx.Rect{X: x, Y: content.Y + float32(index)*step + 1, Width: width, Height: 1.5}, palette.mapLine)
			}
		}
	}
	state.paintDocumentMapMarkers(canvas, content, doc, value)
	canvas.Unclip()
	canvas.HitWithOptions(documentMapID, content, "Scroll Document Map", gfx.HitOptions{Role: gfx.RoleButton, Hint: "Scroll the active editor view"})
}

func (state *model) paintLargeDocumentMapHelper(canvas *gfx.Canvas, bounds gfx.Rect, doc *document.Document) {
	palette := state.palette()
	surface := state.settingsColors()
	prog := doc.LargeProgress()
	pane := 0
	if state.splitEnabled {
		pane = state.activePane
	}
	view := state.largeView(doc, pane)
	curLine, _, _ := view.position()
	totalLines := max(1, prog.Lines)
	pct := min(100, max(0, int(float64(curLine)*100.0/float64(totalLines))))

	canvas.Clip(bounds)
	defer canvas.Unclip()
	y := bounds.Y + 4
	sizeLabel := fmt.Sprintf("%.1f MiB", float64(doc.LargeContentLen())/(1024*1024))
	canvas.Label(state.tr("Large File", "大文件导航"), gfx.Rect{X: bounds.X + 4, Y: y, Width: bounds.Width - 8, Height: 16}, gfx.TextStyle{Size: 10.5, Weight: gfx.WeightSemibold, Color: palette.accent})
	y += 18
	canvas.Label(sizeLabel, gfx.Rect{X: bounds.X + 4, Y: y, Width: bounds.Width - 8, Height: 14}, gfx.TextStyle{Size: 10, Mono: true, Color: palette.text})
	y += 16
	lineSummary := fmt.Sprintf(state.tr("%d lines", "共 %d 行"), prog.Lines)
	canvas.Label(canvas.FitLine(lineSummary, 9.5, gfx.WeightRegular, bounds.Width-8), gfx.Rect{X: bounds.X + 4, Y: y, Width: bounds.Width - 8, Height: 14}, gfx.TextStyle{Size: 9.5, Mono: true, Color: palette.muted})
	y += 18
	posSummary := fmt.Sprintf("L%d (%d%%)", curLine, pct)
	canvas.Label(canvas.FitLine(posSummary, 9.5, gfx.WeightMedium, bounds.Width-8), gfx.Rect{X: bounds.X + 4, Y: y, Width: bounds.Width - 8, Height: 14}, gfx.TextStyle{Size: 9.5, Mono: true, Color: palette.text})
	y += 16
	track := gfx.Rect{X: bounds.X + 4, Y: y, Width: max(12, bounds.Width-8), Height: 6}
	canvas.Rounded(track, 3, surface.border)
	fillW := max(4, track.Width*float32(pct)/100.0)
	canvas.Rounded(gfx.Rect{X: track.X, Y: track.Y, Width: min(track.Width, fillW), Height: 6}, 3, palette.accent)
	y += 14

	jumps := [...]struct {
		label string
		ratio float64
	}{
		{state.tr("Top (1)", "文件首行"), 0.0},
		{"25%", 0.25},
		{"50%", 0.50},
		{"75%", 0.75},
		{state.tr("Bottom", "文件末尾"), 1.0},
	}
	for i, j := range jumps {
		if y+22 > bounds.Y+bounds.Height-28 {
			break
		}
		btn := gfx.Rect{X: bounds.X + 4, Y: y, Width: max(20, bounds.Width-8), Height: 20}
		id := largeMapJumpScope.At(i)
		bg := surface.btnBg
		if canvas.Hovered() == id {
			bg = surface.btnHoverBg
		}
		canvas.RoundedBorder(btn, 4, 1, surface.btnBorder, bg)
		canvas.LabelCenter(j.label, btn, gfx.TextStyle{Size: 10, Color: palette.text})
		if hitButton(canvas, id, btn, j.label) {
			target := max(1, min(totalLines, int(float64(totalLines-1)*j.ratio)+1))
			v := state.largeView(doc, state.activePane)
			v.top = target
			v.fraction = 0
			state.invalidator.Invalidate()
		}
		y += 24
	}
	if y+24 <= bounds.Y+bounds.Height {
		gotoBtn := gfx.Rect{X: bounds.X + 4, Y: y + 2, Width: max(20, bounds.Width-8), Height: 22}
		if state.settingsButton(canvas, largeMapGoToID, gotoBtn, state.tr("Go to Line…", "跳转到行…"), true) {
			state.command("Go to Line...")
		}
	}
}
