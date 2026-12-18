package main

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/rivo/uniseg"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/macro"
)

type multiEditKind uint8

const (
	multiInsert multiEditKind = iota
	multiPaste
	multiDeleteBackward
	multiDeleteForward
	multiDeleteWordBackward
	multiDeleteWordForward
	multiDeleteLineStart
	multiDeleteLineEnd
)

func (state *model) multiIndentString(doc *document.Document) string {
	useTabs := state.indentMode == "tabs"
	if state.indentMode == "language" {
		opts, known := codeOptions(state.languageFor(doc))
		if known {
			useTabs = opts.HardTabs
		} else {
			useTabs = false
		}
	}
	if useTabs {
		return "\t"
	}
	w := state.tabWidth
	if w <= 0 {
		w = 4
	}
	return strings.Repeat(" ", w)
}

func (state *model) unindentMultiSelection(pane int) (bool, error) {
	doc := state.paneDocument(pane)
	state.syncMultiSelection(pane, doc)
	selected := state.multiSelections[pane]
	if !selected.active || state.isReadOnly(doc) {
		return false, nil
	}
	before := doc.Editor.String()
	w := state.tabWidth
	if w <= 0 {
		w = 4
	}
	seenLine := make(map[int]bool)
	var changes []text.Replacement
	type lineShift struct {
		lineStart int
		removed   int
	}
	var shifts []lineShift
	for _, sel := range selected.ranges {
		bStart := doc.Editor.ByteOffset(sel.Start)
		ls := strings.LastIndexByte(before[:bStart], '\n') + 1
		if seenLine[ls] {
			continue
		}
		seenLine[ls] = true
		rem := 0
		if ls < len(before) && before[ls] == '\t' {
			rem = 1
		} else {
			for rem < w && ls+rem < len(before) && before[ls+rem] == ' ' {
				rem++
			}
		}
		if rem > 0 {
			rStart := doc.Editor.RuneIndex(ls)
			changes = append(changes, text.Replacement{Range: text.Range{Start: rStart, End: rStart + rem}, Text: ""})
			shifts = append(shifts, lineShift{lineStart: rStart, removed: rem})
		}
	}
	if len(changes) == 0 {
		return false, nil
	}
	slices.SortFunc(changes, func(a, b text.Replacement) int { return a.Range.Start - b.Range.Start })
	slices.SortFunc(shifts, func(a, b lineShift) int { return a.lineStart - b.lineStart })
	prefixRemoved := make([]int, len(shifts)+1)
	for i, sh := range shifts {
		prefixRemoved[i+1] = prefixRemoved[i] + sh.removed
	}
	adjust := func(pos int) int {
		idx := sort.Search(len(shifts), func(i int) bool { return shifts[i].lineStart >= pos })
		out := pos - prefixRemoved[idx]
		if idx > 0 {
			prev := shifts[idx-1]
			if pos < prev.lineStart+prev.removed {
				out += (prev.lineStart + prev.removed) - pos
			}
		}
		return out
	}
	carets := make([]text.Range, 0, len(selected.ranges))
	for _, sel := range selected.ranges {
		carets = append(carets, text.Range{Start: adjust(sel.Start), End: adjust(sel.End)})
	}
	carets = uniqueMultiCarets(carets)
	main := carets[len(carets)-1]
	state.bookmarkLines(doc)
	if err := doc.Editor.ReplaceRangesWith(changes, text.ReplaceRangesOptions{AfterSelection: &main}); err != nil {
		return false, err
	}
	state.bookmarkLines(doc)
	after := doc.Editor.String()
	state.multiSelections[pane] = multiSelectionState{doc: doc, value: after, ranges: carets, active: true}
	doc.Editor.SetSelection(main)
	state.recordMultiSelectionTransition(pane, doc, before, after, selected)
	return before != after, nil
}

