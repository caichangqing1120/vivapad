package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/crashguard"
	"vivapad/internal/document"
)

type largeExtractJob struct {
	doc        *document.Document
	lang       string
	overlayVer uint64
	hasOverlay bool
	cancel     context.CancelFunc
	reply      chan largeExtractReply
}

type largeExtractReply struct {
	lines     []string
	truncated bool
	err       error
}

const (
	highlightTokenAutoCommand = "Highlight Selection (Multi-Color)"
	extractStyledLinesCommand = "Extract Highlighted Lines"
)

var (
	tokenMarkerPillScope     = tree.Sub(page, tree.Name("token-marker-pill"))
	tokenMarkerClearScope    = tree.Sub(page, tree.Name("token-marker-clear"))
	tokenMarkerExtractScope  = tree.Sub(page, tree.Name("token-marker-extract"))
	tokenMarkerClearAllScope = tree.Sub(page, tree.Name("token-marker-clear-all"))
)

type activeTokenStyle struct {
	style int
	label string
	count int
}

func shortenTokenPillLabel(label string) string {
	label = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ").Replace(label)
	if utf8.RuneCountInString(label) > 16 {
		var b strings.Builder
		n := 0
		for _, r := range label {
			if n >= 15 {
				break
			}
			b.WriteRune(r)
			n++
		}
		label = b.String() + "…"
	}
	return label
}

func (state *model) collectActiveTokenStyles(doc *document.Document, value string, provisional bool) []activeTokenStyle {
	if doc != nil && doc.LargeFile() != nil {
		tokens, ok := state.largeStyledTokens[doc]
		if !ok {
			return nil
		}
		var out []activeTokenStyle
		for style := range tokenStyleCount {
			tok := tokens[style]
			if tok == "" {
				continue
			}
			spans := findLargeViewportTokenSpans(value, tok)
			out = append(out, activeTokenStyle{
				style: style,
				label: shortenTokenPillLabel(tok),
				count: len(spans),
			})
		}
		return out
	}
	stored := state.styledMarks[doc]
	if stored == nil {
		return nil
	}
	var out []activeTokenStyle
	for style := range tokenStyleCount {
		var spans []text.Span
		if provisional {
			spans = stored.styles[style]
		} else {
			spans = state.styleSpans(doc, style)
		}
		if len(spans) == 0 {
			continue
		}
		label := stored.labels[style]
		if label == "" {
			first := spans[0]
			if first.Start >= 0 && first.End <= len(value) && first.Start < first.End {
				label = value[first.Start:first.End]
			} else {
				label = fmt.Sprintf("#%d", style+1)
			}
		}
		out = append(out, activeTokenStyle{style: style, label: shortenTokenPillLabel(label), count: len(spans)})
	}
	return out
}

func (state *model) cancelLargeExtract() {
	if job := state.largeExtract; job != nil {
		state.largeExtract = nil
		if job.cancel != nil {
			job.cancel()
		}
	}
}

func (state *model) consumeLargeExtract() {
	job := state.largeExtract
	if job == nil {
		return
	}
	select {
	case reply := <-job.reply:
		state.largeExtract = nil
		if job.cancel != nil {
			job.cancel()
		}
		if reply.err != nil {
			if !errors.Is(reply.err, context.Canceled) {
				state.notice = reply.err.Error()
			}
			state.invalidator.Invalidate()
			return
		}
		if state.documentIndex(job.doc) < 0 {
			state.invalidator.Invalidate()
			return
		}
		if job.hasOverlay && (job.doc.Overlay() == nil || job.doc.Overlay().Version() != job.overlayVer) {
			state.notice = staleSearchResultNotice
			state.invalidator.Invalidate()
			return
		}
		if len(reply.lines) == 0 {
			state.notice = state.tr("No highlighted tokens to extract", "当前没有可提取的高亮标记行")
			state.invalidator.Invalidate()
			return
		}
		target := state.space.NewDocument()
		target.Editor.Insert(strings.Join(reply.lines, "\n"))
		target.Editor.MoveTo(0, false)
		target.Editor.ClearHistory()
		if job.lang != "" {
			state.assignKnownSyntaxLanguage(target, job.lang)
		}
		state.showInActivePane(target)
		msg := fmt.Sprintf(state.tr("Extracted %d highlighted line(s)", "已提取 %d 行高亮内容"), len(reply.lines))
		if reply.truncated {
			msg += state.tr(" (capped)", "（已达上限）")
		}
		state.notice = msg
		state.showToast(msg)
		state.invalidator.Invalidate()
	default:
	}
}

