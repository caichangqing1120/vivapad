package largefile

import (
	"errors"
	"fmt"
	"os"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type windowsRenameInfo struct {
	flags         uint32
	rootDirectory windows.Handle
	nameBytes     uint32
	name          [1]uint16
}

var (
	kernel32Replace = windows.NewLazySystemDLL("kernel32.dll")
	procReplaceFile = kernel32Replace.NewProc("ReplaceFileW")
)

type windowsRenameOps struct{}

func (windowsRenameOps) sleep(delay time.Duration) { time.Sleep(delay) }

func (windowsRenameOps) tryPosixRename(draft, target string) error {
	from, err := windowsSharedPath(draft)
	if err != nil {
		return err
	}
	to, err := windowsSharedPath(target)
	if err != nil {
		return err
	}
	fromName, err := windows.UTF16PtrFromString(from)
	if err != nil {
		return err
	}
	handle, err := windows.CreateFile(fromName, windows.DELETE|windows.SYNCHRONIZE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return err
	}
	// Close before any fallback runs: ReplaceFileW/MoveFileExW no longer compete
	// with the POSIX attempt's own open handle for the draft.
	defer windows.CloseHandle(handle)
	name, err := windows.UTF16FromString(to)
	if err != nil {
		return err
	}
	var layout windowsRenameInfo
	buffer := make([]byte, int(unsafe.Offsetof(layout.name))+len(name)*2)
	info := (*windowsRenameInfo)(unsafe.Pointer(&buffer[0]))
	info.flags = windows.FILE_RENAME_REPLACE_IF_EXISTS | windows.FILE_RENAME_POSIX_SEMANTICS
	info.nameBytes = uint32((len(name) - 1) * 2)
	copy(unsafe.Slice(&info.name[0], len(name)), name)
	return windows.SetFileInformationByHandle(handle, windows.FileRenameInfoEx, &buffer[0], uint32(len(buffer)))
}

// replaceFile calls ReplaceFileW(target, draft, NULL, 0, NULL, NULL). It
// preserves the destination ACLs and attributes and is supported on the file
// systems that reject FILE_RENAME_POSIX_SEMANTICS.
func (windowsRenameOps) replaceFile(draft, target string) error {
	targetPath, err := windowsSharedPath(target)
	if err != nil {
		return err
	}
	draftPath, err := windowsSharedPath(draft)
	if err != nil {
		return err
	}
	targetName, err := windows.UTF16PtrFromString(targetPath)
	if err != nil {
		return err
	}
	draftName, err := windows.UTF16PtrFromString(draftPath)
	if err != nil {
		return err
	}
	result, _, callErr := procReplaceFile.Call(
		uintptr(unsafe.Pointer(targetName)), uintptr(unsafe.Pointer(draftName)), 0, 0, 0, 0)
	if result != 0 {
		return nil
	}
	if errno, ok := callErr.(syscall.Errno); ok && errno != 0 {
		return errno
	}
	return fmt.Errorf("ReplaceFileW failed for %s", target)
}

func (windowsRenameOps) moveFileEx(draft, target string) error {
	from, err := windowsSharedPath(draft)
	if err != nil {
		return err
	}
	to, err := windowsSharedPath(target)
	if err != nil {
		return err
	}
	fromName, err := windows.UTF16PtrFromString(from)
	if err != nil {
		return err
	}
	toName, err := windows.UTF16PtrFromString(to)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(fromName, toName, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}

func commitReplacement(draft, target string) error {
	if err := commitReplacementVia(windowsRenameOps{}, draft, target); err != nil {
		var linkErr *os.LinkError
		if errors.As(err, &linkErr) {
			return err
		}
		return &os.LinkError{Op: "replace", Old: draft, New: target, Err: err}
	}
	return nil
}
