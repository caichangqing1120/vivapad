package main

import (
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"vivapad/internal/document"
	"vivapad/internal/markdown"
	"vivapad/internal/syntax"
)

const (
	markdownPreviewCommand     = "Markdown Preview"
	markdownPreviewOnlyCommand = "Markdown Preview Only"
)

var (
	markdownLinkScope     = tree.Sub(page, tree.Name("markdown-preview-links"))
	markdownCodeCopyScope = tree.Sub(page, tree.Name("markdown-code-copy"))
	markdownSplitterID    = tree.ID(page, "markdown-preview-splitter")
	markdownPreviewOnlyID = tree.ID(page, "markdown-preview-only")
	markdownPreviewBarID  = tree.ID(page, "markdown-preview-scrollbar")
)

type markdownSplitState struct {
	bounds     gfx.Rect
	ratio      float32
	centerX    float32
	grabOffset float32
	dragging   bool
}

type markdownPreviewState struct {
	markdownPreviewOpen    bool
	markdownPreviewOnly    bool
	markdownMenuEnabled    bool
	markdownScrollY        float32
	markdownMaxScroll      float32
	markdownBody           gfx.Rect
	markdownBarGrabY       float32
	markdownSplit          markdownSplitState
	markdownSync           markdownPreviewSyncState
	markdownHeadingAnchors map[string]float32
	markdownPendingAnchor  string
	markdownAnchorDoc      *document.Document
	markdownSelection      markdownPreviewSelection
}

func (state *model) canShowMarkdownPreview(doc *document.Document) bool {
	if state.splitEnabled || state.distractionFree || state.comparison != nil || doc == nil || doc.Lightweight() || doc.LargeFile() != nil {
		return false
	}
	lang := state.languageFor(doc)
	return lang == ".md" || lang == ".markdown"
}

func (state *model) shouldShowMarkdownPreview(doc *document.Document) bool {
	return state.markdownPreviewOpen && state.canShowMarkdownPreview(doc)
}

func (state *model) markdownPreviewOnlyActive() bool {
	return state.markdownPreviewOnly && state.shouldShowMarkdownPreview(state.space.Current())
}

func (state *model) markdownSplitter(canvas *gfx.Canvas) components.Resizable {
	split := &state.markdownSplit
	return components.BeginResizable(canvas, state.uiTheme(), gfx.ID{}, split.bounds, split.ratio).
		LimitsPx(220, 120).HandleSize(8).Step(16)
}

func (state *model) paintMarkdownSplit(canvas *gfx.Canvas, bounds gfx.Rect, doc *document.Document) {
	state.markdownSplit.bounds = bounds
	layout := state.markdownSplitter(canvas).Paint(state.tr("Resize Markdown preview", "调整 Markdown 预览宽度"))
	// Keep the preview divider's accessibility semantics aligned with the editor splitter.
	canvas.HitWithOptions(markdownSplitterID, layout.Hit, state.tr("Resize Markdown preview", "调整 Markdown 预览宽度"), gfx.HitOptions{
		Role: gfx.RoleSlider, Cursor: gfx.PointerCursorResizeHorizontal,
	})
	state.markdownSplit.centerX = layout.Hit.X + layout.Hit.Width/2
	// Keep the whole drag target clear of the editor scrollbar and preview hits.
	padding := (layout.Hit.Width - layout.Handle.Width) / 2
	state.paintPane(canvas, layout.First.Inset(gfx.Insets{Right: padding}), 0, doc)
	state.syncPreviewFromEditor(state.codeEditorForPane(0), doc)
	state.paintMarkdownPreview(canvas, layout.Second.Inset(gfx.Insets{Left: padding}), doc)
}

