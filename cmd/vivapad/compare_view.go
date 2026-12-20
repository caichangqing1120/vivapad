package main

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/compare"
	"vivapad/internal/document"
	"vivapad/internal/syntax"
)

const (
	compareMenu             = "Compare"
	scratchDiffCommand      = "New Scratch Diff"
	compareSplitCommand     = "Compare Split Views"
	compareSavedCommand     = "Compare with Saved"
	compareClipboardCommand = "Compare with Clipboard"
	nextDiffCommand         = "Next Difference"
	previousDiffCommand     = "Previous Difference"
	clearCompareCommand     = "Clear Compare"
	compareLineLimit        = 1_000_000
)

var compareCommands = []string{scratchDiffCommand, compareSplitCommand, compareSavedCommand, compareClipboardCommand, compareGitHeadCommand, nextDiffCommand, previousDiffCommand, clearCompareCommand}

var readCompareClipboard = app.ClipboardText

var (
	comparePreviewID          = tree.ID(page, "compare-saved-preview")
	compareScrollID           = tree.ID(page, "compare-saved-scrollbar")
	compareHorizID            = tree.ID(page, "compare-saved-horizontal")
	compareSemanticLeftID     = tree.ID(page, "compare-semantic-left")
	compareSemanticLeftScroll = tree.ID(page, "compare-semantic-left-scroll")
	compareSemanticLeftHoriz  = tree.ID(page, "compare-semantic-left-horiz")
	compareSemanticRightID    = tree.ID(page, "compare-semantic-right")
	compareSemanticRightScrl  = tree.ID(page, "compare-semantic-right-scroll")
	compareSemanticRightHoriz = tree.ID(page, "compare-semantic-right-horiz")
	compareSemanticID         = tree.ID(page, "compare-semantic")
	compareWriteNormalizedID  = tree.ID(page, "compare-write-normalized")
	compareFoldUnchangedID    = tree.ID(page, "compare-fold-unchanged")
	compareCopyHunkID         = tree.ID(page, "compare-copy-hunk")
	compareApplyAllID         = tree.ID(page, "compare-apply-all")
	compareBridgeApplyScope   = tree.Sub(page, tree.Name("compare-bridge-apply"))
	compareBridgeApplyLeftScp = tree.Sub(page, tree.Name("compare-bridge-apply-left"))
	compareOptionsID          = tree.ID(page, "compare-options")
	compareOptionsPanelID     = tree.ID(page, "compare-options-panel")
	compareOptionsScope       = tree.Sub(page, tree.Name("compare-options-items"))
	compareSwapID             = tree.ID(page, "compare-swap-sides")
	compareCopyUnifiedID      = tree.ID(page, "compare-copy-unified")
	compareTargetID           = tree.ID(page, "compare-choose-target")
	compareTargetPanelID      = tree.ID(page, "compare-target-panel")
	compareTargetScope        = tree.Sub(page, tree.Name("compare-targets"))
)

var writeCompareClipboard = app.SetClipboardText

type compareView struct {
	owner              *model
	docs               [2]*document.Document
	revs               [2]uint64
	hasRevs            bool
	rawValues          [2]string
	values             [2]string
	starts             [2][]int
	result             compare.LineDiff
	options            compare.Options
	lastOptions        compare.Options
	forceRefresh       bool
	current            int
	seen               [2]float32
	positionDirty      bool
	reveal             bool
	saved              bool
	clipboard          bool
	gitHead            bool
	historyLabel       string
	savedPane          int
	wasSplit           bool
	preview            components.CodeEditor
	previewMultiline   *syntax.MultilineHighlighter
	semanticEditors    [2]components.CodeEditor
	palette            *themePalette
	marks              [2][]components.CodeEditorMarkLayer
	bars               [2][]components.CodeEditorGutterBar
	semanticNormalized bool
	lastSemantic       bool
	foldUnchanged      bool
	cachedUnchanged    [2][]components.CodeEditorFoldRange
	cachedFoldValid    bool
	optionsOpen        bool
	targetPickerOpen   bool
	optionsPanel       gfx.Rect
}

func (view *compareView) isPreview() bool {
	return view.saved || view.clipboard || view.gitHead
}

