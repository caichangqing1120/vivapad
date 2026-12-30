package main

import (
	"testing"

	"vivapad/internal/document"
)

func TestMarkdownPreviewSelectionRange(t *testing.T) {
	state := newModel()
	state.markdownSelection.doc = document.New("sample.md")
	state.markdownSelection.text = "Title\nbody text"
	state.markdownSelection.anchor = 11
	state.markdownSelection.caret = 0
	start, end, ok := state.markdownPreviewSelectionRange()
	if !ok || start != 0 || end != 11 {
		t.Fatalf("selection range = %d:%d, ok=%v", start, end, ok)
	}
}

func TestMarkdownPreviewSelectionOffsetUsesNearestLine(t *testing.T) {
	state := newModel()
	state.markdownSelection.doc = document.New("sample.md")
	state.appendMarkdownPreviewSelectionLine("first", 10, 20, 50, 20)
	state.appendMarkdownPreviewSelectionLine("second", 10, 45, 60, 20)
	if got := state.markdownPreviewSelectionOffset(35, 52); got <= 5 {
		t.Fatalf("selection offset = %d, want an offset in second line", got)
	}
}
