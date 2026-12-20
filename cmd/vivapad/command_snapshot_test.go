package main

import (
	"reflect"
	"strings"
	"testing"

	"github.com/vivaui/viva/text"
)

func TestCommandReadOnlyAvoidsFullSnapshot(t *testing.T) {
	for _, command := range []string{"Document Map", "Select All", "Word Wrap", "Show Line Numbers", "Zoom In", "Zoom Out", "Restore Default Zoom"} {
		t.Run(command, func(t *testing.T) {
			state := newModel()
			state.preferencesPath = ""
			doc := state.space.Current()
			doc.Editor.Insert(strings.Repeat("alpha\nbeta\n", 1024))
			valid := func() bool { return reflect.ValueOf(doc.Editor).Elem().FieldByName("textValid").Bool() }
			if valid() {
				t.Fatal("fixture must have no cached full text")
			}
			revision := doc.Editor.TrackEdits()
			state.command(command)
			if doc.Editor.TrackEdits() != revision {
				t.Fatal("read-only command edited text")
			}
			if valid() {
				t.Fatal("read-only command materialized full text")
			}
		})
	}
}

func TestCommandReadOnlyPreservesPendingAnchorsAndBookmarks(t *testing.T) {
	state := newModel()
	doc := state.space.Current()
	doc.Editor.Insert("a\nb\nc")
	state.setBookmarkLines(doc, []int{1})
	state.selectAnchors[0] = selectAnchor{doc: doc, index: 3, value: doc.Editor.String()}
	doc.Editor.SetSelection(text.Range{})
	doc.Editor.Insert("prefix\n")
	state.command("Select All")
	if got := state.bookmarkLines(doc); len(got) != 1 || got[0] != 2 {
		t.Fatalf("bookmarks %v", got)
	}
	if anchor := state.selectAnchors[0]; anchor.index != 10 || anchor.value != doc.Editor.String() {
		t.Fatalf("anchor %+v", anchor)
	}
}
