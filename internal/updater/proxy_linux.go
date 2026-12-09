//go:build linux

package updater

import (
	"context"
	"os/exec"
	"time"
)

const linuxGSettingsTimeout = 1 * time.Second

func loadSystemProxyConfig() systemProxyConfig {
	path, err := exec.LookPath("gsettings")
	if err != nil || path == "" {
		return systemProxyConfig{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), linuxGSettingsTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "list-recursively", "org.gnome.system.proxy").Output()
	if err != nil {
		return systemProxyConfig{}
	}
	return parseLinuxGSettingsProxy(string(out))
}