func (state *model) openScratchDiff() {
	var left *document.Document
	if len(state.space.Documents) == 1 && state.space.IsSoleBlankUntitled() && state.space.Documents[0].Editor.RuneCount() == 0 {
		left = state.space.Documents[0]
	} else {
		left = state.space.NewDocument()
	}
	left.Name = state.tr("Scratch A", "对比草稿 A")
	right := state.space.NewDocument()
	right.Name = state.tr("Scratch B", "对比草稿 B")

	state.splitEnabled = true
	state.splitHorizontal = false
	state.paneDocs = [2]*document.Document{left, right}
	state.paneOwner[left] = 0
	state.paneOwner[right] = 1
	state.paneTabScratch = [2][]*document.Document{}
	state.activePane = 0
	if idx := state.documentIndex(left); idx >= 0 {
		state.space.Select(idx)
	}
	view := &compareView{
		owner:         state,
		current:       -1,
		wasSplit:      true,
		positionDirty: true,
		docs:          [2]*document.Document{left, right},
	}
	if view.refresh() {
		state.comparison = view
		state.notice = view.status()
	}
	state.requestEditorCommandFocus()
}

func (state *model) compareCommand(command string) bool {
	switch command {
	case scratchDiffCommand:
		state.openScratchDiff()
		state.invalidator.Invalidate()
		return true
	case compareGitHeadCommand:
		state.compareWithGitHEAD()
		state.invalidator.Invalidate()
		return true
	case compareSplitCommand, compareSavedCommand, compareClipboardCommand:
		if command == compareSplitCommand && !state.splitEnabled && len(state.space.Documents) >= 2 {
			state.toggleSplit()
		}
		view := &compareView{owner: state, current: -1, wasSplit: state.splitEnabled, positionDirty: true}
		switch command {
		case compareSplitCommand:
			if !state.splitEnabled || state.paneDocument(0) == state.paneDocument(1) {
				state.notice = "Open two different documents in Split View to compare them"
				return true
			}
			view.docs = [2]*document.Document{state.paneDocument(0), state.paneDocument(1)}
		case compareSavedCommand:
			doc := state.space.Current()
			if doc.Path == "" {
				state.notice = "Save this document before comparing it with disk"
				return true
			}
			if !canCompareDocument(doc) {
				state.notice = "Compare is unavailable for large documents"
				return true
			}
			saved, err := document.ReadSearchSource(doc.Path, doc.Encoding(), document.LargeFileThreshold-1)
			if err != nil {
				state.notice = "Compare with Saved: " + err.Error()
				return true
			}
			view.saved, view.savedPane = true, 1-state.activePane
			view.docs[1-view.savedPane] = doc
			view.values[view.savedPane] = saved.Text
		case compareClipboardCommand:
			doc := state.space.Current()
			if !canCompareDocument(doc) {
				state.notice = "Compare is unavailable for large documents"
				return true
			}
			clipText, err := readCompareClipboard()
			if err != nil {
				state.notice = state.tr("Compare with Clipboard: ", "与剪贴板对比失败：") + err.Error()
				return true
			}
			normalized := strings.ReplaceAll(strings.ReplaceAll(clipText, "\r\n", "\n"), "\r", "\n")
			view.clipboard, view.savedPane = true, 1-state.activePane
			view.docs[1-view.savedPane] = doc
			view.values[view.savedPane] = normalized
		}
		if !view.refresh() {
			state.notice = "Compare is unavailable for large documents"
			return true
		}
		state.comparison = view
		state.notice = view.status()
	case nextDiffCommand, previousDiffCommand:
		view := state.activeComparison()
		if view == nil {
			state.notice = "No active comparison"
			return true
		}
		if len(view.result.Hunks) > 0 {
			count := len(view.result.Hunks)
			if command == nextDiffCommand {
				view.current = (view.current + 1) % count
			} else if view.current <= 0 {
				view.current = count - 1
			} else {
				view.current--
			}
			view.reveal = true
			for side, doc := range view.docs {
				if doc != nil {
					doc.Editor.MoveTo(doc.Editor.RuneIndex(view.hunkOffset(side)), false)
				}
			}
		}
		state.notice = view.status()
	case clearCompareCommand:
		state.clearComparison()
		state.notice = "Comparison cleared"
	default:
		return false
	}
	state.invalidator.Invalidate()
	return true
}

func (state *model) clearComparison() {
	if state.comparison != nil {
		state.comparison = nil
		state.syncNeedsCapture = true
		state.fireDiffLaunchWaiters()
		if !state.splitEnabled && state.activePane != 0 {
			state.activePane = 0
		}
	}
}

