package main

import (
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/searchfiles"
)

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

func (state *model) find(backward bool) {
	if doc := state.space.Current(); doc.LargeFile() != nil {
		state.startLargeSearch(doc, false, backward)
		return
	}
	if state.query.String() == "" {
		state.notice = "Enter text to find"
		return
	}
	found, err := state.space.Current().FindWith(state.query.String(), state.searchOptions, backward)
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

func (state *model) markAll() {
	state.markCurrentDocument()
}

func (state *model) clearMarks() {
	state.markedDocument, state.markedValue, state.markedSpans = nil, "", nil
	state.markedTracking = indicatorTracker{}
	state.notice = "Marks cleared"
}
