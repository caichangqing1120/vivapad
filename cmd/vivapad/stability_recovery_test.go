package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"vivapad/internal/drafttrash"
	"vivapad/internal/recovery"
)

func TestStabilityLiveWindowKeepsOwnership(t *testing.T) {
	session := filepath.Join(t.TempDir(), "session.json")
	a := newStartupModelMode(nil, session, true)
	defer a.shutdownLightRecovery(false)
	a.space.Current().Editor.Insert("active scratch")
	a.snapshotRecovery()
	if err := a.recoveryWriter.Wait(); err != nil {
		t.Fatal(err)
	}
	for _, independent := range []bool{true, false} {
		b := newStartupModelMode(nil, session, independent)
		if b.recoveredDocCount != 0 {
			t.Error("active window was restored")
		}
		b.shutdownLightRecovery(false)
	}
	if _, err := os.Stat(a.recoveryPath); err != nil {
		t.Fatal(err)
	}
	a.shutdownLightRecovery(false)
	next := newStartupModel(nil, session)
	defer next.shutdownLightRecovery(false)
	if next.recoveredDocCount != 1 {
		t.Fatal("abandoned window not recovered")
	}
	got, ok, err := recovery.LoadExisting(next.recoveryPath)
	if err != nil || !ok || len(got.Tabs) != 1 || got.Tabs[0].Content != "active scratch" {
		t.Fatal("original removed before handoff was durable", err)
	}
}

func TestStabilityLightDiskConflictBeforeFirstCheckpoint(t *testing.T) {
	path := smallLightFixtureFile(t)
	session := filepath.Join(t.TempDir(), "session.json")
	a := newStartupModel([]string{path}, session)
	doc := a.space.Current()
	if err := os.WriteFile(path, []byte(strings.Repeat("external\n", 300)), 0600); err != nil {
		t.Fatal(err)
	}
	doc.Editor.MoveTo(0, false)
	doc.Editor.Insert("mine\n")
	forceLightCheckpoint(t, a, doc)
	a.shutdownLightRecovery(false)
	b := newStartupModel(nil, session)
	defer b.shutdownLightRecovery(false)
	recovered := b.space.Current()
	if recovered.Path != "" || !recovered.Dirty() || !strings.HasPrefix(recovered.Editor.String(), "mine\n") {
		t.Fatalf("draft not detached safely: path=%q dirty=%t", recovered.Path, recovered.Dirty())
	}
	if err := recovered.Save(""); err == nil {
		t.Fatal("silent overwrite allowed")
	}
	if raw, err := os.ReadFile(path); err != nil || !strings.HasPrefix(string(raw), "external") {
		t.Fatal("base changed")
	}
	recovered.Editor.MoveTo(0, false)
	recovered.Editor.Insert("again\n")
	forceLightCheckpoint(t, b, recovered)
	b.shutdownLightRecovery(false)
	c := newStartupModel(nil, session)
	defer c.shutdownLightRecovery(false)
	if cur := c.space.Current(); cur.Path != "" || !strings.HasPrefix(cur.Editor.String(), "again\nmine") {
		t.Fatal("detached draft not recoverable twice")
	}
}

func TestStabilityLightRetryWithoutTyping(t *testing.T) {
	path := smallLightFixtureFile(t)
	root := t.TempDir()
	block := filepath.Join(root, lightRecoveryDirectory)
	if e := os.WriteFile(block, []byte("block"), 0600); e != nil {
		t.Fatal(e)
	}
	s := newStartupModel([]string{path}, filepath.Join(root, "session.json"))
	defer s.shutdownLightRecovery(false)
	d := s.space.Current()
	d.Editor.Insert("unsaved edit")
	s.snapshotRecovery()
	entry := s.lightRecovery[d]
	entry.lastEdit = time.Now().Add(-time.Minute)
	s.snapshotRecovery()
	deadline := time.Now().Add(3 * time.Second)
	for entry.journal.LastError() == "" && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond * 10)
	}
	if entry.journal.LastError() == "" {
		t.Fatal("fixture did not fail")
	}
	if err := os.Rename(block, block+"-old"); err != nil {
		t.Fatal(err)
	}
	entry.lastCheckpoint = time.Now().Add(-time.Minute)
	s.snapshotRecovery()
	entry.journal.stop(false)
	if _, err := os.Stat(entry.journal.path); err != nil {
		t.Errorf("no checkpoint after temporary outage: %v", err)
	}
}