func canCompareDocument(doc *document.Document) bool {
	if doc == nil || doc.LargeFile() != nil || doc.Editor == nil {
		return false
	}
	return int64(doc.Editor.RuneCount()) < document.LargeFileThreshold
}

func (state *model) activeComparison() *compareView {
	view := state.comparison
	if view == nil {
		return nil
	}
	for _, doc := range view.docs {
		if doc != nil && state.documentIndex(doc) < 0 {
			state.clearComparison()
			state.notice = "Comparison cleared"
			return nil
		}
	}
	previewMode := view.isPreview()
	// Suspend rendering without destroying comparison state when user temporarily
	// switches to unrelated tabs, toggles split, or enters distraction-free mode.
	if state.distractionFree || state.splitEnabled != view.wasSplit ||
		previewMode && (state.activePane == view.savedPane || state.space.Current() != view.docs[1-view.savedPane]) ||
		!previewMode && view.docs != [2]*document.Document{state.paneDocument(0), state.paneDocument(1)} {
		return nil
	}
	return view
}

func (view *compareView) refresh() bool {
	raw := view.rawValues
	revs := view.revs
	for side, doc := range view.docs {
		if doc != nil {
			if !canCompareDocument(doc) {
				return false
			}
			if doc.Editor.CompositionActive() {
				return true
			}
			revs[side] = doc.Editor.TrackEdits()
			if view.owner != nil {
				raw[side] = view.owner.cachedDocText(doc)
			} else {
				raw[side] = doc.Editor.String()
			}
			if int64(len(raw[side])) >= document.LargeFileThreshold {
				return false
			}
		} else if raw[side] == "" && view.values[side] != "" {
			raw[side] = view.values[side]
		}
	}
	if !view.forceRefresh && view.starts[0] != nil &&
		((view.hasRevs && revs == view.revs && raw == view.rawValues) || (raw == view.rawValues)) &&
		view.options == view.lastOptions && view.semanticNormalized == view.lastSemantic {
		return true
	}
	values := raw
	if view.semanticNormalized {
		for side := range values {
			if canonical, ok := canonicalizeStructuredPayload(raw[side]); ok {
				values[side] = canonical
			}
		}
	}
	for _, value := range values {
		if int64(len(value)) >= document.LargeFileThreshold || strings.Count(value, "\n") >= compareLineLimit {
			return false
		}
	}
	view.rawValues = raw
	view.values = values
	view.revs, view.hasRevs = revs, true
	view.lastOptions, view.lastSemantic, view.forceRefresh = view.options, view.semanticNormalized, false
	view.cachedFoldValid = false
	view.result = compare.DiffLinesWithOptions(values[0], values[1], view.options)
	for side, value := range values {
		starts := append(view.starts[side][:0], 0)
		for offset := 0; offset < len(value); offset++ {
			if value[offset] == '\n' {
				starts = append(starts, offset+1)
			}
		}
		view.starts[side] = starts
	}
	if view.current >= len(view.result.Hunks) {
		view.current = len(view.result.Hunks) - 1
	}
	view.palette, view.positionDirty, view.reveal = nil, true, false
	return true
}

func (view *compareView) status() string {
	count := len(view.result.Hunks)
	if count == 0 {
		return "Compare: files are identical"
	}
	message := fmt.Sprintf("Compare: %d difference blocks", count)
	if view.current >= 0 {
		message = fmt.Sprintf("Compare: difference %d of %d", view.current+1, count)
	}
	if view.result.Approximate {
		message += " (dense changes grouped)"
	}
	return message
}

// syncCompareActiveDocument reconciles split panes, the active side, and the
// workspace current document with the comparison view. Preview comparisons
// keep the live document on the active side so the comparison stays visible
// and edit commands act on the live tab.
func (state *model) syncCompareActiveDocument(view *compareView) {
	if view == nil {
		return
	}
	if view.isPreview() {
		live := 1 - view.savedPane
		doc := view.docs[live]
		if doc == nil {
			doc = state.space.Current()
		}
		state.activePane = live
		if doc != nil {
			state.paneDocs[live] = doc
			state.paneOwner[doc] = live
			if state.splitEnabled {
				if other := state.paneDocs[1-live]; other != nil && other != doc {
					state.paneOwner[other] = 1 - live
				}
			}
			if idx := state.documentIndex(doc); idx >= 0 {
				state.space.Select(idx)
			}
		}
		return
	}
	if !state.splitEnabled {
		return
	}
	for side, doc := range view.docs {
		if doc == nil {
			continue
		}
		state.paneDocs[side] = doc
		state.paneOwner[doc] = side
	}
	if doc := state.paneDocument(state.activePane); doc != nil {
		if idx := state.documentIndex(doc); idx >= 0 {
			state.space.Select(idx)
		}
	}
}

