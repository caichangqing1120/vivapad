package main

import (
	"fmt"
	"slices"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/pipeline"
)

const (
	copyRedactedCommand = "Copy Redacted Text"
	smartRedactCommand  = "Smart Redact"
)

var (
	detectSensitiveFn      = document.DetectSensitive
	writeRedactedClipboard = app.SetClipboardText
)

func (state *model) redactionEnabled() bool {
	return state.redaction.Enabled
}

func (state *model) redactRules() document.RedactRules {
	r := state.redaction.Rules
	return document.RedactRules{
		BearerJWT:             r.BearerJWT,
		CredentialAssignments: r.CredentialAssignments,
		IP:                    r.IP,
		Email:                 r.Email,
		Phone:                 r.Phone,
	}
}

func (state *model) pipelineRedactOptions() pipeline.RedactOptions {
	return pipeline.RedactOptions{Enabled: state.redactionEnabled(), Rules: state.redactRules()}
}

func (state *model) redactRuleLabel(rule document.RedactRule) string {
	switch rule {
	case document.RedactRuleBearerJWT:
		return "Bearer/JWT"
	case document.RedactRuleCredentialAssignments:
		return state.tr("credentials", "凭据")
	case document.RedactRuleIP:
		return "IP"
	case document.RedactRuleEmail:
		return state.tr("email", "邮箱")
	case document.RedactRulePhone:
		return state.tr("phone", "电话")
	default:
		return string(rule)
	}
}

func (state *model) redactCountsSummary(result document.RedactResult) string {
	parts := make([]string, 0, len(document.AllRedactRules))
	for _, rule := range document.AllRedactRules {
		if count := result.Counts[rule]; count > 0 {
			parts = append(parts, fmt.Sprintf("%s: %d", state.redactRuleLabel(rule), count))
		}
	}
	return strings.Join(parts, ", ")
}

func (state *model) showRedactSummary(prefixEn, prefixZh string, result document.RedactResult) string {
	prefix := state.tr(prefixEn, prefixZh)
	summary := state.redactCountsSummary(result)
	msg := prefix
	if summary != "" {
		msg = fmt.Sprintf("%s: %s", prefix, summary)
	}
	state.notice = msg
	state.showToast(msg)
	return msg
}

func (state *model) redactTarget(doc *document.Document) (value string, baseOffset int, ok bool) {
	if doc == nil || doc.Editor == nil || doc.LargeFile() != nil || doc.Lightweight() {
		state.notice = state.tr("Smart redaction is unavailable for large documents", "大文件不支持智能脱敏")
		return "", 0, false
	}
	runes := []rune(doc.Editor.String())
	selection := doc.Editor.Selection()
	start, end := selection.Start, selection.End
	if start > end {
		start, end = end, start
	}
	if start < end && end <= len(runes) {
		return string(runes[start:end]), start, true
	}
	return string(runes), 0, true
}

// copyRedactedText builds a redacted copy and writes it to the clipboard
// without touching the document, selection, dirty state, or undo history.
func (state *model) copyRedactedText(doc *document.Document) {
	if !state.redactionEnabled() {
		return
	}
	if doc == nil {
		doc = state.paneDocument(state.activePane)
	}
	value, _, ok := state.redactTarget(doc)
	if !ok {
		return
	}
	result, err := detectSensitiveFn(value, state.redactRules())
	if err != nil {
		state.notice = state.tr("Redact failed: ", "脱敏失败：") + err.Error()
		return
	}
	copyText := value
	if len(result.Matches) > 0 {
		masked, _, err := document.MaskMatches(value, result.Matches, doc.RedactMaskRune(false))
		if err != nil {
			state.notice = state.tr("Redact failed: ", "脱敏失败：") + err.Error()
			return
		}
		copyText = masked
	}
	if err := writeRedactedClipboard(copyText); err != nil {
		state.notice = err.Error()
		return
	}
	state.recordClipboardHistory(copyText)
	if result.Total() == 0 {
		msg := state.tr("No sensitive data found", "未发现敏感信息")
		state.notice = msg
		state.showToast(msg)
		return
	}
	state.showRedactSummary("Copied redacted text", "已复制脱敏文本", result)
}

// smartRedact applies redaction to the active selection (or whole document)
// only after verifying the document identity and revision remain current.
func (state *model) smartRedact(doc *document.Document) {
	if !state.redactionEnabled() {
		return
	}
	if doc == nil {
		doc = state.paneDocument(state.activePane)
	}
	if doc == nil {
		return
	}
	if doc.LargeFile() != nil || doc.Lightweight() {
		state.notice = state.tr("Smart redaction is unavailable for large documents", "大文件不支持智能脱敏")
		return
	}
	if state.isReadOnly(doc) {
		state.notice = "Read-only document"
		return
	}
	snapshot := doc.Editor.String()
	revision := doc.Editor.TrackEdits()
	runes := []rune(snapshot)
	selection := doc.Editor.Selection()
	start, end := selection.Start, selection.End
	if start > end {
		start, end = end, start
	}
	target, baseOffset := snapshot, 0
	if start < end && end <= len(runes) {
		target = string(runes[start:end])
		baseOffset = start
	}
	result, err := detectSensitiveFn(target, state.redactRules())
	if err != nil {
		state.notice = state.tr("Redact failed: ", "脱敏失败：") + err.Error()
		return
	}
	if result.Total() == 0 {
		msg := state.tr("No sensitive data found", "未发现敏感信息")
		state.notice = msg
		state.showToast(msg)
		return
	}
	// Re-verify identity and revision after detection before mutating.
	if state.paneDocument(state.activePane) != doc || state.documentIndex(doc) < 0 ||
		doc.Editor.TrackEdits() != revision || doc.Editor.String() != snapshot {
		state.notice = state.tr("Document changed; smart redaction canceled", "文档已发生变化，已取消智能脱敏")
		return
	}
	if state.isReadOnly(doc) {
		state.notice = "Read-only document"
		return
	}
	ranges := make([]text.Range, 0, len(result.Matches))
	for _, match := range result.Matches {
		ranges = append(ranges, text.Range{Start: baseOffset + match.Start, End: baseOffset + match.End})
	}
	var changed bool
	var applyErr error
	state.editWithBookmarkAnchor(doc, func() { changed, applyErr = doc.RedactRanges(ranges, false) })
	if applyErr != nil {
		state.notice = state.tr("Redact failed: ", "脱敏失败：") + applyErr.Error()
		return
	}
	if !changed {
		return
	}
	if state.macroRecording {
		state.cancelMacroUnsupported("redaction")
	}
	state.showRedactSummary("Redacted sensitive data", "已脱敏敏感信息", result)
}

