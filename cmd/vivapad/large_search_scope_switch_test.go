package main

import (
	"context"
	"strings"
	"testing"

	"vivapad/internal/largefile"
)

func pendingLargeScopeSearch(state *model) (*largeSearchJob, context.Context) {
	doc := state.space.Current()
	ctx, cancel := context.WithCancel(context.Background())
	job := &largeSearchJob{
		doc: doc, query: state.query.String(), options: state.searchOptions,
		sourceQuery: state.query.String(), sourceOptions: state.searchOptions,
		revision: doc.LargeFile().Progress().Revision, all: true, cancel: cancel,
		reply: make(chan largeSearchReply, 1),
	}
	state.largeSearch = job
	state.setLargeSearchNotice(doc, "Searching large file...")
	return job, ctx
}

func TestFindAllOpenCancelsPendingLargeSearchResult(t *testing.T) {
	state, _ := largeReplaceFixture(t)
	largeDoc := state.space.Current()
	ordinary := state.space.NewDocument()
	ordinary.Editor.Insert("alpha")
	state.space.Select(state.documentIndex(largeDoc))
	state.showInActivePane(largeDoc)
	state.query.Insert("alpha")
	job, ctx := pendingLargeScopeSearch(state)
	defer job.cancel()
	state.findAllOpenDocuments()
	waitOpenSearch(t, state)
	if state.largeSearch != nil || ctx.Err() != context.Canceled || state.largeNoticeDoc != nil {
		t.Fatalf("scope switch kept old job: job=%v canceled=%v marker=%v", state.largeSearch, ctx.Err(), state.largeNoticeDoc)
	}
	job.reply <- largeSearchReply{result: largefile.SearchResult{Matches: []largefile.Match{{Line: 99, Offset: 0, End: 5}}}}
	state.consumeLargeSearch()
	if !state.resultOpenDocuments || state.fileResults.FilesSkipped != 0 || len(state.fileResults.Matches) < 2 ||
		state.resultDocuments[len(state.resultDocuments)-1] != ordinary ||
		state.fileResults.Matches[0].Line == 99 {
		t.Fatalf("old large-file reply replaced open-document result: result=%+v open=%t docs=%v notice=%q", state.fileResults, state.resultOpenDocuments, state.resultDocuments, state.notice)
	}
}

func TestOpeningFilesDialogCancelsPendingLargeSearch(t *testing.T) {
	state, _ := largeReplaceFixture(t)
	state.query.Insert("alpha")
	job, ctx := pendingLargeScopeSearch(state)
	defer job.cancel()
	state.openFilesDialog()
	if state.largeSearch != nil || ctx.Err() != context.Canceled || state.largeNoticeDoc != nil || !state.filesDialogOpen {
		t.Fatalf("files dialog kept old job: job=%v canceled=%v marker=%v open=%t", state.largeSearch, ctx.Err(), state.largeNoticeDoc, state.filesDialogOpen)
	}
}

func TestReplaceOpenWarningCancelsPendingLargeSearch(t *testing.T) {
	state, _ := largeReplaceFixture(t)
	state.query.Insert("alpha")
	job, ctx := pendingLargeScopeSearch(state)
	defer job.cancel()
	state.replaceAllOpenDocuments()
	if state.largeSearch != nil || ctx.Err() != context.Canceled || !strings.Contains(state.notice, "large file") {
		t.Fatalf("replace-open warning kept old job: job=%v canceled=%v notice=%q", state.largeSearch, ctx.Err(), state.notice)
	}
}
