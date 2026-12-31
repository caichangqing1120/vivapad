package main

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/drafttrash"
	"vivapad/internal/syntax"
	"vivapad/internal/themeimport"
)

func (state *model) paintEditor(canvas *gfx.Canvas, bounds gfx.Rect) {
	palette := state.palette()
	state.splitWidth = bounds.Width
	if view := state.activeComparison(); view != nil {
		if view.refresh() {
			state.paintComparison(canvas, bounds, view)
			return
		}
		state.clearComparison()
		state.notice = "Compare is unavailable for large documents"
	}
	if !state.splitEnabled {
		doc := state.space.Current()
		switch {
		case !state.shouldShowMarkdownPreview(doc):
			state.paintPane(canvas, bounds, 0, doc)
		case state.markdownPreviewOnly:
			state.paintMarkdownPreview(canvas, bounds, doc)
		default:
			state.paintMarkdownSplit(canvas, bounds, doc)
		}
		state.paintTabDragSplitOverlay(canvas, bounds)
		return
	}
	state.splitWidth = bounds.Width
	state.splitHeight = bounds.Height
	if state.splitHorizontal {
		posY := state.splitVerticalPosition(bounds.Height)
		topPane := gfx.Rect{X: bounds.X, Y: bounds.Y, Width: bounds.Width, Height: posY}
		divider := gfx.Rect{X: bounds.X, Y: bounds.Y + posY, Width: bounds.Width, Height: 8}
		bottomTabs := gfx.Rect{X: bounds.X, Y: divider.Y + 8, Width: bounds.Width, Height: tabHeight}
		bottomPane := gfx.Rect{X: bounds.X, Y: bottomTabs.Y + tabHeight, Width: bounds.Width, Height: max(40, bounds.Height-posY-8-tabHeight)}
		state.paintPane(canvas, topPane, 0, state.paneDocument(0))
		canvas.Fill(divider, palette.tabs)
		canvas.Fill(gfx.Rect{X: divider.X, Y: divider.Y + 3, Width: divider.Width, Height: 1}, palette.border)
		canvas.HitWithOptions(splitterID, divider, "Resize editor views", gfx.HitOptions{Role: gfx.RoleSlider, Cursor: gfx.PointerCursorResizeVertical})
		state.paintPaneTabs(canvas, 1, bottomTabs)
		state.paintPane(canvas, bottomPane, 1, state.paneDocument(1))
		state.syncScrollAfterPaint()
		state.paintTabDragSplitOverlay(canvas, bounds)
		return
	}
	position := state.splitPosition(bounds.Width)
	left := gfx.Rect{X: bounds.X, Y: bounds.Y, Width: position, Height: bounds.Height}
	right := gfx.Rect{X: bounds.X + position + 8, Y: bounds.Y, Width: bounds.Width - position - 8, Height: bounds.Height}
	state.paintPane(canvas, left, 0, state.paneDocument(0))
	divider := gfx.Rect{X: bounds.X + position, Y: bounds.Y, Width: 8, Height: bounds.Height}
	canvas.Fill(divider, palette.tabs)
	canvas.Fill(gfx.Rect{X: divider.X + 3, Y: divider.Y, Width: 1, Height: divider.Height}, palette.border)
	canvas.HitWithOptions(splitterID, divider, "Resize editor views", gfx.HitOptions{Role: gfx.RoleSlider, Cursor: gfx.PointerCursorResizeHorizontal})
	state.paintPane(canvas, right, 1, state.paneDocument(1))
	state.syncScrollAfterPaint()
	state.paintTabDragSplitOverlay(canvas, bounds)
}

