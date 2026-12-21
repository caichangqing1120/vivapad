package privatejson

import (
	"errors"
	"os"
	"path/filepath"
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

// Go's directory-relative open shares delete access on Windows, so each
// reader can finish reading its snapshot after a concurrent replacement.
func openConfig(path string) (*os.File, error) {
	var file *os.File
	err := retrySharingViolation(func() error {
		var err error
		file, err = os.OpenInRoot(filepath.Dir(path), filepath.Base(path))
		return err
	})
	return file, err
}

func Replace(source, target string) error {
	// All atomic writes use sibling temporaries. Root.Rename requests POSIX
	// replacement on Windows and falls back on filesystems without it.
	dir := filepath.Dir(target)
	if filepath.Dir(source) == dir {
		root, err := os.OpenRoot(dir)
		if err != nil {
			return err
		}
		defer root.Close()
		return retrySharingViolation(func() error {
			return root.Rename(filepath.Base(source), filepath.Base(target))
		})
	}
	return retrySharingViolation(func() error { return os.Rename(source, target) })
}
