package main

import (
	"fmt"
	"sort"

	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/searchfiles"
)

type searchSelectionBounds struct {
	doc       *document.Document
	rev       uint64
	startByte int
	endByte   int
	active    bool
}

type searchMarkCache struct {
	doc     *document.Document
	value   string
	query   string
	options document.SearchOptions
	spans   []text.Span
}

type fileSearchResponse struct {
	kind       fileJobKind
	generation uint64
	query      string
	result     searchfiles.Result
	plan       *searchfiles.ReplacePlan
	applied    searchfiles.ApplyResult
	err        error
}

type fileJobKind uint8

const (
	fileJobFind fileJobKind = iota
	fileJobReplacePreview
	fileJobReplaceApply
)

func (state *model) captureSearchSelectionScope(doc *document.Document) {
	state.searchSelectionScope = searchSelectionBounds{}
	if doc == nil || doc.LargeFile() != nil || doc.Editor == nil {
		return
	}
	sel := doc.Editor.Selection()
	r0, r1 := min(sel.Start, sel.End), max(sel.Start, sel.End)
	if r0 >= r1 {
		return
	}
	state.searchSelectionScope = searchSelectionBounds{
		doc:       doc,
		rev:       doc.Editor.TrackEdits(),
		startByte: doc.Editor.ByteOffset(r0),
		endByte:   doc.Editor.ByteOffset(r1),
		active:    true,
	}
}

func (state *model) setSearchInSelection(enabled bool) {
	state.searchInSelection = enabled
	if enabled {
		state.captureSearchSelectionScope(state.space.Current())
	} else {
		state.searchSelectionScope = searchSelectionBounds{}
	}
}

func (state *model) activeSearchSelectionBounds(doc *document.Document) (int, int, bool) {
	if !state.searchInSelection || doc == nil || doc.LargeFile() != nil || doc.Editor == nil {
		return 0, 0, false
	}
	valLen := len(doc.Editor.String())
	if state.searchSelectionScope.active && state.searchSelectionScope.doc == doc && state.searchSelectionScope.rev == doc.Editor.TrackEdits() {
		from := min(max(0, state.searchSelectionScope.startByte), valLen)
		to := min(max(from, state.searchSelectionScope.endByte), valLen)
		return from, to, true
	}
	sel := doc.Editor.Selection()
	r0, r1 := min(sel.Start, sel.End), max(sel.Start, sel.End)
	if r0 >= r1 {
		return 0, 0, false
	}
	from, to := doc.Editor.ByteOffset(r0), doc.Editor.ByteOffset(r1)
	state.searchSelectionScope = searchSelectionBounds{
		doc:       doc,
		rev:       doc.Editor.TrackEdits(),
		startByte: from,
		endByte:   to,
		active:    true,
	}
	return from, to, true
}

func (state *model) findInSelectionRange(doc *document.Document, query string, backward bool, fromByte, toByte int) (bool, error) {
	spans, err := doc.MatchesWith(query, state.searchOptions)
	if err != nil {
		return false, err
	}
	var inRange []text.Span
	for _, sp := range spans {
		if sp.Start >= fromByte && sp.End <= toByte {
			inRange = append(inRange, sp)
		}
	}
	if len(inRange) == 0 {
		return false, nil
	}
	sel := doc.Editor.Selection()
	r0, r1 := min(sel.Start, sel.End), max(sel.Start, sel.End)
	curStart, curEnd := doc.Editor.ByteOffset(r0), doc.Editor.ByteOffset(r1)
	var chosen text.Span
	picked := false
	if backward {
		for i := len(inRange) - 1; i >= 0; i-- {
			if inRange[i].End <= curStart {
				chosen, picked = inRange[i], true
				break
			}
		}
		if !picked {
			chosen = inRange[len(inRange)-1]
		}
	} else {
		searchFrom := curEnd
		if curStart == fromByte && curEnd == toByte {
			searchFrom = fromByte
		}
		for _, sp := range inRange {
			if sp.Start >= searchFrom {
				chosen, picked = sp, true
				break
			}
		}
		if !picked {
			chosen = inRange[0]
		}
	}
	doc.Editor.SetSelection(text.Range{
		Start: doc.Editor.RuneIndex(chosen.Start),
		End:   doc.Editor.RuneIndex(chosen.End),
	})
	state.codeEditor().Reveal(chosen.Start)
	return true, nil
}

