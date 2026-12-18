package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/session"
	"vivapad/internal/syntax"
)

type foldCache struct {
	value       string
	mode        string
	editor      *text.Editor
	lineCursor  uint64
	lineTracked bool
	regions     []syntax.FoldRegion
}

func (state *model) armFoldLineTracking(doc *document.Document) {
	if doc == nil || doc.Editor == nil || len(state.folded[doc]) == 0 {
		return
	}
	mode := state.languageFor(doc)
	valLen := len(state.cachedDocText(doc))
	if entry := state.asyncFoldCache[doc]; entry != nil {
		entry.mu.Lock()
		if !entry.foldTracked || entry.foldEditor != doc.Editor || entry.foldPrevMode != mode {
			entry.foldEditor = doc.Editor
			entry.foldCursor = doc.Editor.TrackLineEdits()
			entry.foldPrevLen = valLen
			entry.foldPrevMode = mode
			entry.foldTracked = true
		}
		entry.mu.Unlock()
	}
	if cached, ok := state.foldCache[doc]; ok {
		if !cached.lineTracked || cached.editor != doc.Editor || cached.mode != mode {
			cached.editor = doc.Editor
			cached.lineCursor = doc.Editor.TrackLineEdits()
			cached.lineTracked = true
			state.foldCache[doc] = cached
		}
	}
}

func migrateFoldedHeaders(folded map[int]bool, oldRegions []syntax.FoldRegion, edits []text.LineEdit, complete bool, prevLen int) map[int]bool {
	if len(folded) == 0 || !complete {
		return nil
	}
	if len(edits) == 0 {
		out := make(map[int]bool, len(folded))
		for h, on := range folded {
			if on {
				out[h] = true
			}
		}
		return out
	}
	lastByHeader := make(map[int]int, len(oldRegions))
	for _, r := range oldRegions {
		lastByHeader[r.Header] = r.LastLine
	}
	type trackedFold struct {
		header   int
		lastLine int
	}
	active := make([]trackedFold, 0, len(folded))
	for h, on := range folded {
		if !on {
			continue
		}
		last, ok := lastByHeader[h]
		if !ok || last < h {
			last = h
		}
		active = append(active, trackedFold{header: h, lastLine: last})
	}
	length := prevLen
	for _, edit := range edits {
		if edit.Removed > 0 && edit.Start == 0 && edit.Removed == length {
			return nil
		}
		editFirst := edit.Line
		editLast := edit.Line + edit.RemovedLines
		delta := edit.InsertedLines - edit.RemovedLines
		next := active[:0]
		for _, f := range active {
			switch {
			case editLast < f.header || (editFirst == f.header && edit.AtLineStart && edit.Removed == 0 && edit.InsertedLines > 0):
				f.header += delta
				f.lastLine += delta
				if f.header >= 0 && f.lastLine >= f.header {
					next = append(next, f)
				}
			case editFirst > f.lastLine || (editFirst == f.lastLine && !edit.AtLineStart && edit.Removed == 0 && edit.InsertedLines > 0):
				next = append(next, f)
			default:
				// Edit touched the fold header, body, or closing boundary; unfold this block safely.
			}
		}
		active = next
		length += edit.Inserted - edit.Removed
		if len(active) == 0 {
			return nil
		}
	}
	out := make(map[int]bool, len(active))
	for _, f := range active {
		out[f.header] = true
	}
	return out
}

func intersectFoldedWithRegions(folded map[int]bool, regions []syntax.FoldRegion) map[int]bool {
	if len(folded) == 0 || len(regions) == 0 {
		return nil
	}
	valid := make(map[int]bool, len(regions))
	for _, r := range regions {
		if folded[r.Header] {
			valid[r.Header] = true
		}
	}
	if len(valid) == 0 {
		return nil
	}
	return valid
}