func (state *model) markdownSplitPointer(event gfx.PointerEvent) gfx.EventResult {
	split := &state.markdownSplit
	switch event.Kind {
	case gfx.PointerDown:
		split.dragging = event.Button == gfx.PointerButtonPrimary
		split.grabOffset = event.X - split.centerX
	case gfx.PointerMove, gfx.PointerUp:
		if split.dragging && event.Captured {
			split.ratio = state.markdownSplitter(nil).FractionAt(event.X - split.grabOffset)
			if event.Kind == gfx.PointerUp {
				split.dragging = false
				state.persistMarkdownPreview()
			} else {
				split.dragging = true
			}
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	return gfx.EventResult{Handled: true}
}

func (state *model) markdownScrollArea(canvas *gfx.Canvas) components.ScrollArea {
	body := state.markdownBody
	content := gfx.Size{Width: body.Width, Height: body.Height + state.markdownMaxScroll}
	theme := state.uiTheme()
	theme.Border = state.palette().muted
	return components.BeginScrollArea(canvas, theme, body, content).Offset(0, state.markdownScrollY)
}

func (state *model) scrollMarkdownPreviewTo(y float32) gfx.EventResult {
	state.markdownScrollY = min(max(0, y), state.markdownMaxScroll)
	if !state.markdownSelection.dragging {
		state.clearMarkdownPreviewSelection()
	}
	if !state.markdownPreviewOnly {
		state.syncEditorFromPreview(state.codeEditorForPane(0), state.space.Current())
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (state *model) markdownScrollbarPointer(event gfx.PointerEvent) gfx.EventResult {
	geometry := state.markdownScrollArea(nil).Geometry()
	if event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonPrimary {
		thumb := geometry.VerticalThumb
		state.markdownBarGrabY = event.Y - thumb.Y
		if state.markdownBarGrabY >= 0 && state.markdownBarGrabY <= thumb.Height {
			return gfx.EventResult{Handled: true}
		}
		state.markdownBarGrabY = thumb.Height / 2
	} else if event.Kind != gfx.PointerMove || !event.Captured {
		return gfx.EventResult{}
	}
	return state.scrollMarkdownPreviewTo(geometry.VerticalOffsetForThumb(event.Y - state.markdownBarGrabY))
}

type mdStyledFragment struct {
	kind  markdown.SpanKind
	text  string
	url   string
	width float32
}

type mdWrappedLine struct {
	frags []mdStyledFragment
}

func (state *model) cachedMarkdownBlocks(doc *document.Document) []markdown.Block {
	if doc == nil || doc.Editor == nil {
		return nil
	}
	rev := doc.Editor.TrackEdits()
	s := state.ensureDocSession(doc)
	if s.hasMarkdownAST && s.markdownAST.revision == rev {
		return s.markdownAST.blocks
	}
	blocks := markdown.Parse(state.cachedDocText(doc))
	s.markdownAST = markdownASTCache{revision: rev, blocks: blocks}
	s.hasMarkdownAST = true
	return blocks
}

func markdownHeadingSlug(text string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(text)) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_':
			b.WriteRune(r)
			lastDash = false
		case unicode.IsSpace(r) || r == '-':
			if b.Len() > 0 && !lastDash {
				b.WriteByte('-')
				lastDash = true
			}
		default:
			// GitHub-style heading anchors drop punctuation.
		}
	}
	return strings.Trim(b.String(), "-")
}

func markdownFragmentSlug(fragment string) string {
	if v, err := url.PathUnescape(fragment); err == nil {
		fragment = v
	}
	return markdownHeadingSlug(fragment)
}

func (state *model) handleMarkdownLinkClick(doc *document.Document, rawURL string) {
	trimmed := strings.TrimSpace(rawURL)
	if strings.HasPrefix(trimmed, "#") {
		slug := markdownFragmentSlug(trimmed[1:])
		if y, ok := state.markdownHeadingAnchors[slug]; ok {
			state.markdownScrollY = min(max(0, y), state.markdownMaxScroll)
			state.notice = state.tr("Jumped to heading: ", "已跳转到标题：") + strings.TrimPrefix(trimmed, "#")
			state.invalidator.Invalidate()
			return
		}
		// Forward links may point at headings painted later in the same frame.
		state.markdownPendingAnchor = slug
		state.markdownAnchorDoc = doc
		state.invalidator.Invalidate()
		return
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		openFn := state.openURLFn
		if openFn == nil {
			openFn = app.OpenURL
		}
		if err := openFn(trimmed); err != nil {
			_ = app.SetClipboardText(trimmed)
			state.notice = state.tr("Copied link URL: ", "无法打开浏览器，已复制链接：") + trimmed
		} else {
			state.notice = state.tr("Opened link in browser: ", "已在默认浏览器打开：") + trimmed
		}
		return
	}
	if doc != nil && doc.Path != "" && !strings.Contains(lower, "://") && !strings.HasPrefix(lower, "mailto:") {
		pathPart, fragment, hasFragment := strings.Cut(trimmed, "#")
		if decoded, err := url.PathUnescape(pathPart); err == nil {
			pathPart = decoded
		}
		if pathPart == "" && hasFragment {
			state.handleMarkdownLinkClick(doc, "#"+fragment)
			return
		}
		resolved := filepath.Clean(filepath.Join(filepath.Dir(doc.Path), filepath.FromSlash(pathPart)))
		if info, err := os.Stat(resolved); err == nil && info.Mode().IsRegular() {
			if state.openDocumentPaths([]string{resolved}) {
				linked := state.space.Current()
				if hasFragment && fragment != "" && state.shouldShowMarkdownPreview(linked) {
					// The old document may still be painting this click. Resolve only
					// against the next layout of the document we just opened.
					state.markdownPendingAnchor = markdownFragmentSlug(fragment)
					state.markdownAnchorDoc = linked
					state.invalidator.Invalidate()
				}
				state.notice = state.tr("Opened linked file: ", "已打开链接文件：") + pathPart
			}
			return
		}
		state.notice = state.tr("Linked file not found: ", "未找到链接文件：") + pathPart
		return
	}
	_ = app.SetClipboardText(trimmed)
	state.notice = state.tr("Copied link URL: ", "已复制链接地址：") + trimmed
}

func (state *model) paintMarkdownPreview(canvas *gfx.Canvas, bounds gfx.Rect, doc *document.Document) {
	palette := state.palette()
	surface := state.settingsColors()
	header := gfx.Rect{X: bounds.X, Y: bounds.Y, Width: bounds.Width, Height: 26}
	canvas.Fill(header, palette.tabs)
	canvas.Fill(gfx.Rect{X: header.X, Y: header.Y + header.Height - 1, Width: header.Width, Height: 1}, palette.border)

	titleRight := state.paintMarkdownHeaderControls(canvas, header)
	if titleW := titleRight - (header.X + 10); titleW >= 24 {
		title := canvas.FitLine(state.tr("Markdown Preview", "Markdown 实时预览"), 11, gfx.WeightRegular, titleW)
		smallLabel(canvas, title, gfx.Rect{X: header.X + 10, Y: header.Y, Width: titleW, Height: header.Height}, palette.text, 11)
	}

	body := gfx.Rect{X: bounds.X, Y: bounds.Y + header.Height, Width: bounds.Width, Height: max(0, bounds.Height-header.Height)}
	state.beginMarkdownPreviewSelection(doc, doc.Editor.TrackEdits(), body.Width)
	// One source line can wrap across many screens. Keep the position within
	// its block before the new width replaces the preview's layout anchors.
	reflow := body.Width != state.markdownBody.Width && state.markdownScrollY > 0
	atEnd := reflow && state.markdownScrollY == state.markdownMaxScroll
	blockIndex := -1
	var blockFraction float32
	if reflow && !atEnd {
		for i, anchor := range state.markdownSync.anchors {
			if state.markdownScrollY < anchor.bottomY {
				blockIndex = i
				blockFraction = (state.markdownScrollY - anchor.topY) / max(1, anchor.bottomY-anchor.topY)
				break
			}
		}
	}
	state.markdownBody = body
	canvas.Fill(body, palette.editorBackground)
	canvas.HitWithOptions(markdownPreviewID, body, state.tr("Markdown preview", "Markdown 预览"), gfx.HitOptions{Role: gfx.RoleGroup})

	state.resetMarkdownSyncAnchors()
	if state.markdownHeadingAnchors == nil {
		state.markdownHeadingAnchors = make(map[string]float32)
	} else {
		for key := range state.markdownHeadingAnchors {
			delete(state.markdownHeadingAnchors, key)
		}
	}
	headingSlugCounts := make(map[string]int)
	blocks := state.cachedMarkdownBlocks(doc)
	if len(blocks) == 0 {
		smallLabel(canvas, state.tr("Empty Markdown document", "Markdown 文档为空"), body.Inset(gfx.All(16)), palette.muted, 12)
		state.markdownScrollY, state.markdownMaxScroll = 0, 0
		return
	}

	const padX = float32(20)
	const padY = float32(16)
	contentW := max(80, body.Width-2*padX)
	curY := padY - state.markdownScrollY
	monoFace := state.editorMonoFace()
	monoCellW, _ := canvas.MonoCellSize(12, monoFace)
	if monoCellW <= 0 {
		monoCellW = 7.2
	}
	linkSeq := 0
	codeSeq := 0

	canvas.Clip(body)
	defer canvas.Unclip()

	paintRichLines := func(spans []markdown.InlineSpan, fallback string, baseSize, baseWeight, lineH, startX, availW float32, baseColor gfx.Color) {
		if len(spans) == 0 && fallback != "" {
			spans = []markdown.InlineSpan{{Kind: markdown.SpanPlain, Text: fallback}}
		}
		lines := wrapRichMarkdownSpans(canvas, spans, baseSize, baseWeight, monoCellW, availW)
		for _, ln := range lines {
			lineText := ""
			lineWidth := float32(0)
			for _, fragment := range ln.frags {
				lineText += fragment.text
				lineWidth += fragment.width
			}
			lineStart, lineEnd := state.appendMarkdownPreviewSelectionLine(lineText, startX, body.Y+curY, min(availW, lineWidth), lineH)
			if middle := curY + lineH/2; middle >= 0 && middle <= body.Height {
				state.paintMarkdownSelection(canvas, lineStart, lineEnd, startX, body.Y+curY, min(availW, lineWidth), lineH)
				x := startX
				for _, f := range ln.frags {
					if f.text == "" {
						continue
					}
					w := min(f.width, max(8, startX+availW-x))
					rect := gfx.Rect{X: x, Y: body.Y + curY, Width: w, Height: lineH}
					switch f.kind {
					case markdown.SpanCode:
						pill := gfx.Rect{X: x + 1, Y: body.Y + curY + (lineH-18)/2, Width: max(10, w-2), Height: 18}
						canvas.RoundedBorder(pill, 4, 1, surface.border, surface.sidebar)
						codeTxt := canvas.FitLine(f.text, baseSize-1, gfx.WeightRegular, max(4, pill.Width-8))
						canvas.Label(codeTxt, gfx.Rect{X: pill.X + 4, Y: rect.Y, Width: max(4, pill.Width-8), Height: lineH}, gfx.TextStyle{
							Size: baseSize - 1, Color: palette.accent, Mono: true, MonoFace: monoFace,
						})
					case markdown.SpanBold:
						canvas.Label(f.text, rect, gfx.TextStyle{Size: baseSize, Weight: gfx.WeightSemibold, Color: palette.editorForeground})
					case markdown.SpanItalic:
						canvas.Label(f.text, rect, gfx.TextStyle{Size: baseSize, Weight: baseWeight, Color: palette.pin})
					case markdown.SpanStrike:
						canvas.Label(f.text, rect, gfx.TextStyle{Size: baseSize, Weight: baseWeight, Color: palette.muted})
						midY := rect.Y + lineH*0.53
						canvas.Fill(gfx.Rect{X: rect.X, Y: midY, Width: rect.Width, Height: 1}, palette.muted)
					case markdown.SpanLink:
						linkID := markdownLinkScope.At(linkSeq)
						linkSeq++
						ink := palette.accent
						if canvas.Hovered() == linkID {
							ink = palette.pin
						}
						canvas.Label(f.text, rect, gfx.TextStyle{Size: baseSize, Weight: gfx.WeightMedium, Color: ink})
						canvas.Fill(gfx.Rect{X: rect.X, Y: rect.Y + lineH - 3, Width: rect.Width, Height: 1}, ink)
						if rect.Y >= body.Y+2 && rect.Y+rect.Height <= body.Y+body.Height-2 && rect.Width >= 6 {
							canvas.HitWithOptions(linkID, rect, f.text, gfx.HitOptions{Role: gfx.RoleButton, Hint: f.url, SkipFocus: true})
							if canvas.Clicked(linkID) && f.url != "" {
								state.handleMarkdownLinkClick(doc, f.url)
								state.showToast(state.notice)
							}
						}
					default:
						canvas.Label(f.text, rect, gfx.TextStyle{Size: baseSize, Weight: baseWeight, Color: baseColor})
					}
					x += f.width
				}
			}
			curY += lineH
		}
	}

	totalH := padY
	for _, b := range blocks {
		blockTop := totalH - padY
		startCurY := curY
		switch b.Kind {
		case markdown.HeadingBlock:
			slug := markdownHeadingSlug(b.Text)
			if slug != "" {
				count := headingSlugCounts[slug]
				headingSlugCounts[slug] = count + 1
				if count > 0 {
					slug = slug + "-" + strconv.Itoa(count)
				}
				state.markdownHeadingAnchors[slug] = blockTop
			}
			sz := float32(22 - min(b.Level-1, 5)*2)
			lineH := sz * 1.45
			paintRichLines(b.Spans, b.Text, sz, gfx.WeightSemibold, lineH, body.X+padX, contentW, palette.text)
			if b.Level <= 2 {
				if curY >= 0 && curY <= body.Height {
					canvas.Fill(gfx.Rect{X: body.X + padX, Y: body.Y + curY + 2, Width: contentW, Height: 1}, palette.border)
				}
				curY += 8
			}
			curY += 6
		case markdown.CodeBlock:
			codeLines := strings.Split(b.Text, "\n")
			lineH := float32(19)
			headH := float32(22)
			boxH := headH + float32(len(codeLines))*lineH + 14
			copyBtnID := markdownCodeCopyScope.At(codeSeq)
			codeSeq++
			if curY+boxH >= 0 && curY <= body.Height {
				box := gfx.Rect{X: body.X + padX, Y: body.Y + curY, Width: contentW, Height: boxH}
				canvas.RoundedBorder(box, 8, 1, palette.border, palette.dock)
				hdr := gfx.Rect{X: box.X + 1, Y: box.Y + 1, Width: box.Width - 2, Height: headH}
				canvas.Fill(gfx.Rect{X: hdr.X, Y: hdr.Y + hdr.Height - 1, Width: hdr.Width, Height: 1}, palette.border)
				langLabel := strings.ToUpper(strings.TrimSpace(b.Language))
				if langLabel == "" {
					langLabel = "CODE"
				}
				copyLbl := state.tr("Copy", "复制")
				copyW := max(float32(38), canvas.TextWidth(copyLbl, 10)+12)
				copyRect := gfx.Rect{X: hdr.X + hdr.Width - copyW - 6, Y: hdr.Y + 2, Width: copyW, Height: headH - 4}
				smallLabel(canvas, langLabel, gfx.Rect{X: hdr.X + 10, Y: hdr.Y, Width: max(20, copyRect.X-hdr.X-16), Height: hdr.Height}, palette.muted, 10)
				if copyRect.Y >= body.Y+2 && copyRect.Y+copyRect.Height <= body.Y+body.Height-2 {
					cbg := surface.card
					if canvas.Hovered() == copyBtnID {
						cbg = palette.hover
					}
					canvas.RoundedBorder(copyRect, 4, 1, palette.border, cbg)
					canvas.LabelCenter(copyLbl, copyRect, gfx.TextStyle{Size: 10, Color: palette.text})
					if hitButton(canvas, copyBtnID, copyRect, state.tr("Copy code block", "复制代码块")) {
						_ = app.SetClipboardText(b.Text)
						state.recordClipboardHistory(b.Text)
						msg := state.tr("Copied code block", "已复制代码块内容")
						state.notice = msg
						state.showToast(msg)
					}
				}
				fenceMode := syntax.NormalizeFenceLanguage(b.Language)
				y := box.Y + headH + 7
				for _, cl := range codeLines {
					lineRect := gfx.Rect{X: box.X + 10, Y: y, Width: max(16, contentW-20), Height: lineH}
					lineStart, lineEnd := state.appendMarkdownPreviewSelectionLine(cl, lineRect.X, lineRect.Y, lineRect.Width, lineRect.Height)
					if y+lineH < body.Y+4 || y+6 > body.Y+body.Height {
						y += lineH
						continue
					}
					state.paintMarkdownSelection(canvas, lineStart, lineEnd, lineRect.X, lineRect.Y, lineRect.Width, lineRect.Height)
					if fenceMode != "" && len(cl) <= 512 {
						runs := state.syntax.Highlight(fenceMode, cl, nil)
						if len(runs) > 0 {
							paintHighlightedPreviewCodeLine(canvas, cl, runs, lineRect, monoFace, monoCellW, palette.text)
							y += lineH
							continue
						}
					}
					canvas.Label(canvas.FitLine(cl, 12, gfx.WeightRegular, lineRect.Width), lineRect, gfx.TextStyle{
						Size: 12, Color: palette.text, Mono: true, MonoFace: monoFace,
					})
					y += lineH
				}
			}
			curY += boxH + 10
		case markdown.QuoteBlock:
			lineH := float32(21)
			quoteSpans := b.Spans
			if len(quoteSpans) == 0 {
				quoteSpans = []markdown.InlineSpan{{Kind: markdown.SpanPlain, Text: b.Text}}
			}
			wrapped := wrapRichMarkdownSpans(canvas, quoteSpans, 12.5, gfx.WeightRegular, monoCellW, max(40, contentW-18))
			boxH := float32(len(wrapped))*lineH + 8
			if curY+boxH >= 0 && curY <= body.Height {
				quoteBg := surface.sidebar
				quoteBg.Alpha = 0.55
				canvas.Rounded(gfx.Rect{X: body.X + padX, Y: body.Y + curY, Width: contentW, Height: boxH}, 6, quoteBg)
				canvas.Rounded(gfx.Rect{X: body.X + padX, Y: body.Y + curY, Width: 3.5, Height: boxH}, 1.75, palette.accent)
			}
			curY += 4
			paintRichLines(quoteSpans, b.Text, 12.5, gfx.WeightRegular, lineH, body.X+padX+14, max(40, contentW-18), palette.muted)
			curY += 12
		case markdown.ListItemBlock:
			lineH := float32(22)
			indentX := float32(22)
			if b.TaskState > 0 {
				indentX = 24
				if curY+lineH >= 0 && curY <= body.Height {
					cb := gfx.Rect{X: body.X + padX + 2, Y: body.Y + curY + 4, Width: 14, Height: 14}
					state.paintModernCheckbox(canvas, palette, cb, b.TaskState == 2)
				}
			} else if curY+lineH >= 4 && curY+6 <= body.Height {
				canvas.Label(b.Language, gfx.Rect{X: body.X + padX + 2, Y: body.Y + curY, Width: 20, Height: lineH}, gfx.TextStyle{
					Size: 13, Weight: gfx.WeightSemibold, Color: palette.accent,
				})
			}
			itemColor := palette.text
			if b.TaskState == 2 {
				itemColor = palette.muted
			}
			paintRichLines(b.Spans, b.Text, 13, gfx.WeightRegular, lineH, body.X+padX+indentX, max(40, contentW-indentX), itemColor)
			curY += 3
		case markdown.RuleBlock:
			if curY+8 >= 0 && curY <= body.Height {
				canvas.Fill(gfx.Rect{X: body.X + padX, Y: body.Y + curY + 5, Width: contentW, Height: 1}, palette.border)
			}
			curY += 14
		case markdown.TableBlock:
			rowH := float32(26)
			boxH := float32(len(b.Rows)) * rowH
			if len(b.Rows) > 0 && curY+boxH >= 0 && curY <= body.Height {
				cols := max(1, len(b.Rows[0]))
				colW := contentW / float32(cols)
				tableOuter := gfx.Rect{X: body.X + padX, Y: body.Y + curY, Width: contentW, Height: boxH}
				canvas.RoundedBorder(tableOuter, 6, 1, palette.border, palette.editorBackground)
				for rIdx, row := range b.Rows {
					ry := body.Y + curY + float32(rIdx)*rowH
					rowText := strings.Join(row, "\t")
					rowStart, rowEnd := state.appendMarkdownPreviewSelectionLine(rowText, body.X+padX, ry, contentW, rowH)
					w := gfx.WeightRegular
					if rIdx == 0 {
						canvas.Fill(gfx.Rect{X: body.X + padX + 1, Y: ry + 1, Width: contentW - 2, Height: rowH - 1}, palette.tabs)
						w = gfx.WeightSemibold
					} else if rIdx%2 == 1 {
						alt := surface.sidebar
						alt.Alpha = 0.35
						canvas.Fill(gfx.Rect{X: body.X + padX + 1, Y: ry, Width: contentW - 2, Height: rowH}, alt)
					}
					if rIdx > 0 {
						canvas.Fill(gfx.Rect{X: body.X + padX, Y: ry, Width: contentW, Height: 1}, palette.border)
					}
					state.paintMarkdownSelection(canvas, rowStart, rowEnd, body.X+padX, ry, contentW, rowH)
					for cIdx := 0; cIdx < cols && cIdx < len(row); cIdx++ {
						if cIdx > 0 {
							canvas.Fill(gfx.Rect{X: body.X + padX + float32(cIdx)*colW, Y: ry, Width: 1, Height: rowH}, palette.border)
						}
						if ry+rowH >= body.Y+4 && ry+6 <= body.Y+body.Height {
							cellRect := gfx.Rect{X: body.X + padX + float32(cIdx)*colW + 8, Y: ry, Width: max(12, colW-14), Height: rowH}
							canvas.Label(canvas.FitLine(row[cIdx], 12, w, cellRect.Width), cellRect, gfx.TextStyle{Size: 12, Weight: w, Color: palette.text})
						}
					}
				}
			}
			curY += boxH + 10
		default:
			lineH := float32(22)
			paintRichLines(b.Spans, b.Text, 13, gfx.WeightRegular, lineH, body.X+padX, contentW, palette.text)
			curY += 8
		}
		totalH += curY - startCurY
		state.appendMarkdownSyncAnchor(b, blockTop, totalH-padY)
	}
	totalH += padY
	state.markdownMaxScroll = max(0, totalH-body.Height)
	anchorJumped := false
	if pending := state.markdownPendingAnchor; pending != "" && state.markdownAnchorDoc == doc {
		state.markdownPendingAnchor = ""
		state.markdownAnchorDoc = nil
		if y, ok := state.markdownHeadingAnchors[pending]; ok {
			state.markdownScrollY = min(max(0, y), state.markdownMaxScroll)
			state.notice = state.tr("Jumped to heading: ", "已跳转到标题：") + pending
			anchorJumped = true
		} else {
			state.notice = state.tr("Heading not found: ", "未找到标题：") + pending
		}
		state.showToast(state.notice)
		state.invalidator.Invalidate()
	}
	nextY := min(state.markdownScrollY, state.markdownMaxScroll)
	if anchorJumped {
		// Keep the resolved anchor target for this frame.
	} else if atEnd {
		nextY = state.markdownMaxScroll
	} else if blockIndex >= 0 && blockIndex < len(state.markdownSync.anchors) {
		anchor := state.markdownSync.anchors[blockIndex]
		nextY = min(state.markdownMaxScroll, anchor.topY+blockFraction*(anchor.bottomY-anchor.topY))
	}
	if state.markdownScrollY != nextY {
		state.markdownScrollY = nextY
		state.invalidator.Invalidate()
	}
	area := state.markdownScrollArea(canvas).VerticalScrollbar(markdownPreviewBarID, state.tr("Markdown preview scrollbar", "Markdown 预览滚动条"), "")
	area.EndContent()
}

func paintHighlightedPreviewCodeLine(canvas *gfx.Canvas, line string, runs []components.CodeEditorRun, bounds gfx.Rect, monoFace gfx.MonoFace, cellW float32, defaultInk gfx.Color) {
	maxCols := max(4, int(bounds.Width/max(4, cellW)))
	cursor := 0
	x := bounds.X
	colCount := 0
	emitSeg := func(seg string, ink gfx.Color) bool {
		if seg == "" {
			return true
		}
		runes := utf8.RuneCountInString(seg)
		if colCount+runes > maxCols {
			keep := max(0, maxCols-colCount)
			seg = truncateRunes(seg, keep)
			runes = keep
		}
		if seg != "" {
			segW := float32(visualMonoColumns(seg)) * cellW
			canvas.Label(seg, gfx.Rect{X: x, Y: bounds.Y, Width: max(8, bounds.X+bounds.Width-x), Height: bounds.Height}, gfx.TextStyle{
				Size: 12, Color: ink, Mono: true, MonoFace: monoFace,
			})
			x += segW
			colCount += runes
		}
		return colCount < maxCols
	}
	for _, r := range runs {
		s := max(cursor, r.Start)
		e := min(len(line), r.End)
		if s > cursor {
			if !emitSeg(line[cursor:s], defaultInk) {
				return
			}
		}
		if e > s {
			if !emitSeg(line[s:e], r.Color) {
				return
			}
			cursor = e
		}
	}
	if cursor < len(line) {
		emitSeg(line[cursor:], defaultInk)
	}
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	n := 0
	for idx := range s {
		if n == maxRunes {
			return s[:idx]
		}
		n++
	}
	return s
}

func visualMonoColumns(s string) int {
	cols := 0
	for _, r := range s {
		if r == '\t' {
			cols += 4
		} else if isWidePreviewRune(r) {
			cols += 2
		} else {
			cols++
		}
	}
	return cols
}

func isWidePreviewRune(r rune) bool {
	return unicode.Is(unicode.Han, r) ||
		unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) ||
		unicode.Is(unicode.Hangul, r) ||
		(r >= 0x3000 && r <= 0x303F) ||
		(r >= 0xFF00 && r <= 0xFFEF)
}

