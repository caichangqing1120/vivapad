package privilegedsave

import (
	"errors"
	"syscall"
	"strings"
	"testing"
)

func TestShellExecuteErrorMapsUACCancel(t *testing.T) {
	if err := shellExecuteError(uacCanceledErrno); !errors.Is(err, ErrCanceled) {
		t.Fatalf("ERROR_CANCELLED mapped to %v, want ErrCanceled", err)
	}
	denied := syscall.Errno(5)
	if err := shellExecuteError(denied); err == nil || errors.Is(err, ErrCanceled) || !errors.Is(err, denied) {
		t.Fatalf("access denied mapped to %v", err)
	}
}

func TestElevatedExitErrorMapsExitCodes(t *testing.T) {
	if err := elevatedExitError(0); err != nil {
		t.Fatalf("zero exit code = %v", err)
	}
	if err := elevatedExitError(legacyCanceledExitCode); !errors.Is(err, ErrCanceled) {
		t.Fatalf("legacy cancel exit code mapped to %v", err)
	}
	err := elevatedExitError(7)
	if err == nil || errors.Is(err, ErrCanceled) || !strings.Contains(err.Error(), "7") {
		t.Fatalf("nonzero exit code mapped to %v", err)
	}
}
