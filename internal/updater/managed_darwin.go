//go:build darwin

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
	homeDir, _ := os.UserHomeDir()
	return detectDarwinManaged(executable, resolved, homeDir, os.Getenv("HOMEBREW_PREFIX"), isExistingDir)
}
