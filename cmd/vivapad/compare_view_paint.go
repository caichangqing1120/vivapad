package main

import (
	"fmt"
	"sort"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"vivapad/internal/compare"
	"vivapad/internal/document"
	"vivapad/internal/syntax"
	"vivapad/internal/texttools"
)

func (state *model) paintComparison(canvas *gfx.Canvas, bounds gfx.Rect, view *compareView) {
	palette := state.palette()
	view.style(palette)
	const barHeight = float32(32)
	bar := gfx.Rect{X: bounds.X, Y: bounds.Y, Width: bounds.Width, Height: barHeight}
	canvas.Fill(bar, palette.tabs)
	canvas.Fill(gfx.Rect{X: bar.X, Y: bar.Y + bar.Height - 1, Width: bar.Width, Height: 1}, palette.chromeLine)
	count := len(view.result.Hunks)
	badgeText := state.tr("Identical", "完全一致")
	if count > 0 {
		if view.current >= 0 {
			h := view.result.Hunks[view.current]
			dl := h.LeftEnd - h.LeftStart
			dr := h.RightEnd - h.RightStart
			if dl != dr {
				badgeText = fmt.Sprintf(state.tr("Diff %d/%d (-%d/+%d)", "差异 %d/%d (-%d/+%d)"), view.current+1, count, dl, dr)
			} else {
				badgeText = fmt.Sprintf(state.tr("Diff %d / %d", "差异 %d / %d"), view.current+1, count)
			}
		} else {
			badgeText = fmt.Sprintf(state.tr("%d diffs", "%d 处差异"), count)
		}
	}
	rightX := bar.X + bar.Width - 10
	closeBtn := gfx.Rect{X: rightX - 68, Y: bar.Y + 4, Width: 68, Height: 24}
	nextBtn := gfx.Rect{X: closeBtn.X - 60, Y: bar.Y + 4, Width: 56, Height: 24}
	prevBtn := gfx.Rect{X: nextBtn.X - 60, Y: bar.Y + 4, Width: 56, Height: 24}
	copyHunkBtn := gfx.Rect{X: prevBtn.X - 52, Y: bar.Y + 4, Width: 48, Height: 24}
	applyAllBtn := gfx.Rect{X: copyHunkBtn.X - 58, Y: bar.Y + 4, Width: 54, Height: 24}
	applyRightBtn := gfx.Rect{X: applyAllBtn.X - 32, Y: bar.Y + 4, Width: 28, Height: 24}
	applyLeftBtn := gfx.Rect{X: applyRightBtn.X - 32, Y: bar.Y + 4, Width: 28, Height: 24}
	cursorX := applyLeftBtn.X
	surface := state.settingsColors()
	diffAction := func(id gfx.ID, rect gfx.Rect, label string, active, disabled bool) bool {
		bg, fg := palette.toolbar, palette.text
		border := palette.border
		if disabled {
			fg = palette.muted
		} else if active {
			bg = surface.accentSoft
			fg = surface.accent
			border = surface.accentBorder
		} else if canvas.Hovered() == id {
			bg = palette.hover
		}
		canvas.RoundedBorder(rect, 5, 1, border, bg)
		canvas.LabelCenter(canvas.FitLine(label, 11, gfx.WeightRegular, rect.Width-6), rect, gfx.TextStyle{Size: 11, Color: fg})
		canvas.HitWithOptions(id, rect, label, gfx.HitOptions{Role: gfx.RoleButton, Disabled: disabled})
		return !disabled && canvas.Clicked(id)
	}
	optionsLabel := state.tr("Options", "选项") + " ▾"
	optionsW := max(float32(78), canvas.TextWidth(optionsLabel, 11)+18)
	optionsBtn := gfx.Rect{X: cursorX - optionsW - 8, Y: bar.Y + 4, Width: optionsW, Height: 24}
	cursorX = optionsBtn.X
	badgeW := canvas.TextWidth(badgeText, 11) + 14
	badgeRect := gfx.Rect{X: cursorX - badgeW - 8, Y: bar.Y + 5, Width: badgeW, Height: 22}
	if badgeRect.X > bar.X+70 {
		canvas.RoundedBorder(badgeRect, 4, 1, palette.chromeLine, palette.popup)
		canvas.LabelCenter(badgeText, badgeRect, gfx.TextStyle{Size: 11, Color: palette.accent})
	}
	canApplyRight := !view.semanticNormalized && count > 0 && view.docs[1] != nil && !state.isReadOnly(view.docs[1])
	canApplyLeft := !view.semanticNormalized && count > 0 && view.docs[0] != nil && !state.isReadOnly(view.docs[0])
	if diffAction(compareApplyLeftID, applyLeftBtn, "←", false, !canApplyLeft) {
		state.applyCompareHunkAt(view, max(0, view.current), 1, 0)
	}
	if diffAction(compareApplyRightID, applyRightBtn, "→", false, !canApplyRight) {
		state.applyCompareHunkAt(view, max(0, view.current), 0, 1)
	}
	applyAllToRight := canApplyRight && (!canApplyLeft || state.activePane == 0)
	allLabel := state.tr("All →", "全采纳→")
	if !applyAllToRight && canApplyLeft {
		allLabel = state.tr("← All", "←全采纳")
	}
	if diffAction(compareApplyAllID, applyAllBtn, allLabel, false, !canApplyRight && !canApplyLeft) {
		if applyAllToRight {
			state.applyAllCompareHunks(view, 0, 1)
		} else {
			state.applyAllCompareHunks(view, 1, 0)
		}
	}
	if diffAction(compareCopyHunkID, copyHunkBtn, state.tr("Copy", "复制块"), false, count == 0) {
		state.copyCurrentCompareHunk(view)
	}
	if diffAction(comparePrevID, prevBtn, state.tr("↑ Prev", "↑ 上一处"), false, count == 0) {
		state.command(previousDiffCommand)
	}
	if diffAction(compareNextID, nextBtn, state.tr("↓ Next", "↓ 下一处"), false, count == 0) {
		state.command(nextDiffCommand)
	}
	if diffAction(compareCloseID, closeBtn, state.tr("Exit ×", "退出 ×"), false, false) {
		state.command(clearCompareCommand)
		return
	}
	if diffAction(compareOptionsID, optionsBtn, optionsLabel, view.optionsOpen, false) {
		view.optionsOpen = !view.optionsOpen
		view.targetPickerOpen = false
		state.invalidator.Invalidate()
	}
	if view.optionsOpen {
		state.paintCompareOptionsMenu(canvas, bounds, view, optionsBtn, palette, surface)
	}
	previewSuffix := state.tr(" (Saved)", "（已保存）")
	previewHeaderSuffix := state.tr(" (Saved, Read-Only)", "（已保存，只读）")
	previewLabel := state.tr("Saved version (Read-Only)", "已保存版本（只读）")
	if view.historyLabel != "" {
		previewSuffix = " (" + view.historyLabel + ")"
		previewHeaderSuffix = " (" + view.historyLabel + state.tr(", Read-Only)", "，只读）")
		previewLabel = view.historyLabel + state.tr(" (Read-Only)", "（只读）")
	} else if view.clipboard {
		previewSuffix = state.tr(" (Clipboard)", "（剪贴板）")
		previewHeaderSuffix = state.tr(" (Clipboard, Read-Only)", "（剪贴板，只读）")
		previewLabel = state.tr("Clipboard snapshot (Read-Only)", "剪贴板快照（只读）")
	} else if view.gitHead {
		previewSuffix = " (Git HEAD)"
		previewHeaderSuffix = state.tr(" (Git HEAD, Read-Only)", "（Git HEAD，只读）")
		previewLabel = state.tr("Git HEAD revision (Read-Only)", "Git HEAD 版本（只读）")
	}
	leftLabel := ""
	if view.docs[0] != nil {
		leftLabel = view.docs[0].Name
	} else if view.docs[1] != nil {
		leftLabel = view.docs[1].Name + previewSuffix
	}
	rightLabel := ""
	if view.docs[1] != nil {
		rightLabel = view.docs[1].Name
	} else if view.docs[0] != nil {
		rightLabel = view.docs[0].Name + previewSuffix
	}
	title := canvas.FitLine(leftLabel+"  ⇄  "+rightLabel, 11, gfx.WeightSemibold, max(40, badgeRect.X-bar.X-18))
	canvas.Label(title, gfx.Rect{X: bar.X + 10, Y: bar.Y, Width: max(40, badgeRect.X-bar.X-18), Height: bar.Height}, gfx.TextStyle{Size: 11, Weight: gfx.WeightSemibold, Color: palette.text})
	bounds.Y, bounds.Height = bounds.Y+barHeight, max(40, bounds.Height-barHeight)
	bridgeW := float32(8)
	if bounds.Width >= 680 && count > 0 {
		bridgeW = 26
		if canApplyLeft && canApplyRight {
			bridgeW = 38
		}
	}
	position := max(120, min(bounds.Width-120-bridgeW, state.splitPosition(bounds.Width)-(bridgeW-8)/2))
	divider := gfx.Rect{X: bounds.X + position, Y: bounds.Y, Width: bridgeW, Height: bounds.Height}
	canvas.Fill(divider, palette.tabs)
	canvas.Fill(gfx.Rect{X: divider.X, Y: divider.Y, Width: 1, Height: divider.Height}, palette.chromeLine)
	canvas.Fill(gfx.Rect{X: divider.X + divider.Width - 1, Y: divider.Y, Width: 1, Height: divider.Height}, palette.chromeLine)
	if bridgeW == 8 && state.splitEnabled && !view.isPreview() {
		canvas.HitWithOptions(splitterID, divider, state.tr("Resize editor views", "调整左右分栏宽度"), gfx.HitOptions{Role: gfx.RoleSlider, Cursor: gfx.PointerCursorResizeHorizontal})
	}
	left := gfx.Rect{X: bounds.X, Y: bounds.Y, Width: position, Height: bounds.Height}
	right := gfx.Rect{X: divider.X + divider.Width, Y: bounds.Y, Width: max(60, bounds.Width-position-bridgeW), Height: bounds.Height}
	for side, pane := range [2]gfx.Rect{left, right} {
		var label string
		if doc := view.docs[side]; doc != nil {
			label = doc.Name
			if view.isPreview() {
				label += state.tr(" (Current)", "（当前）")
			}
			if view.semanticNormalized {
				label += state.tr(" [Normalized Preview]", " [语义只读预览]")
			}
		} else {
			label = view.docs[1-side].Name + previewHeaderSuffix
		}
		header := gfx.Rect{X: pane.X, Y: pane.Y, Width: pane.Width, Height: 23}
		canvas.Border(header, 1, palette.border, palette.tabs)
		smallLabel(canvas, canvas.FitLine(label, 11, gfx.WeightRegular, max(0, header.Width-16)), header.Inset(gfx.All(5)), palette.text, 11)
		pane.Y, pane.Height = pane.Y+header.Height, pane.Height-header.Height
		if doc := view.docs[side]; doc != nil && !view.semanticNormalized {
			state.paintPane(canvas, pane, side, doc)
		} else {
			theme := state.editorTheme()
			langDoc := view.docs[side]
			if langDoc == nil {
				langDoc = view.docs[1-side]
			}
			previewLang := ""
			if langDoc != nil {
				previewLang = state.languageFor(langDoc)
			}
			var previewHighlight func(string, string, []components.CodeEditorRun) []components.CodeEditorRun
			var previewHighlightLine func(string, int, string, []components.CodeEditorRun) []components.CodeEditorRun
			if previewLang != "" && previewLang != ".nfo" {
				previewHighlight = state.syntax.Highlight
				if view.docs[side] == nil && syntax.SupportsMultilineContext(previewLang) && len(view.values[side]) < asyncHighlightThresholdBytes {
					if view.previewMultiline == nil || view.previewMultiline.Mode() != strings.ToLower(previewLang) {
						view.previewMultiline = syntax.NewMultilineHighlighter(previewLang, &state.syntax)
					}
					previewHighlightLine = view.previewMultiline.ForText(view.values[side])
				}
			}
			edID, scrID, hScrID := comparePreviewID, compareScrollID, compareHorizID
			edLabel := previewLabel
			targetEd := &view.preview
			if view.docs[side] != nil {
				edLabel = label
				targetEd = &view.semanticEditors[side]
				if side == 0 {
					edID, scrID, hScrID = compareSemanticLeftID, compareSemanticLeftScroll, compareSemanticLeftHoriz
				} else {
					edID, scrID, hScrID = compareSemanticRightID, compareSemanticRightScrl, compareSemanticRightHoriz
				}
			}
			fontPane := side
			if view.docs[side] == nil {
				fontPane = 1 - side
			}
			snapshot := components.CodeEditorSnapshot{ID: edID, Label: edLabel, ReadOnly: true,
				Value: view.values[side], FontSize: float32(state.paneFontSize(fontPane)), MonoFace: state.editorMonoFace(), TabWidth: state.tabWidth,
				LineNumbers: state.showLineNumbers, Wrap: state.wrap, ScrollbarID: scrID, HorizontalScrollbarID: hScrID,
				Language: previewLang, Highlight: previewHighlight, HighlightLine: previewHighlightLine}
			if previewHighlight != nil {
				var styleTokens map[gfx.Color]gfx.Color
				if state.editorStyle != nil {
					styleTokens = state.editorStyle.tokens
				}
				state.renderTheme.ApplyColors(previewLang, &snapshot, styleTokens)
			}
			view.decorate(&snapshot, side, palette)
			targetEd.Paint(canvas, theme, pane, snapshot)
		}
	}
	if bridgeW >= 24 && count > 0 {
		state.paintCompareBridgeConnectors(canvas, divider, bounds.Y+23, max(0, bounds.Height-23), view, canApplyLeft, canApplyRight)
	}
	state.syncCompareAfterPaint(view)
	if !view.isPreview() && !view.semanticNormalized {
		state.syncScrollAfterPaint()
	}
}

