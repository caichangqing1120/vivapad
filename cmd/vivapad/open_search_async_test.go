package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

func waitOpenSearch(t *testing.T, state *model) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for state.openSearch != nil {
		state.consumeOpenSearch()
		if time.Now().After(deadline) {
			t.Fatal("open document search did not finish")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestOpenDocumentSearchPublishesOnlyCurrentSnapshot(t *testing.T) {
	state, _ := largeReplaceFixture(t)
	state.query.Insert("alpha")
	state.findAllOpenDocuments()
	if state.openSearch == nil {
		t.Fatal("large document search ran synchronously on the UI thread")
	}
	state.query.Insert("new")
	waitOpenSearch(t, state)
	if state.resultOpenDocuments || len(state.fileResults.Matches) != 0 {
		t.Fatal("search published results for an obsolete query")
	}
}

func TestOpenDocumentSearchCanBeCanceled(t *testing.T) {
	state, _ := largeReplaceFixture(t)
	state.query.Insert("alpha")
	state.findAllOpenDocuments()
	if state.openSearch == nil {
		t.Fatal("missing cancellable search")
	}
	state.cancelFileSearch()
	if state.openSearch != nil {
		t.Fatal("cancel kept the open document job")
	}
}

func TestOpenDocumentSearchRejectsEditedSnapshot(t *testing.T) {
	state, _ := startDriver(t)
	doc := state.space.Current()
	doc.Editor.Insert(strings.Repeat("alpha beta\n", 30000))
	state.query.Insert("alpha")
	state.findAllOpenDocuments()
	job := state.openSearch
	if job == nil {
		t.Fatal("sizeable buffer search ran on the UI thread")
	}
	// An equal-length edit must also invalidate an already completed worker reply.
	doc.Editor.SetSelection(text.Range{Start: 0, End: 5})
	doc.Editor.Insert("omega")
	waitOpenSearch(t, state)
	if state.resultsOpen || len(state.fileResults.Matches) != 0 || state.notice != staleSearchResultNotice {
		t.Fatalf("published an edited source: results=%d notice=%q", len(state.fileResults.Matches), state.notice)
	}
}

func TestOpenDocumentSearchEscapeCancelsWorker(t *testing.T) {
	state, _ := largeReplaceFixture(t)
	state.query.Insert("alpha")
	state.findAllOpenDocuments()
	job := state.openSearch
	if job == nil {
		t.Fatal("missing background search")
	}
	result := state.handleKey(gfx.KeyEvent{Key: gfx.KeyEscape})
	if !result.Handled || state.openSearch != nil {
		t.Fatal("Escape did not cancel the open-document job")
	}
	select {
	case <-job.reply:
	case <-time.After(3 * time.Second):
		t.Fatal("canceled worker did not return")
	}
}

func TestOpenDocumentSearchClosingSourceCancelsWorker(t *testing.T) {
	state, _ := largeReplaceFixture(t)
	state.query.Insert("alpha")
	state.findAllOpenDocuments()
	job := state.openSearch
	state.releaseDocument(state.space.Current())
	if state.openSearch != nil {
		t.Fatal("closing the source left a background reader alive")
	}
	select {
	case <-job.reply:
	case <-time.After(3 * time.Second):
		t.Fatal("worker did not finish after closing its source")
	}
}

func TestOpenDocumentSearchHonorsCanceledContext(t *testing.T) {
	state, _ := startDriver(t)
	doc := state.space.Current()
	doc.Editor.Insert("alpha\n")
	snapshot := captureDocumentSnapshot(doc)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	reply := runOpenSearch(ctx, &openSearchJob{
		query:   "alpha",
		sources: []openSearchSource{{snapshot: snapshot}},
	})
	if !errors.Is(reply.err, context.Canceled) || len(reply.result.Matches) != 0 {
		t.Fatalf("canceled scan returned %+v", reply)
	}
}