func (state *model) paintTabDragSplitOverlay(canvas *gfx.Canvas, bounds gfx.Rect) {
	state.tabDropSplitZone = 0
	if !state.tabDragging || state.tabDragDoc == nil || bounds.Width < 320 || bounds.Height < 180 {
		return
	}
	px, py := state.tabDragX, state.tabDragY
	if px < bounds.X || px > bounds.X+bounds.Width || py < bounds.Y+28 || py > bounds.Y+bounds.Height {
		return
	}
	var dropRect gfx.Rect
	var label string
	if px >= bounds.X+bounds.Width*0.74 {
		state.tabDropSplitZone = 1
		dropRect = gfx.Rect{X: bounds.X + bounds.Width/2, Y: bounds.Y + 4, Width: bounds.Width/2 - 4, Height: bounds.Height - 8}
		label = state.tr("Release to Split Right", "松开以在右侧分屏打开")
	} else if py >= bounds.Y+bounds.Height*0.74 {
		state.tabDropSplitZone = 2
		dropRect = gfx.Rect{X: bounds.X + 4, Y: bounds.Y + bounds.Height/2, Width: bounds.Width - 8, Height: bounds.Height/2 - 4}
		label = state.tr("Release to Split Down", "松开以在下方上下分屏打开")
	} else {
		return
	}
	palette := state.palette()
	canvas.Rounded(dropRect, 10, gfx.RGBA(99, 102, 241, 0.14))
	canvas.RoundedBorder(dropRect, 10, 2, palette.accent, gfx.Color{})
	pillW := min(dropRect.Width-24, max(160, canvas.TextWidthWeight(label, 12.5, gfx.WeightSemibold)+34))
	pillH := float32(34)
	pill := gfx.Rect{
		X:      dropRect.X + (dropRect.Width-pillW)/2,
		Y:      dropRect.Y + (dropRect.Height-pillH)/2,
		Width:  pillW,
		Height: pillH,
	}
	canvas.Elevate(pill, 17, gfx.ShadowMD)
	canvas.RoundedBorder(pill, 17, 1, palette.accent, palette.popup)
	canvas.LabelCenter(label, pill, gfx.TextStyle{Size: 12.5, Weight: gfx.WeightSemibold, Color: palette.text})
}

func singleEditPlainASCII(editor *text.Editor, cursor, revision uint64, value string) (bool, bool) {
	edits, next, complete := editor.EditsSince(cursor, nil)
	if !complete || next != revision || len(edits) != 1 {
		return false, false
	}
	edit := edits[0]
	if edit.Start < 0 || edit.Inserted < 0 || edit.Start > len(value) || edit.Inserted > len(value)-edit.Start {
		return false, false
	}
	return lightweightPlainASCII(value[edit.Start : edit.Start+edit.Inserted]), true
}

func (state *model) cachedLightweightPlainASCII(doc *document.Document, value string) bool {
	if doc == nil || doc.Editor == nil {
		return lightweightPlainASCII(value)
	}
	revision := doc.Editor.TrackEdits()
	_, composing := doc.Editor.Composition()
	if composing || state.provisional.doc == doc {
		delete(state.lightweightPlainCache, doc)
		return lightweightPlainASCII(value)
	}
	cached, ok := state.lightweightPlainCache[doc]
	if ok && cached.editor == doc.Editor && cached.revision == revision {
		return cached.plain
	}
	plain, usable := false, false
	if ok && cached.editor == doc.Editor && cached.plain {
		plain, usable = singleEditPlainASCII(doc.Editor, cached.revision, revision, value)
	}
	if !usable {
		plain = lightweightPlainASCII(value)
	}
	if state.lightweightPlainCache == nil {
		state.lightweightPlainCache = make(map[*document.Document]lightweightPlainCacheEntry)
	}
	entry := lightweightPlainCacheEntry{editor: doc.Editor, revision: revision, plain: plain}
	if cached.editor == doc.Editor && cached.revision == revision && cached.hasGridSafe {
		entry.gridSafe, entry.hasGridSafe = cached.gridSafe, true
	}
	state.lightweightPlainCache[doc] = entry
	return plain
}