func (state *model) extractLargeStyledLines(doc *document.Document) {
	if state.largeExtract != nil && state.largeExtract.doc == doc {
		state.cancelLargeExtract()
		state.notice = state.tr("Extraction canceled", "已取消高亮行提取")
		state.invalidator.Invalidate()
		return
	}
	tokensMap, ok := state.largeStyledTokens[doc]
	if !ok {
		state.notice = state.tr("No highlighted tokens to extract", "当前没有可提取的高亮标记行")
		return
	}
	var activeTokens []string
	for _, tok := range tokensMap {
		if tok != "" {
			activeTokens = append(activeTokens, tok)
		}
	}
	if len(activeTokens) == 0 {
		state.notice = state.tr("No highlighted tokens to extract", "当前没有可提取的高亮标记行")
		return
	}
	var (
		src        io.Reader
		hasOverlay bool
		overlayVer uint64
	)
	if ov := doc.Overlay(); ov != nil {
		hasOverlay = true
		overlayVer = ov.Version()
		src = io.NewSectionReader(ov, 0, ov.Len())
	} else if lf := doc.LargeFile(); lf != nil {
		src = io.NewSectionReader(lf, 0, doc.LargeContentLen())
	}
	if src == nil {
		return
	}
	state.cancelLargeExtract()
	ctx, cancel := context.WithCancel(context.Background())
	job := &largeExtractJob{
		doc:        doc,
		lang:       state.languageFor(doc),
		overlayVer: overlayVer,
		hasOverlay: hasOverlay,
		cancel:     cancel,
		reply:      make(chan largeExtractReply, 1),
	}
	state.largeExtract = job
	state.notice = state.tr("Extracting highlighted lines...", "正在后台提取高亮行…")
	wake := state.invalidator.Invalidate
	crashguard.Go(func() {
		const (
			maxExtractLines = 10000
			maxExtractBytes = 8 << 20
		)
		reader := bufio.NewReaderSize(src, 128<<10)
		var (
			extracted  []string
			totalBytes int
			truncated  bool
			scanned    int
		)
		for {
			if scanned&255 == 0 {
				if err := ctx.Err(); err != nil {
					job.reply <- largeExtractReply{err: err}
					wake()
					return
				}
			}
			scanned++
			chunk, err := reader.ReadBytes('\n')
			if len(chunk) > 0 {
				raw := strings.TrimSuffix(string(chunk), "\n")
				raw = strings.TrimSuffix(raw, "\r")
				matched := false
				for _, tok := range activeTokens {
					if len(findLargeViewportTokenSpans(raw, tok)) > 0 {
						matched = true
						break
					}
				}
				if matched {
					if len(extracted) >= maxExtractLines || totalBytes+len(raw)+1 > maxExtractBytes {
						truncated = true
						break
					}
					extracted = append(extracted, raw)
					totalBytes += len(raw) + 1
				}
			}
			if err != nil {
				if errors.Is(err, io.EOF) {
					break
				}
				job.reply <- largeExtractReply{err: err}
				wake()
				return
			}
		}
		job.reply <- largeExtractReply{lines: extracted, truncated: truncated}
		wake()
	})
	state.invalidator.Invalidate()
}