func (state *model) find(backward bool) {
	if doc := state.space.Current(); doc.LargeFile() != nil {
		if state.searchInSelection {
			state.notice = state.tr("In-selection search is not supported in large files", "大文件暂不支持仅在选区内查找")
			return
		}
		state.startLargeSearch(doc, false, backward)
		return
	}
	state.clearLargeSearchNotice()
	if state.query.String() == "" {
		state.notice = "Enter text to find"
		return
	}
	state.recordFindHistory(state.query.String())
	doc := state.space.Current()
	if state.searchInSelection {
		from, to, scoped := state.activeSearchSelectionBounds(doc)
		if !scoped {
			state.notice = state.tr("Select text first to search within selection", "请先选中文本后再在选区内查找")
			return
		}
		found, err := state.findInSelectionRange(doc, state.query.String(), backward, from, to)
		if err != nil {
			state.notice = err.Error()
		} else if found {
			state.notice = ""
		} else {
			state.notice = "Text not found"
		}
		return
	}
	found, err := doc.FindWith(state.query.String(), state.searchOptions, backward)
	if err != nil {
		state.notice = err.Error()
	} else if found {
		state.notice = ""
	} else {
		state.notice = "Text not found"
	}
}

func (state *model) searchMarks() []text.Span {
	if !state.searchOpen || state.query.String() == "" {
		return nil
	}
	doc := state.space.Current()
	value, query := doc.Editor.String(), state.query.String()
	if state.marks.doc == doc && state.marks.value == value && state.marks.query == query && state.marks.options == state.searchOptions {
		return state.marks.spans
	}
	spans, err := doc.MatchesWith(query, state.searchOptions)
	if err != nil {
		return nil
	}
	state.marks = searchMarkCache{doc: doc, value: value, query: query, options: state.searchOptions, spans: spans}
	return spans
}

func (state *model) searchMatchCount() (current, total int, ok bool) {
	if !state.searchOpen || state.query.String() == "" {
		return 0, 0, false
	}
	doc := state.space.Current()
	if doc == nil || doc.LargeFile() != nil || doc.Lightweight() {
		return 0, 0, false
	}
	if state.searchOptions.Regex {
		if _, err := state.searchEngineInfo(); err != nil {
			return 0, 0, false
		}
	}
	spans := state.searchMarks()
	if state.searchInSelection {
		fromByte, toByte, ok := state.activeSearchSelectionBounds(doc)
		if !ok {
			return 0, 0, true
		}
		filtered := make([]text.Span, 0, len(spans))
		for _, sp := range spans {
			if sp.Start >= fromByte && sp.End <= toByte {
				filtered = append(filtered, sp)
			}
		}
		spans = filtered
	}
	total = len(spans)
	sel := doc.Editor.Selection()
	selStart, selEnd := doc.Editor.ByteOffset(sel.Start), doc.Editor.ByteOffset(sel.End)
	if selStart > selEnd {
		selStart, selEnd = selEnd, selStart
	}
	caret := doc.Editor.ByteOffset(doc.Editor.Caret())
	targetPos := selStart
	if selStart == selEnd {
		targetPos = caret
	}
	idx := sort.Search(len(spans), func(i int) bool { return spans[i].End >= targetPos })
	for j := max(0, idx-1); j < len(spans) && j <= idx+1; j++ {
		sp := spans[j]
		if selStart == sp.Start && selEnd == sp.End || selStart == selEnd && caret >= sp.Start && caret <= sp.End {
			current = j + 1
			break
		}
	}
	return current, total, true
}

