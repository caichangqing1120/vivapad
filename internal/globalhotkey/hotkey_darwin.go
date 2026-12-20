//go:build darwin

package globalhotkey

import (
	"fmt"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"
)

// Carbon virtual key codes, modifier masks, and event constants (HIToolbox/Events.h).
const (
	carbonCmdKey     = 1 << 8
	carbonShiftKey   = 1 << 9
	carbonOptionKey  = 1 << 11
	carbonControlKey = 1 << 12

	carbonEventClassKeyboard  = 0x6b657962 // 'keyb'
	carbonEventHotKeyPressed  = 5
	carbonEventParamDirectObj = 0x2d2d2d2d // '----'
	carbonTypeEventHotKeyID   = 0x686b6964 // 'hkid'
	carbonHotKeySignature     = 0x56504144 // 'VPAD'
)

type carbonEventTypeSpec struct {
	EventClass uint32
	EventKind  uint32
}

type carbonEventHotKeyID struct {
	Signature uint32
	ID        uint32
}

var (
	carbonOnce    sync.Once
	carbonErr     error
	carbonApp     func() uintptr
	carbonInstall func(target uintptr, handler uintptr, numTypes uintptr, list *carbonEventTypeSpec, userData uintptr, outHandlerRef *uintptr) int32
	carbonGetParm func(event uintptr, name uint32, desiredType uint32, outActualType uintptr, bufSize uintptr, outActualSize uintptr, outData unsafe.Pointer) int32
	carbonReg     func(keyCode uint32, mods uint32, hotKeyID uint64, target uintptr, opts uint32, outRef *uintptr) int32
	carbonUnrg    func(ref uintptr) int32

	darwinMu          sync.Mutex
	darwinHandlerInit bool
	darwinHandlerRef  uintptr
	darwinNextID      uint32
	darwinCallbacks   = make(map[uint32]func())
)

type darwinHandle struct {
	spec Spec
	id   uint32
	ref  uintptr
	mu   sync.Mutex
	open bool
}

func (h *darwinHandle) Spec() Spec { return h.spec }

func (h *darwinHandle) Close() error {
	h.mu.Lock()
	if !h.open {
		h.mu.Unlock()
		return nil
	}
	h.open = false
	ref := h.ref
	h.ref = 0
	id := h.id
	h.mu.Unlock()

	darwinMu.Lock()
	delete(darwinCallbacks, id)
	darwinMu.Unlock()

	if ref != 0 && carbonUnrg != nil {
		if rc := carbonUnrg(ref); rc != 0 {
			return fmt.Errorf("UnregisterEventHotKey failed (OSStatus %d)", rc)
		}
	}
	return nil
}

func darwinEventCallback(_ uintptr, theEvent uintptr, _ uintptr) int32 {
	if theEvent == 0 || carbonGetParm == nil {
		return 0
	}
	var hk carbonEventHotKeyID
	rc := carbonGetParm(theEvent, carbonEventParamDirectObj, carbonTypeEventHotKeyID, 0, unsafe.Sizeof(hk), 0, unsafe.Pointer(&hk))
	if rc != 0 || hk.Signature != carbonHotKeySignature {
		return 0
	}
	darwinDispatchByID(hk.ID)
	return 0
}

func darwinDispatchByID(id uint32) {
	darwinMu.Lock()
	fn := darwinCallbacks[id]
	darwinMu.Unlock()
	if fn != nil {
		fn()
	}
}

func platformStatus() (bool, string, string) {
	if err := loadCarbon(); err != nil {
		return false,
			"Carbon HIToolbox unavailable: " + err.Error(),
			"macOS Carbon 热键框架加载失败：" + err.Error()
	}
	return true,
		"Supported via macOS Carbon RegisterEventHotKey (no Accessibility permission required).",
		"已通过 macOS Carbon 原生全局热键支持（无需辅助功能权限即可后台唤醒）。"
}