// lightweightGridSafe reports whether a document can use the monospace grid
// without native bidi shaping. CJK, Hangul, Kana and their punctuation have
// stable cell widths. Combining, emoji, RTL and other scripts stay on the
// shaped path for correct clusters and directionality.
func lightweightGridSafe(value string) bool {
	for _, r := range value {
		switch {
		case r == '\t' || r == '\n' || r == '\r' || r >= 0x20 && r <= 0x7e:
			continue
		case r >= 0x3000 && r <= 0x303f,
			r >= 0x3040 && r <= 0x30ff,
			r >= 0x3100 && r <= 0x312f,
			r >= 0x3130 && r <= 0x318f,
			r >= 0x3400 && r <= 0x4dbf,
			r >= 0x4e00 && r <= 0x9fff,
			r >= 0xac00 && r <= 0xd7af,
			r >= 0xf900 && r <= 0xfaff,
			r >= 0xff00 && r <= 0xffef,
			r >= 0x20000 && r <= 0x2ffff:
			continue
		default:
			return false
		}
	}
	return true
}

func (state *model) cachedLightweightGridSafe(doc *document.Document, value string) bool {
	if doc == nil || doc.Editor == nil {
		return lightweightGridSafe(value)
	}
	revision := doc.Editor.TrackEdits()
	_, composing := doc.Editor.Composition()
	if composing || state.provisional.doc == doc {
		delete(state.lightweightPlainCache, doc)
		return lightweightGridSafe(value)
	}
	cached, ok := state.lightweightPlainCache[doc]
	if ok && cached.editor == doc.Editor && cached.revision == revision && cached.hasGridSafe {
		return cached.gridSafe
	}
	gridSafe := cached.plain || lightweightGridSafe(value)
	if state.lightweightPlainCache == nil {
		state.lightweightPlainCache = make(map[*document.Document]lightweightPlainCacheEntry)
	}
	cached.editor, cached.revision, cached.gridSafe, cached.hasGridSafe = doc.Editor, revision, gridSafe, true
	state.lightweightPlainCache[doc] = cached
	return gridSafe
}

func (state *model) shouldUseShapedEditor(doc *document.Document, value string) bool {
	if doc == nil || doc.RTL {
		return true
	}
	if doc.Lightweight() && !state.fontLigatures && state.cachedLightweightGridSafe(doc, value) {
		return false
	}
	if (doc.Lightweight() || !state.fontLigatures || len(value) >= plainASCIICacheThresholdBytes) && state.cachedLightweightPlainASCII(doc, value) {
		return false
	}
	return true
}

func (state *model) advanceSmoothWheel(canvas *gfx.Canvas, pane int) {
	if pane < 0 || pane > 1 || !state.wheelSmooth[pane].Active() {
		return
	}
	now := time.Now()
	if state.clock != nil {
		now = state.clock()
	}
	delta, active := state.wheelSmooth[pane].Step(now)
	if delta != 0 {
		_ = state.codeEditorForPane(pane).Scroll(gfx.ScrollEvent{
			DeltaY:    delta,
			Precise:   true,
			Modifiers: state.wheelSmoothModifiers[pane],
		})
		state.syncScrollFrom(pane)
	}
	if active {
		canvas.RequestFrame()
	} else {
		state.wheelSmoothModifiers[pane] = 0
	}
}

