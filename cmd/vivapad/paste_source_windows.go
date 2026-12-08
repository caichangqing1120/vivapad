//go:build windows

package main

import (
	"bytes"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	clipSourceUser32           = syscall.NewLazyDLL("user32.dll")
	clipSourceKernel32         = syscall.NewLazyDLL("kernel32.dll")
	clipRegisterFormatW        = clipSourceUser32.NewProc("RegisterClipboardFormatW")
	clipOpenClipboard          = clipSourceUser32.NewProc("OpenClipboard")
	clipCloseClipboard         = clipSourceUser32.NewProc("CloseClipboard")
	clipIsFormatAvailable      = clipSourceUser32.NewProc("IsClipboardFormatAvailable")
	clipGetClipboardData       = clipSourceUser32.NewProc("GetClipboardData")
	clipGlobalSize             = clipSourceKernel32.NewProc("GlobalSize")
	clipGlobalLock             = clipSourceKernel32.NewProc("GlobalLock")
	clipGlobalUnlock           = clipSourceKernel32.NewProc("GlobalUnlock")
	clipRtlMoveMemory          = clipSourceKernel32.NewProc("RtlMoveMemory")
	registeredWindowsHTMLFmtID = sync.OnceValue(func() uintptr { return registerWindowsClipboardFormat("HTML Format") })
	registeredWindowsRTFFmtID  = sync.OnceValue(func() uintptr { return registerWindowsClipboardFormat("Rich Text Format") })
)

func registerWindowsClipboardFormat(name string) uintptr {
	ptr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0
	}
	id, _, _ := clipRegisterFormatW.Call(uintptr(unsafe.Pointer(ptr)))
	return id
}

func nativeClipboardSource(kind clipboardSourceFormat, limit int) ([]byte, error) {
	format := registeredWindowsHTMLFmtID()
	if kind == clipboardRTFSource {
		format = registeredWindowsRTFFmtID()
	}
	if format == 0 {
		return nil, fmt.Errorf("windows: register clipboard source format failed")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var openErr error
	for attempt := 0; ; attempt++ {
		opened, _, callErr := clipOpenClipboard.Call(0)
		if opened != 0 {
			openErr = nil
			break
		}
		openErr = callErr
		if !errors.Is(callErr, syscall.ERROR_ACCESS_DENIED) || attempt == 9 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if openErr != nil {
		return nil, fmt.Errorf("windows: open clipboard: %w", openErr)
	}
	defer clipCloseClipboard.Call()
	if available, _, _ := clipIsFormatAvailable.Call(format); available == 0 {
		return nil, errNoClipboardSource
	}
	handle, _, callErr := clipGetClipboardData.Call(format)
	if handle == 0 {
		return nil, fmt.Errorf("windows: read clipboard source: %w", callErr)
	}
	size, _, callErr := clipGlobalSize.Call(handle)
	if size == 0 {
		return nil, fmt.Errorf("windows: size clipboard source: %w", callErr)
	}
	memory, _, callErr := clipGlobalLock.Call(handle)
	if memory == 0 {
		return nil, fmt.Errorf("windows: lock clipboard source: %w", callErr)
	}
	defer clipGlobalUnlock.Call(handle)
	copyLen := int(min(size, uintptr(limit)+1))
	block := make([]byte, copyLen)
	if copyLen > 0 {
		clipRtlMoveMemory.Call(uintptr(unsafe.Pointer(&block[0])), memory, uintptr(copyLen))
	}
	return copyWindowsClipboardSource(block, limit)
}

func copyWindowsClipboardSource(block []byte, limit int) ([]byte, error) {
	if end := bytes.IndexByte(block, 0); end >= 0 {
		block = block[:end]
	}
	if len(block) == 0 {
		return nil, errNoClipboardSource
	}
	if len(block) > limit {
		return nil, errClipboardSourceTooLarge
	}
	return block, nil
}