// multiLocalDeleteTarget computes the adjacent grapheme deletion range using a
// bounded local window around the caret instead of allocating a full-document
// grapheme boundary slice (avoiding >100 MiB allocations on large files).
func multiLocalDeleteTarget(doc *document.Document, before string, selection text.Range, kind multiEditKind) text.Range {
	if selection.Start < selection.End {
		return selection
	}
	caret := selection.Start
	byteOff := doc.Editor.ByteOffset(caret)
	const windowBytes = 128
	winStart := max(0, byteOff-windowBytes)
	for winStart > 0 && winStart < len(before) && before[winStart]&0xC0 == 0x80 {
		winStart--
	}
	// Expand backward slightly past any line boundary inside the window if available.
	if nl := strings.LastIndexByte(before[winStart:byteOff], '\n'); nl >= 0 {
		winStart = winStart + nl
	}
	winEnd := min(len(before), byteOff+windowBytes)
	for winEnd < len(before) && before[winEnd]&0xC0 == 0x80 {
		winEnd++
	}
	if winStart >= winEnd {
		return selection
	}
	baseRune := doc.Editor.RuneIndex(winStart)
	segment := before[winStart:winEnd]
	boundaries := make([]int, 1, 32)
	boundaries[0] = baseRune
	runes := baseRune
	for graphemes := uniseg.NewGraphemes(segment); graphemes.Next(); {
		start, end := graphemes.Positions()
		runes += utf8.RuneCountInString(segment[start:end])
		boundaries = append(boundaries, runes)
	}
	return multiDeleteTarget(selection, kind, boundaries)
}

func multiDeleteTarget(selection text.Range, kind multiEditKind, boundaries []int) text.Range {
	if selection.Start < selection.End {
		return selection
	}
	caret := selection.Start
	index, found := slices.BinarySearch(boundaries, caret)
	if !found && index > 0 {
		return text.Range{Start: boundaries[index-1], End: boundaries[index]}
	}
	if kind == multiDeleteBackward && index > 0 {
		return text.Range{Start: boundaries[index-1], End: caret}
	}
	if kind == multiDeleteForward && index+1 < len(boundaries) {
		return text.Range{Start: caret, End: boundaries[index+1]}
	}
	return selection
}

func (state *model) editMultiSelection(pane int, value string, kind multiEditKind) (bool, error) {
	doc := state.paneDocument(pane)
	state.syncMultiSelection(pane, doc)
	selected := state.multiSelections[pane]
	if !selected.active {
		return false, fmt.Errorf("multi-selection changed")
	}
	if state.isReadOnly(doc) {
		return false, fmt.Errorf("read-only document")
	}
	before := doc.Editor.String()
	runeCount := doc.Editor.RuneCount()
	deleting := kind == multiDeleteBackward || kind == multiDeleteForward ||
		kind == multiDeleteWordBackward || kind == multiDeleteWordForward ||
		kind == multiDeleteLineStart || kind == multiDeleteLineEnd
	type indexedEdit struct {
		index  int
		target text.Range
	}
	edits := make([]indexedEdit, 0, len(selected.ranges))
	for index, selection := range selected.ranges {
		if selection.Start < 0 || selection.End > runeCount || selection.End < selection.Start {
			return false, fmt.Errorf("invalid multi-selection")
		}
		target := selection
		if deleting && selection.Start == selection.End {
			switch kind {
			case multiDeleteWordBackward, multiDeleteWordForward:
				doc.Editor.SetSelection(selection)
				doc.Editor.MoveWord(kind == multiDeleteWordForward, true)
				target = doc.Editor.Selection()
			case multiDeleteLineStart, multiDeleteLineEnd:
				doc.Editor.SetSelection(selection)
				doc.Editor.MoveLineBoundary(kind == multiDeleteLineEnd, true)
				target = doc.Editor.Selection()
			default:
				target = multiLocalDeleteTarget(doc, before, selection, kind)
			}
		}
		edits = append(edits, indexedEdit{index: index, target: target})
	}
	slices.SortFunc(edits, func(left, right indexedEdit) int { return left.target.Start - right.target.Start })
	parts := []string{value}
	if kind == multiPaste {
		parts = document.MultiCursorPasteParts(value, len(edits))
	} else if deleting {
		parts[0] = ""
	}
	changes := make([]text.Replacement, 0, len(edits))
	carets := make([]text.Range, len(edits))
	hasEdits := false
	shift := 0
	for first := 0; first < len(edits); {
		target := edits[first].target
		next := first + 1
		for next < len(edits) && (edits[next].target.Start < target.End || edits[next].target.Start == target.Start) {
			target.End = max(target.End, edits[next].target.End)
			next++
		}
		replacement := parts[0]
		if len(parts) > 1 {
			replacement = parts[first]
		}
		inserted := utf8.RuneCountInString(replacement)
		changes = append(changes, text.Replacement{Range: target, Text: replacement})
		hasEdits = hasEdits || target.Start != target.End || inserted != 0
		caret := target.Start + shift + inserted
		for _, edit := range edits[first:next] {
			carets[edit.index] = text.Range{Start: caret, End: caret}
		}
		shift += inserted - (target.End - target.Start)
		first = next
	}
	if !hasEdits {
		return false, nil
	}
	carets = uniqueMultiCarets(carets)
	main := carets[len(carets)-1]
	state.bookmarkLines(doc)
	if err := doc.Editor.ReplaceRangesWith(changes, text.ReplaceRangesOptions{AfterSelection: &main}); err != nil {
		return false, err
	}
	state.bookmarkLines(doc)
	after := doc.Editor.String()
	state.multiSelections[pane] = multiSelectionState{doc: doc, value: after, ranges: carets, active: true}
	doc.Editor.SetSelection(main)
	state.recordMultiSelectionTransition(pane, doc, before, after, selected)
	state.relocateSelectAnchors(doc, before, after, -1)
	if state.macroRecording {
		step := macro.Step{Kind: macro.MultiTextStep, TextKind: app.TextCommandEvent}
		switch kind {
		case multiInsert:
			if value == "" {
				state.cancelMacroUnsupported("multi-selection cut")
				return true, nil
			}
			step.TextKind, step.Text = app.TextInsert, value
		case multiPaste:
			step.TextKind, step.Text = app.TextPaste, value
		case multiDeleteBackward:
			step.Command = app.TextDeleteBackward
		case multiDeleteForward:
			step.Command = app.TextDeleteForward
		}
		state.recordMacro(doc, step)
	}
	return before != after, nil
}

