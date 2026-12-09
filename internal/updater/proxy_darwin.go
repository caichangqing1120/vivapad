//go:build darwin

package updater

import (
	"context"
	"os/exec"
	"time"
)

const darwinScutilTimeout = 2 * time.Second

func loadSystemProxyConfig() systemProxyConfig {
	ctx, cancel := context.WithTimeout(context.Background(), darwinScutilTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/sbin/scutil", "--proxy").Output()
	if err != nil {
		return systemProxyConfig{}
	}
	return parseDarwinScutilProxy(string(out))
}