func (state *model) compareEditor(view *compareView, side int) *components.CodeEditor {
	if view.isPreview() && side == view.savedPane {
		return &view.preview
	}
	if view.semanticNormalized && view.docs[side] != nil {
		return &view.semanticEditors[side]
	}
	return state.codeEditorForPane(side)
}

func (state *model) paintCompareBridgeConnectors(canvas *gfx.Canvas, divider gfx.Rect, contentTop, contentH float32, view *compareView, canApplyLeft, canApplyRight bool) {
	if contentH < 32 {
		return
	}
	palette := state.palette()
	surface := state.settingsColors()
	leftEd := state.compareEditor(view, 0)
	rightEd := state.compareEditor(view, 1)
	canvas.Clip(gfx.Rect{X: divider.X, Y: contentTop, Width: divider.Width, Height: contentH})
	lastPillEnd := contentTop + 2
	appliedIdx := -1
	appliedDir := 0 // 1 = left->right, -1 = right->left
	for idx, h := range view.result.Hunks {
		ly0, lok := leftEd.YAtOffset(view.offset(0, h.LeftStart))
		ry0, rok := rightEd.YAtOffset(view.offset(1, h.RightStart))
		if !lok && !rok {
			continue
		}
		ly := contentTop + (ly0 - leftEd.ScrollY()) + 8
		ry := contentTop + (ry0 - rightEd.ScrollY()) + 8
		if !lok {
			ly = ry
		} else if !rok {
			ry = ly
		}
		minY, maxY := min(ly, ry), max(ly, ry)+18
		if maxY < contentTop || minY > contentTop+contentH {
			continue
		}
		bandTint := palette.diff[2]
		bandTint.Alpha = 0.22
		if idx == view.current {
			bandTint = palette.accent
			bandTint.Alpha = 0.34
		}
		canvas.Fill(gfx.Rect{X: divider.X + 1, Y: max(contentTop, minY), Width: divider.Width - 2, Height: max(3, min(contentTop+contentH, maxY)-max(contentTop, minY))}, bandTint)
		// Alignment ticks at left and right edges of bridge
		tickColor := palette.diff[2]
		if idx == view.current {
			tickColor = palette.accent
		}
		canvas.Fill(gfx.Rect{X: divider.X + 1, Y: ly, Width: 5, Height: 2}, tickColor)
		canvas.Fill(gfx.Rect{X: divider.X + divider.Width - 6, Y: ry, Width: 5, Height: 2}, tickColor)

		if !canApplyRight && !canApplyLeft {
			continue
		}
		pillY := (ly + ry) / 2
		if pillY < lastPillEnd || pillY+18 > contentTop+contentH-2 {
			continue
		}
		if canApplyLeft && canApplyRight && divider.Width >= 36 {
			halfW := (divider.Width - 7) / 2
			leftPill := gfx.Rect{X: divider.X + 2, Y: pillY, Width: halfW, Height: 18}
			rightPill := gfx.Rect{X: leftPill.X + halfW + 3, Y: pillY, Width: halfW, Height: 18}
			lID := compareBridgeApplyLeftScp.At(idx)
			rID := compareBridgeApplyScope.At(idx)
			for _, item := range []struct {
				id   gfx.ID
				rect gfx.Rect
				txt  string
				hint string
				dir  int
			}{
				{lID, leftPill, "←", state.tr("Accept right into left", "采用右侧块到左侧"), -1},
				{rID, rightPill, "→", state.tr("Accept left into right", "采用左侧块到右侧"), 1},
			} {
				bg, fg, border := surface.card, palette.text, palette.border
				if idx == view.current {
					bg, fg, border = surface.accentSoft, surface.accent, surface.accentBorder
				}
				if canvas.Hovered() == item.id {
					bg, fg, border = palette.accent, surface.primaryText, palette.accent
				}
				canvas.RoundedBorder(item.rect, 4, 1, border, bg)
				canvas.LabelCenter(item.txt, item.rect, gfx.TextStyle{Size: 9.5, Weight: gfx.WeightSemibold, Color: fg})
				canvas.HitWithOptions(item.id, item.rect, item.hint, gfx.HitOptions{Role: gfx.RoleButton, Hint: item.hint, SkipFocus: true})
				if canvas.Clicked(item.id) {
					appliedIdx, appliedDir = idx, item.dir
				}
			}
		} else {
			pill := gfx.Rect{X: divider.X + 3, Y: pillY, Width: divider.Width - 6, Height: 18}
			btnID := compareBridgeApplyScope.At(idx)
			arrow, hint := "→", state.tr("Apply hunk to right", "应用此差异块到右侧")
			dir := 1
			if !canApplyRight {
				arrow, hint, dir = "←", state.tr("Apply hunk to left", "应用此差异块到左侧"), -1
			}
			bg, fg, border := surface.card, palette.text, palette.border
			if idx == view.current {
				bg, fg, border = surface.accentSoft, surface.accent, surface.accentBorder
			}
			if canvas.Hovered() == btnID {
				bg, fg, border = palette.accent, surface.primaryText, palette.accent
			}
			canvas.RoundedBorder(pill, 4, 1, border, bg)
			canvas.LabelCenter(arrow, pill, gfx.TextStyle{Size: 10.5, Weight: gfx.WeightSemibold, Color: fg})
			canvas.HitWithOptions(btnID, pill, hint, gfx.HitOptions{Role: gfx.RoleButton, Hint: hint, SkipFocus: true})
			if canvas.Clicked(btnID) {
				appliedIdx, appliedDir = idx, dir
			}
		}
		lastPillEnd = pillY + 21
	}
	canvas.Unclip()
	if appliedIdx >= 0 {
		view.current = appliedIdx
		if appliedDir > 0 && canApplyRight {
			state.applyCompareHunkAt(view, appliedIdx, 0, 1)
		} else if appliedDir < 0 && canApplyLeft {
			state.applyCompareHunkAt(view, appliedIdx, 1, 0)
		}
	}
}

