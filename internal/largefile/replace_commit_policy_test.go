package largefile

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

const (
	errDiskFull       = syscall.Errno(112)
	errHandleDiskFull = syscall.Errno(39)
	errAccessDenied   = syscall.Errno(5)
	errFileNotFound   = syscall.Errno(2)
)

type fakeRenameOps struct {
	posix      []error
	replace    error
	move       error
	posixCalls int
	repCalls   int
	moveCalls  int
	sleeps     int
}

func (f *fakeRenameOps) tryPosixRename(string, string) error {
	index := f.posixCalls
	f.posixCalls++
	if len(f.posix) == 0 {
		return nil
	}
	if index >= len(f.posix) {
		return nil
	}
	return f.posix[index]
}

func (f *fakeRenameOps) replaceFile(string, string) error {
	f.repCalls++
	return f.replace
}

func (f *fakeRenameOps) moveFileEx(string, string) error {
	f.moveCalls++
	return f.move
}

func (f *fakeRenameOps) sleep(time.Duration) { f.sleeps++ }

func withoutRenameDelays(t *testing.T, delays ...time.Duration) {
	t.Helper()
	old := renameRetryDelays
	renameRetryDelays = delays
	t.Cleanup(func() { renameRetryDelays = old })
}

func TestCommitReplacementDegradesForUnsupportedFileSystems(t *testing.T) {
	withoutRenameDelays(t)
	for _, unsupported := range []syscall.Errno{renameErrInvalidFunction, renameErrNotSupported, renameErrInvalidParameter, renameErrCallNotImplemented} {
		t.Run(unsupported.Error(), func(t *testing.T) {
			ops := &fakeRenameOps{posix: []error{unsupported}}
			if err := commitReplacementVia(ops, "draft", "target"); err != nil {
				t.Fatalf("unsupported rename did not degrade: %v", err)
			}
			if ops.posixCalls != 1 || ops.repCalls != 1 || ops.moveCalls != 0 {
				t.Fatalf("calls posix=%d replace=%d move=%d", ops.posixCalls, ops.repCalls, ops.moveCalls)
			}
		})
	}
}

func TestCommitReplacementFallsBackToMoveFileEx(t *testing.T) {
	ops := &fakeRenameOps{posix: []error{renameErrNotSupported}, replace: errAccessDenied}
	if err := commitReplacementVia(ops, "draft", "target"); err != nil {
		t.Fatalf("move fallback failed: %v", err)
	}
	if ops.repCalls != 1 || ops.moveCalls != 1 {
		t.Fatalf("calls replace=%d move=%d", ops.repCalls, ops.moveCalls)
	}
}

func TestCommitReplacementRetriesTransientErrorsWithBoundedBackoff(t *testing.T) {
	withoutRenameDelays(t, 0, 0, 0)
	ops := &fakeRenameOps{posix: []error{renameErrSharingViolation, renameErrLockViolation}}
	if err := commitReplacementVia(ops, "draft", "target"); err != nil {
		t.Fatalf("transient retries did not succeed: %v", err)
	}
	if ops.posixCalls != 3 || ops.repCalls != 0 || ops.sleeps != 2 {
		t.Fatalf("calls posix=%d replace=%d sleeps=%d", ops.posixCalls, ops.repCalls, ops.sleeps)
	}
}

func TestCommitReplacementRetriesAreFiniteAndPreserveFiles(t *testing.T) {
	dir := t.TempDir()
	draft := filepath.Join(dir, "draft")
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(draft, []byte("new contents"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	withoutRenameDelays(t, 0, 0, 0)
	ops := &fakeRenameOps{
		posix:   []error{renameErrSharingViolation, renameErrSharingViolation, renameErrSharingViolation, renameErrSharingViolation},
		replace: renameErrSharingViolation,
		move:    renameErrSharingViolation,
	}
	err := commitReplacementVia(ops, draft, target)
	if err == nil || !strings.Contains(err.Error(), "MoveFileEx failed") {
		t.Fatalf("persistent failure = %v", err)
	}
	if ops.posixCalls != 1+len(renameRetryDelays) {
		t.Fatalf("rename attempts = %d, want %d", ops.posixCalls, 1+len(renameRetryDelays))
	}
	assertUnchangedFile(t, draft, "new contents")
	assertUnchangedFile(t, target, "original")
}

func TestCommitReplacementDoesNotDegradeForUnrecoverableErrors(t *testing.T) {
	for _, failure := range []syscall.Errno{errDiskFull, errHandleDiskFull, errAccessDenied, errFileNotFound} {
		t.Run(failure.Error(), func(t *testing.T) {
			ops := &fakeRenameOps{posix: []error{failure}}
			err := commitReplacementVia(ops, "draft", "target")
			if !errors.Is(err, failure) {
				t.Fatalf("error = %v, want %v", err, failure)
			}
			if ops.repCalls != 0 || ops.moveCalls != 0 {
				t.Fatalf("unrecoverable error reached fallback replace=%d move=%d", ops.repCalls, ops.moveCalls)
			}
		})
	}
}

func assertUnchangedFile(t *testing.T, path, want string) {
	t.Helper()
	contents, err := os.ReadFile(path)
	if err != nil || string(contents) != want {
		t.Fatalf("%s = %q, %v, want %q", filepath.Base(path), contents, err, want)
	}
}

func TestCommitReplacementPreservesFilesOnDiskFull(t *testing.T) {
	dir := t.TempDir()
	draft := filepath.Join(dir, "draft")
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(draft, []byte("draft bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("original bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	ops := &fakeRenameOps{posix: []error{errDiskFull}}
	if err := commitReplacementVia(ops, draft, target); !errors.Is(err, errDiskFull) {
		t.Fatalf("disk full = %v", err)
	}
	assertUnchangedFile(t, draft, "draft bytes")
	assertUnchangedFile(t, target, "original bytes")
}

func TestCommitReplacementPreservesFilesOnPermissionDenied(t *testing.T) {
	dir := t.TempDir()
	draft := filepath.Join(dir, "draft")
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(draft, []byte("draft bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("original bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	ops := &fakeRenameOps{posix: []error{errAccessDenied}}
	if err := commitReplacementVia(ops, draft, target); !errors.Is(err, errAccessDenied) {
		t.Fatalf("permission denied = %v", err)
	}
	if ops.repCalls != 0 || ops.moveCalls != 0 {
		t.Fatalf("permission denial reached fallback replace=%d move=%d", ops.repCalls, ops.moveCalls)
	}
	assertUnchangedFile(t, draft, "draft bytes")
	assertUnchangedFile(t, target, "original bytes")
}

func TestStabilityRenameStopsOnPermanentRetryError(t *testing.T) {
	withoutRenameDelays(t, 0, 0)
	for _, e := range []error{errAccessDenied, errDiskFull, errFileNotFound} {
		ops := &fakeRenameOps{posix: []error{renameErrSharingViolation, e}}
		got := commitReplacementVia(ops, "draft", "target")
		if !errors.Is(got, e) || ops.repCalls != 0 || ops.moveCalls != 0 {
			t.Errorf("after retry expected %v; got %v, fallback=%d", e, got, ops.repCalls)
		}
	}
}
