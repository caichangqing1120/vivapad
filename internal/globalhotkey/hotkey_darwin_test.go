//go:build darwin

package globalhotkey

import (
	"strings"
	"testing"
)

func TestGlobalHotkeyCarbonRegistrationErrors(t *testing.T) {
	if err := loadCarbon(); err != nil {
		t.Fatal(err)
	}
	oldApp, oldInstall, oldReg, oldUnreg := carbonApp, carbonInstall, carbonReg, carbonUnrg
	oldInit, oldRef := darwinHandlerInit, darwinHandlerRef
	defer func() {
		carbonApp, carbonInstall, carbonReg, carbonUnrg = oldApp, oldInstall, oldReg, oldUnreg
		darwinHandlerInit, darwinHandlerRef = oldInit, oldRef
	}()
	spec, _ := Parse("Ctrl+Alt+F9")
	for _, test := range []struct {
		name         string
		target       uintptr
		install, reg int32
	}{
		{"target", 0, 0, 0}, {"handler", 1, -50, 0}, {"conflict", 1, 0, -9878}, {"failed", 1, 0, -1},
	} {
		t.Run(test.name, func(t *testing.T) {
			carbonApp = func() uintptr { return test.target }
			carbonInstall = func(uintptr, uintptr, uintptr, *carbonEventTypeSpec, uintptr, *uintptr) int32 { return test.install }
			carbonReg = func(uint32, uint32, uint64, uintptr, uint32, *uintptr) int32 { return test.reg }
			darwinHandlerInit = false
			count := len(darwinCallbacks)
			h, err := registerPlatform(spec, func() {})
			if err == nil || h != nil {
				t.Fatalf("false success %v %v", h, err)
			}
			if len(darwinCallbacks) != count {
				t.Fatal("leaked callback")
			}
			if test.name == "conflict" && !strings.Contains(err.Error(), "-9878") {
				t.Fatal(err)
			}
		})
	}
}
