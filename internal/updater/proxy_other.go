//go:build !darwin && !windows && !linux

package updater

func loadSystemProxyConfig() systemProxyConfig {
	return systemProxyConfig{}
}