func (state *model) pasteMultiSelection(pane int, value string) {
	if value != "" {
		if _, err := state.editMultiSelection(pane, value, multiPaste); err != nil {
			state.notice = "Multi-selection paste failed: " + err.Error()
		}
	}
}

func (selected multiSelectionState) hasClipboardText() bool {
	return selected.active && slices.ContainsFunc(selected.ranges, func(selection text.Range) bool {
		return selection.Start != selection.End
	})
}

func (selected multiSelectionState) rectangularClipboard() bool {
	return len(selected.ranges) > 1
}

func (selected multiSelectionState) clipboardText() string {
	if !selected.hasClipboardText() {
		return ""
	}
	doc := selected.doc
	separator := "\n"
	switch doc.LineEnding() {
	case document.CRLF:
		separator = "\r\n"
	case document.CR:
		separator = "\r"
	}
	var output strings.Builder
	for _, selection := range selected.ranges {
		start, end := doc.Editor.ByteOffset(selection.Start), doc.Editor.ByteOffset(selection.End)
		span := selected.value[start:end]
		if strings.Contains(span, "\n") {
			if doc.MixedLineEndings() {
				line := strings.Count(selected.value[:start], "\n")
				for {
					part, rest, found := strings.Cut(span, "\n")
					output.WriteString(part)
					if !found {
						break
					}
					output.WriteString(doc.LineEndingAt(line))
					span = rest
					line++
				}
			} else {
				output.WriteString(strings.ReplaceAll(span, "\n", separator))
			}
		} else {
			output.WriteString(span)
		}
		if selected.rectangularClipboard() {
			output.WriteString(separator)
		}
	}
	return output.String()
}

func (state *model) copyMultiSelection(doc *document.Document, cut bool) {
	pane := state.activePane
	state.syncMultiSelection(pane, doc)
	selected := state.multiSelections[pane]
	value := selected.clipboardText()
	if value == "" {
		return
	}
	writeClipboard := app.SetClipboardText
	if selected.rectangularClipboard() {
		writeClipboard = app.SetRectangularClipboardText
	}
	if err := writeClipboard(value); err != nil {
		state.notice = "Copy failed: " + err.Error()
		return
	}
	if cut {
		if _, err := state.editMultiSelection(pane, "", multiInsert); err != nil {
			state.notice = "Cut failed: " + err.Error()
		}
	}
}

