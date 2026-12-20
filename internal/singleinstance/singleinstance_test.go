package singleinstance

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRejectedLaunchIsNotAcknowledged(t *testing.T) {
	endpoint := EndpointPath(t.TempDir())
	server, err := Listen(endpoint, func(LaunchRequest) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	if forwarded, err := TrySend(endpoint, LaunchRequest{Args: []string{"example.txt"}}); err != nil || forwarded {
		t.Fatalf("rejected launch was forwarded: %t, err: %v", forwarded, err)
	}
}

func TestSingleInstanceRoundTripAndStaleRecovery(t *testing.T) {
	dir := t.TempDir()
	endpoint := EndpointPath(dir)
	if endpoint == "" {
		t.Fatal("EndpointPath returned empty path")
	}

	// No running instance yet.
	forwarded, err := TrySend(endpoint, LaunchRequest{Args: []string{"foo.txt"}})
	if err != nil || forwarded {
		t.Fatalf("expected TrySend without server = (false, nil), got (%t, %v)", forwarded, err)
	}

	// Simulate stale endpoint file before first Listen.
	if err := os.WriteFile(endpoint, []byte("99999\nstaletoken\n"), 0600); err != nil {
		t.Fatal(err)
	}

	received := make(chan LaunchRequest, 1)
	srv, err := Listen(endpoint, func(req LaunchRequest) bool {
		received <- req
		return true
	})
	if err != nil {
		t.Fatalf("Listen failed after stale file cleanup: %v", err)
	}
	defer func() { _ = srv.Close() }()

	// Second Listen while alive must report ErrAlreadyRunning.
	if second, err := Listen(endpoint, nil); err != ErrAlreadyRunning {
		if second != nil {
			_ = second.Close()
		}
		t.Fatalf("second Listen err = %v, want ErrAlreadyRunning", err)
	}

	// Forward args + piped stdin.
	bigStdin := strings.Repeat("log line\n", 4096)
	want := LaunchRequest{
		Args:           []string{"--json", "sample.json:12:4"},
		Cwd:            filepath.Join(dir, "work"),
		Stdin:          bigStdin,
		HasStdin:       true,
		StdinTruncated: true,
	}
	forwarded, err = TrySend(endpoint, want)
	if err != nil || !forwarded {
		t.Fatalf("TrySend = (%t, %v), want (true, nil)", forwarded, err)
	}

	select {
	case got := <-received:
		if len(got.Args) != len(want.Args) || got.Args[1] != want.Args[1] || got.Cwd != want.Cwd || got.Stdin != want.Stdin || !got.HasStdin || !got.StdinTruncated {
			t.Fatalf("received mismatch: %+v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for forwarded LaunchRequest")
	}

	if err := srv.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	if _, err := os.Stat(endpoint); !os.IsNotExist(err) {
		t.Fatalf("endpoint file remained after Close: %v", err)
	}
}

func TestWaitSessionSignalsDoneForMultipleClients(t *testing.T) {
	endpoint := EndpointPath(t.TempDir())
	done := make(chan struct{})
	var requests atomic.Int32
	srv, err := ListenWait(endpoint, func(req LaunchRequest) (bool, <-chan struct{}) {
		requests.Add(1)
		if req.Wait {
			return true, done
		}
		return true, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	// A non-wait launch returns immediately even though done stays open.
	if forwarded, err := TrySend(endpoint, LaunchRequest{Args: []string{"file.txt"}}); err != nil || !forwarded {
		t.Fatalf("TrySend = (%t, %v), want (true, nil)", forwarded, err)
	}

	results := make(chan bool, 2)
	for i := 0; i < 2; i++ {
		go func() {
			ok, err := TrySendWait(endpoint, LaunchRequest{Args: []string{"file.txt"}})
			if err != nil {
				t.Errorf("TrySendWait err: %v", err)
			}
			results <- ok
		}()
	}
	// Both clients should stay blocked until the session completes.
	select {
	case ok := <-results:
		t.Fatalf("wait client returned before completion: %t", ok)
	case <-time.After(80 * time.Millisecond):
	}
	close(done)
	for i := 0; i < 2; i++ {
		select {
		case ok := <-results:
			if !ok {
				t.Fatal("wait client was not accepted")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for wait clients")
		}
	}
}

func TestWaitSessionReleasesOnServerCloseAndReject(t *testing.T) {
	endpoint := EndpointPath(t.TempDir())
	srv, err := ListenWait(endpoint, func(req LaunchRequest) (bool, <-chan struct{}) {
		if len(req.Args) > 0 && req.Args[0] == "reject" {
			return false, nil
		}
		return true, nil // nil done means wait until window/server exit.
	})
	if err != nil {
		t.Fatal(err)
	}
	if forwarded, err := TrySendWait(endpoint, LaunchRequest{Args: []string{"reject"}}); err != nil || forwarded {
		t.Fatalf("rejected wait = (%t, %v), want (false, nil)", forwarded, err)
	}

	result := make(chan bool, 1)
	go func() {
		ok, err := TrySendWait(endpoint, LaunchRequest{Args: []string{"file.txt"}})
		if err != nil {
			t.Errorf("TrySendWait err: %v", err)
		}
		result <- ok
	}()
	select {
	case ok := <-result:
		t.Fatalf("wait client returned before server close: %t", ok)
	case <-time.After(80 * time.Millisecond):
	}
	if err := srv.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case ok := <-result:
		if !ok {
			t.Fatal("wait client not accepted")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("wait client did not unblock after server close")
	}
}
