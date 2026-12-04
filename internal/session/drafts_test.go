package session

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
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

func TestLoadDraftsRejectsFutureUnknownAndTruncatedJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "session-drafts.json")
	valid := DraftState{
		Tabs:        []DraftTab{{Index: 0, Name: "new 1", Content: "unique payload"}},
		Active:      0,
		LeftActive:  -1,
		RightActive: -1,
	}
	if err := SaveDrafts(path, valid); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string][]byte{
		"future version": bytes.Replace(raw, []byte(`"version":1`), []byte(`"version":2`), 1),
		"unknown field":  bytes.Replace(raw, []byte(`"version":1`), []byte(`"version":1,"future_flag":true`), 1),
		"truncated JSON": raw[:len(raw)-3],
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			casePath := filepath.Join(t.TempDir(), "session-drafts.json")
			if err := os.WriteFile(casePath, data, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadDrafts(casePath); err == nil {
				t.Fatalf("LoadDrafts accepted %s", name)
			}
		})
	}
}

func TestCheckDraftsSizeAndPreserveBackup(t *testing.T) {
	// 3 tabs x 2 MiB of '<' is 6 MiB raw, but >36 MiB once JSON-escaped.
	chunk := strings.Repeat("<", 2<<20)
	overflow := DraftState{
		Tabs: []DraftTab{
			{Index: 0, Name: "new 1", Content: chunk},
			{Index: 1, Name: "new 2", Content: chunk},
			{Index: 2, Name: "new 3", Content: chunk},
		},
		Active:      0,
		LeftActive:  -1,
		RightActive: -1,
	}
	if err := CheckDraftsSize(overflow); !errors.Is(err, ErrDraftsTooLarge) {
		t.Fatalf("CheckDraftsSize(escaped overflow) = %v, want ErrDraftsTooLarge", err)
	}
	overflow.Tabs = overflow.Tabs[:2]
	if err := CheckDraftsSize(overflow); err != nil {
		t.Fatalf("CheckDraftsSize(two tabs) = %v, want nil", err)
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "session-drafts.json")
	original1 := []byte(`{"version":2,"tabs":[{"name":"future-1"}]}`)
	if err := os.WriteFile(path, original1, 0600); err != nil {
		t.Fatal(err)
	}
	backup1, err := PreserveDraftsBackup(path)
	if err != nil {
		t.Fatal(err)
	}
	got1, err := os.ReadFile(backup1)
	if err != nil || !bytes.Equal(got1, original1) {
		t.Fatalf("backup1 = %q, %v; want %q", got1, err, original1)
	}
	original2 := []byte(`{"version":3,"tabs":[{"name":"future-2"}]}`)
	if err := os.WriteFile(path, original2, 0600); err != nil {
		t.Fatal(err)
	}
	backup2, err := PreserveDraftsBackup(path)
	if err != nil {
		t.Fatal(err)
	}
	if backup2 == backup1 {
		t.Fatalf("second backup overwrote first backup path: %q", backup2)
	}
	got1After, err := os.ReadFile(backup1)
	if err != nil || !bytes.Equal(got1After, original1) {
		t.Fatalf("first backup was modified: %q, %v", got1After, err)
	}
	got2, err := os.ReadFile(backup2)
	if err != nil || !bytes.Equal(got2, original2) {
		t.Fatalf("backup2 = %q, %v; want %q", got2, err, original2)
	}
}