func (state *model) livePreviewFindMatch() {
	state.liveSearchDoc = nil
	state.liveSearchMark = text.Span{}
	q := state.query.String()
	if q == "" {
		return
	}
	doc := state.space.Current()
	if doc == nil || doc.LargeFile() != nil || doc.Lightweight() || doc.Editor == nil {
		return
	}
	if len(doc.Editor.String()) > 4<<20 {
		return
	}
	spans := state.searchMarks()
	if len(spans) == 0 {
		return
	}
	if state.searchInSelection {
		from, to, scoped := state.activeSearchSelectionBounds(doc)
		if !scoped {
			return
		}
		inRange := make([]text.Span, 0, len(spans))
		for _, sp := range spans {
			if sp.Start >= from && sp.End <= to {
				inRange = append(inRange, sp)
			}
		}
		if len(inRange) == 0 {
			return
		}
		spans = inRange
	}
	caretByte := doc.Editor.ByteOffset(doc.Editor.Selection().Start)
	chosen := spans[0]
	for _, sp := range spans {
		if sp.Start >= caretByte {
			chosen = sp
			break
		}
	}
	state.liveSearchDoc = doc
	state.liveSearchMark = chosen
	state.codeEditor().Reveal(chosen.Start)
}

func (state *model) markAll() {
	state.markCurrentDocument()
}

func (state *model) clearMarks() {
	state.markedDocument, state.markedValue, state.markedSpans = nil, "", nil
	state.markedTracking = indicatorTracker{}
	state.notice = "Marks cleared"
}

func (state *model) replaceCurrentAndFindNext() {
	state.recordFindHistory(state.query.String())
	state.recordReplaceHistory(state.replacement.String())
	doc := state.space.Current()
	if doc.LargeFile() != nil {
		if state.searchInSelection {
			state.notice = "Selection replacement is not supported in large files"
			return
		}
		state.prepareLargeReplace(true)
		return
	}
	if state.isReadOnly(doc) {
		state.notice = "Read-only document"
		return
	}
	fromScope, toScope, scoped := 0, 0, false
	if state.searchInSelection {
		fromScope, toScope, scoped = state.activeSearchSelectionBounds(doc)
		if !scoped {
			state.notice = state.tr("Select text first to replace within selection", "请先选中文本后再在选区内替换")
			return
		}
	}
	if scoped {
		sel := doc.Editor.Selection()
		r0, r1 := min(sel.Start, sel.End), max(sel.Start, sel.End)
		b0, b1 := doc.Editor.ByteOffset(r0), doc.Editor.ByteOffset(r1)
		if b0 < fromScope || b1 > toScope {
			found, err := state.findInSelectionRange(doc, state.query.String(), false, fromScope, toScope)
			if err != nil {
				state.notice = err.Error()
			} else if !found {
				state.notice = "Text not found"
			}
			return
		}
	}
	state.bookmarkLines(doc)
	replaced, edit, err := doc.ReplaceCurrentWithEdit(state.query.String(), state.replacement.String(), state.searchOptions)
	state.bookmarkLines(doc)
	if err != nil {
		state.notice = err.Error()
		return
	}
	if !replaced {
		state.find(false)
		return
	}
	state.marks = searchMarkCache{}
	if scoped {
		delta := len(edit.Text) - (edit.End - edit.Start)
		newEnd := max(fromScope, toScope+delta)
		state.searchSelectionScope = searchSelectionBounds{
			doc:       doc,
			rev:       doc.Editor.TrackEdits(),
			startByte: fromScope,
			endByte:   newEnd,
			active:    true,
		}
		_, _ = state.findInSelectionRange(doc, state.query.String(), false, fromScope, newEnd)
		return
	}
	_, _ = doc.FindWith(state.query.String(), state.searchOptions, false)
}