func (state *model) redactSelection(bullet bool) {
	doc := state.paneDocument(state.activePane)
	if state.isReadOnly(doc) {
		state.notice = "Read-only document"
		return
	}
	selection := state.rectangles[state.activePane]
	activeRectangle := selection.active && selection.doc == doc && selection.value == doc.Editor.String()
	multi := state.multiSelections[state.activePane]
	activeMulti := !activeRectangle && multi.active && multi.doc == doc && multi.value == doc.Editor.String()
	var ranges []text.Range
	if activeRectangle {
		for _, row := range doc.RectangleRows(state.rectangleForPane(state.activePane)) {
			if row.Range.Start < row.Range.End {
				ranges = append(ranges, row.Range)
			}
		}
	} else if activeMulti {
		ranges = append(ranges, multi.ranges...)
		slices.SortFunc(ranges, func(left, right text.Range) int { return left.Start - right.Start })
	} else if selected := doc.Editor.Selection(); selected.Start < selected.End {
		ranges = append(ranges, selected)
	}
	if len(ranges) == 0 {
		return
	}
	before := doc.Editor.String()
	var changed bool
	var err error
	state.editWithBookmarkAnchor(doc, func() { changed, err = doc.RedactRanges(ranges, bullet) })
	if err != nil {
		state.notice = "Redact failed: " + err.Error()
		return
	}
	if !changed {
		return
	}
	if activeRectangle {
		state.rectangles[state.activePane] = rectangleSelection{}
		state.recordRectangleTransition(state.activePane, doc, before, doc.Editor.String(), selection)
	}
	if activeMulti {
		state.multiSelections[state.activePane] = multiSelectionState{}
		state.recordMultiSelectionTransition(state.activePane, doc, before, doc.Editor.String(), multi)
	}
	if state.macroRecording {
		state.cancelMacroUnsupported("redaction")
	}
}

func (state *model) paintOnSelectionMenu(canvas *gfx.Canvas, size gfx.Size, parentRight float32) {
	palette := state.palette()
	x, width := placeSubmenuHorizontal(size.Width, state.submenuParentLeft(parentRight), parentRight, 280)
	items := []struct {
		label, command string
	}{
		{"Open File", "Open File from Selection"},
		{"Open Containing Folder", "Open Containing Folder from Selection"},
		{"Redact Selection (Shift: ●)", "Redact Selection"},
	}
	if state.redactionEnabled() {
		items = append(items, struct{ label, command string }{copyRedactedCommand, copyRedactedCommand})
	}
	items = append(items,
		struct{ label, command string }{webSearchCommand, webSearchCommand},
		struct{ label, command string }{webSearchSettingsCommand, webSearchSettingsCommand},
	)
	height := float32(len(items)*27 + 8)
	anchorY := menuHeight + 4 + 23*24
	if triggerY, ok := state.currentOpenFlyoutTriggerY(canvas); ok {
		anchorY = triggerY
	}
	y := min(anchorY, max(menuHeight, size.Height-statusHeight-height-4))
	_, _, childLayer := state.openMenuLayers()
	canvas.PushLayer(childLayer)
	panel := gfx.Rect{X: x, Y: y, Width: width, Height: height}
	state.paintElevatedSurface(canvas, panel, 8)
	canvas.HitWithOptions(onSelectionScope.At(3), panel, "On Selection", gfx.HitOptions{Role: gfx.RoleMenu})
	for index, item := range items {
		bounds := gfx.Rect{X: x + 4, Y: y + 4 + float32(index)*27, Width: width - 8, Height: 27}
		hitIndex := index
		if hitIndex >= 3 {
			hitIndex++ // Index 3 is the menu panel itself.
		}
		id := onSelectionScope.At(hitIndex)
		if canvas.Hovered() == id || canvas.FocusVisible() == id {
			canvas.Rounded(bounds, 5, palette.hover)
		}
		display := state.preferenceText(item.label)
		smallLabel(canvas, canvas.FitLine(display, 11, gfx.WeightRegular, bounds.Width-16), bounds.Inset(gfx.All(8)), palette.text, 11)
		canvas.HitWithOptions(id, bounds, item.label, gfx.HitOptions{Role: gfx.RoleMenuItem, Hint: display})
		if canvas.Clicked(id) {
			command := item.command
			if item.command == "Redact Selection" && state.menuPointerShift {
				command = "Redact Selection with Bullets"
			}
			state.command(command)
		}
	}
	canvas.PopLayer()
}
