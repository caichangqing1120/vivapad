package main

import (
	"cmp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
)

const (
	addCursorAboveCommand     = "Add Cursor Above"
	addCursorBelowCommand     = "Add Cursor Below"
	addCursorsLineEndsCommand = "Add Cursors to Line Ends"
)

type multiSelectionState struct {
	doc      *document.Document
	value    string
	ranges   []text.Range
	reversed []bool
	active   bool
}

func (state *model) syncMultiSelection(pane int, doc *document.Document) {
	selected := &state.multiSelections[pane]
	if selected.active && (selected.doc != doc || selected.value != doc.Editor.String() ||
		pane == state.activePane && len(selected.ranges) != 0 && doc.Editor.Selection() != selected.ranges[len(selected.ranges)-1]) {
		*selected = multiSelectionState{}
	}
}

func (state *model) exitMultiSelection(pane int) bool {
	doc := state.paneDocument(pane)
	state.syncMultiSelection(pane, doc)
	rectangle := state.rectangles[pane]
	if doc.Editor.CompositionActive() || !state.multiSelections[pane].active &&
		(rectangle.doc != doc || rectangle.value != doc.Editor.String() || !rectangle.active && !rectangle.pending) {
		return false
	}
	state.multiSelections[pane] = multiSelectionState{}
	state.rectangles[pane] = rectangleSelection{}
	state.altEditorGesture = altEditorGesture{}
	doc.Editor.MoveTo(doc.Editor.Caret(), false)
	if state.macroRecording {
		state.cancelMacroUnsupported("exit multi-selection")
	}
	return true
}

func multiMovementForKey(key gfx.Key) app.TextCommand {
	switch key {
	case gfx.KeyLeft:
		return app.TextMoveLeft
	case gfx.KeyRight:
		return app.TextMoveRight
	case gfx.KeyHome:
		return app.TextMoveLineStart
	case gfx.KeyEnd:
		return app.TextMoveLineEnd
	}
	return 0
}

func multiMovementForKeyEvent(event gfx.KeyEvent) app.TextCommand {
	extend := event.Modifiers&gfx.ModifierShift != 0
	wordMod := event.Modifiers&gfx.ModifierControl != 0
	if runtime.GOOS == "darwin" {
		wordMod = event.Modifiers&gfx.ModifierAlt != 0
	}
	otherMods := event.Modifiers &^ (gfx.ModifierShift | gfx.ModifierControl | gfx.ModifierAlt)
	if otherMods != 0 {
		// On macOS Cmd+Left/Right moves to line start/end.
		if runtime.GOOS == "darwin" && otherMods == gfx.ModifierMeta && !wordMod {
			switch event.Key {
			case gfx.KeyLeft:
				if extend {
					return app.TextMoveLineStartAndModifySelection
				}
				return app.TextMoveLineStart
			case gfx.KeyRight:
				if extend {
					return app.TextMoveLineEndAndModifySelection
				}
				return app.TextMoveLineEnd
			}
		}
		return 0
	}
	if !wordMod && (event.Modifiers&gfx.ModifierAlt != 0 || event.Modifiers&gfx.ModifierControl != 0) {
		return 0
	}
	switch event.Key {
	case gfx.KeyLeft:
		if wordMod {
			if extend {
				return app.TextMoveWordLeftAndModifySelection
			}
			return app.TextMoveWordLeft
		}
		if extend {
			return app.TextMoveLeftAndModifySelection
		}
		return app.TextMoveLeft
	case gfx.KeyRight:
		if wordMod {
			if extend {
				return app.TextMoveWordRightAndModifySelection
			}
			return app.TextMoveWordRight
		}
		if extend {
			return app.TextMoveRightAndModifySelection
		}
		return app.TextMoveRight
	case gfx.KeyHome:
		if wordMod {
			return 0
		}
		if extend {
			return app.TextMoveLineStartAndModifySelection
		}
		return app.TextMoveLineStart
	case gfx.KeyEnd:
		if wordMod {
			return 0
		}
		if extend {
			return app.TextMoveLineEndAndModifySelection
		}
		return app.TextMoveLineEnd
	}
	return 0
}