func (state *model) paintPane(canvas *gfx.Canvas, bounds gfx.Rect, pane int, doc *document.Document) {
	if state.isCSVTableActive(doc) {
		state.paintCSVTable(canvas, bounds, pane, doc)
		return
	}
	if doc.LargeFile() != nil {
		state.paintLargePane(canvas, bounds, pane, doc)
		return
	}
	palette := state.palette()
	paneReadOnly := state.isReadOnlyForPaint(doc)
	if paneReadOnly {
		state.cancelDocumentComposition(doc)
	}
	theme := state.editorTheme()
	// ScrollArea uses Border for the thumb; Input and Ring keep the editor borderless.
	theme.Border = palette.muted
	fontSize := state.paneFontSize(pane)
	theme.Metrics.RadiusControl, theme.Metrics.FontSizeM = 0, float32(fontSize)
	value := state.cachedDocText(doc)
	// A live preedit is not committed source. Painting must not settle the
	// edit-tracked indicator groups (fold regions, hidden lines, Find Mark
	// spans, user styles) from the transient final text; the terminal event
	// settles them exactly once on a later paint.
	provisional := state.provisional.doc == doc
	regions, hidden := state.foldCache[doc].regions, state.hiddenLines[doc]
	if !provisional {
		if len(value) >= asyncFoldThresholdBytes || doc.Lightweight() {
			regions = state.asyncFoldRegions(doc, state.languageFor(doc), value)
		} else {
			regions = state.foldRegions(doc)
		}
		hidden = state.hiddenRanges(doc)
		state.revealHiddenCaret(doc)
		state.syncFindMarks(doc)
	}
	selection := doc.Editor.Selection()
	composition, composing := doc.Editor.Composition()
	id, barID, horizontalID := editorID, scrollbarID, horizontalBarID
	if pane == 1 {
		id, barID, horizontalID = rightEditorID, rightScrollbarID, rightHorizontalID
	}
	representations := state.codeRepresentations()
	if (doc.Lightweight() || len(value) >= plainASCIICacheThresholdBytes) && state.cachedLightweightPlainASCII(doc, value) {
		representations = nil
	}
	state.advanceSmoothWheel(canvas, pane)
	showEmptyLaunchpad := !state.splitEnabled && !state.distractionFree && !state.postIt.active &&
		len(state.space.Documents) == 1 && state.space.IsSoleBlankUntitled() && doc.Editor.RuneCount() == 0 &&
		!state.editorCommandFocusBlocked() && state.commandPalette == nil
	snapshot := components.CodeEditorSnapshot{
		ID: id, Label: "Text editor", Value: value,
		ShapedBidi: state.shouldUseShapedEditor(doc, value), Direction: editorDirection(doc),
		ReadOnly:       paneReadOnly,
		MarkerGutter:   true,
		ShowCaret:      selection.Start == selection.End,
		Caret:          doc.Editor.ByteOffset(doc.Editor.Caret()),
		CaretColor:     palette.accent,
		SelectionStart: doc.Editor.ByteOffset(selection.Start), SelectionEnd: doc.Editor.ByteOffset(selection.End),
		FontSize: float32(fontSize), TabWidth: state.tabWidth, Wrap: state.wrap, LineNumbers: state.showLineNumbers,
		CurrentLine: !showEmptyLaunchpad, MatchBrackets: true,
		ShowWhitespace: state.showWhitespace, ShowEOL: state.showEOL, ShowIndentGuides: state.showIndentGuides && !doc.Lightweight(), ShowWrapSymbol: state.showWrapSymbol, InvisibleColor: palette.invisible,
		Representations: representations,
		MonoFace:        state.editorMonoFace(),
		ScrollbarID:     barID, HorizontalScrollbarID: horizontalID,
		Language: state.languageFor(doc), Highlight: state.syntax.Highlight,
	}
	if snapshot.Language == ".nfo" {
		snapshot.MonoFace, snapshot.Highlight = gfx.MonoClassic, nil
	}
	if state.rainbowCSV && (strings.EqualFold(snapshot.Language, ".csv") || strings.EqualFold(snapshot.Language, ".tsv")) {
		suffix := ":rainbow-light"
		if state.renderTheme != syntax.ClassicLight {
			suffix = ":rainbow-dark"
		}
		snapshot.Language = strings.ToLower(snapshot.Language) + suffix
	}
	language, _ := syntax.LanguageByMode(snapshot.Language)
	if (doc.Lightweight() || int64(len(value)) >= document.LightweightThreshold) && snapshot.Language != "" && snapshot.Language != ".nfo" {
		delete(state.lineHighlighters, doc)
		async := state.asyncHighlighters[doc]
		if async == nil {
			if state.asyncHighlighters == nil {
				state.asyncHighlighters = make(map[*document.Document]*syntax.AsyncLineHighlighter)
			}
			async = syntax.NewAsyncLineHighlighter(snapshot.Language, &state.syntax, state.invalidator.Invalidate)
			state.asyncHighlighters[doc] = async
		}
		async.UpdateWithEditor(snapshot.Language, doc.Editor, value)
		snapshot.Highlight = nil
		snapshot.HighlightLine = async.HighlightLine
	} else {
		if async := state.asyncHighlighters[doc]; async != nil {
			async.Close()
			delete(state.asyncHighlighters, doc)
		}
		if hl := syntax.DefaultRegistry().Acquire(snapshot.Language, state.lineHighlighters[doc], &state.syntax); hl != nil {
			if state.lineHighlighters == nil {
				state.lineHighlighters = make(map[*document.Document]syntax.LineHighlighter)
			}
			state.lineHighlighters[doc] = hl
			snapshot.HighlightLine = hl.ForText(value)
		} else {
			delete(state.lineHighlighters, doc)
		}
	}
	state.applyUDLHighlight(doc, &snapshot)
	var styleTokens map[gfx.Color]gfx.Color
	if state.editorStyle != nil {
		styleTokens = state.editorStyle.tokens
	}
	styleTokens = state.mergedCustomStyleTokens(styleTokens)
	state.renderTheme.ApplyColors(snapshot.Language, &snapshot, styleTokens)
	if language.Mode == ".ans" {
		background := state.ansiBackgrounds[doc]
		if background == nil {
			if state.ansiBackgrounds == nil {
				state.ansiBackgrounds = make(map[*document.Document]*syntax.ANSIBackground)
			}
			background = new(syntax.ANSIBackground)
			state.ansiBackgrounds[doc] = background
		}
		snapshot.MarkLayers = background.AppendLayers(value, snapshot.MarkLayers)
	} else {
		delete(state.ansiBackgrounds, doc)
	}
	state.applyChangeDecorations(&snapshot, doc)
	state.paintRectangleSelection(&snapshot, doc, pane)
	state.paintMultiSelection(&snapshot, doc, pane)
	foldScope, hideScope, badgeScope := leftFoldScope, hideLineScope, leftFoldBadgeScope
	if pane == 1 {
		foldScope, hideScope, badgeScope = rightFoldScope, rightHideLineScope, rightFoldBadgeScope
	}
	if len(regions) != 0 || len(hidden) != 0 {
		snapshot.FoldGutter = true
		if provisional {
			snapshot.FoldedLines = provisionalFoldRanges(regions, hidden, state.folded[doc])
		} else {
			snapshot.FoldedLines = state.visualFoldRanges(doc)
		}
		for _, region := range regions {
			marker := components.CodeEditorFoldMarker{
				Line: region.Header, ID: foldScope.At(region.Header), Collapsed: state.folded[doc][region.Header],
			}
			if marker.Collapsed {
				marker.PlaceholderID = badgeScope.At(region.Header)
			}
			snapshot.FoldMarkers = append(snapshot.FoldMarkers, marker)
		}
		for _, group := range hidden {
			header := group.Start - 1
			snapshot.FoldMarkers = slices.DeleteFunc(snapshot.FoldMarkers, func(marker components.CodeEditorFoldMarker) bool { return marker.Line == header })
			snapshot.FoldMarkers = append(snapshot.FoldMarkers, components.CodeEditorFoldMarker{
				Line: header, ID: hideScope.At(header), PlaceholderID: badgeScope.At(header), Collapsed: true, Label: "Show hidden lines",
			})
		}
		slices.SortFunc(snapshot.FoldMarkers, func(left, right components.CodeEditorFoldMarker) int { return left.Line - right.Line })
	}
	if doc.LineEnding() == document.CRLF {
		snapshot.EOLLabel = "CRLF"
	} else if doc.LineEnding() == document.CR {
		snapshot.EOLLabel = "CR"
	} else {
		snapshot.EOLLabel = "LF"
	}
	if state.showEOL {
		state.eolLabels[pane] = doc.EOLLabels(state.eolLabels[pane])
		snapshot.EOLLabels = state.eolLabels[pane]
	}
	var bookmarks []int
	if state.provisional.doc == doc {
		// A live preedit has not yet committed its line mapping. Painting the
		// pre-composition lines keeps bookmarks from walking on every frame.
		if stored := state.bookmarks[doc]; stored != nil {
			bookmarks = stored.lines
		}
	} else {
		bookmarks = state.bookmarkLines(doc)
	}
	for _, line := range bookmarks {
		snapshot.GutterMarkers = append(snapshot.GutterMarkers, components.CodeEditorGutterMarker{Line: line, Color: palette.bookmark})
	}
	if state.wb != nil {
		for _, dec := range state.wb.Decorations(documentDecorationKey(doc)) {
			if dec.Line <= 0 {
				continue
			}
			col, ok := themeimport.ParseHex(dec.Color)
			if !ok {
				col = palette.accent
			}
			snapshot.GutterMarkers = append(snapshot.GutterMarkers, components.CodeEditorGutterMarker{
				Line:  dec.Line - 1,
				Color: col,
			})
		}
	}
	if len(snapshot.GutterMarkers) == 0 {
		snapshot.MarkerGutter = false
	}
	for style, color := range palette.tokenMarks {
		var spans []text.Span
		if provisional {
			if stored := state.styledMarks[doc]; stored != nil && style < len(stored.styles) {
				spans = stored.styles[style]
			}
		} else {
			spans = state.styleSpans(doc, style)
		}
		if len(spans) != 0 {
			if state.renderTheme == syntax.ClassicLight {
				color.Alpha = 100.0 / 255
			}
			snapshot.MarkLayers = append(snapshot.MarkLayers, components.CodeEditorMarkLayer{Spans: spans, Color: color})
		}
	}
	if state.incrementOpen && state.incrementHighlight && doc == state.space.Current() {
		snapshot.Marks = state.incrementMatches
		snapshot.CurrentMark = text.Span{Start: snapshot.SelectionStart, End: snapshot.SelectionEnd}
	} else if state.searchOpen && doc == state.space.Current() {
		snapshot.Marks = state.searchMarks()
		snapshot.CurrentMark = text.Span{Start: snapshot.SelectionStart, End: snapshot.SelectionEnd}
		if snapshot.CurrentMark.Start == snapshot.CurrentMark.End && state.liveSearchDoc == doc && state.liveSearchMark.End > state.liveSearchMark.Start {
			snapshot.CurrentMark = state.liveSearchMark
			if state.renderTheme != syntax.ClassicLight {
				liveCol := palette.accent
				liveCol.Alpha = 0.35
				snapshot.MarkLayers = append(snapshot.MarkLayers, components.CodeEditorMarkLayer{Spans: []text.Span{state.liveSearchMark}, Color: liveCol})
			}
		}
	} else if state.markedDocument == doc {
		snapshot.MarkLayers = append(snapshot.MarkLayers, components.CodeEditorMarkLayer{Spans: state.markedSpans, Color: palette.findMark})
	}
	if state.renderTheme != syntax.ClassicLight && len(snapshot.Marks) > 0 {
		snapshot.MarkLayers = append(snapshot.MarkLayers, components.CodeEditorMarkLayer{Spans: snapshot.Marks, Color: palette.findMatch})
		snapshot.Marks = nil
	}
	if composing {
		snapshot.CompositionStart = doc.Editor.ByteOffset(composition.Start)
		snapshot.CompositionEnd = doc.Editor.ByteOffset(composition.End)
	}
	if view := state.activeComparison(); view != nil && view.docs[pane] == doc {
		view.decorate(&snapshot, pane, palette)
	}
	bounds = state.paintTokenMarkerBar(canvas, bounds, pane, doc, value, provisional)
	editorBounds := bounds
	showOverviewRuler := bounds.Width >= 220 && bounds.Height >= 60 && !showEmptyLaunchpad && !state.distractionFree
	var rulerBounds gfx.Rect
	if showOverviewRuler {
		editorBounds.Width = max(40, bounds.Width-overviewRulerWidth)
		rulerBounds = gfx.Rect{X: editorBounds.X + editorBounds.Width, Y: bounds.Y, Width: overviewRulerWidth, Height: bounds.Height}
	}
	ed := state.codeEditorForPane(pane)
	ed.Paint(canvas, theme, editorBounds, snapshot)
	if showOverviewRuler {
		state.paintOverviewRuler(canvas, rulerBounds, pane, doc, value, ed, snapshot, bookmarks)
	}
	if s := state.docSession(doc); s != nil && s.pendingFollowBottom {
		s.pendingFollowBottom = false
		ed.SetScrollY(ed.MaxScrollY())
	}
	decorationLane := float32(0)
	if dec, ok := snapshot.Decorations.(*components.CodeEditorDecorations); ok && dec != nil && dec.GutterWidth > 0 {
		decorationLane = dec.GutterWidth
	}
	state.paintStickyScroll(canvas, editorBounds, pane, doc, value, snapshot.FoldGutter || len(snapshot.FoldMarkers) > 0, snapshot.MarkerGutter || len(snapshot.GutterMarkers) > 0, decorationLane)
	for _, marker := range snapshot.FoldMarkers {
		if !canvas.Clicked(marker.ID) && !canvas.Clicked(marker.PlaceholderID) {
			continue
		}
		if marker.ID.Scope() == hideScope {
			state.showHiddenLines(doc, marker.Line)
		} else {
			state.toggleFold(doc, marker.Line)
		}
		break
	}
	if showEmptyLaunchpad {
		state.paintEmptyEditorWatermark(canvas, editorBounds)
	}
	if state.monitors[doc] != nil && state.monitorPaused[doc] && editorBounds.Width >= 220 && editorBounds.Height >= 80 {
		pillText := state.tr("↓ Tail paused · Jump to bottom", "↓ 已暂停跟随 · 回到底部")
		pillW := min(editorBounds.Width-24, canvas.TextWidth(pillText, 11)+24)
		pill := gfx.Rect{X: editorBounds.X + editorBounds.Width - pillW - 18, Y: editorBounds.Y + editorBounds.Height - 40, Width: pillW, Height: 28}
		canvas.Rounded(gfx.Rect{X: pill.X, Y: pill.Y + 2, Width: pill.Width, Height: pill.Height + 1}, 14, gfx.RGBA(0, 0, 0, 0.16))
		bg := palette.accent
		if canvas.Hovered() == smallFollowResumeID {
			bg = palette.pin
		}
		fg := palette.activeTab
		if state.renderTheme != syntax.ClassicLight {
			fg = palette.editorBackground
		}
		canvas.Rounded(pill, 14, bg)
		canvas.LabelCenter(pillText, pill, gfx.TextStyle{Size: 11, Weight: gfx.WeightSemibold, Color: fg})
		if hitButton(canvas, smallFollowResumeID, pill, pillText) {
			state.resumeMonitoringFollow(doc)
		}
	} else {
		state.paintSmartOverlays(canvas, editorBounds, pane, doc, value)
	}
}

