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

// Keep only one batch of previews and stable row IDs. Counts and source
// snapshots let later pages skip documents that cannot intersect the batch.
const openPageSize = 4096

type openSearchSummary struct {
	total, offset     int
	searched, skipped int
	counts            map[*document.Document]int
	sources           []openSearchSource
	options           document.SearchOptions
}

type openSearchJob struct {
	page             *openSearchSummary
	offset, navigate int
	query            string
	options          document.SearchOptions
	sources          []openSearchSource
	cancel           context.CancelFunc
	reply            chan openSearchReply
}

type openSearchReply struct {
	summary openSearchSummary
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
	state.recordFindHistory(query)
	job := &openSearchJob{query: query, options: state.searchOptions}
	for _, doc := range state.space.Documents {
		snapshot := captureDocumentSnapshot(doc)
		source := document.SearchSource{Path: snapshot.path, Text: snapshot.value, Encoding: doc.Encoding(), DiskDigest: doc.DiskDigest()}
		job.sources = append(job.sources, openSearchSource{snapshot: snapshot, source: source})
	}
	state.discardFileResults()
	state.startOpenSearch(job)
}

func (state *model) changeOpenPage(offset, navigate int) bool {
	page := state.openResults
	if page == nil || state.openSearch != nil || offset < 0 || offset >= page.total {
		return false
	}
	if state.query.String() != state.resultQuery || state.searchOptions != page.options {
		state.notice = staleSearchResultNotice
		return false
	}
	state.startOpenSearch(&openSearchJob{query: state.resultQuery, options: page.options, sources: page.sources, page: page, offset: offset, navigate: navigate})
	return true
}

func (state *model) startOpenSearch(job *openSearchJob) {
	ctx, cancel := context.WithCancel(context.Background())
	job.cancel, job.reply = cancel, make(chan openSearchReply, 1)
	var bytes int64
	large := false
	for _, src := range job.sources {
		bytes += src.snapshot.size
		large = large || src.snapshot.file != nil
	}
	state.openSearch = job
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
	reply := openSearchReply{summary: openSearchSummary{counts: make(map[*document.Document]int), options: job.options, offset: job.offset}}
	page := &reply.summary
	for _, source := range job.sources {
		if err := ctx.Err(); err != nil {
			return openSearchReply{err: err}
		}
		s := source.snapshot
		skip := max(0, job.offset-page.total)
		limit := openPageSize - len(reply.result.Matches)
		var matches []searchfiles.Match
		var total int
		var err error
		if job.page != nil && (limit == 0 || skip >= job.page.counts[s.doc]) {
			total = job.page.counts[s.doc]
		} else if s.file != nil {
			matches, total, err = searchfiles.FindLargePage(ctx, s.reader(), s.path, source.source.Encoding, s.file, s.overlay, s.size, s.revision, job.query, job.options, skip, limit)
			if errors.Is(err, regexengine.ErrRE2OnlySearch) {
				reply.result.FilesSkipped++
				continue
			}
		} else {
			matches, total, err = searchfiles.FindSourcePage(ctx, source.source, job.query, job.options, skip, limit)
		}
		if err != nil {
			return openSearchReply{err: err}
		}
		if job.page != nil && total != job.page.counts[s.doc] {
			return openSearchReply{err: errors.New(staleSearchResultNotice)}
		}
		reply.result.FilesSearched++
		if total > 0 {
			page.total += total
			page.counts[s.doc] = total
			page.sources = append(page.sources, source)
		}
		reply.result.Matches = append(reply.result.Matches, matches...)
		for range matches {
			reply.sources = append(reply.sources, s.doc)
		}
	}
	// Refreshing a page only visits sources with hits. Keep the original
	// scan statistics, including documents with no hits and skipped files.
	if job.page != nil {
		reply.result.FilesSearched = job.page.searched
		reply.result.FilesSkipped = job.page.skipped
	}
	page.searched, page.skipped = reply.result.FilesSearched, reply.result.FilesSkipped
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
		group := true
		if job.page != nil && state.openResults != nil {
			group = state.resultGroupByFile
		}
		state.replaceFileResults(reply.result)
		state.openResults = &reply.summary
		state.resultGroupByFile = group
		state.resultOffset, state.resultSelected, state.resultQuery = 0, -1, job.query
		state.resultDocument, state.resultDocuments, state.resultOpenDocuments = nil, reply.sources, true
		state.resultsOpen, state.searchOpen, state.goToOpen = true, false, false
		state.activeBottomDock = "results"
		state.notice = fmt.Sprintf("%d matches in open documents", reply.summary.total)
		if reply.result.FilesSkipped != 0 {
			state.notice += fmt.Sprintf("; %d large files skipped; use Find All in Current Document", reply.result.FilesSkipped)
		}
		if job.navigate != 0 && len(reply.sources) > 0 {
			target := 0
			if job.navigate < 0 {
				target = len(reply.sources) - 1
			}
			state.openFileResult(target)
		}
		state.invalidator.Invalidate()
	default:
	}
}