func (state *model) moveMultiSelection(pane int, movement app.TextCommand) bool {
	var extend bool
	switch movement {
	case app.TextMoveLeft, app.TextMoveRight, app.TextMoveWordLeft, app.TextMoveWordRight, app.TextMoveLineStart, app.TextMoveLineEnd:
		extend = false
	case app.TextMoveLeftAndModifySelection, app.TextMoveRightAndModifySelection,
		app.TextMoveWordLeftAndModifySelection, app.TextMoveWordRightAndModifySelection,
		app.TextMoveLineStartAndModifySelection, app.TextMoveLineEndAndModifySelection:
		extend = true
	default:
		return false
	}
	doc := state.paneDocument(pane)
	state.syncMultiSelection(pane, doc)
	selected := &state.multiSelections[pane]
	if !selected.active || doc.Editor.CompositionActive() {
		return false
	}
	carets := make([]text.Range, 0, len(selected.ranges))
	revs := make([]bool, 0, len(selected.ranges))
	mainCaret := doc.Editor.Caret()
	for index, selection := range selected.ranges {
		rev := index < len(selected.reversed) && selected.reversed[index]
		if index == len(selected.ranges)-1 && selection.Start != selection.End {
			rev = mainCaret == selection.Start
		}
		if rev {
			selection.Start, selection.End = selection.End, selection.Start
		}
		doc.Editor.SetSelection(selection)
		switch movement {
		case app.TextMoveLeft, app.TextMoveLeftAndModifySelection:
			doc.Editor.MoveLeft(extend)
		case app.TextMoveRight, app.TextMoveRightAndModifySelection:
			doc.Editor.MoveRight(extend)
		case app.TextMoveWordLeft, app.TextMoveWordLeftAndModifySelection:
			doc.Editor.MoveWord(false, extend)
		case app.TextMoveWordRight, app.TextMoveWordRightAndModifySelection:
			doc.Editor.MoveWord(true, extend)
		case app.TextMoveLineStart, app.TextMoveLineStartAndModifySelection:
			doc.Editor.MoveLineBoundary(false, extend)
		case app.TextMoveLineEnd, app.TextMoveLineEndAndModifySelection:
			doc.Editor.MoveLineBoundary(true, extend)
		}
		nextSel := doc.Editor.Selection()
		nextRev := nextSel.Start != nextSel.End && doc.Editor.Caret() == nextSel.Start
		carets = append(carets, nextSel)
		revs = append(revs, nextRev)
	}
	selected.ranges, selected.reversed = uniqueMultiSelections(carets, revs)
	if len(selected.ranges) > 0 {
		last := selected.ranges[len(selected.ranges)-1]
		if len(selected.reversed) == len(selected.ranges) && selected.reversed[len(selected.ranges)-1] {
			doc.Editor.SetSelection(text.Range{Start: last.End, End: last.Start})
		} else {
			doc.Editor.SetSelection(last)
		}
	}
	if state.macroRecording {
		state.cancelMacroUnsupported("multi-selection movement")
	}
	return true
}

func uniqueMultiSelections(ranges []text.Range, reversed []bool) ([]text.Range, []bool) {
	seen := make(map[text.Range]struct{}, len(ranges))
	outR := make([]text.Range, 0, len(ranges))
	outRev := make([]bool, 0, len(ranges))
	for i := len(ranges) - 1; i >= 0; i-- {
		r := ranges[i]
		if _, dup := seen[r]; dup {
			continue
		}
		seen[r] = struct{}{}
		outR = append(outR, r)
		rev := i < len(reversed) && reversed[i]
		outRev = append(outRev, rev)
	}
	slices.Reverse(outR)
	slices.Reverse(outRev)
	return outR, outRev
}

