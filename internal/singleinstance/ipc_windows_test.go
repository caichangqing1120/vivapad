//go:build windows

package singleinstance

import (
	"errors"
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
		wg         sync.WaitGroup
		winners    atomic.Int32
		already    atomic.Int32
		otherErrs  atomic.Int32
		winnerMu   sync.Mutex
		winnerSrv  *Server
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
