//go:build windows

package privilegedsave

import (
	"errors"
	"fmt"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	seeMaskNoCloseProcess = 0x00000040
	shellExecuteShow      = 1 // SW_SHOWNORMAL
)

var (
	shell32DLL          = windows.NewLazySystemDLL("shell32.dll")
	procShellExecuteExW = shell32DLL.NewProc("ShellExecuteExW")
)

// shellExecuteInfo mirrors SHELLEXECUTEINFOW. Handle and pointer fields use
// uintptr-sized types so the layout is correct on both 386 and amd64.
type shellExecuteInfo struct {
	cbSize       uint32
	fMask        uint32
	hwnd         windows.Handle
	lpVerb       *uint16
	lpFile       *uint16
	lpParameters *uint16
	lpDirectory  *uint16
	nShow        int32
	hInstApp     windows.Handle
	lpIDList     unsafe.Pointer
	lpClass      *uint16
	hkeyClass    windows.Handle
	dwHotKey     uint32
	hIcon        windows.Handle
	hProcess     windows.Handle
}

func authorize(request Request) error {
	executable, err := resolveExecutable()
	if err != nil {
		return err
	}
	encoded, err := request.Encode()
	if err != nil {
		return err
	}
	return runElevated(executable, oneShotFlag+" "+encoded)
}

func authorizeHelper(bootstrapPath, _ string, _ time.Duration) error {
	executable, err := resolveExecutable()
	if err != nil {
		return err
	}
	return runElevated(executable, helperLaunchFlag+" "+quoteWindowsArgument(bootstrapPath))
}

// runElevated starts executable through ShellExecuteExW with the "runas" verb,
// waits for it to finish and maps its exit code exactly as the previous
// PowerShell launcher did. The UAC dismissal is identified from
// ShellExecuteExW's own ERROR_CANCELLED rather than from a wrapper process.
func runElevated(executable, parameters string) error {
	verb, err := windows.UTF16PtrFromString("runas")
	if err != nil {
		return err
	}
	file, err := windows.UTF16PtrFromString(executable)
	if err != nil {
		return err
	}
	params, err := windows.UTF16PtrFromString(parameters)
	if err != nil {
		return err
	}
	info := shellExecuteInfo{
		cbSize:       uint32(unsafe.Sizeof(shellExecuteInfo{})),
		fMask:        seeMaskNoCloseProcess,
		lpVerb:       verb,
		lpFile:       file,
		lpParameters: params,
		nShow:        shellExecuteShow,
	}
	result, _, callErr := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&info)))
	if result == 0 {
		if errno, ok := callErr.(syscall.Errno); ok && errno != 0 {
			return shellExecuteError(errno)
		}
		return errors.New("administrator authorization failed or was canceled: ShellExecuteExW returned no process")
	}
	if info.hProcess == 0 {
		return errors.New("administrator authorization failed: ShellExecuteExW did not return a process handle")
	}
	defer windows.CloseHandle(info.hProcess)
	if _, err := windows.WaitForSingleObject(info.hProcess, windows.INFINITE); err != nil {
		return fmt.Errorf("administrator authorization wait failed: %w", err)
	}
	var exitCode uint32
	if err := windows.GetExitCodeProcess(info.hProcess, &exitCode); err != nil {
		return fmt.Errorf("administrator authorization exit code unavailable: %w", err)
	}
	return elevatedExitError(exitCode)
}