func (state *model) foldRegions(doc *document.Document) []syntax.FoldRegion {
	value, mode := state.cachedDocText(doc), state.languageFor(doc)
	if len(value) >= asyncFoldThresholdBytes || (doc != nil && doc.Lightweight()) {
		return state.asyncFoldRegions(doc, mode, value)
	}
	cached, ok := state.foldCache[doc]
	if ok && cached.value == value && cached.mode == mode {
		return cached.regions
	}
	regions := syntax.FoldRegions(mode, value)
	var lineCursor uint64
	var lineTracked bool
	if doc != nil && doc.Editor != nil {
		if len(state.folded[doc]) > 0 {
			if ok && cached.lineTracked && cached.mode == mode && cached.editor == doc.Editor {
				edits, next, complete := doc.Editor.LineEditsSince(cached.lineCursor, nil)
				lineCursor = next
				lineTracked = true
				migrated := migrateFoldedHeaders(state.folded[doc], cached.regions, edits, complete, len(cached.value))
				migrated = intersectFoldedWithRegions(migrated, regions)
				if len(migrated) == 0 {
					delete(state.folded, doc)
					lineTracked = false
				} else {
					state.folded[doc] = migrated
				}
			} else {
				if ok && cached.mode != mode {
					delete(state.folded, doc)
				} else {
					kept := intersectFoldedWithRegions(state.folded[doc], regions)
					if len(kept) == 0 {
						delete(state.folded, doc)
					} else {
						state.folded[doc] = kept
					}
				}
				if len(state.folded[doc]) > 0 {
					lineCursor = doc.Editor.TrackLineEdits()
					lineTracked = true
				}
			}
		}
	} else {
		delete(state.folded, doc)
	}
	var ed *text.Editor
	if doc != nil {
		ed = doc.Editor
	}
	state.foldCache[doc] = foldCache{value: value, mode: mode, editor: ed, lineCursor: lineCursor, lineTracked: lineTracked, regions: regions}
	return regions
}

func (state *model) foldRanges(doc *document.Document) []components.CodeEditorFoldRange {
	if len(state.folded[doc]) == 0 {
		return nil
	}
	regions := state.foldRegions(doc)
	if len(state.folded[doc]) == 0 {
		return nil
	}
	var ranges []components.CodeEditorFoldRange
	lastEnd := -1
	for _, region := range regions {
		if state.folded[doc][region.Header] && region.Header > lastEnd {
			ranges = append(ranges, components.CodeEditorFoldRange{Header: region.Header, LastLine: region.LastLine})
			lastEnd = region.LastLine
		}
	}
	return ranges
}

func (state *model) foldHeaders(doc *document.Document) []int {
	if len(state.folded[doc]) == 0 {
		return nil
	}
	regions := state.foldRegions(doc)
	if len(state.folded[doc]) == 0 {
		return nil
	}
	var headers []int
	for _, region := range regions {
		if state.folded[doc][region.Header] {
			headers = append(headers, region.Header)
		}
	}
	return headers
}

func (state *model) applyFoldHeaders(doc *document.Document, headers []int) error {
	if len(headers) == 0 {
		return nil
	}
	regions := state.foldRegions(doc)
	if len(regions) == 0 && doc != nil && doc.Editor != nil {
		value, mode := state.cachedDocText(doc), state.languageFor(doc)
		if len(value) >= asyncFoldThresholdBytes && len(value) <= asyncFoldMaxBytes {
			computed := syntax.FoldRegions(mode, value)
			if len(computed) > 0 {
				if state.asyncFoldCache == nil {
					state.asyncFoldCache = make(map[*document.Document]*asyncFoldEntry)
				}
				entry := state.asyncFoldCache[doc]
				if entry == nil {
					entry = &asyncFoldEntry{}
					state.asyncFoldCache[doc] = entry
				}
				rev := doc.Editor.TrackEdits()
				entry.mu.Lock()
				entry.regions = computed
				entry.doneRev = rev
				entry.doneMode = mode
				entry.hasDone = true
				entry.intersectCount = -1
				entry.mu.Unlock()
				regions = computed
			}
		}
	}
	valid := make(map[int]bool, len(regions))
	for _, region := range regions {
		valid[region.Header] = true
	}
	for _, line := range headers {
		if !valid[line] {
			return fmt.Errorf("fold header line %d is unavailable", line)
		}
	}
	if len(headers) != 0 {
		if state.folded[doc] == nil {
			state.folded[doc] = make(map[int]bool, len(headers))
		}
		for _, line := range headers {
			state.folded[doc][line] = true
		}
		state.armFoldLineTracking(doc)
		state.moveCaretOutOfFold(doc)
	}
	return nil
}