func (state *model) swapComparisonSides(view *compareView) {
	if view == nil {
		return
	}
	preview := view.isPreview()
	if state.splitEnabled {
		state.paneDocs[0], state.paneDocs[1] = state.paneDocs[1], state.paneDocs[0]
		state.activePane = 1 - state.activePane
		for side, doc := range state.paneDocs {
			if doc != nil {
				state.paneOwner[doc] = side
			}
		}
	}
	view.docs[0], view.docs[1] = view.docs[1], view.docs[0]
	if preview {
		view.savedPane = 1 - view.savedPane
	}
	view.rawValues[0], view.rawValues[1] = view.rawValues[1], view.rawValues[0]
	view.values[0], view.values[1] = view.values[1], view.values[0]
	view.starts[0], view.starts[1] = view.starts[1], view.starts[0]
	view.revs[0], view.revs[1] = view.revs[1], view.revs[0]
	view.marks[0], view.marks[1] = view.marks[1], view.marks[0]
	view.bars[0], view.bars[1] = view.bars[1], view.bars[0]
	view.semanticEditors[0], view.semanticEditors[1] = view.semanticEditors[1], view.semanticEditors[0]
	view.current = -1
	view.forceRefresh = true
	state.syncCompareActiveDocument(view)
	if !view.refresh() {
		state.notice = "Compare is unavailable for large documents"
		return
	}
	msg := state.tr("Swapped comparison sides", "已交换左右对比")
	state.notice = msg
	state.showToast(msg)
	state.invalidator.Invalidate()
}

func (state *model) setCompareTarget(view *compareView, doc *document.Document) {
	if view == nil || doc == nil {
		return
	}
	if view.isPreview() {
		current := view.docs[1-view.savedPane]
		if current == nil {
			current = state.space.Current()
		}
		if doc == current {
			return
		}
		if !state.splitEnabled {
			state.toggleSplit()
			view.wasSplit = true
		}
		view.saved, view.clipboard, view.gitHead, view.historyLabel = false, false, false, ""
		view.savedPane = 0
		view.docs = [2]*document.Document{current, doc}
		view.rawValues = [2]string{}
		view.values = [2]string{}
		view.starts = [2][]int{}
		view.revs = [2]uint64{}
		view.hasRevs = false
	} else {
		left := view.docs[0]
		if left == doc {
			return
		}
		view.docs[1] = doc
		if state.splitEnabled {
			state.paneDocs[1] = doc
			state.paneOwner[doc] = 1
			if left != nil {
				state.paneDocs[0] = left
				state.paneOwner[left] = 0
			}
		}
	}
	state.syncCompareActiveDocument(view)
	view.current = -1
	view.forceRefresh = true
	if !view.refresh() {
		state.notice = "Compare is unavailable for large documents"
		return
	}
	msg := state.tr("Updated comparison target: ", "已更新对比目标：") + doc.Name
	state.notice = msg
	state.showToast(msg)
	state.invalidator.Invalidate()
}

func (state *model) copyUnifiedCompareDiff(view *compareView) {
	if view == nil {
		return
	}
	if len(view.result.Hunks) == 0 {
		msg := state.tr("Files are identical", "文件内容完全一致")
		state.notice = msg
		state.showToast(msg)
		return
	}
	leftName, rightName := "left", "right"
	if view.docs[0] != nil {
		leftName = view.docs[0].Name
	}
	if view.docs[1] != nil {
		rightName = view.docs[1].Name
	}
	var b strings.Builder
	fmt.Fprintf(&b, "--- %s\n+++ %s\n", leftName, rightName)
	for _, hunk := range view.result.Hunks {
		b.WriteString(compare.FormatUnifiedHunk(view.values[0], view.values[1], view.starts[0], view.starts[1], hunk))
	}
	if err := writeCompareClipboard(b.String()); err != nil {
		state.notice = err.Error()
		return
	}
	msg := fmt.Sprintf(state.tr("Copied unified diff (%d blocks)", "已复制 Unified Diff（%d 个差异块）"), len(view.result.Hunks))
	state.notice = msg
	state.showToast(msg)
}

func (view *compareView) offset(side, line int) int {
	if line >= len(view.starts[side]) {
		return len(view.values[side])
	}
	return view.starts[side][line]
}

