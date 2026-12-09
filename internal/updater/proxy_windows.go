//go:build windows

package updater

import (
	"strconv"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const windowsInternetSettingsKey = `Software\Microsoft\Windows\CurrentVersion\Internet Settings`

func loadSystemProxyConfig() systemProxyConfig {
	key, err := registry.OpenKey(registry.CURRENT_USER, windowsInternetSettingsKey, registry.QUERY_VALUE)
	if err != nil {
		return systemProxyConfig{}
	}
	defer key.Close()

	enable, _, err := key.GetIntegerValue("ProxyEnable")
	if err != nil {
		if strVal, _, sErr := key.GetStringValue("ProxyEnable"); sErr == nil {
			parsed, _ := strconv.ParseUint(strings.TrimSpace(strVal), 10, 64)
			enable = parsed
		} else if binVal, _, bErr := key.GetBinaryValue("ProxyEnable"); bErr == nil && len(binVal) > 0 && binVal[0] != 0 {
			enable = 1
		} else {
			return systemProxyConfig{}
		}
	}
	if enable == 0 {
		return systemProxyConfig{}
	}
	server, _, err := key.GetStringValue("ProxyServer")
	if err != nil || strings.TrimSpace(server) == "" {
		return systemProxyConfig{}
	}
	override, _, _ := key.GetStringValue("ProxyOverride")
	return parseWindowsProxySettings(enable, server, override)
}
