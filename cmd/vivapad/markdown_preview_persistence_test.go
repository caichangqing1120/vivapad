package main

import (
	"testing"
)

func TestMarkdownPreviewPreferencesRoundTrip(t *testing.T) {
	state := newModel()
	state.markdownPreviewOpen = true
	state.markdownPreviewOnly = true
	state.markdownSplit.ratio = 0.63

	stored := state.currentPreferences()
	if stored.MarkdownPreviewMode != "only" {
		t.Fatalf("saved markdown preview mode = %q, want only", stored.MarkdownPreviewMode)
	}
	if stored.MarkdownPreviewRatio != 0.63 {
		t.Fatalf("saved markdown preview ratio = %g, want 0.63", stored.MarkdownPreviewRatio)
	}

	restored := newModel()
	restored.applyPreferences(stored)
	if !restored.markdownPreviewOpen || !restored.markdownPreviewOnly {
		t.Fatalf("restored markdown preview state = open:%v only:%v, want open only", restored.markdownPreviewOpen, restored.markdownPreviewOnly)
	}
	if restored.markdownSplit.ratio != 0.63 {
		t.Fatalf("restored markdown preview ratio = %g, want 0.63", restored.markdownSplit.ratio)
	}
}
