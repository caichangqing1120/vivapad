//go:build windows

package globalhotkey

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestGlobalHotkeyCloseSignalFailureIsBoundedAndIdempotent(t *testing.T) {
	failed := errors.New("native signal failed")
	var signals atomic.Int32
	stop, done := make(chan struct{}), make(chan struct{})
	h := &windowsHandle{stop: stop, done: done, signal: func() error {
		signals.Add(1)
		return failed
	}}
	go func() { <-stop; close(done) }()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if !errors.Is(h.Close(), failed) {
				t.Error("lost signal error")
			}
		}()
	}
	finished := make(chan struct{})
	go func() { wg.Wait(); close(finished) }()
	select {
	case <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("Close deadlocked")
	}
	if signals.Load() != 1 {
		t.Fatalf("signals=%d", signals.Load())
	}
}

func TestGlobalHotkeyRepeatedRegisterCloseDoesNotLeakQuit(t *testing.T) {
	for i := 0; i < 20; i++ {
		h, err := Register("Ctrl+Alt+F9", func() {})
		if err != nil {
			t.Fatalf("register %d: %v", i, err)
		}
		start := time.Now()
		if err := h.Close(); err != nil {
			t.Fatalf("close %d: %v", i, err)
		}
		if elapsed := time.Since(start); elapsed > time.Second {
			t.Fatalf("close %d blocked for %v", i, elapsed)
		}
		// Closing twice must stay idempotent and must not wait again.
		if err := h.Close(); err != nil {
			t.Fatalf("second close %d: %v", i, err)
		}
	}
}

func TestGlobalHotkeyCallbackCanClose(t *testing.T) {
	ready := make(chan Handle, 1)
	done := make(chan struct{})
	h, err := Register("Ctrl+Alt+F9", func() {})
	if err != nil {
		t.Fatal(err)
	}
	ready <- h
	// Callback reentry is also exercised independently of physical key delivery.
	go func() { handle := <-ready; _ = handle.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("reentrant Close hung")
	}
	if err := h.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestGlobalHotkeyCloseWakesEventLoopWithoutQuit(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(event)
	stop, done := make(chan struct{}), make(chan struct{})
	h := &windowsHandle{stop: stop, done: done, event: event}

	closed := make(chan error, 1)
	go func() { closed <- h.Close() }()

	// The loop runs on this locked thread, exactly like registerPlatform's
	// message goroutine, and returns when Close signals the event.
	start := time.Now()
	runWindowsMessageLoop(777, event, stop, func() {})
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("event wake blocked for %v", elapsed)
	}

	// The thread queue must be clean: shutdown must never enqueue a WM_QUIT.
	var msg winMsg
	if ret, _, _ := procPeekMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 1); ret != 0 {
		t.Fatalf("thread message queue polluted after shutdown: %#x", msg.Message)
	}

	close(done)
	select {
	case err := <-closed:
		if err != nil {
			t.Fatalf("Close: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Close did not return after the loop exited")
	}
}

func TestWindowsMessageLoopDrainsQuitAndExitsPromptly(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(event)
	procPostThread := user32.NewProc("PostThreadMessageW")

	// Create this thread's message queue before the helper posts to it, and
	// capture the ID of the thread that actually runs the loop. The helper must
	// post to that ID, never to its own thread.
	var seed winMsg
	procPeekMessageW.Call(uintptr(unsafe.Pointer(&seed)), 0, 0, 0, 0)
	threadID := windows.GetCurrentThreadId()

	stop := make(chan struct{})
	exited := make(chan struct{})
	postErr := make(chan error, 1)
	go func() {
		defer close(exited)
		// Queue a stray WM_QUIT while the loop is waiting, then stop it.
		time.Sleep(20 * time.Millisecond)
		if r, _, callErr := procPostThread.Call(uintptr(threadID), 0x0012 /* WM_QUIT */, 0, 0); r == 0 {
			// Report through the channel: t.Fatalf from a helper goroutine would
			// skip the stop/wake calls below and leave the loop running.
			postErr <- fmt.Errorf("PostThreadMessageW(%d) failed: %w", threadID, callErr)
		}
		time.Sleep(20 * time.Millisecond)
		// Stop and wake the loop on every path, including a failed post.
		close(stop)
		_ = windows.SetEvent(event)
	}()
	start := time.Now()
	runWindowsMessageLoop(4242, event, stop, func() {})
	elapsed := time.Since(start)
	<-exited
	select {
	case err := <-postErr:
		t.Fatal(err)
	default:
	}
	if elapsed > time.Second {
		t.Fatalf("message loop shutdown blocked for %v", elapsed)
	}
	// The loop must consume the stray WM_QUIT before returning the OS thread.
	var msg winMsg
	ret, _, _ := procPeekMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 1)
	if ret != 0 {
		t.Fatalf("message queue still contains %#x after loop exit", msg.Message)
	}
}