func (view *compareView) hunkOffset(side int) int {
	start, _ := view.result.Hunks[view.current].Range(side)
	return view.offset(side, start)
}

func inlineDiffSpans(lineText, peerText string) []text.Span {
	lineTrimmed := strings.TrimRight(lineText, "\r\n")
	peerTrimmed := strings.TrimRight(peerText, "\r\n")
	if lineTrimmed == peerTrimmed {
		return nil
	}
	prefix := 0
	limit := min(len(lineTrimmed), len(peerTrimmed))
	for prefix < limit && lineTrimmed[prefix] == peerTrimmed[prefix] {
		prefix++
	}
	// Back off if we split a UTF-8 multi-byte rune.
	for prefix > 0 && prefix < len(lineTrimmed) && lineTrimmed[prefix]&0xC0 == 0x80 {
		prefix--
	}
	suffix := 0
	for suffix < len(lineTrimmed)-prefix && suffix < len(peerTrimmed)-prefix &&
		lineTrimmed[len(lineTrimmed)-1-suffix] == peerTrimmed[len(peerTrimmed)-1-suffix] {
		suffix++
	}
	end := len(lineTrimmed) - suffix
	for end < len(lineTrimmed) && lineTrimmed[end]&0xC0 == 0x80 {
		end++
	}
	peerEnd := len(peerTrimmed) - (len(lineTrimmed) - end)
	if end <= prefix {
		return nil
	}
	if peerEnd <= prefix {
		return []text.Span{{Start: prefix, End: end}}
	}
	midLine := lineTrimmed[prefix:end]
	midPeer := peerTrimmed[prefix:peerEnd]
	// Pre-check byte complexity before allocating []rune and offset arrays on giant single-line payloads.
	if len(midLine) == 0 || len(midPeer) == 0 || len(midLine) > 65536 || len(midPeer) > 65536 || int64(len(midLine))*int64(len(midPeer)) > 65536*4 {
		return []text.Span{{Start: prefix, End: end}}
	}
	a := make([]rune, 0, len(midLine))
	offsets := make([]int, 0, len(midLine)+1)
	for pos, r := range midLine {
		a = append(a, r)
		offsets = append(offsets, pos)
	}
	offsets = append(offsets, len(midLine))
	b := []rune(midPeer)
	if len(a) == 0 || len(b) == 0 || len(a)*len(b) > 65536 {
		return []text.Span{{Start: prefix, End: end}}
	}
	cols := len(b) + 1
	dp := make([]int, (len(a)+1)*cols)
	for i := len(a) - 1; i >= 0; i-- {
		row := i * cols
		nextRow := (i + 1) * cols
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[row+j] = dp[nextRow+j+1] + 1
			} else {
				dp[row+j] = max(dp[nextRow+j], dp[row+j+1])
			}
		}
	}
	matched := make([]bool, len(a))
	for i, j := 0, 0; i < len(a) && j < len(b); {
		if a[i] == b[j] {
			matched[i] = true
			i++
			j++
		} else if dp[(i+1)*cols+j] >= dp[i*cols+j+1] {
			i++
		} else {
			j++
		}
	}
	var spans []text.Span
	for i := 0; i < len(a); {
		if matched[i] {
			i++
			continue
		}
		startI := i
		for i < len(a) && !matched[i] {
			i++
		}
		spans = append(spans, text.Span{
			Start: prefix + offsets[startI],
			End:   prefix + offsets[i],
		})
	}
	if len(spans) == 0 {
		return []text.Span{{Start: prefix, End: end}}
	}
	return spans
}