func wrapRichMarkdownSpans(canvas *gfx.Canvas, spans []markdown.InlineSpan, baseSize, baseWeight, monoCellW, maxW float32) []mdWrappedLine {
	if len(spans) == 0 || maxW < 24 {
		return []mdWrappedLine{{}}
	}
	measure := func(kind markdown.SpanKind, txt string) float32 {
		switch kind {
		case markdown.SpanCode:
			return float32(visualMonoColumns(txt))*monoCellW + 10
		case markdown.SpanBold:
			return canvas.TextWidthWeight(txt, baseSize, gfx.WeightSemibold)
		case markdown.SpanLink:
			return canvas.TextWidthWeight(txt, baseSize, gfx.WeightMedium)
		default:
			return canvas.TextWidthWeight(txt, baseSize, baseWeight)
		}
	}

	var lines []mdWrappedLine
	var cur mdWrappedLine
	curW := float32(0)

	pushToken := func(kind markdown.SpanKind, tok, url string) {
		if tok == "" {
			return
		}
		if curW == 0 && tok == " " && kind == markdown.SpanPlain {
			return
		}
		w := measure(kind, tok)
		if curW > 0 && curW+w > maxW {
			lines = append(lines, cur)
			cur = mdWrappedLine{}
			curW = 0
			if tok == " " && kind == markdown.SpanPlain {
				return
			}
		}
		// Merge adjacent plain/bold/italic/strike fragments on the same line (except code pills & links).
		if kind != markdown.SpanCode && kind != markdown.SpanLink && len(cur.frags) > 0 {
			last := &cur.frags[len(cur.frags)-1]
			if last.kind == kind && last.url == url {
				combined := last.text + tok
				cw := measure(kind, combined)
				curW = curW - last.width + cw
				last.text = combined
				last.width = cw
				return
			}
		}
		cur.frags = append(cur.frags, mdStyledFragment{kind: kind, text: tok, url: url, width: w})
		curW += w
	}

	for _, sp := range spans {
		if sp.Kind == markdown.SpanCode || sp.Kind == markdown.SpanLink {
			pushToken(sp.Kind, sp.Text, sp.URL)
			continue
		}
		for _, tok := range splitCJKAndWordUnits(sp.Text) {
			pushToken(sp.Kind, tok, sp.URL)
		}
	}
	if len(cur.frags) > 0 || len(lines) == 0 {
		lines = append(lines, cur)
	}
	return lines
}