func (state *model) replaceAllInCurrentDoc() {
	state.recordFindHistory(state.query.String())
	state.recordReplaceHistory(state.replacement.String())
	doc := state.space.Current()
	if doc.LargeFile() != nil {
		if state.searchInSelection {
			state.notice = "Selection replacement is not supported in large files"
		} else {
			state.prepareLargeReplace(false)
		}
		return
	}
	if state.isReadOnly(doc) {
		state.notice = "Read-only document"
		return
	}
	state.bookmarkLines(doc)
	var count int
	var err error
	if state.searchInSelection {
		if from, to, scoped := state.activeSearchSelectionBounds(doc); scoped {
			var edits []document.ReplacementEdit
			count, edits, err = doc.ReplaceAllInByteRangeWithEdits(state.query.String(), state.replacement.String(), state.searchOptions, from, to)
			if err == nil {
				delta := 0
				for _, ed := range edits {
					delta += len(ed.Text) - (ed.End - ed.Start)
				}
				state.searchSelectionScope = searchSelectionBounds{
					doc:       doc,
					rev:       doc.Editor.TrackEdits(),
					startByte: from,
					endByte:   max(from, to+delta),
					active:    true,
				}
			}
		} else {
			count, err = doc.ReplaceAllInSelectionWith(state.query.String(), state.replacement.String(), state.searchOptions)
		}
	} else {
		count, _, err = doc.ReplaceAllWithEdits(state.query.String(), state.replacement.String(), state.searchOptions)
	}
	state.bookmarkLines(doc)
	if err != nil {
		state.notice = err.Error()
	} else {
		state.marks = searchMarkCache{}
		state.notice = fmt.Sprintf("Replaced %d occurrence(s)", count)
	}
}

func (state *model) selectAllFindMatchesAsMultiCursors() bool {
	doc := state.space.Current()
	query := state.query.String()
	if doc == nil || doc.LargeFile() != nil || doc.Editor == nil || query == "" {
		return false
	}
	spans, err := doc.MatchesWith(query, state.searchOptions)
	if err != nil {
		state.notice = err.Error()
		return false
	}
	if state.searchInSelection {
		fromByte, toByte, ok := state.activeSearchSelectionBounds(doc)
		if !ok {
			state.notice = state.tr("Select a range first for In Selection", "请先选中一段文本后再启用“仅在选区内”")
			return false
		}
		inRange := make([]text.Span, 0, len(spans))
		for _, sp := range spans {
			if sp.Start >= fromByte && sp.End <= toByte {
				inRange = append(inRange, sp)
			}
		}
		spans = inRange
	}
	if len(spans) == 0 {
		state.notice = "Text not found"
		return false
	}
	const maxCursors = 2000
	truncated := false
	if len(spans) > maxCursors {
		spans = spans[:maxCursors]
		truncated = true
	}
	ranges := make([]text.Range, 0, len(spans))
	for _, sp := range spans {
		ranges = append(ranges, text.Range{Start: doc.Editor.RuneIndex(sp.Start), End: doc.Editor.RuneIndex(sp.End)})
	}
	state.recordFindHistory(query)
	pane := state.activePane
	state.rectangles[pane] = rectangleSelection{}
	state.altEditorGesture = altEditorGesture{}
	last := ranges[len(ranges)-1]
	doc.Editor.SetSelection(last)
	state.codeEditorForPane(pane).Reveal(doc.Editor.ByteOffset(last.End))
	state.multiSelections[pane] = multiSelectionState{
		doc:    doc,
		value:  doc.Editor.String(),
		ranges: ranges,
		active: len(ranges) > 1,
	}
	if truncated {
		state.notice = fmt.Sprintf(state.tr("Selected first %d matches as cursors", "已将前 %d 处匹配转为多光标"), len(ranges))
	} else {
		state.notice = fmt.Sprintf(state.tr("Selected %d matches as cursors", "已将 %d 处匹配转为多光标"), len(ranges))
	}
	return true
}