func (state *model) applyCurrentCompareHunk(view *compareView, fromSide, toSide int) {
	if view == nil {
		return
	}
	state.applyCompareHunkAt(view, view.current, fromSide, toSide)
}

func applyCompareEdits(doc *document.Document, targetLen int, edits []document.ReplacementEdit) error {
	if doc == nil || len(edits) == 0 {
		return nil
	}
	delta := 0
	for _, ed := range edits {
		ed.Text = toolLineEndings.Replace(ed.Text)
		delta += len(ed.Text) - (ed.End - ed.Start)
	}
	if int64(targetLen+delta) >= document.LargeFileThreshold {
		return fmt.Errorf("comparison apply exceeds the 64 MiB editable limit")
	}
	normalized := make([]document.ReplacementEdit, len(edits))
	for i, ed := range edits {
		normalized[i] = document.ReplacementEdit{
			Start: ed.Start,
			End:   ed.End,
			Text:  toolLineEndings.Replace(ed.Text),
		}
	}
	batch, err := doc.PrepareTargetEdits(normalized)
	if err != nil {
		return err
	}
	return batch.Apply()
}

func compareHunkReplacement(view *compareView, hunk compare.Hunk, fromSide, toSide int) document.ReplacementEdit {
	fromStart, fromEnd := hunk.Range(fromSide)
	toStart, toEnd := hunk.Range(toSide)
	s0, s1 := view.offset(fromSide, fromStart), view.offset(fromSide, fromEnd)
	t0, t1 := view.offset(toSide, toStart), view.offset(toSide, toEnd)
	s0 = min(max(0, s0), len(view.values[fromSide]))
	s1 = min(max(s0, s1), len(view.values[fromSide]))
	t0 = min(max(0, t0), len(view.values[toSide]))
	t1 = min(max(t0, t1), len(view.values[toSide]))
	insertText := view.values[fromSide][s0:s1]
	if insertText != "" && !strings.HasSuffix(insertText, "\n") && t1 < len(view.values[toSide]) {
		insertText += "\n"
	}
	return document.ReplacementEdit{Start: t0, End: t1, Text: insertText}
}