func (state *model) extractStyledLines(doc *document.Document) {
	if doc == nil {
		return
	}
	if doc.LargeFile() != nil {
		state.extractLargeStyledLines(doc)
		return
	}
	if doc.Editor == nil {
		return
	}
	var allSpans []text.Span
	for style := range tokenStyleCount {
		allSpans = append(allSpans, state.styleSpans(doc, style)...)
	}
	if state.markedDocument == doc && len(state.markedSpans) > 0 {
		allSpans = append(allSpans, state.markedSpans...)
	}
	if len(allSpans) == 0 {
		state.notice = state.tr("No highlighted tokens to extract", "当前没有可提取的高亮标记行")
		return
	}
	slices.SortFunc(allSpans, func(a, b text.Span) int {
		if a.Start != b.Start {
			return a.Start - b.Start
		}
		return a.End - b.End
	})

	value := doc.Editor.String()
	lines := strings.Split(value, "\n")
	lineStart := 0
	spanIdx := 0
	var extracted []string
	for _, line := range lines {
		lineEnd := lineStart + len(line)
		for spanIdx < len(allSpans) && allSpans[spanIdx].End <= lineStart && allSpans[spanIdx].Start < lineStart {
			spanIdx++
		}
		matched := false
		for k := spanIdx; k < len(allSpans); k++ {
			sp := allSpans[k]
			if sp.Start > lineEnd {
				break
			}
			if sp.End > lineStart && sp.Start <= lineEnd {
				matched = true
				break
			}
		}
		if matched {
			extracted = append(extracted, strings.TrimSuffix(line, "\r"))
		}
		lineStart = lineEnd + 1
	}
	if len(extracted) == 0 {
		state.notice = state.tr("No highlighted tokens to extract", "当前没有可提取的高亮标记行")
		return
	}
	target := state.space.NewDocument()
	target.Editor.Insert(strings.Join(extracted, "\n"))
	target.Editor.MoveTo(0, false)
	if lang := state.languageFor(doc); lang != "" {
		state.assignKnownSyntaxLanguage(target, lang)
	}
	state.showInActivePane(target)
	msg := fmt.Sprintf(state.tr("Extracted %d highlighted line(s)", "已提取 %d 行高亮内容"), len(extracted))
	state.notice = msg
	state.showToast(msg)
}

