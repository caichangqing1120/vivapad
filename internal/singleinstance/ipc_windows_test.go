//go:build windows

package singleinstance

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestEndpointMutexNameNormalizedAndScoped(t *testing.T) {
	a := endpointMutexName(`C:\Users\Alice\AppData\Roaming\VivaPad\vivapad-ipc.lock`)
	b := endpointMutexName(`c:\users\alice\appdata\roaming\vivapad\.\vivapad-ipc.lock`)
	c := endpointMutexName(`C:\Users\Bob\AppData\Roaming\VivaPad\vivapad-ipc.lock`)

	if !strings.HasPrefix(a, `Local\VivaPadSingleInstance-`) {
		t.Fatalf("unexpected mutex prefix: %q", a)
	}
	if a != b {
		t.Fatalf("case/clean normalization mismatch: %q vs %q", a, b)
	}
	if a == c {
		t.Fatalf("distinct endpoints collided on mutex name: %q", a)
	}
}

func TestWindowsNamedMutexSerializesConcurrentListen(t *testing.T) {
	endpoint := EndpointPath(t.TempDir())
	const workers = 12
	start := make(chan struct{})
	var (
		wg        sync.WaitGroup
		winners   atomic.Int32
		already   atomic.Int32
		otherErrs atomic.Int32
		winnerMu  sync.Mutex
		winnerSrv *Server
	)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			srv, err := Listen(endpoint, nil)
			if err == nil {
				winners.Add(1)
				winnerMu.Lock()
				winnerSrv = srv
				winnerMu.Unlock()
				return
			}
			if errors.Is(err, ErrAlreadyRunning) {
				already.Add(1)
				return
			}
			otherErrs.Add(1)
			t.Errorf("unexpected Listen error: %v", err)
		}()
	}

	close(start)
	wg.Wait()
	if winnerSrv != nil {
		defer func() { _ = winnerSrv.Close() }()
	}

	if winners.Load() != 1 || already.Load() != workers-1 || otherErrs.Load() != 0 {
		t.Fatalf("concurrent Listen results: winners=%d already=%d other=%d, want 1/%d/0",
			winners.Load(), already.Load(), otherErrs.Load(), workers-1)
	}
}

func TestWindowsNamedMutexTimeoutWhenHeldByOtherThread(t *testing.T) {
	endpoint := EndpointPath(t.TempDir())
	held := make(chan struct{})
	done := make(chan struct{})

	go func() {
		release, err := acquireEndpointMutex(endpoint, time.Second)
		if err != nil {
			t.Errorf("holder acquireEndpointMutex: %v", err)
			close(held)
			return
		}
		defer release()
		close(held)
		<-done
	}()

	<-held
	if _, err := acquireEndpointMutex(endpoint, 50*time.Millisecond); !errors.Is(err, errMutexTimeout) {
		close(done)
		t.Fatalf("contended acquire = %v, want errMutexTimeout", err)
	}
	close(done)

	release, err := acquireEndpointMutex(endpoint, time.Second)
	if err != nil {
		t.Fatalf("acquire after release failed: %v", err)
	}
	release()
}

func TestEndpointMutexNameResolvesRelativeAndSymlinkParent(t *testing.T) {
	root := t.TempDir()
	realDir := filepath.Join(root, "real-config")
	if err := os.MkdirAll(realDir, 0700); err != nil {
		t.Fatal(err)
	}
	realEndpoint := EndpointPath(realDir)

	wd, err := os.Getwd()
	if err == nil {
		if rel, relErr := filepath.Rel(wd, realEndpoint); relErr == nil {
			if got, want := endpointMutexName(rel), endpointMutexName(realEndpoint); got != want {
				t.Fatalf("relative vs absolute mutex name mismatch: %q vs %q", got, want)
			}
		}
	}

	linkDir := filepath.Join(root, "link-config")
	if err := os.Symlink(realDir, linkDir); err == nil {
		linkEndpoint := EndpointPath(linkDir)
		if got, want := endpointMutexName(linkEndpoint), endpointMutexName(realEndpoint); got != want {
			t.Fatalf("symlinked parent dir mutex name mismatch: %q vs %q", got, want)
		}
	}
}

func TestWindowsServerCloseMutexTimeoutPreservesForeignTokenLockFile(t *testing.T) {
	prevTimeout := mutexCloseTimeout
	mutexCloseTimeout = 30 * time.Millisecond
	t.Cleanup(func() { mutexCloseTimeout = prevTimeout })

	// 1. Foreign token in lockfile while mutex is contended: Close() must NOT delete it.
	dir1 := t.TempDir()
	ep1 := EndpointPath(dir1)
	srv1, err := Listen(ep1, nil)
	if err != nil {
		t.Fatal(err)
	}
	foreignToken := strings.Repeat("f", 64)
	if err := writeLockFileAtomic(ep1, "54321", foreignToken); err != nil {
		_ = srv1.Close()
		t.Fatal(err)
	}

	held1 := make(chan struct{})
	done1 := make(chan struct{})
	go func() {
		release, err := acquireEndpointMutex(ep1, time.Second)
		if err != nil {
			close(held1)
			return
		}
		defer release()
		close(held1)
		<-done1
	}()
	<-held1
	if err := srv1.Close(); err != nil {
		close(done1)
		t.Fatalf("srv1.Close: %v", err)
	}
	close(done1)

	if _, tok, ok := readLockFile(ep1); !ok || tok != foreignToken {
		t.Fatalf("Close() under mutex timeout deleted or corrupted foreign lockfile: ok=%v tok=%q", ok, tok)
	}

	// 2. Own token in lockfile while mutex is contended: Close() still removes its own lockfile.
	dir2 := t.TempDir()
	ep2 := EndpointPath(dir2)
	srv2, err := Listen(ep2, nil)
	if err != nil {
		t.Fatal(err)
	}
	held2 := make(chan struct{})
	done2 := make(chan struct{})
	go func() {
		release, err := acquireEndpointMutex(ep2, time.Second)
		if err != nil {
			close(held2)
			return
		}
		defer release()
		close(held2)
		<-done2
	}()
	<-held2
	if err := srv2.Close(); err != nil {
		close(done2)
		t.Fatalf("srv2.Close: %v", err)
	}
	close(done2)

	if _, err := os.Stat(ep2); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected own lockfile removed even on mutex timeout, got err=%v", err)
	}
}