func (state *model) applyCompareHunkAt(view *compareView, hunkIndex, fromSide, toSide int) {
	if view == nil || hunkIndex < 0 || hunkIndex >= len(view.result.Hunks) {
		return
	}
	target := view.docs[toSide]
	if target == nil || state.isReadOnly(target) {
		return
	}
	ed := compareHunkReplacement(view, view.result.Hunks[hunkIndex], fromSide, toSide)
	if err := applyCompareEdits(target, len(view.values[toSide]), []document.ReplacementEdit{ed}); err != nil {
		state.notice = err.Error()
		return
	}
	view.forceRefresh = true
	view.refresh()
	state.notice = state.tr("Applied difference to target document", "已将差异片段应用到目标文档")
}

func (state *model) applyAllCompareHunks(view *compareView, fromSide, toSide int) {
	if view == nil || len(view.result.Hunks) == 0 {
		return
	}
	target := view.docs[toSide]
	if target == nil || state.isReadOnly(target) {
		return
	}
	n := len(view.result.Hunks)
	edits := make([]document.ReplacementEdit, 0, n)
	for _, h := range view.result.Hunks {
		edits = append(edits, compareHunkReplacement(view, h, fromSide, toSide))
	}
	if err := applyCompareEdits(target, len(view.values[toSide]), edits); err != nil {
		state.notice = err.Error()
		return
	}
	view.forceRefresh = true
	view.refresh()
	msg := fmt.Sprintf(state.tr("Applied all %d difference blocks", "已全部采纳 %d 处差异块"), n)
	state.notice = msg
	state.showToast(msg)
}

