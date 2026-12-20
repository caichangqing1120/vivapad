//go:build windows

package globalhotkey

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	modAlt      = 0x0001
	modControl  = 0x0002
	modShift    = 0x0004
	modWin      = 0x0008
	modNoRepeat = 0x4000
	wmHotKey    = 0x0312

	qsAllInput           = 0x04FF
	waitObject0          = 0x00000000
	hotkeyPollFallbackMS = 50
)

var (
	user32           = windows.NewLazySystemDLL("user32.dll")
	procRegisterHK   = user32.NewProc("RegisterHotKey")
	procUnregisterHK = user32.NewProc("UnregisterHotKey")
	procPeekMessageW = user32.NewProc("PeekMessageW")
	procMsgWait      = user32.NewProc("MsgWaitForMultipleObjects")
	nextHotkeyID     atomic.Int32
)

type winMsg struct {
	HWnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	PtX     int32
	PtY     int32
}

type windowsHandle struct {
	spec     Spec
	threadID uint32
	done     chan struct{}
	once     sync.Once
	stop     chan struct{}
	event    windows.Handle
	closeErr error
	signal   func() error
}

func (h *windowsHandle) Spec() Spec { return h.spec }

func (h *windowsHandle) Close() error {
	h.once.Do(func() {
		// Wake the message loop through a kernel event rather than posting a
		// WM_QUIT to the thread queue. A stray WM_QUIT would otherwise be
		// inherited by the next hotkey registration that reuses this OS thread.
		// Signal before closing stop: the loop is still running (and therefore
		// still owns an open event handle), and the stop channel plus the short
		// MsgWait timeout keep shutdown bounded even when signaling fails.
		var signalErr error
		if h.signal != nil {
			signalErr = h.signal()
		} else if h.event != 0 {
			if err := windows.SetEvent(h.event); err != nil {
				signalErr = fmt.Errorf("SetEvent failed: %w", err)
			}
		}
		if h.stop != nil {
			close(h.stop)
		}
		h.closeErr = signalErr
		select {
		case <-h.done:
		case <-time.After(time.Second):
			if h.closeErr != nil {
				h.closeErr = fmt.Errorf("global hotkey shutdown timed out: %w", h.closeErr)
			} else {
				h.closeErr = fmt.Errorf("global hotkey shutdown timed out")
			}
		}
	})
	return h.closeErr
}

func platformStatus() (bool, string, string) {
	return true,
		"Supported via Win32 RegisterHotKey.",
		"已通过 Windows RegisterHotKey 原生支持。"
}

func registerPlatform(spec Spec, onTrigger func()) (Handle, error) {
	vk, ok := windowsVirtualKey(spec.Key)
	if !ok {
		return nil, fmt.Errorf("unsupported Windows virtual key %q", spec.Key)
	}
	var mods uint32 = modNoRepeat
	if spec.Ctrl {
		mods |= modControl
	}
	if spec.Alt {
		mods |= modAlt
	}
	if spec.Shift {
		mods |= modShift
	}
	if spec.Super {
		mods |= modWin
	}
	id := nextHotkeyID.Add(1)
	ready := make(chan error, 1)
	tidCh := make(chan uint32, 1)
	done := make(chan struct{})
	stop := make(chan struct{})
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return nil, fmt.Errorf("CreateEventW failed: %w", err)
	}
	go func() {
		defer close(done)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer func() {
			// Drain every queued message, including an externally posted
			// WM_QUIT, before this OS thread returns to the Go runtime.
			drainThreadMessages(id, nil)
			_ = windows.CloseHandle(event)
		}()
		tid := windows.GetCurrentThreadId()
		r1, _, callErr := procRegisterHK.Call(0, uintptr(id), uintptr(mods), uintptr(vk))
		if r1 == 0 {
			if errors.Is(callErr, windows.ERROR_HOTKEY_ALREADY_REGISTERED) {
				callErr = fmt.Errorf("shortcut %s is already in use: %w", spec.String(), callErr)
			}
			tidCh <- 0
			ready <- fmt.Errorf("RegisterHotKey failed: %w", callErr)
			return
		}
		defer procUnregisterHK.Call(0, uintptr(id))
		tidCh <- tid
		ready <- nil
		runWindowsMessageLoop(id, event, stop, onTrigger)
	}()
	tid := <-tidCh
	if err := <-ready; err != nil {
		return nil, err
	}
	return &windowsHandle{spec: spec, threadID: tid, done: done, stop: stop, event: event}, nil
}

func drainThreadMessages(id int32, onTrigger func()) {
	var msg winMsg
	for {
		ret, _, _ := procPeekMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 1)
		if ret == 0 {
			return
		}
		if onTrigger != nil && msg.Message == wmHotKey && int32(msg.WParam) == id {
			// Callbacks may close their own handle. Keep them off the message thread.
			go onTrigger()
		}
	}
}

func runWindowsMessageLoop(id int32, event windows.Handle, stop <-chan struct{}, onTrigger func()) {
	defer drainThreadMessages(id, nil)
	for {
		select {
		case <-stop:
			return
		default:
		}
		drainThreadMessages(id, onTrigger)
		select {
		case <-stop:
			return
		default:
		}
		handles := [1]uintptr{uintptr(event)}
		r, _, _ := procMsgWait.Call(1, uintptr(unsafe.Pointer(&handles[0])), 0, hotkeyPollFallbackMS, qsAllInput)
		if r == waitObject0 {
			return
		}
		if r == windows.WAIT_FAILED {
			select {
			case <-stop:
				return
			case <-time.After(10 * time.Millisecond):
			}
		}
	}
}

func windowsVirtualKey(key string) (uint32, bool) {
	if len(key) == 1 {
		c := key[0]
		if (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			return uint32(c), true
		}
	}
	switch key {
	case "SPACE":
		return 0x20, true
	case "RETURN", "ENTER":
		return 0x0D, true
	case "F1":
		return 0x70, true
	case "F2":
		return 0x71, true
	case "F3":
		return 0x72, true
	case "F4":
		return 0x73, true
	case "F5":
		return 0x74, true
	case "F6":
		return 0x75, true
	case "F7":
		return 0x76, true
	case "F8":
		return 0x77, true
	case "F9":
		return 0x78, true
	case "F10":
		return 0x79, true
	case "F11":
		return 0x7A, true
	case "F12":
		return 0x7B, true
	}
	return 0, false
}
