//go:build windows

package privilegedsave

import (
	"testing"
	"unsafe"
)

func TestShellExecuteInfoMatchesWindowsLayout(t *testing.T) {
	want := uintptr(60) // 32-bit SHELLEXECUTEINFOW
	processOffset := uintptr(56)
	if unsafe.Sizeof(uintptr(0)) == 8 {
		want = 112 // 64-bit SHELLEXECUTEINFOW
		processOffset = 104
	}
	if got := unsafe.Sizeof(shellExecuteInfo{}); got != want {
		t.Fatalf("shellExecuteInfo size = %d, want %d", got, want)
	}
	if got := unsafe.Offsetof(shellExecuteInfo{}.hProcess); got != processOffset {
		t.Fatalf("hProcess offset = %d, want %d", got, processOffset)
	}
	if got := unsafe.Offsetof(shellExecuteInfo{}.lpParameters); got != map[uintptr]uintptr{4: 20, 8: 32}[unsafe.Sizeof(uintptr(0))] {
		t.Fatalf("lpParameters offset = %d", got)
	}
}
