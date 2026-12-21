package privatejson

import (
	"errors"
	"os"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

// During an atomic replacement another process may hold a handle that
// denies sharing. Only retry that error and bound the total delay to 60 ms.
func retrySharingViolation(op func() error) error {
	for delay := 4 * time.Millisecond; ; delay *= 2 {
		err := op()
		if !errors.Is(err, windows.ERROR_SHARING_VIOLATION) || delay > 32*time.Millisecond {
			return err
		}
		time.Sleep(delay)
	}
}

// Share delete as well as read/write so a reader keeps its snapshot while
// a second window replaces the name. The caller still validates file identity.
func openConfig(path string) (*os.File, error) {
	full, err := windows.FullPath(path)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	if len(full) >= 248 && !strings.HasPrefix(full, `\\?\`) && !strings.HasPrefix(full, `\\.\`) {
		if strings.HasPrefix(full, `\\`) {
			full = `\\?\UNC\` + full[2:]
		} else {
			full = `\\?\` + full
		}
	}
	name, err := windows.UTF16PtrFromString(full)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	var h windows.Handle
	err = retrySharingViolation(func() error {
		var openErr error
		h, openErr = windows.CreateFile(name, windows.GENERIC_READ,
			windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
			nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
		return openErr
	})
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}

func Replace(source, target string) error {
	from, err := windows.UTF16PtrFromString(source)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	return retrySharingViolation(func() error {
		return windows.MoveFileEx(from, to, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
	})
}
