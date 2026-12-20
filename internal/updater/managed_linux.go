//go:build linux

package updater

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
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
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if program, err := exec.LookPath("dpkg-query"); err == nil {
		if output, err := exec.CommandContext(ctx, program, "-S", executable).CombinedOutput(); err == nil && strings.Contains(string(output), executable) {
			owner, _, ok := strings.Cut(strings.TrimSpace(string(output)), ": ")
			if !ok || (owner != "vivapad" && !strings.HasPrefix(owner, "vivapad:")) {
				return ManagedInfo{}
			}
			var policy string
			if apt, err := exec.LookPath("apt-cache"); err == nil {
				command := exec.CommandContext(ctx, apt, "policy", "vivapad")
				command.Env = append(os.Environ(), "LC_ALL=C")
				if data, err := command.Output(); err == nil {
					policy = string(data)
				}
			}
			return linuxDEBManaged(policy)
		}
	}
	if program, err := exec.LookPath("rpm"); err == nil {
		if exec.CommandContext(ctx, program, "-qf", executable).Run() == nil {
			return ManagedInfo{
				Managed: true,
				Manager: "rpm",
				Command: "sudo dnf upgrade vivapad",
			}
		}
	}
	return ManagedInfo{}
}
