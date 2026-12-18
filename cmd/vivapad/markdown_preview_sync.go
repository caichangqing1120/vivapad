package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"vivapad/internal/document"
	"vivapad/internal/markdown"
	"vivapad/internal/syntax"
)

const exportMarkdownHTMLCommand = "Export Markdown to HTML..."

var (
	markdownSyncBtnID    = tree.ID(page, "markdown-preview-sync")
	markdownExportHTMLID = tree.ID(page, "markdown-preview-export-html")
)

type markdownBlockAnchor struct {
	startLine int
	endLine   int
	topY      float32
	bottomY   float32
}

type markdownPreviewSyncState struct {
	syncDisabled       bool
	lastEditorScrollY  float32
	lastPreviewScrollY float32
	anchors            []markdownBlockAnchor
}

func (state *model) markdownSyncEnabled() bool {
	return !state.markdownSync.syncDisabled
}

func (state *model) resetMarkdownSyncAnchors() {
	state.markdownSync.anchors = state.markdownSync.anchors[:0]
}

func (state *model) appendMarkdownSyncAnchor(b markdown.Block, topY, bottomY float32) {
	if b.StartLine <= 0 {
		return
	}
	state.markdownSync.anchors = append(state.markdownSync.anchors, markdownBlockAnchor{
		startLine: b.StartLine,
		endLine:   max(b.StartLine, b.EndLine),
		topY:      topY,
		bottomY:   max(topY, bottomY),
	})
}

func (state *model) previewYForFraction(doc *document.Document, ratio float32) float32 {
	if state.markdownMaxScroll <= 0 {
		return 0
	}
	ratio = min(max(0, ratio), 1)
	anchors := state.markdownSync.anchors
	if len(anchors) == 0 || doc == nil || doc.LineCount() <= 1 {
		return ratio * state.markdownMaxScroll
	}
	totalLines := doc.LineCount()
	targetLine := float32(1) + ratio*float32(totalLines-1)
	for i, a := range anchors {
		if targetLine <= float32(a.startLine) {
			if i == 0 {
				span := max(1, float32(a.startLine-1))
				return min(max(0, (targetLine-1)/span*a.topY), state.markdownMaxScroll)
			}
			prev := anchors[i-1]
			span := max(1, float32(a.startLine-prev.endLine))
			t := min(max(0, (targetLine-float32(prev.endLine))/span), 1)
			return min(max(0, prev.bottomY+t*(a.topY-prev.bottomY)), state.markdownMaxScroll)
		}
		if targetLine <= float32(a.endLine) {
			span := max(1, float32(a.endLine-a.startLine+1))
			t := min(max(0, (targetLine-float32(a.startLine))/span), 1)
			return min(max(0, a.topY+t*(a.bottomY-a.topY)), state.markdownMaxScroll)
		}
	}
	return ratio * state.markdownMaxScroll
}

func (state *model) fractionForPreviewY(doc *document.Document, prevY float32) float32 {
	if state.markdownMaxScroll <= 0 {
		return 0
	}
	prevY = min(max(0, prevY), state.markdownMaxScroll)
	anchors := state.markdownSync.anchors
	if len(anchors) == 0 || doc == nil || doc.LineCount() <= 1 {
		return prevY / state.markdownMaxScroll
	}
	totalLines := float32(doc.LineCount() - 1)
	for i, a := range anchors {
		if prevY <= a.bottomY {
			if prevY <= a.topY {
				if i == 0 {
					t := float32(0)
					if a.topY > 0 {
						t = prevY / a.topY
					}
					line := 1 + t*float32(max(0, a.startLine-1))
					return min(max(0, (line-1)/totalLines), 1)
				}
				prev := anchors[i-1]
				span := max(1, a.topY-prev.bottomY)
				t := min(max(0, (prevY-prev.bottomY)/span), 1)
				line := float32(prev.endLine) + t*float32(max(0, a.startLine-prev.endLine))
				return min(max(0, (line-1)/totalLines), 1)
			}
			span := max(1, a.bottomY-a.topY)
			t := min(max(0, (prevY-a.topY)/span), 1)
			line := float32(a.startLine) + t*float32(max(0, a.endLine-a.startLine))
			return min(max(0, (line-1)/totalLines), 1)
		}
	}
	return prevY / state.markdownMaxScroll
}

func (state *model) syncPreviewFromEditor(editor *components.CodeEditor, doc *document.Document) {
	if !state.markdownSyncEnabled() || editor == nil || doc == nil {
		return
	}
	edScroll := editor.ScrollY()
	if edScroll == state.markdownSync.lastEditorScrollY {
		return
	}
	edMax := editor.MaxScrollY()
	ratio := float32(0)
	if edMax > 0 {
		ratio = min(max(0, edScroll/edMax), 1)
	}
	targetY := state.previewYForFraction(doc, ratio)
	state.markdownScrollY = targetY
	state.markdownSync.lastEditorScrollY = edScroll
	state.markdownSync.lastPreviewScrollY = targetY
}