func (state *model) copyCurrentCompareHunk(view *compareView) {
	if view == nil || len(view.result.Hunks) == 0 {
		return
	}
	idx := max(0, min(view.current, len(view.result.Hunks)-1))
	patch := compare.FormatUnifiedHunk(view.values[0], view.values[1], view.starts[0], view.starts[1], view.result.Hunks[idx])
	if patch == "" {
		return
	}
	if err := writeCompareClipboard(patch); err != nil {
		state.notice = err.Error()
		return
	}
	msg := fmt.Sprintf(state.tr("Copied diff hunk %d/%d", "已复制差异块 %d/%d"), idx+1, len(view.result.Hunks))
	state.notice = msg
	state.showToast(msg)
}

func canonicalizeStructuredPayload(src string) (string, bool) {
	trimmed := strings.TrimSpace(src)
	if trimmed == "" {
		return "", false
	}
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		if sorted, err := texttools.SortJSONKeys(src, "  "); err == nil {
			return strings.ReplaceAll(sorted, "\r\n", "\n"), true
		}
	}
	if strings.HasPrefix(trimmed, "<") {
		if formatted, err := texttools.FormatXML(src, "  "); err == nil {
			return strings.ReplaceAll(formatted, "\r\n", "\n"), true
		}
	}
	return "", false
}

func (state *model) toggleComparisonSemanticPreview(view *compareView) {
	if view == nil {
		return
	}
	if view.semanticNormalized {
		view.semanticNormalized = false
		view.forceRefresh = true
		view.refresh()
		msg := state.tr("Restored original text comparison view", "已恢复原始文本对比视图")
		state.notice = msg
		state.showToast(msg)
		return
	}
	normalizedCount := 0
	for side := 0; side < 2; side++ {
		raw := view.rawValues[side]
		if doc := view.docs[side]; doc != nil && doc.Editor != nil {
			raw = state.cachedDocText(doc)
		} else if raw == "" {
			raw = view.values[side]
		}
		if _, ok := canonicalizeStructuredPayload(raw); ok {
			normalizedCount++
		}
	}
	if normalizedCount == 0 {
		state.notice = state.tr("Neither pane contains valid JSON or XML", "两侧均未检测到有效的 JSON 或 XML 内容")
		return
	}
	view.semanticNormalized = true
	view.forceRefresh = true
	view.refresh()
	msg := state.tr("Semantic preview active (buffers unchanged)", "已启用 JSON/XML 语义归一化视图（原文档未修改）")
	state.notice = msg
	state.showToast(msg)
}