func (state *model) paintTokenMarkerBar(canvas *gfx.Canvas, bounds gfx.Rect, pane int, doc *document.Document, value string, provisional bool) gfx.Rect {
	state.consumeLargeExtract()
	if bounds.Height < 140 || bounds.Width < 240 {
		return bounds
	}
	active := state.collectActiveTokenStyles(doc, value, provisional)
	if len(active) == 0 {
		return bounds
	}
	palette := state.palette()
	surface := state.settingsColors()
	const barH = float32(28)
	bar := gfx.Rect{X: bounds.X, Y: bounds.Y, Width: bounds.Width, Height: barH}
	canvas.Fill(bar, palette.tabs)
	canvas.Fill(gfx.Rect{X: bar.X, Y: bar.Y + barH - 1, Width: bar.Width, Height: 1}, palette.chromeLine)

	hovered := canvas.Hovered()
	clearAllID := tokenMarkerClearAllScope.At(pane)
	extractID := tokenMarkerExtractScope.At(pane)

	clearLabel := state.tr("Clear", "清空")
	clearW := max(42, canvas.TextWidth(clearLabel, 10.5)+14)
	clearRect := gfx.Rect{X: bar.X + bar.Width - clearW - 8, Y: bar.Y + 4, Width: clearW, Height: 20}
	clearBg := surface.btnBg
	if hovered == clearAllID {
		clearBg = surface.btnHoverBg
	}
	canvas.RoundedBorder(clearRect, 5, 1, surface.btnBorder, clearBg)
	canvas.LabelCenter(clearLabel, clearRect, gfx.TextStyle{Size: 10.5, Color: palette.muted})
	canvas.HitWithOptions(clearAllID, clearRect, state.tr("Clear All Token Styles", "清除全部多色标记"), gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand, SkipFocus: true})
	clickedClearAll := canvas.Clicked(clearAllID)

	extractLabel := state.tr("Extract Lines", "提取高亮行")
	if state.largeExtract != nil && state.largeExtract.doc == doc {
		extractLabel = state.tr("Cancel Extract", "取消提取")
	}
	extractW := max(72, canvas.TextWidthWeight(extractLabel, 10.5, gfx.WeightMedium)+16)
	extractRect := gfx.Rect{X: clearRect.X - extractW - 6, Y: bar.Y + 4, Width: extractW, Height: 20}
	clickedExtract := false
	rightLimit := clearRect.X - 6
	if extractRect.X > bar.X+90 {
		extBg, extBorder := surface.accentSoft, surface.accentBorder
		if hovered == extractID {
			extBg = surface.navHover
		}
		canvas.RoundedBorder(extractRect, 5, 1, extBorder, extBg)
		canvas.LabelCenter(extractLabel, extractRect, gfx.TextStyle{Size: 10.5, Weight: gfx.WeightMedium, Color: surface.accent})
		canvas.HitWithOptions(extractID, extractRect, extractLabel, gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand, SkipFocus: true})
		clickedExtract = canvas.Clicked(extractID)
		rightLimit = extractRect.X - 8
	}

	x := bar.X + 8
	clickedJump := -1
	clickedClearStyle := -1
	for _, item := range active {
		slot := pane*tokenStyleCount + item.style
		jumpID := tokenMarkerPillScope.At(slot)
		delID := tokenMarkerClearScope.At(slot)
		textLabel := fmt.Sprintf("%s (%d)", item.label, item.count)
		if doc != nil && doc.LargeFile() != nil {
			textLabel = fmt.Sprintf(state.tr("%s (view %d)", "%s (视口 %d)"), item.label, item.count)
		}
		textW := canvas.TextWidthWeight(textLabel, 10.5, gfx.WeightMedium)
		pillW := min(180, max(58, 18+textW+8+18))
		if x+pillW > rightLimit {
			break
		}
		pill := gfx.Rect{X: x, Y: bar.Y + 4, Width: pillW, Height: 20}
		swatch := palette.tokenMarks[item.style]
		swatch.Alpha = 1
		bg := swatch
		bg.Alpha = 0.16
		border := swatch
		border.Alpha = 0.55
		if hovered == jumpID || hovered == delID {
			bg.Alpha = 0.26
			border.Alpha = 0.85
		}
		canvas.RoundedBorder(pill, 10, 1, border, bg)
		dot := gfx.Rect{X: pill.X + 7, Y: pill.Y + 6, Width: 8, Height: 8}
		canvas.Rounded(dot, 4, swatch)

		jumpRect := gfx.Rect{X: pill.X, Y: pill.Y, Width: pill.Width - 19, Height: pill.Height}
		delRect := gfx.Rect{X: pill.X + pill.Width - 19, Y: pill.Y, Width: 19, Height: pill.Height}
		labelBox := gfx.Rect{X: pill.X + 19, Y: pill.Y, Width: max(12, jumpRect.Width-21), Height: pill.Height}
		canvas.Label(canvas.FitLine(textLabel, 10.5, gfx.WeightMedium, labelBox.Width), labelBox, gfx.TextStyle{Size: 10.5, Weight: gfx.WeightMedium, Color: palette.text})
		canvas.DrawIcon(closeIcon, gfx.Rect{X: delRect.X + 4, Y: delRect.Y + 5, Width: 10, Height: 10}, palette.muted)

		canvas.HitWithOptions(jumpID, jumpRect, textLabel, gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand, SkipFocus: true, Hint: state.tr("Click to jump to next occurrence", "点击跳转到下一处匹配")})
		canvas.HitWithOptions(delID, delRect, state.tr("Clear style ", "清除标记 ")+item.label, gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand, SkipFocus: true})
		if canvas.Clicked(jumpID) {
			clickedJump = item.style
		}
		if canvas.Clicked(delID) {
			clickedClearStyle = item.style
		}
		x += pillW + 6
	}

	switch {
	case clickedClearAll:
		state.activatePane(pane)
		state.clearStyles(-1)
	case clickedExtract:
		state.activatePane(pane)
		state.extractStyledLines(doc)
	case clickedClearStyle >= 0:
		state.activatePane(pane)
		state.clearStyles(clickedClearStyle)
	case clickedJump >= 0:
		state.activatePane(pane)
		state.navigateStyle(clickedJump, false)
	}

	return gfx.Rect{X: bounds.X, Y: bounds.Y + barH, Width: bounds.Width, Height: bounds.Height - barH}
}