func (state *model) moveMultiSelectionVertical(pane int, up, extend bool) bool {
	doc := state.paneDocument(pane)
	state.syncMultiSelection(pane, doc)
	selected := &state.multiSelections[pane]
	if !selected.active || doc.Editor.CompositionActive() {
		return false
	}
	value := selected.value
	lineStarts := []int{0}
	for i := 0; i < len(value); i++ {
		if value[i] == '\n' {
			lineStarts = append(lineStarts, i+1)
		}
	}
	lineCount := len(lineStarts)
	lineRuneBounds := func(line int) (startRune, endRune int) {
		sb := lineStarts[line]
		eb := len(value)
		if line+1 < lineCount {
			eb = lineStarts[line+1] - 1
			if eb > sb && value[eb-1] == '\r' {
				eb--
			}
		}
		return doc.Editor.RuneIndex(sb), doc.Editor.RuneIndex(eb)
	}
	moveRuneVert := func(runePos int) int {
		bOff := doc.Editor.ByteOffset(runePos)
		line := sort.SearchInts(lineStarts, bOff+1) - 1
		if line < 0 {
			line = 0
		}
		curStart, _ := lineRuneBounds(line)
		col := runePos - curStart
		targetLine := line + 1
		if up {
			targetLine = line - 1
		}
		if targetLine < 0 {
			return 0
		}
		if targetLine >= lineCount {
			return doc.Editor.RuneCount()
		}
		tStart, tEnd := lineRuneBounds(targetLine)
		return min(tStart+col, tEnd)
	}
	carets := make([]text.Range, 0, len(selected.ranges))
	revs := make([]bool, 0, len(selected.ranges))
	mainCaret := doc.Editor.Caret()
	for idx, sel := range selected.ranges {
		rev := idx < len(selected.reversed) && selected.reversed[idx]
		if idx == len(selected.ranges)-1 && sel.Start != sel.End {
			rev = mainCaret == sel.Start
		}
		anchor, caret := sel.Start, sel.End
		if rev {
			anchor, caret = sel.End, sel.Start
		}
		nextCaret := moveRuneVert(caret)
		if extend {
			if nextCaret < anchor {
				carets = append(carets, text.Range{Start: nextCaret, End: anchor})
				revs = append(revs, true)
			} else {
				carets = append(carets, text.Range{Start: anchor, End: nextCaret})
				revs = append(revs, false)
			}
		} else {
			carets = append(carets, text.Range{Start: nextCaret, End: nextCaret})
			revs = append(revs, false)
		}
	}
	selected.ranges, selected.reversed = uniqueMultiSelections(carets, revs)
	if len(selected.ranges) > 0 {
		last := selected.ranges[len(selected.ranges)-1]
		if selected.reversed[len(selected.ranges)-1] {
			doc.Editor.SetSelection(text.Range{Start: last.End, End: last.Start})
		} else {
			doc.Editor.SetSelection(last)
		}
	}
	if state.macroRecording {
		state.cancelMacroUnsupported("multi-selection vertical movement")
	}
	return true
}

func (state *model) addCursorVertical(up bool) {
	pane := state.activePane
	doc := state.paneDocument(pane)
	if doc == nil || doc.LargeFile() != nil || doc.Editor == nil || doc.Editor.CompositionActive() {
		return
	}
	state.syncMultiSelection(pane, doc)
	selected := &state.multiSelections[pane]
	value := doc.Editor.String()
	lineStarts := []int{0}
	for i := 0; i < len(value); i++ {
		if value[i] == '\n' {
			lineStarts = append(lineStarts, i+1)
		}
	}
	lineCount := len(lineStarts)
	lineRuneBounds := func(line int) (startRune, endRune int) {
		sb := lineStarts[line]
		eb := len(value)
		if line+1 < lineCount {
			eb = lineStarts[line+1] - 1
			if eb > sb && value[eb-1] == '\r' {
				eb--
			}
		}
		return doc.Editor.RuneIndex(sb), doc.Editor.RuneIndex(eb)
	}
	var base text.Range
	baseReversed := false
	if selected.active && len(selected.ranges) > 0 {
		last := len(selected.ranges) - 1
		base = selected.ranges[last]
		if last < len(selected.reversed) {
			baseReversed = selected.reversed[last]
		}
	} else {
		c := doc.Editor.Caret()
		base = text.Range{Start: c, End: c}
		state.rectangles[pane] = rectangleSelection{}
		state.selectAnchors[pane] = selectAnchor{}
		*selected = multiSelectionState{doc: doc, value: value, ranges: []text.Range{base}, reversed: []bool{false}, active: true}
	}
	caret := base.End
	if baseReversed {
		caret = base.Start
	}
	bOff := doc.Editor.ByteOffset(caret)
	line := strings.Count(value[:bOff], "\n")
	curStart, _ := lineRuneBounds(line)
	col := caret - curStart
	targetLine := line + 1
	if up {
		targetLine = line - 1
	}
	if targetLine < 0 || targetLine >= lineCount {
		return
	}
	tStart, tEnd := lineRuneBounds(targetLine)
	nextPos := min(tStart+col, tEnd)
	nextRange := text.Range{Start: nextPos, End: nextPos}
	selected.ranges, selected.reversed = uniqueMultiSelections(append(selected.ranges, nextRange), append(selected.reversed, false))
	doc.Editor.SetSelection(selected.ranges[len(selected.ranges)-1])
	state.invalidator.Invalidate()
}