func (state *model) compareHasPendingNormalizedWriteBack(view *compareView) bool {
	if view == nil || !view.semanticNormalized {
		return false
	}
	for side := 0; side < 2; side++ {
		doc := view.docs[side]
		if doc == nil || doc.Editor == nil || state.isReadOnly(doc) {
			continue
		}
		if view.values[side] != view.rawValues[side] {
			return true
		}
	}
	return false
}

func (state *model) writeBackComparisonNormalized(view *compareView) {
	if view == nil {
		return
	}
	type preparedWrite struct {
		doc   *document.Document
		batch *document.TargetBatch
	}
	var pending []preparedWrite
	for side := 0; side < 2; side++ {
		doc := view.docs[side]
		if doc == nil || doc.Editor == nil || state.isReadOnly(doc) {
			continue
		}
		current := doc.Editor.String()
		canonical, ok := canonicalizeStructuredPayload(current)
		if !ok || current == canonical {
			continue
		}
		converted := toolLineEndings.Replace(canonical)
		if converted == current {
			continue
		}
		if int64(len(converted)) >= document.LightweightThreshold {
			msg := fmt.Sprintf(state.tr("Write back aborted: %s exceeds editable tool size limit", "写回已中止：%s 超过可编辑工具大小上限"), doc.Name)
			state.notice = msg
			state.showToastKind(msg, toastError)
			return
		}
		batch, err := doc.PrepareTargetEdits([]document.ReplacementEdit{{Start: 0, End: len(current), Text: converted}})
		if err != nil {
			msg := fmt.Sprintf(state.tr("Write back aborted for %s: %v", "写回已中止（%s）：%v"), doc.Name, err)
			state.notice = msg
			state.showToastKind(msg, toastError)
			return
		}
		pending = append(pending, preparedWrite{doc: doc, batch: batch})
	}
	written := 0
	var failedDoc string
	var failedErr error
	for _, item := range pending {
		if err := item.batch.Apply(); err != nil {
			failedDoc, failedErr = item.doc.Name, err
			break
		}
		written++
	}
	view.forceRefresh = true
	view.refresh()
	if failedErr != nil {
		var msg string
		if written > 0 {
			msg = fmt.Sprintf(state.tr("Partial write back (%d succeeded; %s failed: %v)", "部分写回失败（已写回 %d 侧，%s 失败：%v）"), written, failedDoc, failedErr)
		} else {
			msg = fmt.Sprintf(state.tr("Write back failed for %s: %v", "写回失败（%s）：%v"), failedDoc, failedErr)
		}
		state.notice = msg
		state.showToastKind(msg, toastError)
		return
	}
	if written > 0 {
		msg := state.tr("Wrote normalized JSON/XML back to buffer(s)", "已将语义归一化后的 JSON/XML 写回原文档（可撤销）")
		state.notice = msg
		state.showToast(msg)
	}
}

func (state *model) compareWithTab(doc *document.Document) {
	active := state.space.Current()
	if doc == nil || active == nil || doc == active {
		state.notice = state.tr("Select a different tab to compare with the active tab", "请选择另一个标签页与当前标签页进行对比")
		return
	}
	if !canCompareDocument(doc) || !canCompareDocument(active) {
		state.notice = "Compare is unavailable for large documents"
		return
	}
	if !state.splitEnabled {
		state.toggleSplit()
	}
	state.paneDocs[0] = doc
	state.paneDocs[1] = active
	state.paneTabAnchor = [2]*document.Document{doc, active}
	state.paneTabScratch = [2][]*document.Document{}
	state.activePane = 1
	if idx := state.documentIndex(active); idx >= 0 {
		state.space.Select(idx)
	}
	state.command(compareSplitCommand)
}

func (state *model) syncCompareFrom(view *compareView, side int) {
	if len(view.starts[0]) == 0 || len(view.starts[1]) == 0 {
		return
	}
	source, peer := state.compareEditor(view, side), state.compareEditor(view, 1-side)
	if rowStart, ok := source.OffsetAtY(source.ScrollY()); ok {
		line := sort.SearchInts(view.starts[side], rowStart+1) - 1
		peerLine := view.result.PeerLine(side, max(0, line))
		peerOffset := view.offset(1-side, peerLine)
		if offset := view.starts[side][max(0, line)]; rowStart > offset && view.offset(1-side, peerLine+1) > peerOffset {
			peerOffset += min(rowStart-offset, view.offset(1-side, peerLine+1)-peerOffset-1)
		}
		if position, ok := peer.YAtOffset(peerOffset); ok {
			peer.SetScrollY(position)
		}
	}
	view.seen[side], view.seen[1-side] = source.ScrollY(), peer.ScrollY()
}

