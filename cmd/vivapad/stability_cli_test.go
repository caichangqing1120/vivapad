package main

import (
	"github.com/vivaui/viva/text"
	"os"
	"path/filepath"
	"testing"
	"time"
	"vivapad/internal/recovery"
	"vivapad/internal/singleinstance"
)

func TestStabilityCLIStdinAndFailedWait(t *testing.T) {
	s, driver := startDriver(t)
	dir := t.TempDir()
	runtimeDir := filepath.Join(dir, "runtime")
	if err := s.listenForLaunchRequests(runtimeDir); err != nil {
		t.Fatal(err)
	}
	defer s.launchServer.Close()
	p := filepath.Join(dir, "existing.txt")
	if err := os.WriteFile(p, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	s.openArguments([]string{p}, nil)
	doc := s.space.Current()
	doc.Editor.Insert("new ")
	doc.Editor.SetSelection(text.Range{Start: 0, End: doc.Editor.RuneCount()})
	send := func(req singleinstance.LaunchRequest) chan bool {
		done := make(chan bool, 1)
		go func() {
			ok, err := singleinstance.TrySendWait(singleInstanceEndpoint(runtimeDir), req)
			done <- ok && err == nil
		}()
		return done
	}
	done := send(singleinstance.LaunchRequest{Args: []string{"--wait", "-"}, Stdin: "stdin data", HasStdin: true, Cwd: dir})
	pumpUntil(t, driver, 3*time.Second, func() bool { return len(s.launchWaiters) == 1 })
	if next := s.space.Current(); next == doc || next.Path != "" || next.Editor.String() != "stdin data" || doc.Editor.String() != "new old" || !doc.Editor.CanUndo() {
		t.Errorf("stdin changed existing tab: %q undo=%t", doc.Editor.String(), doc.Editor.CanUndo())
	} else {
		s.closeTab(s.documentIndex(next))
		if s.pendingClose >= 0 {
			s.finishClose(true)
		}
		select {
		case ok := <-done:
			if !ok {
				t.Error("stdin not forwarded")
			}
		case <-time.After(2 * time.Second):
			t.Error("stdin wait blocked")
		}
	}
	failed := send(singleinstance.LaunchRequest{Args: []string{"--wait", "missing-parent/a.txt"}, Cwd: dir})
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); {
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		select {
		case <-failed:
			if s.notice == "" {
				t.Error("missing error notice")
			}
			return
		case <-time.After(10 * time.Millisecond):
		}
	}
	t.Error("client blocked after open failed")
}

func TestStabilityCLINewFile(t *testing.T) {
	for _, ipc := range []bool{false, true} {
		dir := t.TempDir()
		path := filepath.Join(dir, "planned.txt")
		s := newStartupModel(nil, filepath.Join(dir, "state", "session.json"))
		if ipc {
			s.applyIncomingLaunchRequest(singleinstance.LaunchRequest{Args: []string{path}})
		} else {
			s.openArguments([]string{path}, nil)
		}
		d := s.space.Current()
		d.Editor.Insert("new file")
		s.space.NewDocument().Editor.Insert("other unsaved tab")
		s.snapshotRecovery()
		if err := s.recoveryWriter.Wait(); err != nil {
			t.Error(err)
		}
		got, ok, err := recovery.LoadExisting(s.recoveryPath)
		if err != nil || !ok || len(got.Tabs) != 2 || got.Tabs[0].Content != "new file" || got.Tabs[0].Path != "" {
			t.Errorf("recovery failed: %+v %v", got, err)
		}
		if !s.save(s.documentIndex(d), false) {
			t.Errorf("first save failed: %s", s.notice)
			continue
		}
		b, err := os.ReadFile(path)
		if err != nil || string(b) != "new file" || d.Dirty() || d.DiskDigest() == "" {
			t.Fatalf("first save: %q %v", b, err)
		}
		if err := os.WriteFile(path, []byte("external"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := d.Save(path); err == nil {
			t.Fatal("second save missed disk conflict")
		}
	}
}

func TestStabilityCLINewFileCannotReplaceRacingCreator(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "raced.txt")
	s := newModel()
	s.openArguments([]string{path}, nil)
	doc := s.space.Current()
	doc.Editor.Insert("private")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := doc.Save(path); err == nil {
		t.Error("overwrote another creator's empty file")
	}
	if data, err := os.ReadFile(path); err != nil || len(data) != 0 || !doc.Dirty() {
		t.Fatalf("conflict data=%q err=%v dirty=%t", data, err, doc.Dirty())
	}
	if err := doc.Save(filepath.Join(dir, "other.txt")); err != nil {
		t.Fatal(err)
	}
}

func TestStabilityCLIExplicitDocumentAfterRecovery(t *testing.T) {
	dir := t.TempDir()
	sessionPath := filepath.Join(dir, "session.json")
	path := filepath.Join(dir, "file.json")
	if e := os.WriteFile(path, []byte("{\"file\":1}"), 0600); e != nil {
		t.Fatal(e)
	}
	a := newStartupModelMode(nil, sessionPath, true)
	a.space.Current().Editor.Insert("{\"draft\":1}")
	a.snapshotRecovery()
	if e := a.recoveryWriter.Wait(); e != nil {
		t.Fatal(e)
	}
	a.shutdownLightRecovery(false)
	b := newStartupModel([]string{path}, sessionPath)
	b.applyLaunchPlan(parseLaunchPlan([]string{"--json", path}, fileExistsOnDisk), "", false)
	if b.space.Current().Name != "file.json" || b.space.Current().Editor.String() == "{\"file\":1}" {
		t.Errorf("format targeted %s", b.space.Current().Name)
	}
	for _, doc := range b.space.Documents {
		if doc.Path == "" && doc.Editor.String() != "{\"draft\":1}" {
			t.Errorf("unrelated tab changed: %q", doc.Editor.String())
		}
	}
}
