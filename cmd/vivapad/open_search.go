package main

import (
	"context"
	"errors"
	"fmt"

	"vivapad/internal/crashguard"
	"vivapad/internal/document"
	"vivapad/internal/regexengine"
	"vivapad/internal/searchfiles"
)

type openSearchSource struct {
	snapshot documentSnapshot
	source   document.SearchSource
}

type openSearchJob struct {
	query   string
	options document.SearchOptions
	sources []openSearchSource
	cancel  context.CancelFunc
	reply   chan openSearchReply
}

type openSearchReply struct {
	result  searchfiles.Result
	sources []*document.Document
	err     error
}

func (state *model) cancelOpenSearch() {
	if job := state.openSearch; job != nil {
		job.cancel()
		state.openSearch = nil
	}
}

func (state *model) findAllOpenDocuments() {
	state.cancelLargeSearch()
	state.clearLargeSearchNotice()
	state.cancelFileSearch()
	state.clearResultFocus()
	state.resultSelected = -1
	query := state.query.String()
	if query == "" {
		state.notice = "Enter text to find"
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	job := &openSearchJob{query: query, options: state.searchOptions, cancel: cancel, reply: make(chan openSearchReply, 1)}
	bytes := int64(0)
	large := false
	for _, doc := range state.space.Documents {
		snapshot := captureDocumentSnapshot(doc)
		source := document.SearchSource{Path: snapshot.path, Text: snapshot.value, Encoding: doc.Encoding(), DiskDigest: doc.DiskDigest()}
		job.sources = append(job.sources, openSearchSource{snapshot: snapshot, source: source})
		bytes += snapshot.size
		large = large || snapshot.file != nil
	}
	state.openSearch = job
	state.discardFileResults()
	// Keep tiny scratch searches immediate; file scans and sizeable buffers never block events.
	if !large && bytes < 256<<10 {
		job.reply <- runOpenSearch(ctx, job)
		state.consumeOpenSearch()
		return
	}
	state.notice = state.tr("Searching open documents... (Esc to cancel)", "正在搜索已打开文档…（Esc 取消）")
	wake := state.invalidator.Invalidate
	crashguard.Go(func() {
		job.reply <- runOpenSearch(ctx, job)
		wake()
	})
	state.invalidator.Invalidate()
}

func runOpenSearch(ctx context.Context, job *openSearchJob) openSearchReply {
	reply := openSearchReply{}
	for _, source := range job.sources {
		if err := ctx.Err(); err != nil {
			reply.err = err
			return reply
		}
		remaining := max(1, 2000-len(reply.result.Matches))
		var part searchfiles.Result
		var err error
		s := source.snapshot
		if s.file != nil {
			part, err = searchfiles.FindLargeSource(ctx, s.path, source.source.Encoding, s.file, s.overlay, s.size, s.revision, job.query, job.options, remaining)
			if errors.Is(err, regexengine.ErrRE2OnlySearch) {
				reply.result.FilesSkipped++
				continue
			}
		} else {
			part, err = searchfiles.FindSource(ctx, source.source, job.query, job.options, remaining)
		}
		if err != nil {
			reply.err = err
			return reply
		}
		reply.result.FilesSearched++
		if len(reply.result.Matches) == 2000 {
			if len(part.Matches) != 0 {
				reply.result.Truncated = true
				break
			}
			continue
		}
		reply.result.Matches = append(reply.result.Matches, part.Matches...)
		for range part.Matches {
			reply.sources = append(reply.sources, s.doc)
		}
		if part.Truncated {
			reply.result.Truncated = true
			break
		}
	}
	return reply
}

func (state *model) consumeOpenSearch() {
	job := state.openSearch
	if job == nil {
		return
	}
	if state.query.String() != job.query || state.searchOptions != job.options {
		state.cancelOpenSearch()
		state.notice = "Search canceled"
		return
	}
	for _, source := range job.sources {
		if state.documentIndex(source.snapshot.doc) < 0 || !source.snapshot.current() {
			state.cancelOpenSearch()
			state.notice = staleSearchResultNotice
			return
		}
	}
	select {
	case reply := <-job.reply:
		state.cancelOpenSearch()
		if reply.err != nil {
			state.notice = reply.err.Error()
			return
		}
		state.replaceFileResults(reply.result)
		state.resultOffset, state.resultSelected, state.resultQuery = 0, -1, job.query
		state.resultDocument, state.resultDocuments, state.resultOpenDocuments = nil, reply.sources, true
		state.resultsOpen, state.searchOpen, state.goToOpen = true, false, false
		state.activeBottomDock = "results"
		state.notice = fmt.Sprintf("%d matches in open documents", len(reply.result.Matches))
		if reply.result.Truncated {
			state.notice = "Showing first 2000 matches in open documents"
		}
		if reply.result.FilesSkipped != 0 {
			state.notice += fmt.Sprintf("; %d large files skipped; use Find All in Current Document", reply.result.FilesSkipped)
		}
		state.invalidator.Invalidate()
	default:
	}
}
