package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"vivapad/internal/document"
	"vivapad/internal/overlaylog"
)

func finishLargeSaveAs(t *testing.T, state *model, doc *document.Document, target string) {
	t.Helper()
	state.saveLargeFilePicker = func(app.SaveFileOptions) (string, error) { return target, nil }
	state.save(state.documentIndex(doc), true)
	if state.largeSave == nil {
		t.Fatal(state.notice)
	}
	<-state.largeSave.done
	state.consumeOverlaySave()
}

func TestLargeSaveAsProtectedDestination(t *testing.T) {
	for _, kind := range []string{"private file", "open file hard link"} {
		t.Run(kind, func(t *testing.T) {
			state, doc, _ := journalFixture(t)
			target := filepath.Join(filepath.Dir(doc.Path), "other.txt")
			if err := os.WriteFile(target, []byte("untouched\r\n"), 0600); err != nil {
				t.Fatal(err)
			}
			choice := target
			if kind == "private file" {
				state.preferencesPath = target
			} else {
				other, err := document.OpenSearchDocument(target, document.UTF8, 1<<20)
				if err != nil {
					t.Fatal(err)
				}
				if err := state.space.AddOpened(other); err != nil {
					t.Fatal(err)
				}
				choice = target + ".alias"
				if err := os.Link(target, choice); err != nil {
					t.Fatal(err)
				}
			}
			if err := doc.Overlay().Insert(0, []byte("draft")); err != nil {
				t.Fatal(err)
			}
			oldPath := doc.Path
			state.saveLargeFilePicker = func(app.SaveFileOptions) (string, error) { return choice, nil }
			state.save(state.documentIndex(doc), true)
			if job := state.largeSave; job != nil {
				<-job.done
				state.consumeOverlaySave()
				t.Error("started save to protected destination")
			}
			data, err := os.ReadFile(choice)
			if err != nil || string(data) != "untouched\r\n" || doc.Path != oldPath || !doc.Dirty() {
				t.Fatalf("target %q, source %s, dirty %v, err %v", data, doc.Path, doc.Dirty(), err)
			}
		})
	}
}

func TestLargeSaveAsRecoveryIdentity(t *testing.T) {
	for _, same := range []bool{false, true} {
		name := "new path"
		if same {
			name = "same path"
		}
		t.Run(name, func(t *testing.T) {
			state, doc, oldLog := journalFixture(t)
			oldPath := doc.Path
			oldLock, err := os.Stat(oldLog + ".lock")
			if err != nil {
				t.Fatal(err)
			}
			target := oldPath
			if !same {
				target = filepath.Join(filepath.Dir(oldPath), "new.txt")
			}
			if err := doc.Overlay().Insert(0, []byte("saved ")); err != nil {
				t.Fatal(err)
			}
			finishLargeSaveAs(t, state, doc, target)
			if !doc.OverlayEditing() || doc.Dirty() {
				t.Fatalf("save: %s", state.notice)
			}
			j := state.overlayJournals[doc]
			if err := j.flush(context.Background()); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(oldLog); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("old journal still offered: %v", err)
			}
			lock, err := os.Stat(oldLog + ".lock")
			if err != nil || !os.SameFile(lock, oldLock) {
				t.Fatalf("old lock replaced: %v", err)
			}
			fp, err := doc.Overlay().Fingerprint()
			if err != nil {
				t.Fatal(err)
			}
			newLog := overlaylog.LogPath(state.largeRecoveryDir(), fp.Path)
			if other, err := overlaylog.Create(newLog, fp); !errors.Is(err, overlaylog.ErrLocked) {
				if other != nil {
					_ = other.Close()
				}
				t.Fatalf("new lock: %v", err)
			}
			if !same {
				oldFP, err := overlaylog.ComputeFingerprint(oldPath)
				if err != nil {
					t.Fatal(err)
				}
				other, err := overlaylog.Create(oldLog, oldFP)
				if err != nil {
					t.Fatal(err)
				}
				if err = other.Remove(); err != nil {
					t.Fatal(err)
				}
			}
			if err := doc.Overlay().Insert(0, []byte("next ")); err != nil {
				t.Fatal(err)
			}
			state.shutdownOverlayJournals()
			restarted := newStartupModel(nil, state.sessionPath)
			defer restarted.shutdownOverlayJournals()
			if len(restarted.largeRecovery) != 1 || restarted.largeRecovery[0].base.Path != fp.Path {
				t.Fatalf("recovery candidates: %+v", restarted.largeRecovery)
			}
			restarted.acceptLargeRecovery()
			restored := restarted.space.Current()
			defer restored.Close()
			if !restored.OverlayEditing() || string(overlayBytes(t, restored)) != "next saved base\n" {
				t.Fatalf("failed to recover new edits: %s", restarted.notice)
			}
		})
	}
}