var smallFollowResumeID = tree.ID(page, "small-follow-resume")

var closeHeaderCloseID = tree.ID(page, "close-header-close")

func (state *model) paintCloseDialog(canvas *gfx.Canvas, size gfx.Size) {
	palette := state.palette()
	if state.pendingClose >= len(state.space.Documents) {
		state.pendingClose = -1
		return
	}
	doc := state.space.Documents[state.pendingClose]
	width := min(float32(430), size.Width-32)
	height := float32(168)
	closeTitle := fmt.Sprintf(state.tr("Save changes to %s?", "保存对 %s 的修改？"), state.localizedUntitledName(doc))
	shell, closeShell, closed := state.beginModalShell(canvas, size, modalShellSpec{
		EscapeID:      cancelCloseID,
		HeaderCloseID: closeHeaderCloseID,
		BackdropLabel: state.preferenceText("Save changes dialog"),
		Title:         closeTitle,
		Width:         width,
		Height:        height,
		OnClose:       state.cancelClose,
	})
	if closed {
		return
	}
	defer closeShell()
	x, y := shell.X, shell.Y
	bodyText := state.tr("Your unsaved changes to this file will be lost if you discard them.", "放弃后，对该文件未保存的修改将丢失。")
	if doc.Path == "" && doc.Editor != nil {
		rawLen := len(doc.Editor.String())
		switch {
		case state.draftTrashStore != nil && state.draftTrashStore.AtCapacity():
			bodyText = state.tr("The draft trash is full. Discard may replace the oldest draft and keeps up to 256 KiB.", "草稿箱已满。放弃可能替换最早的草稿，当前草稿最多保留 256 KiB。")
		case rawLen > drafttrash.MaxEntryBytes:
			bodyText = state.tr("Exceeds 256 KiB trash limit: discarding only keeps the first 256 KiB. Save to keep everything.", "超过 256 KiB 草稿箱上限：放弃后仅保留前 256 KiB，完整保留请先保存。")
		case state.draftTrashPath == "" && state.sessionPath == "":
			bodyText = state.tr("Closed Drafts Trash storage is unavailable; discarding permanently loses changes.", "草稿箱存储不可用，放弃后修改将永久丢失。")
		default:
			bodyText = state.tr("Discarding moves this draft to Closed Drafts Trash (kept for 7 days, up to 256 KiB).", "放弃后移入已关闭草稿箱（保留 7 天，单条上限 256 KiB）。")
		}
	}
	for i, line := range canvas.WrapLines(nil, bodyText, state.interfaceSize(12), gfx.WeightRegular, width-40, 2) {
		state.interfaceLabel(canvas, line, gfx.Rect{X: x + 20, Y: y + 54 + float32(i)*19, Width: width - 40, Height: 20}, palette.muted, 12)
	}
	btnY := y + height - 46
	cancelLabel := state.tr("Cancel", "取消")
	discardLabel := state.tr("Discard", "放弃")
	saveLabel := state.tr("Save", "保存")
	cancelW := max(float32(76), state.settingsButtonWidth(canvas, cancelLabel))
	discardW := max(float32(76), state.settingsButtonWidth(canvas, discardLabel))
	saveW := max(float32(76), state.settingsButtonWidth(canvas, saveLabel))
	saveX := x + width - 20 - saveW
	discardX := saveX - 8 - discardW
	cancelX := discardX - 8 - cancelW
	if state.paintDialogButton(canvas, cancelCloseID, gfx.Rect{X: cancelX, Y: btnY, Width: cancelW, Height: 30}, cancelLabel, false, false) {
		state.cancelClose()
	}
	if state.paintDialogButton(canvas, discardID, gfx.Rect{X: discardX, Y: btnY, Width: discardW, Height: 30}, discardLabel, false, false) {
		state.finishClose(true)
	}
	if state.paintDialogButton(canvas, saveCloseID, gfx.Rect{X: saveX, Y: btnY, Width: saveW, Height: 30}, saveLabel, true, false) {
		canvas.AfterPaint(func() { state.finishClose(false) })
	}
}