func (state *model) restoreSessionFolds(flags map[string]session.FoldState) {
	for _, doc := range state.space.Documents {
		fold, saved := flags[doc.Path]
		if !saved {
			continue
		}
		if fold.Digest != doc.DiskDigest() {
			state.notice = "Fold state skipped for changed file: " + doc.Name
			continue
		}
		if err := state.applyFoldHeaders(doc, fold.Headers); err != nil {
			state.notice = "Fold state skipped: " + err.Error()
		}
	}
}

func (state *model) foldLine(doc *document.Document) int {
	return state.foldLineAt(doc, doc.Editor.Caret())
}

func (state *model) foldLineAt(doc *document.Document, index int) int {
	value := state.cachedDocText(doc)
	return strings.Count(value[:doc.Editor.ByteOffset(index)], "\n")
}

func foldLineAt(doc *document.Document, index int) int {
	value := doc.Editor.String()
	return strings.Count(value[:doc.Editor.ByteOffset(index)], "\n")
}

func (state *model) moveCaretOutOfFold(doc *document.Document) {
	if len(state.folded[doc]) == 0 {
		return
	}
	line := state.foldLine(doc)
	for _, fold := range state.foldRanges(doc) {
		if line > fold.Header && line <= fold.LastLine {
			doc.GoToLine(fold.Header + 1)
			return
		}
	}
}

func (state *model) revealHiddenCaret(doc *document.Document) {
	if len(state.folded[doc]) == 0 {
		return
	}
	ranges := state.foldRanges(doc)
	if len(ranges) == 0 {
		return
	}
	selection := doc.Editor.Selection()
	context := &state.editorContext
	selectedJSONNode := context.doc == doc && context.jsonNode == selection && context.jsonSource == state.cachedDocText(doc)
	var first, last int
	if selection.Start != selection.End {
		first = state.foldLineAt(doc, selection.Start)
		last = state.foldLineAt(doc, selection.End-1)
	} else {
		first = state.foldLine(doc)
		last = first
	}
	for _, fold := range ranges {
		if selectedJSONNode && first <= fold.Header && last >= fold.LastLine {
			continue
		}
		if first <= fold.LastLine && last > fold.Header {
			delete(state.folded[doc], fold.Header)
		}
	}
}

func (state *model) toggleFold(doc *document.Document, header int) {
	for _, region := range state.foldRegions(doc) {
		if region.Header != header {
			continue
		}
		if state.folded[doc] == nil {
			state.folded[doc] = make(map[int]bool)
		}
		if state.folded[doc][header] {
			delete(state.folded[doc], header)
		} else {
			state.folded[doc][header] = true
			state.armFoldLineTracking(doc)
			state.moveCaretOutOfFold(doc)
		}
		state.invalidator.Invalidate()
		return
	}
}

func (state *model) foldCommand(doc *document.Document, command string) {
	regions := state.foldRegions(doc)
	if len(regions) == 0 {
		state.notice = "No foldable regions"
		return
	}
	if state.folded[doc] == nil {
		state.folded[doc] = make(map[int]bool)
	}
	switch command {
	case "Fold All":
		for _, region := range regions {
			state.folded[doc][region.Header] = true
		}
	case "Unfold All":
		clear(state.folded[doc])
	case "Fold Current Level", "Unfold Current Level":
		line := state.foldLine(doc)
		var selected *syntax.FoldRegion
		for index := range regions {
			region := &regions[index]
			if region.Header <= line && line <= region.LastLine && (selected == nil || region.Level > selected.Level) {
				selected = region
			}
		}
		if selected == nil {
			state.notice = "No fold at caret"
			return
		}
		if command == "Fold Current Level" {
			state.folded[doc][selected.Header] = true
		} else {
			delete(state.folded[doc], selected.Header)
		}
	default:
		level, err := strconv.Atoi(command[len(command)-1:])
		if err != nil || level < 1 || level > 8 {
			return
		}
		fold := strings.HasPrefix(command, "Fold Level ")
		for _, region := range regions {
			if region.Level == level {
				if fold {
					state.folded[doc][region.Header] = true
				} else {
					delete(state.folded[doc], region.Header)
				}
			}
		}
	}
	state.armFoldLineTracking(doc)
	state.moveCaretOutOfFold(doc)
	state.notice = command
}

func foldLevelForCommand(command string) bool {
	return strings.HasPrefix(command, "Fold Level ") || strings.HasPrefix(command, "Unfold Level ")
}