func TestLargeSaveAsRecoveryHandoffFailure(t *testing.T) {
	state, doc, oldLog := journalFixture(t)
	oldFP, err := doc.Overlay().Fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.Overlay().Insert(0, []byte("saved ")); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(filepath.Dir(doc.Path), "new.txt")
	absolute, err := document.CanonicalSavePath(target)
	if err != nil {
		t.Fatal(err)
	}
	newLog := overlaylog.LogPath(state.largeRecoveryDir(), absolute)
	if err := os.WriteFile(newLog, []byte("unhandled journal"), 0600); err != nil {
		t.Fatal(err)
	}
	finishLargeSaveAs(t, state, doc, target)
	if doc.OverlayEditing() || !strings.Contains(strings.ToLower(state.notice), "recover") {
		t.Errorf("continued editing or no recovery error: %s", state.notice)
	}
	checkOverlaySaved(t, target, "saved base\n")
	if doc.Path != absolute {
		t.Errorf("saved document path %s", doc.Path)
	}
	if err := overlaylog.CheckAvailable(oldLog, oldFP); err != nil {
		t.Fatalf("old lock still held after the save: %v", err)
	}
	state.shutdownOverlayJournals(true)
	old, err := overlaylog.Replay(oldLog, oldFP)
	if err != nil || len(old.Records) != 1 || string(old.Records[0].Data) != "saved " {
		t.Fatalf("old evidence: %+v %v", old, err)
	}
	got, err := os.ReadFile(newLog)
	if err != nil || string(got) != "unhandled journal" {
		t.Fatalf("overwrote target journal: %q %v", got, err)
	}
}

func TestLargeSaveAsRecoveryFailureWithoutJournalRegistration(t *testing.T) {
	state, doc, _ := journalFixture(t)
	journal := state.overlayJournals[doc]
	target := filepath.Join(filepath.Dir(doc.Path), "saved.txt")
	newLog := overlaylog.LogPath(state.largeRecoveryDir(), target)
	if err := os.WriteFile(newLog, []byte("existing recovery data"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := doc.Overlay().Insert(0, []byte("saved ")); err != nil {
		t.Fatal(err)
	}
	state.startOverlaySaveAs(doc, target)
	job := state.largeSave
	if job == nil {
		t.Fatal(state.notice)
	}
	<-job.done
	if job.recoveryErr == nil {
		t.Fatal("expected recovery handoff failure")
	}
	<-journal.done
	// Exercise the requested defense after the original worker has relinquished ownership.
	delete(state.overlayJournals, doc)
	state.consumeOverlaySave()
	if state.overlayModal() || doc.OverlayEditing() || doc.Dirty() || !strings.Contains(state.notice, "File saved") {
		t.Fatalf("committed file not adopted safely: %q", state.notice)
	}
	checkOverlaySaved(t, target, "saved base\n")
}

func TestLargeSaveAsBlockedJournalCanBeCanceledAfterCommit(t *testing.T) {
	state, doc, _ := journalFixture(t)
	journal := state.overlayJournals[doc]
	entered, release := make(chan struct{}), make(chan struct{})
	write := journal.appendBatch
	journal.appendBatch = func(records []overlaylog.Record) error {
		close(entered)
		<-release
		return write(records)
	}
	defer close(release)
	if err := doc.Overlay().Insert(0, []byte("saved ")); err != nil {
		t.Fatal(err)
	}
	<-entered
	target := filepath.Join(filepath.Dir(doc.Path), "new.txt")
	state.startOverlaySaveAs(doc, target)
	job := state.largeSave
	if job == nil {
		t.Fatal(state.notice)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		raw, _ := os.ReadFile(target)
		if string(raw) == "saved base\n" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("file save never committed")
		}
		time.Sleep(time.Millisecond)
	}
	job.cancel()
	select {
	case <-job.done:
	case <-time.After(time.Second):
		t.Fatal("cancel left the save modal waiting on a blocked journal")
	}
	state.consumeOverlaySave()
	if state.largeSave != nil || doc.Dirty() || doc.OverlayEditing() || !strings.Contains(state.notice, "File saved") {
		t.Fatalf("saved state not adopted: dirty=%v editing=%v notice=%q", doc.Dirty(), doc.OverlayEditing(), state.notice)
	}
	if state.overlayJournals[doc] != journal {
		t.Fatal("lost ownership of the pending journal cleanup")
	}
	if err := state.enableOverlayJournal(doc); err == nil {
		t.Fatal("re-enabled editing while the old recovery worker was still blocked")
	}
}

func TestLargeSaveAsOwnHardLinkPreservesSource(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "base.txt")
	if err := os.WriteFile(source, []byte("base\n"), 0600); err != nil {
		t.Fatal(err)
	}
	alias := source + ".alias"
	if err := os.Link(source, alias); err != nil {
		t.Fatal(err)
	}
	doc, err := document.OpenLarge(source)
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	if err := doc.LargeFile().WaitInitialIndex(context.Background()); err != nil {
		t.Fatal(err)
	}
	state := newStartupModel(nil, filepath.Join(root, "config", "session.json"))
	if err := state.space.AddOpened(doc); err != nil {
		t.Fatal(err)
	}
	if err := state.enableOverlayJournal(doc); err != nil {
		t.Fatal(err)
	}
	defer state.shutdownOverlayJournals()
	if err := doc.Overlay().Insert(0, []byte("draft ")); err != nil {
		t.Fatal(err)
	}
	state.startOverlaySaveAs(doc, alias)
	if job := state.largeSave; job != nil {
		<-job.done
		state.consumeOverlaySave()
	}
	checkOverlaySaved(t, source, "base\n")
	if !doc.Dirty() || doc.Path != source || state.notice == "" {
		t.Fatalf("expected refusal with draft intact: %q", state.notice)
	}
}
