package main

import (
	"context"
	"fmt"
	"regexp"
	"vivapad/internal/crashguard"

	"vivapad/internal/document"
	"vivapad/internal/fastsearch"
	"vivapad/internal/largefile"
	"vivapad/internal/searchfiles"
)

type largeSearchJob struct {
	doc            *document.Document
	query          string
	options        document.SearchOptions
	sourceQuery    string
	sourceOptions  document.SearchOptions
	revision       uint64
	overlayMode    bool
	overlayVersion uint64
	all            bool
	cancel         context.CancelFunc
	reply          chan largeSearchReply
}

type largeSearchReply struct {
	result largefile.SearchResult
	hit    largefile.Match
	found  bool
	err    error
}

func (state *model) setLargeSearchNotice(doc *document.Document, message string) {
	state.notice = message
	state.largeNoticeDoc, state.largeNoticeText = doc, message
}

func (state *model) clearLargeSearchNotice() {
	state.largeNoticeDoc, state.largeNoticeText = nil, ""
}

func (state *model) cancelLargeSearch() {
	if job := state.largeSearch; job != nil {
		state.largeSearch = nil
		job.cancel()
		if state.notice == "Searching large file..." {
			state.notice = ""
		}
	}
}

func (state *model) startLargeSearch(doc *document.Document, all, backward bool) {
	query := state.query.String()
	if query == "" {
		state.notice = "Enter text to find"
		return
	}
	state.startLargeSearchWith(doc, query, state.searchOptions, all, backward)
}

func (state *model) startLargeSearchWith(doc *document.Document, query string, options document.SearchOptions, all, backward bool) {
	state.cancelLargeSearch()
	state.cancelFileSearch()
	file := doc.LargeFile()
	overlay := doc.Overlay()
	overlayMode := doc.OverlayEditing() && overlay != nil
	var overlayVersion uint64
	if overlayMode {
		overlayVersion = overlay.Version()
	}
	ctx, cancel := context.WithCancel(context.Background())
	job := &largeSearchJob{doc: doc, query: query, options: options,
		sourceQuery: state.query.String(), sourceOptions: state.searchOptions, all: all, cancel: cancel,
		revision: file.Progress().Revision, overlayMode: overlayMode, overlayVersion: overlayVersion,
		reply: make(chan largeSearchReply, 1)}
	state.largeSearch = job
	view := state.largeView(doc, state.activePane)
	_, _, boundary := view.position()
	if view.anchor != view.caret && backward {
		caret := view.caret
		view.caret = min(view.anchor, view.caret)
		_, _, boundary = view.position()
		view.caret = caret
	} else if view.hit.Line != 0 && view.hit.Offset == view.hit.End && boundary == view.hit.Offset && !backward {
		boundary++
	}
	if all {
		state.discardFileResults()
	}
	state.notice = "Searching large file..."
	wake := state.invalidator.Invalidate
	crashguard.Go(func() {
		options := largefile.SearchOptions(job.options)
		var reply largeSearchReply
		if overlayMode {
			if all {
				reply.result, reply.err = overlay.Search(ctx, query, options, largefile.MaxMatches)
			} else {
				reply.hit, reply.found, reply.err = overlay.Find(ctx, query, options, boundary, backward)
			}
		} else {
			if all {
				if options.Regex && largefile.IsLineScopedPCRE(query) {
					if _, re2Err := regexp.Compile(query); re2Err != nil {
						reply.result, reply.err = file.SearchLinePCRE(ctx, query, options, largefile.MaxMatches)
					} else {
						reply.result, reply.err = searchLargeFast(ctx, file, query, options, largefile.MaxMatches)
					}
				} else {
					reply.result, reply.err = searchLargeFast(ctx, file, query, options, largefile.MaxMatches)
				}
			} else {
				if options.Regex && largefile.IsLineScopedPCRE(query) {
					if _, re2Err := regexp.Compile(query); re2Err != nil {
						res, pErr := file.SearchLinePCRE(ctx, query, options, largefile.MaxMatches)
						reply.err = pErr
						if pErr == nil && len(res.Matches) > 0 {
							reply.hit, reply.found = pickDirectionalMatch(res.Matches, boundary, backward)
						}
					} else {
						reply.hit, reply.found, reply.err = file.Find(ctx, query, options, boundary, backward)
					}
				} else {
					reply.hit, reply.found, reply.err = file.Find(ctx, query, options, boundary, backward)
				}
			}
		}
		job.reply <- reply
		wake()
	})
}

