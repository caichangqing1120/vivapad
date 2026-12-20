package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"vivapad/internal/logmerge"
)

func assertRemoved(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("temporary result still exists %q: %v", path, err)
	}
}

func TestLogMergeCanceledLateAndUnconsumedFiles(t *testing.T) {
	for _, action := range []string{"cancel", "replace", "close"} {
		for _, late := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s-late-%v", action, late), func(t *testing.T) {
				state := newModel()
				state.logMergeUI = &logMergeDialogState{open: true, busy: true}
				ui := state.logMergeUI
				ctx, generation := ui.slot.Start(nil)
				path := filepath.Join(t.TempDir(), "result.log")
				if err := os.WriteFile(path, []byte("2026-12-20 12:00:00 done\n"), 0600); err != nil {
					t.Fatal(err)
				}
				result := logMergeResult{outPath: path}
				if !late && !ui.publishResult(generation, result) {
					t.Fatal("publish failed")
				}
				started, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
				if late {
					go func() { defer close(done); close(started); <-release; ui.publishResult(generation, result) }()
					<-started
				}
				switch action {
				case "cancel":
					state.cancelLogMerge()
				case "replace":
					state.cancelLogMerge()
					ui.slot.Start(nil)
					ui.busy = true
				case "close":
					state.handleClosed()
				}
				if ctx.Err() != context.Canceled {
					t.Fatal("context not canceled")
				}
				if late {
					close(release)
					<-done
				}
				assertRemoved(t, path)
				before := len(state.space.Documents)
				state.consumeLogMergeResult()
				if len(state.space.Documents) != before {
					t.Fatal("late result opened a document")
				}
			})
		}
	}
}

func TestLogMergeWakeConsumesWithoutPainting(t *testing.T) {
	state := newModel()
	defer state.handleClosed()
	state.logMergeUI = &logMergeDialogState{busy: true, open: true}
	// Document paths are canonicalized on open (e.g. /var -> /private/var on macOS).
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "merged.log")
	if err := os.WriteFile(path, []byte("2026-12-20 12:00:00 merged\n"), 0600); err != nil {
		t.Fatal(err)
	}
	_, generation := state.logMergeUI.slot.Start(nil)
	state.logMergeUI.publishResult(generation, logMergeResult{outPath: path, stats: logmerge.Stats{}})
	before := len(state.space.Documents)
	var canvas gfx.Canvas
	state.paintLogMergeDialog(&canvas, gfx.Size{Width: 1024, Height: 768})
	if len(state.space.Documents) != before {
		t.Fatal("paint consumed log result")
	}
	state.handleWake()
	if state.space.Current().Path != path || state.logMergeUI.open || state.logMergeUI.busy {
		t.Fatal("wake did not open merged document")
	}
	state.handleClosed()
	assertRemoved(t, path)
}

func TestLogMergeRepeatedRealWorker(t *testing.T) {
	state := newModel()
	defer state.handleClosed()
	dir := t.TempDir()
	state.logMergeUI = &logMergeDialogState{open: true}
	for i := 0; i < 2; i++ {
		path := filepath.Join(dir, fmt.Sprintf("%d.log", i))
		if err := os.WriteFile(path, []byte("2026-12-20 12:00:00 entry\n"), 0600); err != nil {
			t.Fatal(err)
		}
		state.logMergeUI.sources = append(state.logMergeUI.sources, logmerge.Source{Path: path})
	}
	state.runLogMergeAsync()
	state.runLogMergeAsync()
	deadline := time.Now().Add(3 * time.Second)
	for state.logMergeUI.busy && time.Now().Before(deadline) {
		state.handleWake()
		time.Sleep(time.Millisecond)
	}
	if state.logMergeUI.busy || len(state.mergedTempFiles) != 1 {
		t.Fatalf("result %+v temps %v", state.logMergeUI, state.mergedTempFiles)
	}
}

func TestCSVStatsCancelOnReplaceSwitchReleaseAndClose(t *testing.T) {
	for _, action := range []string{"replace", "switch", "release", "close"} {
		t.Run(action, func(t *testing.T) {
			state := newModel()
			doc := state.space.Current()
			doc.Name = "original.csv"
			doc.Editor.Insert("name,value\n" + strings.Repeat("a,1\n", 10000))
			state.runCSVStreamStats()
			old := state.csvStats
			if old == nil {
				t.Fatal("ordinary document was not asynchronous")
			}
			_, gen := old.slot.Start(nil)
			switch action {
			case "replace":
				state.runCSVStreamStats()
			case "switch":
				state.showInActivePane(state.space.NewDocument())
			case "release":
				state.releaseDocument(doc)
			case "close":
				state.handleClosed()
			}
			if old.slot.Publish(gen, csvStatsResult{markdown: "stale"}) {
				t.Fatal("old result accepted")
			}
			// Rename while the worker may still be finishing. Workers must only use name snapshots.
			for i := 0; i < 100; i++ {
				doc.Name = fmt.Sprintf("renamed-%d.csv", i)
			}
			if action != "replace" && state.csvStats != nil {
				t.Fatal("CSV job retained after cancel")
			}
			if action != "close" {
				state.handleClosed()
			}
		})
	}
}

func TestCSVStatsWakeOnlyAndImmutableName(t *testing.T) {
	state := newModel()
	defer state.handleClosed()
	doc := state.space.Current()
	doc.Name = "before.csv"
	doc.Editor.Insert("name,value\na,1\nb,2\n")
	state.runCSVStreamStats()
	doc.Name = "after.csv"
	before := len(state.space.Documents)
	deadline := time.Now().Add(3 * time.Second)
	for state.csvStats != nil && time.Now().Before(deadline) {
		state.handleWake()
		time.Sleep(time.Millisecond)
	}
	if state.csvStats != nil || len(state.space.Documents) != before+1 {
		t.Fatal("CSV wake did not finish")
	}
	if got := state.space.Current(); !strings.HasPrefix(got.Name, "before.csv") || !strings.Contains(got.Editor.String(), "before.csv") {
		t.Fatalf("name snapshot lost %q %q", got.Name, got.Editor.String())
	}
}

func TestOpenSearchWindowCloseCancelsAndDiscardsLateReply(t *testing.T) {
	state := newModel()
	ctx, cancel := context.WithCancel(context.Background())
	job := &openSearchJob{cancel: cancel, reply: make(chan openSearchReply, 1)}
	state.openSearch = job
	state.handleClosed()
	if ctx.Err() != context.Canceled || state.openSearch != nil {
		t.Fatal("open search survived window close")
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); job.reply <- openSearchReply{} }()
	wg.Wait()
	state.consumeOpenSearch()
	if state.resultsOpen {
		t.Fatal("closed search displayed late reply")
	}
}