func (state *model) addCursorsToLineEnds() {
	pane := state.activePane
	doc := state.paneDocument(pane)
	if doc == nil || doc.LargeFile() != nil || doc.Editor == nil || doc.Editor.CompositionActive() {
		return
	}
	sel := doc.Editor.Selection()
	if sel.Start == sel.End {
		return
	}
	value := doc.Editor.String()
	r0, r1 := min(sel.Start, sel.End), max(sel.Start, sel.End)
	startByte := doc.Editor.ByteOffset(r0)
	endByte := doc.Editor.ByteOffset(r1)
	if endByte > startByte && value[endByte-1] == '\n' {
		endByte--
	}
	firstLine := strings.Count(value[:startByte], "\n")
	lastLine := strings.Count(value[:endByte], "\n")
	if lastLine <= firstLine {
		return
	}
	var carets []text.Range
	var revs []bool
	line := 0
	pos := 0
	runePos := 0
	for line <= lastLine {
		nextNL := strings.IndexByte(value[pos:], '\n')
		lineEnd := len(value)
		if nextNL >= 0 {
			lineEnd = pos + nextNL
		}
		if line >= firstLine {
			endNoCR := lineEnd
			if endNoCR > pos && value[endNoCR-1] == '\r' {
				endNoCR--
			}
			lineEndRune := runePos + utf8.RuneCountInString(value[pos:endNoCR])
			carets = append(carets, text.Range{Start: lineEndRune, End: lineEndRune})
			revs = append(revs, false)
		}
		if nextNL < 0 {
			break
		}
		runePos += utf8.RuneCountInString(value[pos : lineEnd+1])
		pos = lineEnd + 1
		line++
	}
	if len(carets) == 0 {
		return
	}
	state.rectangles[pane] = rectangleSelection{}
	state.selectAnchors[pane] = selectAnchor{}
	state.multiSelections[pane] = multiSelectionState{doc: doc, value: value, ranges: carets, reversed: revs, active: true}
	doc.Editor.SetSelection(carets[len(carets)-1])
	state.invalidator.Invalidate()
}

func (state *model) handleMultiCursorKey(pane int, event gfx.KeyEvent) bool {
	if event.Release {
		return false
	}
	// Global multi-cursor creation chords: Primary+Alt+Up/Down & Alt+Shift+I
	if event.Modifiers == (primary()|gfx.ModifierAlt) && (event.Key == gfx.KeyUp || event.Key == gfx.KeyDown) {
		state.addCursorVertical(event.Key == gfx.KeyUp)
		return true
	}
	if event.Modifiers == (gfx.ModifierAlt | gfx.ModifierShift) {
		if r, ok := normalizedAltRune(event); ok && r == 'i' {
			doc := state.paneDocument(pane)
			if doc != nil && doc.Editor != nil && doc.Editor.Selection().Start != doc.Editor.Selection().End {
				state.addCursorsToLineEnds()
				return true
			}
		}
	}
	doc := state.paneDocument(pane)
	state.syncMultiSelection(pane, doc)
	if !state.multiSelections[pane].active || doc.Editor.CompositionActive() {
		return false
	}
	if mv := multiMovementForKeyEvent(event); mv != 0 {
		return state.moveMultiSelection(pane, mv)
	}
	if (event.Key == gfx.KeyUp || event.Key == gfx.KeyDown) && (event.Modifiers == 0 || event.Modifiers == gfx.ModifierShift) {
		return state.moveMultiSelectionVertical(pane, event.Key == gfx.KeyUp, event.Modifiers == gfx.ModifierShift)
	}
	if event.Key == gfx.KeyEnter && (event.Modifiers == 0 || event.Modifiers == gfx.ModifierShift) {
		if state.isReadOnly(doc) {
			state.notice = state.tr("Read-only document", "当前文档为只读")
			return true
		}
		_, _ = state.editMultiSelection(pane, "\n", multiInsert)
		return true
	}
	if event.Key == gfx.KeyTab && (event.Modifiers == 0 || event.Modifiers == gfx.ModifierShift) {
		if state.isReadOnly(doc) {
			state.notice = state.tr("Read-only document", "当前文档为只读")
			return true
		}
		if event.Modifiers == gfx.ModifierShift {
			_, _ = state.unindentMultiSelection(pane)
		} else {
			_, _ = state.editMultiSelection(pane, state.multiIndentString(doc), multiInsert)
		}
		return true
	}
	wordMod := gfx.ModifierControl
	if runtime.GOOS == "darwin" {
		wordMod = gfx.ModifierAlt
	}
	if event.Key == gfx.KeyBackspace && event.Modifiers == wordMod {
		if !state.isReadOnly(doc) {
			_, _ = state.editMultiSelection(pane, "", multiDeleteWordBackward)
		}
		return true
	}
	if event.Key == gfx.KeyDelete && event.Modifiers == wordMod {
		if !state.isReadOnly(doc) {
			_, _ = state.editMultiSelection(pane, "", multiDeleteWordForward)
		}
		return true
	}
	if runtime.GOOS == "darwin" && event.Key == gfx.KeyBackspace && event.Modifiers == gfx.ModifierMeta {
		if !state.isReadOnly(doc) {
			_, _ = state.editMultiSelection(pane, "", multiDeleteLineStart)
		}
		return true
	}
	return false
}