func (state *model) syncCompareAfterPaint(view *compareView) {
	left, right := state.compareEditor(view, 0), state.compareEditor(view, 1)
	before := [2]float32{left.ScrollY(), right.ScrollY()}
	if view.reveal && view.current >= 0 {
		for side, editor := range [2]*components.CodeEditor{left, right} {
			if target, ok := editor.YAtOffset(view.hunkOffset(side)); ok {
				editor.SetScrollY(target)
			}
		}
		view.reveal = false
	} else if view.positionDirty || before != view.seen {
		side := state.activePane
		if !view.positionDirty && before[side] == view.seen[side] {
			side = 1 - side
		}
		state.syncCompareFrom(view, side)
	}
	view.positionDirty = false
	view.seen = [2]float32{left.ScrollY(), right.ScrollY()}
	if view.seen != before {
		state.invalidator.Invalidate()
	}
}

func isComparePreview(target gfx.ID) bool {
	return target == comparePreviewID || target == compareScrollID || target == compareHorizID ||
		target == compareSemanticLeftID || target == compareSemanticLeftScroll || target == compareSemanticLeftHoriz ||
		target == compareSemanticRightID || target == compareSemanticRightScrl || target == compareSemanticRightHoriz
}

func comparePreviewTargetEditor(view *compareView, target gfx.ID) (*components.CodeEditor, int, gfx.ID) {
	if view == nil {
		return nil, -1, gfx.ID{}
	}
	switch target {
	case comparePreviewID, compareScrollID, compareHorizID:
		if view.isPreview() {
			return &view.preview, view.savedPane, comparePreviewID
		}
	case compareSemanticLeftID, compareSemanticLeftScroll, compareSemanticLeftHoriz:
		if view.semanticNormalized && view.docs[0] != nil {
			return &view.semanticEditors[0], 0, compareSemanticLeftID
		}
	case compareSemanticRightID, compareSemanticRightScrl, compareSemanticRightHoriz:
		if view.semanticNormalized && view.docs[1] != nil {
			return &view.semanticEditors[1], 1, compareSemanticRightID
		}
	}
	return nil, -1, gfx.ID{}
}

