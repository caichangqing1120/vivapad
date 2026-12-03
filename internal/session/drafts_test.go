package session

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"vivapad/internal/document"
)

func TestDraftsRoundTripAndClear(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "session-drafts.json")
	filePath := filepath.Join(dir, "notes.txt")
	sum := sha256.Sum256([]byte("disk"))
	digest := hex.EncodeToString(sum[:])

	got, err := LoadDrafts(path)
	if err != nil || !reflect.DeepEqual(got, EmptyDraftState()) {
		t.Fatalf("missing drafts = %+v, %v", got, err)
	}

	want := DraftState{
		Tabs: []DraftTab{
			{
				Index:            0,
				Name:             "new 1",
				Content:          "hello\nworld",
				Encoding:         document.UTF8,
				Language:         ".go",
				LanguageSelected: true,
				LineEnding:       document.LF,
				LineEndings:      "L",
				SelectionStart:   2,
				SelectionEnd:     5,
				Pane:             0,
				Pinned:           true,
				RTL:              true,
				TabColor:         2,
			},
			{
				Index:          2,
				Path:           filePath,
				Name:           "notes.txt",
				Content:        "edited\ndisk",
				Encoding:       document.GB18030,
				DiskEncoding:   document.UTF8,
				LineEnding:     document.CRLF,
				LineEndings:    "W",
				DiskDigest:     digest,
				SelectionStart: 6,
				SelectionEnd:   6,
				Pane:           1,
				ReadOnly:       true,
			},
		},
		Active:      1,
		LeftActive:  0,
		RightActive: 1,
		Split:       true,
		ActivePane:  1,
		Divider:     0.45,
	}

	if err := SaveDrafts(path, want); err != nil {
		t.Fatal(err)
	}
	got, err = LoadDrafts(path)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("round trip = %+v, %v; want %+v", got, err, want)
	}
	if err := ClearDrafts(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("drafts file still exists: %v", err)
	}
}

func TestDraftsValidationRejectsInvalidState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session-drafts.json")
	badCases := []DraftState{
		{Active: 0, LeftActive: -1, RightActive: -1},
		{Tabs: []DraftTab{{Index: -1, Name: "new 1", Content: "a"}}, Active: -1, LeftActive: -1, RightActive: -1},
		{Tabs: []DraftTab{{Index: 0, Name: "new 1", Content: "a", DiskDigest: "abc"}}, Active: -1, LeftActive: -1, RightActive: -1},
		{Tabs: []DraftTab{{Index: 0, Path: "relative.txt", Name: "relative.txt", Content: "a"}}, Active: -1, LeftActive: -1, RightActive: -1},
		{Tabs: []DraftTab{{Index: 0, Name: "new 1", Content: "a", SelectionEnd: 9}}, Active: -1, LeftActive: -1, RightActive: -1},
		{Tabs: []DraftTab{{Index: 0, Name: "new 1", Content: "a", Pane: 1}}, Active: -1, LeftActive: -1, RightActive: -1},
	}
	for index, tc := range badCases {
		if err := SaveDrafts(path, tc); err == nil {
			t.Errorf("case %d: expected validation error", index)
		}
	}
}
