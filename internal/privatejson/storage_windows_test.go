package privatejson

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestConfigSharingRetry(t *testing.T) {
	for _, tc := range []struct {
		name      string
		failures  int
		cause     error
		wantCalls int
	}{
		{"transient", 2, windows.ERROR_SHARING_VIOLATION, 3},
		{"busy", 100, windows.ERROR_SHARING_VIOLATION, 5},
		{"permission", 1, windows.ERROR_ACCESS_DENIED, 1},
		{"full", 1, windows.ERROR_DISK_FULL, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			err := retrySharingViolation(func() error {
				calls++
				if calls <= tc.failures {
					return &os.PathError{Op: "open", Path: "settings.json", Err: tc.cause}
				}
				return nil
			})
			if calls != tc.wantCalls || (calls > tc.failures && err != nil) || (calls <= tc.failures && !errors.Is(err, tc.cause)) {
				t.Fatalf("calls=%d err=%v", calls, err)
			}
		})
	}
}

func TestReadConfigAfterExclusiveHandleCloses(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte("saved"), 0600); err != nil {
		t.Fatal(err)
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	closed := make(chan error, 1)
	time.AfterFunc(4*time.Millisecond, func() { closed <- windows.CloseHandle(h) })
	data, err := ReadRegularFile(path, 64)
	if closeErr := <-closed; closeErr != nil {
		t.Fatal(closeErr)
	}
	if err != nil || string(data) != "saved" {
		t.Fatalf("read after release = %q, %v", data, err)
	}
}
