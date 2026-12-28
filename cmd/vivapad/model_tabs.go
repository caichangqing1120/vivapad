package main

import (
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/logfilter"
	"vivapad/internal/pipeline"
	"vivapad/internal/searchfiles"
	"vivapad/internal/workspace"
)

func (state *model) closeTab(index int) {
	if state.overlayModal() {
		return
	}
	closed := state.space.Documents[index]
	if state.space.IsSoleBlankUntitled() && !state.isPinned(closed) {
		return
	}
	state.flushQuickNote(closed)
	forceClose := state.isLiveStreamDoc(closed) && state.isReadOnly(closed)
	if err := state.space.Close(index, forceClose); errors.Is(err, workspace.ErrDirty) {
		if !state.autoArchiveDraftClose(index) {
			state.pendingClose = index
		}
	} else if err != nil {
		state.notice = err.Error()
	} else if len(state.space.Documents) == 1 && state.space.Documents[0] == closed {
		return
	} else {
		state.recordClosed(closed)
		state.releaseDocument(closed)
		state.rebindClosedDocument(closed)
	}
}

func (state *model) releaseDocument(doc *document.Document) {
	if state.markdownAnchorDoc == doc {
		state.markdownAnchorDoc = nil
		state.markdownPendingAnchor = ""
	}
	if job := state.csvStats; job != nil && job.source.doc == doc {
		state.cancelCSVStats()
	}
	if job := state.openSearch; job != nil {
		for _, source := range job.sources {
			if source.snapshot.doc == doc {
				state.cancelOpenSearch()
				break
			}
		}
	}
	if state.logFilter != nil && state.logFilter.doc == doc {
		state.cancelLogFilterJob()
		state.logFilter.doc = nil
		state.logFilter.source = documentSnapshot{}
		state.logFilter.result = logfilter.Result{}
	}
	if state.pipelineUI != nil && (state.pipelineUI.lastDoc == doc || (state.pipelineUI.fullJob != nil && state.pipelineUI.fullJob.doc == doc) || (state.pipelineUI.job != nil && state.pipelineUI.job.doc == doc)) {
		state.cancelPipelineJob()
		state.pipelineUI.lastDoc = nil
		state.pipelineUI.lines = nil
		state.pipelineUI.srcLines = nil
		state.pipelineUI.diffRows = nil
		state.pipelineUI.result = pipeline.Result{}
	}
	if state.searchEngineCache.doc == doc {
		state.searchEngineCache = searchEngineCache{}
	}
	if state.liveSearchDoc == doc {
		state.liveSearchDoc = nil
		state.liveSearchMark = text.Span{}
	}
	if state.searchSelectionScope.doc == doc {
		state.searchSelectionScope = searchSelectionBounds{}
	}
	if state.outlineCacheDoc == doc {
		state.outlineCacheDoc = nil
		state.outlineNodes = nil
		state.outlineFlat = nil
	}
	if state.timeSliceUI != nil && state.timeSliceUI.doc == doc {
		state.cancelTimeSliceJob()
		state.timeSliceUI.doc = nil
	}
	if state.timelineBrush.doc == doc {
		state.timelineBrush = timelineBrushState{}
	}
	if state.localHistoryUI != nil && state.localHistoryUI.doc == doc {
		state.localHistoryUI.open = false
		state.localHistoryUI.doc = nil
		state.localHistoryUI.preview = ""
		state.localHistoryUI.diffRows = nil
	}
	if state.comparison != nil && (state.comparison.docs[0] == doc || state.comparison.docs[1] == doc) {
		state.clearComparison()
	}
	if state.largeCopy != nil && state.largeCopy.doc == doc {
		state.cancelLargeCopy()
	}
	if state.largeExtract != nil && state.largeExtract.doc == doc {
		state.cancelLargeExtract()
	}
	if err := state.removeOverlayJournal(doc); err != nil {
		state.notice = err.Error()
	}
	delete(state.overlayJournals, doc)
	state.releaseExternalWatch(doc)
	delete(state.udlHighlights, doc)
	state.releaseDocumentComposition(doc)
	state.stopMonitor(doc)
	delete(state.monitors, doc)
	// Closing a tab is an explicit discard or a completed save; its lightweight
	// checkpoint must not resurrect the content on the next launch.
	state.removeLightRecovery(doc, true)
	delete(state.autoSave.revisions, doc)
	delete(state.autoSave.lastEditAt, doc)
	if state.largeSearch != nil && state.largeSearch.doc == doc {
		state.cancelLargeSearch()
	}
	if state.largeEnd != nil && state.largeEnd.doc == doc {
		state.cancelLargeEnd()
	}
	if state.largeNoticeDoc == doc {
		if state.notice == state.largeNoticeText {
			state.notice = ""
		}
		state.largeNoticeDoc, state.largeNoticeText = nil, ""
	}
	if state.largeDragDoc == doc {
		state.largeDrag, state.largeDragDoc = 0, nil
	}
	delete(state.largeViews, doc)
	delete(state.csvTables, doc)
	state.deleteDocSession(doc)
	delete(state.updates.approved, doc)
	if state.allowClose == nil {
		delete(state.closingTabSettings, doc)
		delete(state.closingOwners, doc)
	}
	state.resetLargeTypingTracker(doc)
	_ = doc.Close()
	state.cleanupCompressedArchive(doc)
	// A tab strip may not paint again while its view is hidden. Rebuild its
	// scratch list on demand instead of keeping a closed document alive.
	state.paneTabScratch = [2][]*document.Document{}
	delete(state.tabHitIndices, doc)
	for pane, anchor := range state.paneTabAnchor {
		if anchor == doc {
			state.paneTabAnchor[pane] = nil
		}
	}
	delete(state.editors, doc)
	delete(state.secondEditors, doc)
	delete(state.paneOwner, doc)
	delete(state.languages, doc)
	delete(state.legacyRecovery, doc)
	if state.pipelineUI != nil && state.pipelineUI.lastDoc == doc {
		state.pipelineUI.lastDoc = nil
	}
	delete(state.lineHighlighters, doc)
	if async := state.asyncHighlighters[doc]; async != nil {
		async.Close()
	}
	delete(state.asyncHighlighters, doc)
	delete(state.ansiBackgrounds, doc)
	delete(state.bookmarks, doc)
	delete(state.styledMarks, doc)
	delete(state.largeStyledTokens, doc)
	delete(state.changeView, doc)
	state.dropDocPerfCaches(doc)
	if state.streamDocs[doc] && (strings.Contains(state.notice, "stdin") || strings.Contains(state.notice, "标准输入")) {
		state.notice = ""
	}
	delete(state.streamDocs, doc)
	for id, streamDoc := range state.liveStreams {
		if streamDoc == doc {
			delete(state.liveStreams, id)
		}
	}
	if state.wb != nil {
		state.wb.ClearDocumentDecorations(documentDecorationKey(doc))
	}
	if state.noChangeNoticeDoc == doc {
		state.retireNoChangeNotice("")
	}
	for pane := range state.multiSelections {
		if state.multiSelections[pane].doc == doc {
			state.multiSelections[pane] = multiSelectionState{}
		}
	}
	delete(state.folded, doc)
	delete(state.foldCache, doc)
	delete(state.lightweightPlainCache, doc)
	delete(state.hiddenLines, doc)
	delete(state.hiddenValue, doc)
	delete(state.functionSymbols, doc)
	if state.documentListAnchor == doc {
		state.documentListAnchor = nil
	}
	for _, ids := range state.documentListRowIDs {
		delete(ids, doc)
	}
	delete(state.windowsSelected, doc)
	delete(state.windowsRowIDs, doc)
	if state.windowsFocused == doc {
		state.windowsFocused = nil
	}
	if state.functionPaintDoc == doc {
		state.functionPaintDoc, state.functionPaintValue, state.functionPaintMode = nil, "", ""
	}
	delete(state.readOnly, doc)
	delete(state.pinned, doc)
	delete(state.tabColors, doc)
	if state.altEditorGesture.doc == doc {
		state.altEditorGesture = altEditorGesture{}
	}
	for pane := range state.selectAnchors {
		if state.selectAnchors[pane].doc == doc {
			state.selectAnchors[pane] = selectAnchor{}
		}
		if state.rectangles[pane].doc == doc {
			state.rectangles[pane] = rectangleSelection{}
		}
		for _, transition := range state.rectangleHistory[pane] {
			if transition.doc == doc {
				state.rectangleHistory[pane] = nil
				state.rectangleHistoryIndex[pane] = 0
				break
			}
		}
		for _, transition := range state.multiSelectionHistory[pane] {
			if transition.doc == doc {
				state.multiSelectionHistory[pane] = nil
				state.multiSelectionHistoryIndex[pane] = 0
				break
			}
		}
	}
	if state.marks.doc == doc {
		state.marks = searchMarkCache{}
	}
	if state.markedDocument == doc {
		state.markedDocument, state.markedValue, state.markedSpans = nil, "", nil
		state.markedTracking = indicatorTracker{}
	}
	if state.resultDocument == doc {
		state.discardFileResults()
	}
	if state.resultOpenDocuments {
		if page := state.openResults; page != nil && page.counts[doc] > 0 {
			n := page.counts[doc]
			if page.total > openPageSize {
				// A canceled worker can still read its old snapshot and counts.
				sources := slices.DeleteFunc(slices.Clone(page.sources), func(s openSearchSource) bool { return s.snapshot.doc == doc })
				query := state.resultQuery
				state.discardFileResults()
				if len(sources) > 0 && query == state.query.String() && page.options == state.searchOptions {
					state.startOpenSearch(&openSearchJob{query: query, options: page.options, sources: sources, page: page})
				}
				state.fireLaunchWaitersForDoc(doc)
				return
			}
			delete(page.counts, doc)
			for i, source := range page.sources {
				if source.snapshot.doc == doc {
					page.sources = slices.Delete(page.sources, i, i+1)
					break
				}
			}
			page.total -= n
		}
		matches := state.fileResults.Matches[:0]
		sources := state.resultDocuments[:0]
		rowIDs := state.resultRowIDs[:0]
		previousCount := len(state.resultDocuments)
		removedBefore, selectedRemoved := 0, false
		offsetRemoved := 0
		for index, source := range state.resultDocuments {
			if source != doc {
				matches = append(matches, state.fileResults.Matches[index])
				sources = append(sources, source)
				rowIDs = append(rowIDs, state.resultRowIDs[index])
			} else {
				if index < state.resultSelected {
					removedBefore++
				}
				if index < state.resultOffset {
					offsetRemoved++
				}
				selectedRemoved = selectedRemoved || index == state.resultSelected
			}
		}
		if selectedRemoved {
			state.resultSelected = -1
		} else if state.resultSelected >= 0 {
			state.resultSelected -= removedBefore
		}
		for index := len(matches); index < len(state.fileResults.Matches); index++ {
			state.fileResults.Matches[index] = searchfiles.Match{}
			state.resultDocuments[index] = nil
		}
		state.fileResults.Matches, state.resultDocuments, state.resultRowIDs = matches, sources, rowIDs
		state.resultOffset = min(state.resultOffset-offsetRemoved, max(0, len(matches)-1))
		if len(sources) < previousCount {
			if len(sources) == 0 {
				state.discardFileResults()
				state.notice = "No search results remain"
			} else if state.fileResults.Truncated {
				state.notice = strconv.Itoa(len(matches)) + " matches remain from a truncated search"
			} else {
				state.notice = strconv.Itoa(len(matches)) + " matches remain in open documents"
			}
		}
	}
	state.fireLaunchWaitersForDoc(doc)
}

