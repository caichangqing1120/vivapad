package document

import (
	"golang.org/x/sys/windows"
	"os"
)

// MoveFileEx without MOVEFILE_REPLACE_EXISTING also works on FAT volumes.
func publishNewFile(temp, path string) error {
	from, err := windows.UTF16PtrFromString(temp)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	if err := windows.MoveFileEx(from, to, windows.MOVEFILE_WRITE_THROUGH); err != nil {
		return &os.LinkError{Op: "create", Old: temp, New: path, Err: err}
	}
	return nil
}