// wrapCanvasLines wraps plain text with CJK rune-level and Latin word-level line breaking.
func wrapCanvasLines(canvas *gfx.Canvas, text string, size float32, weight float32, maxW float32) []string {
	if text == "" {
		return []string{""}
	}
	if canvas.TextWidthWeight(text, size, weight) <= maxW || maxW < 24 {
		return []string{text}
	}
	tokens := splitCJKAndWordUnits(text)
	var out []string
	var cur strings.Builder
	for _, tok := range tokens {
		if cur.Len() == 0 && tok == " " {
			continue
		}
		cand := cur.String() + tok
		if cur.Len() > 0 && canvas.TextWidthWeight(cand, size, weight) > maxW {
			out = append(out, strings.TrimRight(cur.String(), " "))
			cur.Reset()
			if tok == " " {
				continue
			}
		}
		cur.WriteString(tok)
	}
	if cur.Len() > 0 {
		out = append(out, strings.TrimRight(cur.String(), " "))
	}
	if len(out) == 0 {
		return []string{canvas.FitLine(text, size, weight, maxW)}
	}
	return out
}

func splitCJKAndWordUnits(s string) []string {
	var units []string
	var asciiWord strings.Builder
	flushWord := func() {
		if asciiWord.Len() > 0 {
			units = append(units, asciiWord.String())
			asciiWord.Reset()
		}
	}
	for _, r := range s {
		switch {
		case r == ' ' || r == '\t':
			flushWord()
			if len(units) == 0 || units[len(units)-1] != " " {
				units = append(units, " ")
			}
		case isWidePreviewRune(r):
			flushWord()
			units = append(units, string(r))
		default:
			asciiWord.WriteRune(r)
			if r == '-' || r == '/' {
				flushWord()
			}
		}
	}
	flushWord()
	return units
}
