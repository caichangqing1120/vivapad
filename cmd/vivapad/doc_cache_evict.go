package main

import (
	"vivapad/internal/document"
)

// docCacheRetainLimit bounds how many documents keep heavy derived caches
// (full-text highlight snapshots, fold scans, overview ruler line starts).
// Visible documents are always retained; the rest age out in LRU order. Tabs
// past the limit rebuild caches on demand without touching document text,
// undo history, caret state or the user's folded-line intent.
const docCacheRetainLimit = 3

// modelDocCacheState tracks the recency order used to evict background-tab
// derived caches. It intentionally holds only pointers: document content and
// user state live on document.Document and the other model maps.
type modelDocCacheState struct {
	docCacheOrder []*document.Document
}

// pruneBackgroundDocCaches is called once per paint. It records which document
// was painted and releases heavy derived caches from inactive tabs beyond the
// retain limit.
func (state *model) pruneBackgroundDocCaches() {
	if state.space == nil || len(state.space.Documents) == 0 {
		return
	}
	visible := make(map[*document.Document]bool, 2)
	if current := state.space.Current(); current != nil {
		visible[current] = true
		state.touchDocCache(current)
	}
	if state.splitEnabled {
		for _, doc := range state.paneDocs {
			if doc != nil && !visible[doc] {
				visible[doc] = true
				state.touchDocCache(doc)
			}
		}
	}
	if state.comparison != nil {
		for _, doc := range state.comparison.docs {
			if doc != nil && !visible[doc] {
				visible[doc] = true
				state.touchDocCache(doc)
			}
		}
	}

	// Drop closed documents from the recency list; releaseDocument already
	// cleared their caches.
	order := state.docCacheOrder[:0]
	for _, doc := range state.docCacheOrder {
		if state.documentOpen(doc) {
			order = append(order, doc)
		}
	}
	state.docCacheOrder = order

	for len(state.docCacheOrder) > docCacheRetainLimit {
		oldest := state.docCacheOrder[len(state.docCacheOrder)-1]
		if visible[oldest] {
			break
		}
		state.docCacheOrder = state.docCacheOrder[:len(state.docCacheOrder)-1]
		state.evictDocDerivedCaches(oldest)
	}
}

func (state *model) documentOpen(doc *document.Document) bool {
	if doc == nil || state.space == nil {
		return false
	}
	for _, open := range state.space.Documents {
		if open == doc {
			return true
		}
	}
	return false
}

// touchDocCache moves doc to the front of the recency list without allocating
// once the slice has grown.
func (state *model) touchDocCache(doc *document.Document) {
	order := state.docCacheOrder
	index := -1
	for i, entry := range order {
		if entry == doc {
			index = i
			break
		}
	}
	switch {
	case index == 0:
		return
	case index > 0:
		copy(order[1:index+1], order[:index])
		order[0] = doc
	default:
		order = append(order, nil)
		copy(order[1:], order[:len(order)-1])
		order[0] = doc
	}
	state.docCacheOrder = order
}

// evictDocDerivedCaches releases caches that are pure functions of document
// text. Document content, undo history, caret/selection and folded-line intent
// stay on the document and are never discarded here.
func (state *model) evictDocDerivedCaches(doc *document.Document) {
	if doc == nil {
		return
	}
	if async := state.asyncHighlighters[doc]; async != nil {
		async.Close()
		delete(state.asyncHighlighters, doc)
	}
	delete(state.lineHighlighters, doc)
	delete(state.ansiBackgrounds, doc)
	delete(state.lightweightPlainCache, doc)
	delete(state.foldCache, doc)
	delete(state.changeView, doc)
	delete(state.functionSymbols, doc)
	delete(state.udlHighlights, doc)
	state.dropDocPerfCaches(doc)
	if s := state.docSession(doc); s != nil {
		s.overviewRuler = overviewRulerCache{}
		s.hasOverviewRuler = false
		s.logTimeline = logTimelineCacheEntry{}
		s.hasLogTimeline = false
		s.markdownAST = markdownASTCache{}
		s.hasMarkdownAST = false
		s.outline = outlineSessionCache{}
		s.hasOutline = false
		s.smartPill = smartPillSessionCache{}
		s.stickyScroll = stickyScrollSessionCache{}
		s.statusSel = statusSelectionCache{}
	}
	if state.outlineCacheDoc == doc {
		state.outlineCacheDoc = nil
		state.outlineNodes = nil
		state.outlineFlat = nil
	}
	if lf := doc.LargeFile(); lf != nil {
		lf.TrimCache()
	}
}
