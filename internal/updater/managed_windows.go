//go:build windows

package updater

import (
	"os"
	"path/filepath"
)

func detectPackageManager() ManagedInfo {
	executable, err := os.Executable()
	if err != nil {
		return ManagedInfo{}
	}
	resolved, err := filepath.EvalSymlinks(executable)
	if err != nil {
		resolved = executable
	}
	return detectWindowsManaged(executable, resolved, os.Getenv("SCOOP"), os.Getenv("SCOOP_GLOBAL"))
}
