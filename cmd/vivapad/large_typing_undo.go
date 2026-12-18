package main

import (
	"strings"
	"time"

	"vivapad/internal/document"
)

const (
	undoLargeBurstCommand  = "Undo Typing Burst"
	largeTypingCoalesceWin = 900 * time.Millisecond
)

type largeTypingTracker struct {
	runs          []int
	redoRuns      []int
	lastEnd       int64
	lastBackStart int64
	lastAt        time.Time
}

func (state *model) ensureLargeTypingTracker(doc *document.Document) *largeTypingTracker {
	if state.largeTypingRuns == nil {
		state.largeTypingRuns = make(map[*document.Document]*largeTypingTracker)
	}
	tr := state.largeTypingRuns[doc]
	if tr == nil {
		tr = &largeTypingTracker{}
		state.largeTypingRuns[doc] = tr
	}
	return tr
}

func (state *model) resetLargeTypingTracker(doc *document.Document) {
	if state.largeTypingRuns != nil {
		delete(state.largeTypingRuns, doc)
	}
}

func isCoalescableTypingChunk(start, end int64, value string, paste bool) bool {
	if paste || start != end || value == "" {
		return false
	}
	return !strings.ContainsAny(value, "\r\n\t ")
}

func (state *model) recordLargeTypingEdit(doc *document.Document, start, end int64, value string, typing bool) {
	if doc == nil {
		return
	}
	tr := state.ensureLargeTypingTracker(doc)
	now := state.nowTime()
	coalesceInsert := typing && isCoalescableTypingChunk(start, end, value, false)
	coalesceBackspace := typing && value == "" && end > start && end-start <= 4
	inWindow := len(tr.runs) > 0 && !tr.lastAt.IsZero() && now.Sub(tr.lastAt) <= largeTypingCoalesceWin
	if coalesceInsert && inWindow && tr.lastEnd == start {
		tr.runs[len(tr.runs)-1]++
	} else if coalesceBackspace && inWindow && tr.lastBackStart == end {
		tr.runs[len(tr.runs)-1]++
	} else {
		tr.runs = append(tr.runs, 1)
	}
	tr.redoRuns = tr.redoRuns[:0]
	switch {
	case coalesceInsert:
		tr.lastEnd = start + int64(len(value))
		tr.lastBackStart = -1
		tr.lastAt = now
	case coalesceBackspace:
		tr.lastEnd = -1
		tr.lastBackStart = start
		tr.lastAt = now
	default:
		tr.lastEnd = -1
		tr.lastBackStart = -1
		tr.lastAt = time.Time{}
	}
}

func (state *model) noteRawLargeHistoryStep(doc *document.Document, redo bool) {
	tr := state.largeTypingRuns[doc]
	if tr == nil {
		return
	}
	tr.lastAt = time.Time{}
	if !redo {
		if n := len(tr.runs); n > 0 {
			if tr.runs[n-1] > 1 {
				tr.runs[n-1]--
			} else {
				tr.runs = tr.runs[:n-1]
			}
			tr.redoRuns = append(tr.redoRuns, 1)
		}
	} else {
		if n := len(tr.redoRuns); n > 0 {
			if tr.redoRuns[n-1] > 1 {
				tr.redoRuns[n-1]--
			} else {
				tr.redoRuns = tr.redoRuns[:n-1]
			}
			tr.runs = append(tr.runs, 1)
		}
	}
}

func (state *model) undoLargeTypingBurst(doc *document.Document, redo bool) {
	if doc == nil || doc.LargeFile() == nil {
		return
	}
	if state.cancelLargeComposition(doc) {
		return
	}
	if !state.largeInputAllowed(doc) {
		return
	}
	steps := 1
	tr := state.largeTypingRuns[doc]
	if tr != nil {
		tr.lastAt = time.Time{}
		if !redo && len(tr.runs) > 0 {
			steps = max(1, tr.runs[len(tr.runs)-1])
			tr.runs = tr.runs[:len(tr.runs)-1]
		} else if redo && len(tr.redoRuns) > 0 {
			steps = max(1, tr.redoRuns[len(tr.redoRuns)-1])
			tr.redoRuns = tr.redoRuns[:len(tr.redoRuns)-1]
		}
	}
	applied := 0
	var targetOff int64
	for i := 0; i < steps; i++ {
		off, ok := doc.Overlay().HistoryStart(redo)
		if !ok {
			break
		}
		var changed bool
		if redo {
			changed = doc.Overlay().Redo()
		} else {
			changed = doc.Overlay().Undo()
		}
		if !changed {
			break
		}
		targetOff = off
		applied++
	}
	if applied > 0 {
		if tr != nil {
			if !redo {
				tr.redoRuns = append(tr.redoRuns, applied)
			} else {
				tr.runs = append(tr.runs, applied)
			}
		}
		state.clearLargeSelection(doc)
		state.focusLargeOffset(doc, targetOff)
		state.invalidator.Invalidate()
	}
}

func (state *model) userHistoryLarge(doc *document.Document, redo bool) {
	if state.groupLargeTypingUndo {
		state.undoLargeTypingBurst(doc, redo)
		return
	}
	state.historyLarge(doc, redo)
}