func (state *model) syncEditorFromPreview(editor *components.CodeEditor, doc *document.Document) {
	if !state.markdownSyncEnabled() || editor == nil || doc == nil {
		return
	}
	edMax := editor.MaxScrollY()
	if edMax <= 0 {
		state.markdownSync.lastPreviewScrollY = state.markdownScrollY
		return
	}
	ratio := state.fractionForPreviewY(doc, state.markdownScrollY)
	targetEdY := min(max(0, ratio*edMax), edMax)
	editor.SetScrollY(targetEdY)
	state.markdownSync.lastPreviewScrollY = state.markdownScrollY
	state.markdownSync.lastEditorScrollY = editor.ScrollY()
}

func (state *model) exportMarkdownHTML() {
	doc := state.space.Current()
	if doc == nil || doc.Lightweight() || doc.LargeFile() != nil {
		state.notice = state.tr("HTML export is unavailable for this document", "当前文档不支持导出为 HTML")
		return
	}
	if state.nativePickerActive {
		return
	}
	base := strings.TrimSuffix(doc.Name, filepath.Ext(doc.Name))
	if strings.TrimSpace(base) == "" {
		base = "document"
	}
	defer state.requestNativeChooserFocus()
	chosen, err := state.saveFileNativeWith(state.saveHTMLPicker, app.SaveFileOptions{
		Title:            state.tr("Export Markdown to HTML", "导出 Markdown 为 HTML"),
		SuggestedName:    base + ".html",
		DefaultExtension: "html",
	})
	if err != nil {
		if !errors.Is(err, app.ErrCanceled) {
			state.notice = err.Error()
		}
		return
	}
	target := filepath.Clean(chosen)
	if state.isPrivateDataPath(target) {
		state.notice = state.tr("Refused to overwrite internal VivaPad data file", "拒绝写入 VivaPad 内部数据文件")
		return
	}
	htmlDoc := markdown.RenderHTML(base, doc.Editor.String(), state.renderTheme != syntax.ClassicLight)
	if err := os.WriteFile(target, []byte(htmlDoc), 0600); err != nil {
		state.notice = err.Error()
		return
	}
	state.notice = state.tr("Exported HTML to ", "已导出 HTML：") + filepath.Base(target)
	state.showToast(state.notice)
}

func (state *model) paintMarkdownHeaderControls(canvas *gfx.Canvas, header gfx.Rect) float32 {
	palette := state.palette()
	surface := state.settingsColors()

	closeBtn := gfx.Rect{X: header.X + header.Width - 22, Y: header.Y + 4, Width: 18, Height: 18}
	if canvas.Hovered() == markdownPreviewCloseID {
		canvas.Rounded(closeBtn, 4, palette.hover)
	}
	canvas.DrawIcon(closeIcon, closeBtn.Inset(gfx.All(3)), palette.muted)
	if hitButton(canvas, markdownPreviewCloseID, closeBtn, state.tr("Close Markdown preview", "关闭 Markdown 预览")) {
		canvas.AfterPaint(func() { state.command(markdownPreviewCommand) })
	}

	// Lay out from the right so the mode switch stays reachable in a narrow pane.
	right := closeBtn.X - 6
	button := func(id gfx.ID, label, hint string, active bool) bool {
		width := max(36, canvas.TextWidthWeight(label, 10, gfx.WeightMedium)+12)
		if right-width < header.X+6 {
			return false
		}
		bounds := gfx.Rect{X: right - width, Y: closeBtn.Y, Width: width, Height: closeBtn.Height}
		right = bounds.X - 6
		bg, border, ink := surface.segTrack, palette.border, palette.text
		if active {
			bg, border, ink = surface.accentSoft, surface.accentBorder, surface.accent
		} else if canvas.Hovered() == id {
			bg = palette.hover
		}
		if canvas.FocusVisible() == id {
			border = palette.accent
		}
		canvas.RoundedBorder(bounds, 4, 1, border, bg)
		canvas.LabelCenter(label, bounds, gfx.TextStyle{Size: 10, Weight: gfx.WeightMedium, Color: ink})
		return hitButton(canvas, id, bounds, hint)
	}

	mode := state.tr("Preview Only", "仅预览")
	if state.markdownPreviewOnly {
		mode = state.tr("Split", "分栏")
	}
	if button(markdownPreviewOnlyID, mode, mode, false) {
		canvas.AfterPaint(func() { state.command(markdownPreviewOnlyCommand) })
	}
	if button(markdownExportHTMLID, state.tr("HTML", "导出 HTML"), state.tr("Export Markdown to HTML", "导出为独立 HTML 文件"), false) {
		canvas.AfterPaint(state.exportMarkdownHTML)
	}
	if !state.markdownPreviewOnly && button(markdownSyncBtnID, state.tr("Sync", "同步"), state.tr("Toggle scroll sync", "切换编辑与预览同步滚动"), state.markdownSyncEnabled()) {
		state.markdownSync.syncDisabled = !state.markdownSync.syncDisabled
		state.invalidator.Invalidate()
	}
	return right
}