func (view *compareView) style(palette *themePalette) {
	if view.palette == palette {
		return
	}
	view.palette = palette
	for side := range view.values {
		layers := make([]components.CodeEditorMarkLayer, len(palette.diff)+1)
		for index, color := range palette.diff {
			layers[index].Color = color
			layers[index].Color.Alpha = 0.16
		}
		inlineSide := side
		if view.isPreview() && view.savedPane == 1 {
			inlineSide = 1 - side
		}
		layers[len(palette.diff)].Color = palette.diff[inlineSide]
		layers[len(palette.diff)].Color.Alpha = 0.36
		bars := view.bars[side][:0]
		for _, hunk := range view.result.Hunks {
			start, end := hunk.Range(side)
			peerStart, peerEnd := hunk.Range(1 - side)
			for line := start; line < end; line++ {
				kind := side
				if view.isPreview() && view.savedPane == 1 {
					kind = 1 - side
				}
				peerLine := -1
				if line-start < peerEnd-peerStart {
					kind = 2
					peerLine = peerStart + (line - start)
				}
				color := palette.diff[kind]
				bars = append(bars, components.CodeEditorGutterBar{Line: line, Fill: color, Stroke: color})
				from, to := view.offset(side, line), view.offset(side, line+1)
				if from < to {
					layers[kind].Spans = append(layers[kind].Spans, text.Span{Start: from, End: to})
					if peerLine >= 0 {
						pFrom, pTo := view.offset(1-side, peerLine), view.offset(1-side, peerLine+1)
						for _, span := range inlineDiffSpans(view.values[side][from:to], view.values[1-side][pFrom:pTo]) {
							layers[len(palette.diff)].Spans = append(layers[len(palette.diff)].Spans, text.Span{Start: from + span.Start, End: from + span.End})
						}
					}
				}
			}
		}
		view.marks[side], view.bars[side] = layers, bars
	}
}

func computeCompareUnchangedFolds(totalLines int, hunks []compare.Hunk, side, contextLines int) []components.CodeEditorFoldRange {
	if totalLines <= contextLines*2+2 {
		return nil
	}
	keep := make([]bool, totalLines)
	for _, h := range hunks {
		start, end := h.Range(side)
		lo := max(0, start-contextLines)
		hi := min(totalLines, max(start+1, end)+contextLines)
		for ln := lo; ln < hi; ln++ {
			keep[ln] = true
		}
	}
	var folds []components.CodeEditorFoldRange
	for ln := 0; ln < totalLines; {
		if keep[ln] {
			ln++
			continue
		}
		runStart := ln
		for ln < totalLines && !keep[ln] {
			ln++
		}
		runEnd := ln - 1
		if runEnd-runStart >= 2 {
			folds = append(folds, components.CodeEditorFoldRange{Header: runStart, LastLine: runEnd})
		}
	}
	return folds
}

func mergeSortedFoldRanges(existing, extra []components.CodeEditorFoldRange) []components.CodeEditorFoldRange {
	if len(extra) == 0 {
		return existing
	}
	combined := make([]components.CodeEditorFoldRange, 0, len(existing)+len(extra))
	combined = append(combined, existing...)
	combined = append(combined, extra...)
	slices.SortFunc(combined, func(a, b components.CodeEditorFoldRange) int {
		if a.Header != b.Header {
			return a.Header - b.Header
		}
		return a.LastLine - b.LastLine
	})
	merged := combined[:0]
	for _, cand := range combined {
		if cand.LastLine <= cand.Header {
			continue
		}
		if len(merged) > 0 && cand.Header <= merged[len(merged)-1].LastLine {
			merged[len(merged)-1].LastLine = max(merged[len(merged)-1].LastLine, cand.LastLine)
		} else {
			merged = append(merged, cand)
		}
	}
	return merged
}

func (view *compareView) decorate(snapshot *components.CodeEditorSnapshot, side int, palette *themePalette) {
	if snapshot.Value != view.values[side] {
		return
	}
	if len(view.bars[side]) > 0 {
		snapshot.MarkLayers = append(snapshot.MarkLayers, view.marks[side]...)
		decorations := components.CodeEditorDecorations{GutterWidth: 9, GutterBackground: palette.gutter, GutterBars: view.bars[side]}
		if current, ok := snapshot.Decorations.(*components.CodeEditorDecorations); ok {
			decorations.IndicatorLayers = current.IndicatorLayers
			decorations.GutterBars = append(slices.Clone(current.GutterBars), view.bars[side]...)
			sort.SliceStable(decorations.GutterBars, func(first, second int) bool {
				return decorations.GutterBars[first].Line < decorations.GutterBars[second].Line
			})
		}
		snapshot.Decorations = &decorations
	}
	if view.foldUnchanged {
		if !view.cachedFoldValid {
			view.cachedUnchanged[0] = computeCompareUnchangedFolds(len(view.starts[0]), view.result.Hunks, 0, 3)
			view.cachedUnchanged[1] = computeCompareUnchangedFolds(len(view.starts[1]), view.result.Hunks, 1, 3)
			view.cachedFoldValid = true
		}
		if extra := view.cachedUnchanged[side]; len(extra) > 0 {
			snapshot.FoldGutter = true
			snapshot.FoldedLines = mergeSortedFoldRanges(snapshot.FoldedLines, extra)
		}
	}
}