func (state *model) multiSelectionTextInput(pane int) *app.TextInput {
	doc := state.paneDocument(pane)
	state.syncMultiSelection(pane, doc)
	inputState := app.TextStateOf(doc.Editor)
	clipboardSelection := func() multiSelectionState {
		// Native clipboard callbacks may outlive the displayed text input.
		if state.paneDocument(pane) != doc || doc.Editor.String() != inputState.Value {
			return multiSelectionState{}
		}
		state.syncMultiSelection(pane, doc)
		return state.multiSelections[pane]
	}
	return &app.TextInput{State: inputState, CopyOverride: true, CopyRectangular: state.multiSelections[pane].rectangularClipboard(), CopyText: func() string { return clipboardSelection().clipboardText() }, OnEvent: func(event app.TextEvent) (app.TextState, error) {
		if event.Kind == app.TextCommandEvent && event.CompositionPhase == text.CompositionNone && state.moveMultiSelection(pane, event.Command) {
			return app.TextStateOf(doc.Editor), nil
		}
		if state.isReadOnly(doc) {
			state.cancelDocumentComposition(doc)
			state.notice = "Read-only document"
			return app.TextStateOf(doc.Editor), nil
		}
		if event.CompositionPhase != text.CompositionNone {
			if state.macroRecording {
				state.cancelMacroUnsupported("multi-selection composition")
			}
			next, handled := state.applyMacroComposition(doc, event)
			if handled {
				state.multiSelections[pane] = multiSelectionState{}
			}
			return next, nil
		}
		if state.provisional.doc == doc {
			state.cancelDocumentComposition(doc)
		}
		if event.Kind == app.TextSetSelection {
			if event.Selection == (app.TextRange{Start: doc.Editor.Caret(), End: doc.Editor.Caret()}) ||
				event.Selection == (app.TextRange{Start: doc.Editor.Selection().Start, End: doc.Editor.Selection().End}) {
				return app.TextStateOf(doc.Editor), nil
			}
		}
		if event.Kind == app.TextPasteNoText {
			return app.TextStateOf(doc.Editor), nil
		}
		kind := multiInsert
		value := event.Text
		cutting := event.Kind == app.TextPaste && value == "" && clipboardSelection().hasClipboardText()
		if event.Kind == app.TextCommandEvent {
			switch event.Command {
			case app.TextDeleteBackward:
				kind = multiDeleteBackward
			case app.TextDeleteForward:
				kind = multiDeleteForward
			case app.TextDeleteWordBackward:
				kind = multiDeleteWordBackward
			case app.TextDeleteWordForward:
				kind = multiDeleteWordForward
			case app.TextDeleteToLineStart:
				kind = multiDeleteLineStart
			case app.TextDeleteToLineEnd:
				kind = multiDeleteLineEnd
			case app.TextInsertNewline, app.TextInsertLineBreak:
				kind = multiInsert
				value = "\n"
			case app.TextInsertTab:
				kind = multiInsert
				value = state.multiIndentString(doc)
			case app.TextUndo, app.TextRedo:
				if state.macroRecording {
					state.cancelMacroUnsupported("undo or redo")
				}
				state.bookmarkLines(doc)
				before := doc.Editor.String()
				if event.Command == app.TextUndo && doc.Undo() || event.Command == app.TextRedo && doc.Redo() {
					state.restoreMultiSelectionAcrossViews(doc, before, doc.Editor.String(), event.Command == app.TextUndo)
				}
				state.bookmarkLines(doc)
				return app.TextStateOf(doc.Editor), nil
			default:
				state.multiSelections[pane] = multiSelectionState{}
				return state.macroTextInput(doc).OnEvent(event)
			}
		} else if event.Kind == app.TextPaste && !cutting {
			state.pasteMultiSelection(pane, value)
			return app.TextStateOf(doc.Editor), nil
		} else if !cutting && event.Kind != app.TextInsert {
			state.multiSelections[pane] = multiSelectionState{}
			return state.macroTextInput(doc).OnEvent(event)
		}
		if kind == multiInsert && value == "" && !cutting {
			return app.TextStateOf(doc.Editor), nil
		}
		if _, err := state.editMultiSelection(pane, value, kind); err != nil {
			state.notice = "Multi-selection edit failed: " + err.Error()
		}
		return app.TextStateOf(doc.Editor), nil
	}}
}