func loadCarbon() error {
	carbonOnce.Do(func() {
		lib, err := purego.Dlopen("/System/Library/Frameworks/Carbon.framework/Carbon", purego.RTLD_LAZY)
		if err != nil {
			carbonErr = err
			return
		}
		purego.RegisterLibFunc(&carbonApp, lib, "GetApplicationEventTarget")
		purego.RegisterLibFunc(&carbonInstall, lib, "InstallEventHandler")
		purego.RegisterLibFunc(&carbonGetParm, lib, "GetEventParameter")
		purego.RegisterLibFunc(&carbonReg, lib, "RegisterEventHotKey")
		purego.RegisterLibFunc(&carbonUnrg, lib, "UnregisterEventHotKey")
	})
	return carbonErr
}

func darwinCarbonModifiers(spec Spec) uint32 {
	var m uint32
	if spec.Ctrl {
		m |= carbonControlKey
	}
	if spec.Alt {
		m |= carbonOptionKey
	}
	if spec.Shift {
		m |= carbonShiftKey
	}
	if spec.Super {
		m |= carbonCmdKey
	}
	return m
}

func registerPlatform(spec Spec, onTrigger func()) (Handle, error) {
	keyCode, ok := darwinKeyCode(spec.Key)
	if !ok {
		return nil, fmt.Errorf("macOS virtual key code unavailable for %q", spec.Key)
	}
	if err := loadCarbon(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnsupported, err)
	}
	id := atomic.AddUint32(&darwinNextID, 1)
	darwinMu.Lock()
	defer darwinMu.Unlock()
	target := carbonApp()
	if target == 0 {
		return nil, fmt.Errorf("%w: Carbon application event target unavailable", ErrUnsupported)
	}
	if !darwinHandlerInit {
		evSpec := carbonEventTypeSpec{EventClass: carbonEventClassKeyboard, EventKind: carbonEventHotKeyPressed}
		cb := purego.NewCallback(darwinEventCallback)
		if rc := carbonInstall(target, cb, 1, &evSpec, 0, &darwinHandlerRef); rc != 0 {
			return nil, fmt.Errorf("InstallEventHandler failed (OSStatus %d)", rc)
		}
		darwinHandlerInit = true
	}
	var ref uintptr
	packedID := uint64(carbonHotKeySignature) | (uint64(id) << 32)
	if rc := carbonReg(keyCode, darwinCarbonModifiers(spec), packedID, target, 0, &ref); rc != 0 {
		return nil, fmt.Errorf("RegisterEventHotKey failed for %s (OSStatus %d, shortcut may be in use)", spec.String(), rc)
	}
	if ref == 0 {
		return nil, fmt.Errorf("RegisterEventHotKey returned no registration for %s", spec.String())
	}
	darwinCallbacks[id] = onTrigger
	return &darwinHandle{spec: spec, id: id, ref: ref, open: true}, nil
}

func darwinKeyCode(key string) (uint32, bool) {
	table := map[string]uint32{
		"SPACE": 49, "RETURN": 36, "ENTER": 36,
		"A": 0, "S": 1, "D": 2, "F": 3, "H": 4, "G": 5, "Z": 6, "X": 7, "C": 8, "V": 9,
		"B": 11, "Q": 12, "W": 13, "E": 14, "R": 15, "Y": 16, "T": 17, "1": 18, "2": 19,
		"3": 20, "4": 21, "6": 22, "5": 23, "9": 25, "7": 26, "8": 28, "0": 29, "O": 31,
		"U": 32, "I": 34, "P": 35, "L": 37, "J": 38, "K": 40, "N": 45, "M": 46,
		"F1": 122, "F2": 120, "F3": 99, "F4": 118, "F5": 96, "F6": 97,
		"F7": 98, "F8": 100, "F9": 101, "F10": 109, "F11": 103, "F12": 111,
	}
	code, ok := table[key]
	return code, ok
}