func (state *model) clearCloseSnapshot() {
	state.pendingClose, state.allowClose = -1, nil
	state.closingDocs, state.closingActive = nil, nil
	state.closingTabSettings = nil
	state.closingOwners, state.closingPaneDocs = nil, [2]*document.Document{}
	state.closingSplit = false
}

func (state *model) continueWindowClose(allow func()) {
	for index, doc := range state.space.Documents {
		if state.updates.approved[doc] {
			continue
		}
		state.flushQuickNote(doc)
		if doc.Dirty() && (state.isQuickNote(doc) || !state.willStoreInSession(doc)) {
			state.pendingClose, state.allowClose = index, allow
			state.invalidator.Invalidate()
			return
		}
	}
	if index, ok := state.overflowSessionDraftIndex(); ok {
		state.notice = state.tr(
			"Session drafts exceed 32 MiB; save or discard tabs to close",
			"会话草稿超过 32 MiB 上限；请保存或放弃部分标签页后再关闭",
		)
		state.pendingClose, state.allowClose = index, allow
		state.invalidator.Invalidate()
		return
	}
	if state.updates.restarting {
		state.finishUpdateInstall(allow)
		return
	}
	if !state.persistSession() {
		state.clearCloseSnapshot()
		state.invalidator.Invalidate()
		return
	}
	allow()
}