func searchLargeFast(ctx context.Context, file *largefile.File, query string, opts largefile.SearchOptions, limit int) (largefile.SearchResult, error) {
	if file.Progress().Size < 2<<20 {
		return file.Search(ctx, query, opts, limit)
	}
	fres, err := fastsearch.SearchReaderAt(ctx, file, file.Progress().Size, query, fastsearch.Options{
		MatchCase:  opts.MatchCase,
		WholeWord:  opts.WholeWord,
		Regex:      opts.Regex,
		MaxMatches: limit,
	}, nil)
	if err != nil {
		return largefile.SearchResult{}, err
	}
	out := largefile.SearchResult{Truncated: fres.Truncated, Matches: make([]largefile.Match, len(fres.Matches))}
	for i, m := range fres.Matches {
		out.Matches[i] = largefile.Match{
			Line:    m.Line,
			Column:  m.Column,
			Offset:  m.Offset,
			End:     m.End,
			Preview: m.Preview,
		}
	}
	return out, nil
}

func pickDirectionalMatch(matches []largefile.Match, boundary int64, backward bool) (largefile.Match, bool) {
	if len(matches) == 0 {
		return largefile.Match{}, false
	}
	if backward {
		for i := len(matches) - 1; i >= 0; i-- {
			if matches[i].Offset < boundary {
				return matches[i], true
			}
		}
		return matches[len(matches)-1], true
	}
	for _, m := range matches {
		if m.Offset >= boundary {
			return m, true
		}
	}
	return matches[0], true
}

func (state *model) consumeLargeSearch() {
	job := state.largeSearch
	if job == nil {
		return
	}
	select {
	case reply := <-job.reply:
		state.largeSearch = nil
		job.cancel()
		if state.space.Current() != job.doc || state.query.String() != job.sourceQuery || state.searchOptions != job.sourceOptions {
			if state.notice == "Searching large file..." {
				state.notice = ""
			}
			return
		}
		if reply.err != nil {
			state.setLargeSearchNotice(job.doc, reply.err.Error())
			return
		}
		if job.overlayMode {
			if ov := job.doc.Overlay(); !job.doc.OverlayEditing() || ov == nil || ov.Version() != job.overlayVersion {
				state.setLargeSearchNotice(job.doc, staleSearchResultNotice)
				return
			}
		} else if job.doc.LargeFile().Progress().Revision != job.revision {
			state.setLargeSearchNotice(job.doc, staleSearchResultNotice)
			return
		}
		if !job.all {
			if reply.found {
				state.jumpLarge(job.doc, reply.hit.Line, reply.hit)
				view := state.largeView(job.doc, state.activePane)
				view.hitQuery = job.sourceQuery
				view.hitOptions = job.sourceOptions
				view.hitOverlayVersion = job.overlayVersion
				view.hitHasIdentity = true
				state.setLargeSearchNotice(job.doc, "")
			} else {
				state.setLargeSearchNotice(job.doc, "Text not found")
			}
			return
		}
		result := searchfiles.Result{FilesSearched: 1, Truncated: reply.result.Truncated}
		for _, match := range reply.result.Matches {
			result.Matches = append(result.Matches, searchfiles.Match{
				Path:          job.doc.Path,
				Line:          match.Line,
				Column:        match.Column,
				Start:         int(match.Offset),
				End:           int(match.End),
				Preview:       match.Preview,
				LargeMatch:    true,
				LargeOffset:   match.Offset,
				LargeEnd:      match.End,
				LargeRevision: job.revision,
				LargeOverlay:  job.overlayMode,
			})
		}
		state.replaceFileResults(result)
		state.resultDocument, state.resultQuery, state.largeResultRevision = job.doc, job.query, job.revision
		state.largeResultOverlay, state.largeResultOverlayVersion = job.overlayMode, job.overlayVersion
		state.resultOffset, state.resultSelected = 0, -1
		state.resultsOpen, state.searchOpen, state.goToOpen = true, false, false
		state.setLargeSearchNotice(job.doc, fmt.Sprintf("%d matches in current document", len(result.Matches)))
		if result.Truncated {
			state.setLargeSearchNotice(job.doc, "Showing first 2000 matches in current document")
		}
	default:
	}
}

func (state *model) openLargeResult(doc *document.Document, match searchfiles.Match, index int) bool {
	overlayExpected := state.largeResultOverlay
	wantOverlayVer := state.largeResultOverlayVersion
	wantRev := state.largeResultRevision
	off, endOff := int64(match.Start), int64(match.End)
	if match.LargeMatch {
		overlayExpected = match.LargeOverlay
		wantOverlayVer = match.LargeRevision
		wantRev = match.LargeRevision
		off, endOff = match.LargeOffset, match.LargeEnd
	}
	if overlayExpected {
		if ov := doc.Overlay(); !doc.OverlayEditing() || ov == nil || ov.Version() != wantOverlayVer {
			state.notice = staleSearchResultNotice
			return false
		}
	} else if doc.LargeFile().Progress().Revision != wantRev {
		state.notice = staleSearchResultNotice
		return false
	}
	state.cancelLiveComposition()
	state.space.Select(state.documentIndex(doc))
	state.activateOpenedDocument(doc)
	state.jumpLarge(doc, match.Line, largefile.Match{Line: match.Line, Column: match.Column, Offset: off, End: endOff, Preview: match.Preview})
	state.selectFileResult(index)
	state.notice = ""
	return true
}