func (state *model) paintCompareOptionsMenu(canvas *gfx.Canvas, bounds gfx.Rect, view *compareView, anchor gfx.Rect, palette *themePalette, surface settingsSurface) {
	if view == nil {
		return
	}
	canvas.PushLayer(5)
	type menuItem struct {
		id       gfx.ID
		label    string
		active   bool
		disabled bool
		action   func()
	}
	itemH := float32(26)
	items := []menuItem{
		{compareSpaceID, state.tr("Ignore whitespace", "忽略空白"), view.options.IgnoreWhitespace, false, func() {
			view.options.IgnoreWhitespace = !view.options.IgnoreWhitespace
			view.forceRefresh = true
			view.refresh()
			state.notice = view.status()
		}},
		{compareCaseID, state.tr("Ignore case", "忽略大小写"), view.options.IgnoreCase, false, func() {
			view.options.IgnoreCase = !view.options.IgnoreCase
			view.forceRefresh = true
			view.refresh()
			state.notice = view.status()
		}},
		{compareEOLID, state.tr("Ignore EOL", "忽略换行"), view.options.IgnoreEOL, false, func() {
			view.options.IgnoreEOL = !view.options.IgnoreEOL
			view.forceRefresh = true
			view.refresh()
			state.notice = view.status()
		}},
		{compareSemanticID, state.tr("JSON/XML normalize", "JSON/XML 语义归一"), view.semanticNormalized, false, func() {
			state.toggleComparisonSemanticPreview(view)
		}},
		{compareFoldUnchangedID, state.tr("Fold unchanged ±3", "折叠未变 ±3"), view.foldUnchanged, false, func() {
			view.foldUnchanged = !view.foldUnchanged
			state.invalidator.Invalidate()
		}},
	}
	if view.semanticNormalized && state.compareHasPendingNormalizedWriteBack(view) {
		items = append(items, menuItem{compareWriteNormalizedID, state.tr("Write back original", "写回原文档"), false, false, func() {
			state.writeBackComparisonNormalized(view)
		}})
	}
	actions := []menuItem{
		{compareSwapID, state.tr("Swap sides", "交换左右"), false, false, func() {
			state.swapComparisonSides(view)
		}},
		{compareCopyUnifiedID, state.tr("Copy Unified Diff", "复制 Unified Diff"), false, len(view.result.Hunks) == 0, func() {
			state.copyUnifiedCompareDiff(view)
		}},
		{compareTargetID, state.tr("Choose compare target", "选择对比目标"), view.targetPickerOpen, false, func() {
			view.targetPickerOpen = !view.targetPickerOpen
		}},
	}
	panelH := float32(len(items)+len(actions))*itemH + 8 + 9
	panelW := float32(214)
	panel := gfx.Rect{X: anchor.X, Y: anchor.Y + anchor.Height + 2, Width: panelW, Height: panelH}
	if panel.X+panel.Width > bounds.X+bounds.Width-6 {
		panel.X = bounds.X + bounds.Width - panel.Width - 6
	}
	if panel.Y+panel.Height > bounds.Y+bounds.Height-6 {
		panel.Y = max(bounds.Y+4, bounds.Y+bounds.Height-panel.Height-6)
	}
	view.optionsPanel = panel
	state.paintElevatedSurface(canvas, panel, 8)
	canvas.HitWithOptions(compareOptionsPanelID, panel, state.tr("Compare options", "对比选项"), gfx.HitOptions{Role: gfx.RoleMenu})
	rowY := panel.Y + 4
	for _, item := range items {
		row := gfx.Rect{X: panel.X + 4, Y: rowY, Width: panel.Width - 8, Height: itemH}
		rowY += itemH
		if canvas.Hovered() == item.id {
			canvas.Rounded(row, 5, palette.hover)
		}
		mark := "  "
		if item.active {
			mark = "✓ "
		}
		fg := palette.text
		if item.disabled {
			fg = palette.muted
		}
		canvas.Label(canvas.FitLine(mark+item.label, 11, gfx.WeightRegular, row.Width-12), row.Inset(gfx.Insets{Left: 8, Right: 8}), gfx.TextStyle{Size: 11, Color: fg})
		canvas.HitWithOptions(item.id, row, item.label, gfx.HitOptions{Role: gfx.RoleMenuItem, Checked: item.active, Disabled: item.disabled})
		if !item.disabled && canvas.Clicked(item.id) {
			item.action()
		}
	}
	sepY := rowY + 4
	canvas.Fill(gfx.Rect{X: panel.X + 8, Y: sepY, Width: panel.Width - 16, Height: 1}, surface.border)
	rowY = sepY + 5
	for _, item := range actions {
		row := gfx.Rect{X: panel.X + 4, Y: rowY, Width: panel.Width - 8, Height: itemH}
		rowY += itemH
		if canvas.Hovered() == item.id || (item.id == compareTargetID && view.targetPickerOpen) {
			canvas.Rounded(row, 5, palette.hover)
		}
		fg := palette.text
		if item.disabled {
			fg = palette.muted
		}
		canvas.Label(canvas.FitLine(item.label, 11, gfx.WeightRegular, row.Width-12), row.Inset(gfx.Insets{Left: 8, Right: 8}), gfx.TextStyle{Size: 11, Color: fg})
		canvas.HitWithOptions(item.id, row, item.label, gfx.HitOptions{Role: gfx.RoleMenuItem, Disabled: item.disabled})
		if !item.disabled && canvas.Clicked(item.id) {
			if item.id != compareTargetID {
				view.optionsOpen = false
				view.targetPickerOpen = false
			}
			item.action()
		}
	}
	if view.targetPickerOpen {
		var candidates []*document.Document
		left := view.docs[0]
		if view.isPreview() {
			left = view.docs[1-view.savedPane]
		}
		for _, doc := range state.space.Documents {
			if doc != nil && doc != left {
				candidates = append(candidates, doc)
			}
		}
		targetW := float32(210)
		targetH := float32(max(1, min(len(candidates), 8)))*itemH + 8
		if len(candidates) == 0 {
			targetH = itemH + 8
		}
		targetPanel := gfx.Rect{X: panel.X + panel.Width + 4, Y: panel.Y, Width: targetW, Height: targetH}
		if targetPanel.X+targetPanel.Width > bounds.X+bounds.Width-6 {
			targetPanel.X = panel.X
			targetPanel.Y = panel.Y + panel.Height + 2
		}
		state.paintElevatedSurface(canvas, targetPanel, 8)
		canvas.HitWithOptions(compareTargetPanelID, targetPanel, state.tr("Compare targets", "对比目标"), gfx.HitOptions{Role: gfx.RoleMenu})
		if len(candidates) == 0 {
			canvas.Label(canvas.FitLine(state.tr("No other open documents", "没有其他已打开文档"), 11, gfx.WeightRegular, targetPanel.Width-16), gfx.Rect{X: targetPanel.X + 8, Y: targetPanel.Y + 4, Width: targetPanel.Width - 16, Height: itemH}, gfx.TextStyle{Size: 11, Color: palette.muted})
		}
		for idx, doc := range candidates {
			if idx >= 8 {
				break
			}
			row := gfx.Rect{X: targetPanel.X + 4, Y: targetPanel.Y + 4 + float32(idx)*itemH, Width: targetPanel.Width - 8, Height: itemH}
			id := compareTargetScope.At(idx)
			if canvas.Hovered() == id {
				canvas.Rounded(row, 5, palette.hover)
			}
			canvas.Label(canvas.FitLine(doc.Name, 11, gfx.WeightRegular, row.Width-12), row.Inset(gfx.Insets{Left: 8, Right: 8}), gfx.TextStyle{Size: 11, Color: palette.text})
			canvas.HitWithOptions(id, row, doc.Name, gfx.HitOptions{Role: gfx.RoleMenuItem})
			if canvas.Clicked(id) {
				view.optionsOpen = false
				view.targetPickerOpen = false
				state.setCompareTarget(view, doc)
			}
		}
	}
	canvas.PopLayer()
}