func uniqueMultiCarets(carets []text.Range) []text.Range {
	seen := make(map[text.Range]struct{}, len(carets))
	slices.Reverse(carets)
	carets = slices.DeleteFunc(carets, func(caret text.Range) bool {
		_, duplicate := seen[caret]
		seen[caret] = struct{}{}
		return duplicate
	})
	slices.Reverse(carets)
	return carets
}

func (state *model) multiSelectAll(options document.SearchOptions) {
	state.multiSelect(options, true)
}

func (state *model) multiSelectNext(options document.SearchOptions) {
	state.multiSelect(options, false)
}

func (state *model) multiSelect(options document.SearchOptions, all bool) {
	pane := state.activePane
	doc := state.paneDocument(pane)
	if _, composing := doc.Editor.Composition(); composing {
		return
	}
	state.multiSelectOptions = options
	state.syncMultiSelection(pane, doc)
	selected := &state.multiSelections[pane]
	if !selected.active {
		state.rectangles[pane] = rectangleSelection{}
		state.selectAnchors[pane] = selectAnchor{}
		initial := doc.Editor.Selection()
		initialWasEmpty := initial.Start == initial.End
		if initialWasEmpty {
			var found bool
			initial, found = doc.MultiSelectionWordAtCaret()
			if !found {
				return
			}
			doc.Editor.SetSelection(initial)
		}
		*selected = multiSelectionState{doc: doc, value: doc.Editor.String(), ranges: []text.Range{initial}, active: true}
		if !all && initialWasEmpty {
			return
		}
	}
	main := selected.ranges[len(selected.ranges)-1]
	if main.Start == main.End {
		if !all && slices.ContainsFunc(selected.ranges, func(r text.Range) bool { return r.Start != r.End }) {
			return
		}
		word, found := doc.MultiSelectionWordAtCaret()
		if !found || slices.ContainsFunc(selected.ranges, func(r text.Range) bool {
			return r.Start != r.End && r.Start < word.End && word.Start < r.End
		}) {
			return
		}
		main = word
		selected.ranges[len(selected.ranges)-1] = word
		selected.ranges = trimCoveredMultiSelectCarets(selected.ranges)
		doc.Editor.SetSelection(word)
		if !all {
			return
		}
	}
	if !options.Regex {
		if all {
			originalCount := len(selected.ranges)
			selected.ranges = doc.AppendLiteralSelections(main, selected.ranges, options)
			if len(selected.ranges) > originalCount {
				selected.ranges = trimCoveredMultiSelectCarets(selected.ranges)
				doc.Editor.SetSelection(selected.ranges[len(selected.ranges)-1])
			}
		} else if next, ok := doc.NextLiteralSelection(main, selected.ranges, options); ok {
			selected.ranges = trimCoveredMultiSelectCarets(append(selected.ranges, next))
			doc.Editor.SetSelection(next)
		}
		return
	}
	query := selected.value[doc.Editor.ByteOffset(main.Start):doc.Editor.ByteOffset(main.End)]
	matches, err := doc.MatchesWith(query, options)
	if err != nil || len(matches) == 0 {
		return
	}
	var after, before []text.Range
	for _, match := range matches {
		candidate := text.Range{Start: doc.Editor.RuneIndex(match.Start), End: doc.Editor.RuneIndex(match.End)}
		if candidate.Start >= main.End {
			after = append(after, candidate)
		} else if candidate.End <= main.Start {
			before = append(before, candidate)
		}
	}
	added := false
	for _, candidate := range append(after, before...) {
		overlaps := false
		for _, existing := range selected.ranges {
			if existing.Start != existing.End && candidate.Start < existing.End && candidate.End > existing.Start {
				overlaps = true
				break
			}
		}
		if overlaps {
			continue
		}
		selected.ranges = append(selected.ranges, candidate)
		added = true
		doc.Editor.SetSelection(candidate)
		if !all {
			break
		}
	}
	if added {
		selected.ranges = trimCoveredMultiSelectCarets(selected.ranges)
	}
}

