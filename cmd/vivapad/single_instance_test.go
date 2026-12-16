package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"vivapad/internal/singleinstance"
)

func TestParseLaunchPlanInDirResolvesRelativePathsAndLineTargets(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "app.go")
	if err := os.WriteFile(file, []byte("package app\nfunc run() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	plan := parseLaunchPlanInDir([]string{"--json", "app.go:2:5"}, dir)
	if !plan.formatJSON || len(plan.targets) != 1 || plan.targets[0].path != file || plan.targets[0].line != 2 || plan.targets[0].col != 5 {
		t.Fatalf("unexpected plan: %+v", plan)
	}
}

func TestLaunchStreamDeliversChunksInOrderOnTheWindowThread(t *testing.T) {
	state, driver := startDriver(t)
	initial := state.space.Current()
	input := strings.Repeat("x", stdinStreamChunkBytes-1) + "中文\nlast line"
	done := make(chan struct{})
	go func() {
		defer close(done)
		streamStdinToLocalApp(strings.NewReader(input), "stdin (live)", state.postLaunchRequest)
	}()
	<-done
	if state.space.Current() != initial {
		t.Fatal("stdin changed the document before the window processed the stream")
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	doc := state.space.Current()
	if doc == initial || doc.Name != "stdin" || doc.Editor.String() != input || len(state.liveStreams) != 0 {
		t.Fatalf("incomplete stream: name=%q bytes=%d active=%d", doc.Name, len(doc.Editor.String()), len(state.liveStreams))
	}
}

func TestApplyIncomingLaunchRequestOpensRelativeFileAndJumpsLine(t *testing.T) {
	state, driver := startDriver(t)
	dir := t.TempDir()
	target := filepath.Join(dir, "hello.txt")
	if err := os.WriteFile(target, []byte("line1\nline2 target\nline3\n"), 0600); err != nil {
		t.Fatal(err)
	}

	sessionPath := filepath.Join(dir, "session.json")
	if err := state.listenForLaunchRequests(sessionPath); err != nil {
		t.Fatal(err)
	}
	endpoint := singleInstanceEndpoint(sessionPath)
	request := singleinstance.LaunchRequest{
		Args: []string{"hello.txt:2"},
		Cwd:  dir,
	}
	if ok, err := singleinstance.TrySend(endpoint, request); err != nil || !ok {
		t.Fatalf("forward launch: accepted=%t, err=%v", ok, err)
	}
	if state.space.Current().Path != "" {
		t.Fatal("launch changed the document before the window processed the request")
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	doc := state.space.Current()
	want := target
	if resolved, err := filepath.EvalSymlinks(target); err == nil {
		want = resolved
	}
	if doc.Path != target && doc.Path != want {
		t.Fatalf("opened doc path = %q, want %q", doc.Path, want)
	}
	if line, _ := doc.Position(); line != 2 {
		t.Fatalf("caret line = %d, want 2", line)
	}
	driver.Close()
	if state.postLaunchRequest(request) {
		t.Fatal("closed window accepted a launch request")
	}
	if _, err := os.Stat(endpoint); !os.IsNotExist(err) {
		t.Fatalf("launch endpoint after window close: %v", err)
	}
}
