package privilegedsave

import (
	"fmt"
	"syscall"
)

// uacCanceledErrno is ERROR_CANCELLED, returned by ShellExecuteExW when the
// user dismisses the elevation prompt.
const uacCanceledErrno = syscall.Errno(1223)

// legacyCanceledExitCode was the wrapper exit code the previous PowerShell
// launcher used to report a dismissed UAC prompt. It is kept mapped so a
// helper process exiting that way is still treated as a cancellation.
const legacyCanceledExitCode = 126

// shellExecuteError maps ShellExecuteExW's GetLastError to the package error.
func shellExecuteError(errno syscall.Errno) error {
	if errno == uacCanceledErrno {
		return ErrCanceled
	}
	return fmt.Errorf("administrator authorization failed or was canceled: %w", errno)
}

// elevatedExitError maps the elevated helper's process exit code.
func elevatedExitError(exitCode uint32) error {
	if exitCode == 0 {
		return nil
	}
	if exitCode == legacyCanceledExitCode {
		return ErrCanceled
	}
	return fmt.Errorf("elevated save helper exited with code %d", exitCode)
}