func trimCoveredMultiSelectCarets(ranges []text.Range) []text.Range {
	if !slices.ContainsFunc(ranges, func(r text.Range) bool { return r.Start == r.End }) {
		return ranges
	}
	words := make([]text.Range, 0, len(ranges))
	for _, r := range ranges {
		if r.Start != r.End {
			words = append(words, r)
		}
	}
	slices.SortFunc(words, func(a, b text.Range) int { return cmp.Compare(a.End, b.End) })
	return slices.DeleteFunc(ranges, func(r text.Range) bool {
		if r.Start != r.End {
			return false
		}
		i, _ := slices.BinarySearchFunc(words, r.Start, func(word text.Range, at int) int { return cmp.Compare(word.End, at) })
		return i < len(words) && words[i].Start <= r.Start
	})
}

func (state *model) undoMultiSelect() {
	pane := state.activePane
	doc := state.paneDocument(pane)
	state.syncMultiSelection(pane, doc)
	selected := &state.multiSelections[pane]
	if !selected.active {
		return
	}
	selected.ranges = selected.ranges[:len(selected.ranges)-1]
	if len(selected.ranges) == 0 {
		*selected = multiSelectionState{}
		return
	}
	doc.Editor.SetSelection(selected.ranges[len(selected.ranges)-1])
}

func (state *model) skipMultiSelect() {
	pane := state.activePane
	doc := state.paneDocument(pane)
	state.syncMultiSelection(pane, doc)
	selected := &state.multiSelections[pane]
	var previous text.Range
	if len(selected.ranges) != 0 {
		previous = selected.ranges[len(selected.ranges)-1]
	}
	state.multiSelectNext(state.multiSelectOptions)
	if previous.Start == previous.End || len(selected.ranges) == 0 || selected.ranges[len(selected.ranges)-1] == previous {
		return
	}
	if i := slices.Index(selected.ranges, previous); i >= 0 {
		selected.ranges = slices.Delete(selected.ranges, i, i+1)
	}
}

func (state *model) paintMultiSelection(snapshot *components.CodeEditorSnapshot, doc *document.Document, pane int) {
	state.syncMultiSelection(pane, doc)
	selected := state.multiSelections[pane]
	if !selected.active || len(selected.ranges) == 0 {
		return
	}
	ranges := append([]text.Range(nil), selected.ranges...)
	slices.SortFunc(ranges, func(left, right text.Range) int { return left.Start - right.Start })
	main := selected.ranges[len(selected.ranges)-1]
	snapshot.SelectionRanges, snapshot.ExtraCarets = nil, nil
	for _, selection := range ranges {
		if selection.Start == selection.End {
			if selection != main {
				snapshot.ExtraCarets = append(snapshot.ExtraCarets, components.CodeEditorCaret{Offset: doc.Editor.ByteOffset(selection.Start)})
			}
		} else {
			snapshot.SelectionRanges = append(snapshot.SelectionRanges, text.Span{
				Start: doc.Editor.ByteOffset(selection.Start), End: doc.Editor.ByteOffset(selection.End),
			})
		}
	}
	snapshot.Caret = doc.Editor.ByteOffset(main.End)
	snapshot.SelectionStart, snapshot.SelectionEnd = doc.Editor.ByteOffset(main.Start), snapshot.Caret
	snapshot.ShowCaret = main.Start == main.End
}