// provisionalFoldRanges renders the fold geometry a live preedit has not
// committed: the cached regions and manually hidden ranges at their
// pre-composition positions instead of re-deriving them from the transient
// text. The terminal event replaces this with visualFoldRanges on a later
// paint.
func provisionalFoldRanges(regions []syntax.FoldRegion, hidden []hiddenLineRange, folded map[int]bool) []components.CodeEditorFoldRange {
	var ranges []components.CodeEditorFoldRange
	lastEnd := -1
	for _, region := range regions {
		if folded[region.Header] && region.Header > lastEnd {
			ranges = append(ranges, components.CodeEditorFoldRange{Header: region.Header, LastLine: region.LastLine})
			lastEnd = region.LastLine
		}
	}
	for _, group := range hidden {
		ranges = append(ranges, components.CodeEditorFoldRange{Header: group.Start - 1, LastLine: group.End})
	}
	slices.SortFunc(ranges, func(left, right components.CodeEditorFoldRange) int { return left.Header - right.Header })
	merged := ranges[:0]
	for _, candidate := range ranges {
		if len(merged) != 0 && candidate.Header <= merged[len(merged)-1].LastLine {
			merged[len(merged)-1].LastLine = max(merged[len(merged)-1].LastLine, candidate.LastLine)
		} else {
			merged = append(merged, candidate)
		}
	}
	return merged
}