func TestStabilityArchiveFullKeepsDraftOpen(t *testing.T) {
	s := newStartupModel(nil, filepath.Join(t.TempDir(), "session.json"))
	s.closeUnsavedDraftToTrash = true
	for i := 0; i < drafttrash.MaxEntries+1; i++ {
		d := s.space.NewDocument()
		d.Editor.Insert("draft " + strconv.Itoa(i))
		s.showInActivePane(d)
	}
	s.startBatchClose(nil)
	if s.pendingClose < 0 || s.draftTrashCount() != drafttrash.MaxEntries {
		t.Fatalf("silently closed all: %s pending=%d", s.notice, s.pendingClose)
	}
	if doc := s.space.Documents[s.pendingClose]; !doc.Dirty() || doc.Editor.String() != "draft 25" {
		t.Fatal("lost overflow")
	}
}

// An external rewrite can leave two unsaved buffers for the same source:
// the isolated recovery draft and a newly edited copy of the current file.
func TestStabilityLightSeparateConflictAndCurrentFile(t *testing.T) {
	path := smallLightFixtureFile(t)
	session := filepath.Join(t.TempDir(), "session.json")
	initial := newStartupModel([]string{path}, session)
	original := initial.space.Current()
	original.Editor.Insert("before conflict\n")
	forceLightCheckpoint(t, initial, original)
	initial.shutdownLightRecovery(false)
	if err := os.WriteFile(path, []byte(strings.Repeat("replacement\n", 200)), 0600); err != nil {
		t.Fatal(err)
	}
	next := newStartupModel([]string{path}, session)
	defer next.shutdownLightRecovery(false)
	if len(next.space.Documents) != 2 {
		t.Fatalf("expected separate draft and file, got %d", len(next.space.Documents))
	}
	var raw, detached int
	for i, d := range next.space.Documents {
		if d.Path == "" {
			detached = i
		} else {
			raw = i
		}
	}
	if raw == detached {
		t.Fatal("missing disk or conflict tab")
	}
	for i, prefix := range map[int]string{raw: "current edits\n", detached: "draft edits\n"} {
		d := next.space.Documents[i]
		d.Editor.MoveTo(0, false)
		d.Editor.Insert(prefix)
	}
	next.snapshotRecovery()
	for _, e := range next.lightRecovery {
		e.lastEdit = time.Now().Add(-time.Minute)
	}
	next.snapshotRecovery()
	if len(next.lightRecovery) != 2 {
		t.Fatalf("checkpoint count %d", len(next.lightRecovery))
	}
	if next.lightRecovery[next.space.Documents[raw]].journal.path == next.lightRecovery[next.space.Documents[detached]].journal.path {
		t.Error("two buffers share one recovery file")
	}
	next.shutdownLightRecovery(false)
	restart := newStartupModel(nil, session)
	defer restart.shutdownLightRecovery(false)
	if len(restart.space.Documents) != 2 {
		t.Fatalf("two unsaved buffers needed, got %d", len(restart.space.Documents))
	}
	for _, d := range restart.space.Documents {
		want := "current edits\nreplacement"
		if d.Path == "" {
			want = "draft edits\nbefore conflict"
		}
		if !d.Dirty() || !strings.HasPrefix(d.Editor.String(), want) {
			t.Fatalf("lost %q after second restart", want)
		}
	}
	for _, d := range restart.space.Documents {
		if d.Path == "" {
			restart.removeLightRecovery(d, true)
		}
	}
	restart.shutdownLightRecovery(false)
	final := newStartupModel(nil, session)
	defer final.shutdownLightRecovery(false)
	if final.recoveredDocCount != 1 || !strings.HasPrefix(final.space.Current().Editor.String(), "current edits\nreplacement") {
		t.Fatal("discarding draft damaged the current file's journal")
	}
}
