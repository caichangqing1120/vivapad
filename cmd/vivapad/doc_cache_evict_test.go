package main

import (
	"testing"

	"vivapad/internal/document"
	"vivapad/internal/syntax"
)

func TestPruneBackgroundDocCachesKeepsVisibleAndEvictsLRU(t *testing.T) {
	state := newModel()
	docs := []*document.Document{state.space.Current()}
	for i := 0; i < 4; i++ {
		docs = append(docs, state.space.NewDocument())
	}
	var shared syntax.Highlighter
	for _, doc := range docs {
		doc.Editor.Insert("package bench\nfunc work() int { return 1 }\n")
		if state.asyncHighlighters == nil {
			state.asyncHighlighters = make(map[*document.Document]*syntax.AsyncLineHighlighter)
		}
		state.asyncHighlighters[doc] = syntax.NewAsyncLineHighlighter(".go", &shared, func() {})
		state.foldCache[doc] = foldCache{value: doc.Editor.String()}
		session := state.ensureDocSession(doc)
		session.docText = docTextCacheEntry{revision: doc.Editor.TrackEdits(), value: doc.Editor.String()}
		session.hasDocText = true
		session.overviewRuler = overviewRulerCache{totalLines: 2, lineStarts: []int{0, 20}}
		session.hasOverviewRuler = true
	}
	// User fold intent, document text, undo history and caret must survive cache eviction.
	state.folded[docs[0]] = map[int]bool{1: true}
	docs[0].Editor.Insert("\nsecond line\n")
	docs[0].Editor.MoveTo(3, false)
	textBefore := docs[0].Editor.String()
	caretBefore := docs[0].Editor.Caret()
	if !docs[0].Editor.CanUndo() {
		t.Fatal("expected undo history before eviction")
	}
	state.changeView[docs[0]] = &changeViewCache{value: textBefore}
	state.functionSymbols[docs[0]] = functionSymbolCache{value: textBefore, mode: ".go"}
	state.udlHighlights[docs[0]] = udlHighlightCache{value: textBefore, mode: ".go"}

	visit := func(index int) {
		t.Helper()
		if !state.space.Select(index) {
			t.Fatalf("select %d", index)
		}
		state.pruneBackgroundDocCaches()
	}
	visit(0)
	if len(state.docCacheOrder) != 1 {
		t.Fatalf("order after first paint = %d, want 1", len(state.docCacheOrder))
	}
	visit(1)
	visit(2)
	visit(3)
	if len(state.docCacheOrder) > docCacheRetainLimit {
		t.Fatalf("retained %d docs, limit %d", len(state.docCacheOrder), docCacheRetainLimit)
	}
	if state.asyncHighlighters[docs[0]] != nil {
		t.Fatal("oldest background tab kept its async highlighter")
	}
	if _, ok := state.foldCache[docs[0]]; ok {
		t.Fatal("oldest background tab kept its fold cache")
	}
	if _, ok := state.changeView[docs[0]]; ok {
		t.Fatal("oldest background tab kept its change view cache")
	}
	if _, ok := state.functionSymbols[docs[0]]; ok {
		t.Fatal("oldest background tab kept its function symbol cache")
	}
	if _, ok := state.udlHighlights[docs[0]]; ok {
		t.Fatal("oldest background tab kept its UDL highlight cache")
	}
	if session := state.docSession(docs[0]); session.hasDocText || session.hasOverviewRuler {
		t.Fatal("oldest background tab kept derived session caches")
	}
	if got := docs[0].Editor.String(); got != textBefore {
		t.Fatalf("document text changed after eviction: %q", got)
	}
	if got := docs[0].Editor.Caret(); got != caretBefore {
		t.Fatalf("caret changed after eviction: %d, want %d", got, caretBefore)
	}
	if !docs[0].Editor.CanUndo() {
		t.Fatal("undo history was discarded by cache eviction")
	}
	if !state.folded[docs[0]][1] {
		t.Fatal("folded-line intent was discarded")
	}
	if state.asyncHighlighters[docs[1]] == nil {
		t.Fatal("second-oldest background tab was evicted before the limit")
	}

	// Returning to the evicted tab re-promotes it and evicts the next LRU tab.
	visit(0)
	if state.asyncHighlighters[docs[1]] != nil {
		t.Fatal("LRU did not advance after returning to an evicted tab")
	}
	if _, ok := state.foldCache[docs[3]]; !ok {
		t.Fatal("recently visible tab lost its cache")
	}
}

func TestPruneBackgroundDocCachesProtectsSplitViewDocs(t *testing.T) {
	state := newModel()
	docs := []*document.Document{state.space.Current()}
	for i := 0; i < 3; i++ {
		docs = append(docs, state.space.NewDocument())
	}
	var shared syntax.Highlighter
	if state.asyncHighlighters == nil {
		state.asyncHighlighters = make(map[*document.Document]*syntax.AsyncLineHighlighter)
	}
	for _, doc := range docs {
		doc.Editor.Insert("func f() {}\n")
		state.asyncHighlighters[doc] = syntax.NewAsyncLineHighlighter(".go", &shared, func() {})
	}

	// Line 1 is visible in pane 0, line 3 in pane 1.
	state.splitEnabled = true
	state.paneDocs = [2]*document.Document{docs[1], docs[3]}
	if !state.space.Select(1) {
		t.Fatal("select pane 0 doc")
	}
	state.pruneBackgroundDocCaches()

	if state.asyncHighlighters[docs[3]] == nil {
		t.Fatal("split-view pane document was evicted")
	}
	if state.asyncHighlighters[docs[1]] == nil {
		t.Fatal("active pane document was evicted")
	}
}
