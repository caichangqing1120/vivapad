package largefile

import (
	"errors"
	"fmt"
	"os"
	"syscall"
	"time"
)

// renameOps isolates the Windows replacement primitives from their fallback
// policy. The policy lives in a platform-neutral file so the degradation and
// retry rules can be fault-injected and tested on every platform; only the
// production implementation is Windows-specific.
type renameOps interface {
	// tryPosixRename uses FileRenameInfoEx with FILE_RENAME_POSIX_SEMANTICS.
	tryPosixRename(from, to string) error
	// replaceFile preserves the destination's metadata while replacing it.
	replaceFile(from, to string) error
	// moveFileEx is the last-resort replacement.
	moveFileEx(from, to string) error
	sleep(time.Duration)
}

// renameRetryDelays bounds transient retries with exponential backoff. It is a
// variable so tests can collapse the delays without sleeping.
var renameRetryDelays = []time.Duration{10 * time.Millisecond, 40 * time.Millisecond, 120 * time.Millisecond}

// Windows error codes used for classification. They are declared numerically so
// the policy compiles on every platform; production values only come from the
// Windows implementation, where these numbers are the documented codes.
const (
	renameErrInvalidFunction    = syscall.Errno(1)
	renameErrSharingViolation   = syscall.Errno(32)
	renameErrLockViolation      = syscall.Errno(33)
	renameErrNotSupported       = syscall.Errno(50)
	renameErrInvalidParameter   = syscall.Errno(87)
	renameErrCallNotImplemented = syscall.Errno(120)
)

func renameErrno(err error) (syscall.Errno, bool) {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return errno, true
	}
	return 0, false
}

// renameTransient reports errors that another attempt may resolve. Sharing and
// lock violations happen while a scanner, indexer or antivirus briefly holds
// the file; they are retried a bounded number of times.
func renameTransient(err error) bool {
	errno, ok := renameErrno(err)
	return ok && (errno == renameErrSharingViolation || errno == renameErrLockViolation)
}

// renameUnsupported reports file systems that cannot perform a POSIX-style
// replacement: FAT32/exFAT, some SMB/network redirectors and older filter
// drivers reject FILE_RENAME_POSIX_SEMANTICS.
func renameUnsupported(err error) bool {
	errno, ok := renameErrno(err)
	return ok && (errno == renameErrInvalidFunction || errno == renameErrNotSupported ||
		errno == renameErrInvalidParameter || errno == renameErrCallNotImplemented)
}

// commitReplacementVia tries the preferred POSIX rename, then degrades to
// ReplaceFileW and finally MoveFileExW. Every failure path leaves both the
// draft and the original in place: no fallback is attempted for errors that a
// different primitive cannot fix (disk full, access denied, missing file), and
// retries are bounded so a stuck rename never spins forever.
func commitReplacementVia(ops renameOps, from, to string) error {
	err := ops.tryPosixRename(from, to)
	if err == nil {
		return nil
	}
	switch {
	case renameTransient(err):
		for _, delay := range renameRetryDelays {
			ops.sleep(delay)
			retryErr := ops.tryPosixRename(from, to)
			if retryErr == nil {
				return nil
			}
			err = retryErr
			if renameUnsupported(err) {
				break
			}
			if !renameTransient(err) {
				return &os.LinkError{Op: "replace", Old: from, New: to, Err: err}
			}
		}
		// A transient error that survived the bounded retries is still worth the
		// metadata-preserving fallbacks; they fail harmlessly when the cause was
		// not a capability problem.
	case renameUnsupported(err):
		// Degrade immediately: retrying cannot teach the file system a feature.
	default:
		// Disk full, access denied and similar errors are not fixed by another
		// rename primitive. Return without touching either file.
		return &os.LinkError{Op: "replace", Old: from, New: to, Err: err}
	}
	replaceErr := ops.replaceFile(from, to)
	if replaceErr == nil {
		return nil
	}
	moveErr := ops.moveFileEx(from, to)
	if moveErr == nil {
		return nil
	}
	return &os.LinkError{Op: "replace", Old: from, New: to, Err: fmt.Errorf(
		"posix rename failed: %v; ReplaceFile failed: %v; MoveFileEx failed: %v", err, replaceErr, moveErr)}
}
