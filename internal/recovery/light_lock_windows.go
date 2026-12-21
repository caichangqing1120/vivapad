package recovery

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

func lockLightFile(file *os.File) error {
	var overlap windows.Overlapped
	err := windows.LockFileEx(windows.Handle(file.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &overlap)
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return ErrLightLocked
	}
	return err
}

// Windows denies deletion while the sidecar is open. A concurrent
// opener also denies deletion if it obtained a new handle in the meantime.
func releaseLightLock(lock *os.File) error {
	return errors.Join(lock.Close(), removeLightFile(lock.Name()))
}
