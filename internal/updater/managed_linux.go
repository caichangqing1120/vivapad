//go:build linux

package updater

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func detectPackageManager() ManagedInfo {
	executable, err := os.Executable()
	if err != nil {
		return ManagedInfo{}
	}
	executable, err = filepath.EvalSymlinks(executable)
	if err != nil {
		return ManagedInfo{}
	}
	if program, err := exec.LookPath("dpkg-query"); err == nil {
		if output, err := exec.Command(program, "-S", executable).CombinedOutput(); err == nil && strings.Contains(string(output), executable) {
			return ManagedInfo{
				Managed: true,
				Manager: "dpkg",
				Command: "sudo apt update && sudo apt upgrade vivapad",
			}
		}
	}
	if program, err := exec.LookPath("rpm"); err == nil {
		if exec.Command(program, "-qf", executable).Run() == nil {
			return ManagedInfo{
				Managed: true,
				Manager: "rpm",
				Command: "sudo dnf upgrade vivapad",
			}
		}
	}
	return ManagedInfo{}
}
