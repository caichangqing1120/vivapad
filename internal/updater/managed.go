package updater

import (
	"errors"
	"fmt"
	"os"
	"path"
	"strconv"
	"strings"
)

// ManagedInfo describes whether the current VivaPad installation is owned by an
// external package manager and the recommended upgrade command for the user.
type ManagedInfo struct {
	Managed bool
	Manager string
	Command string
}

const (
	homebrewUpgradeCommand = "brew upgrade --cask vivapad"
	scoopUpgradeCommand    = "scoop update vivapad"
)

func managedByPackageManager() bool {
	return detectPackageManager().Managed
}

// DetectManaged reports whether the running VivaPad installation is managed by
// an external package manager (Homebrew, Scoop, dpkg, or rpm).
func DetectManaged() ManagedInfo {
	return detectPackageManager()
}

func isExistingDir(p string) bool {
	if strings.TrimSpace(p) == "" {
		return false
	}
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

func normalizeSlashPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	return path.Clean(strings.ReplaceAll(p, `\`, "/"))
}

func isInstalledDarwinAppPath(p, homeDir string) bool {
	norm := strings.ToLower(normalizeSlashPath(p))
	if norm == "" {
		return false
	}
	if strings.HasPrefix(norm, "/applications/vivapad.app/") || norm == "/applications/vivapad.app" {
		return true
	}
	if home := strings.ToLower(normalizeSlashPath(homeDir)); home != "" && home != "." && home != "/" {
		userApp := home + "/applications/vivapad.app"
		if strings.HasPrefix(norm, userApp+"/") || norm == userApp {
			return true
		}
	}
	return false
}

func detectDarwinManaged(execPath, resolvedPath, homeDir, homebrewPrefix string, dirExists func(string) bool) ManagedInfo {
	homebrew := ManagedInfo{
		Managed: true,
		Manager: "Homebrew",
		Command: homebrewUpgradeCommand,
	}

	for _, raw := range []string{execPath, resolvedPath} {
		norm := strings.ToLower(normalizeSlashPath(raw))
		if norm == "" {
			continue
		}
		if strings.Contains(norm, "/caskroom/vivapad/") ||
			strings.HasSuffix(norm, "/caskroom/vivapad") ||
			strings.Contains(norm, "/cellar/vivapad/") {
			return homebrew
		}
		if strings.Contains(norm, "/homebrew/caskroom/") && strings.Contains(norm, "vivapad") {
			return homebrew
		}
	}

	if dirExists == nil {
		return ManagedInfo{}
	}

	// Homebrew Cask moves VivaPad.app into /Applications (or ~/Applications)
	// while keeping its receipt directory under <prefix>/Caskroom/vivapad.
	if !isInstalledDarwinAppPath(execPath, homeDir) && !isInstalledDarwinAppPath(resolvedPath, homeDir) {
		return ManagedInfo{}
	}

	prefixes := make([]string, 0, 3)
	if trimmed := normalizeSlashPath(homebrewPrefix); trimmed != "" && trimmed != "." {
		prefixes = append(prefixes, trimmed)
	}
	prefixes = append(prefixes, "/opt/homebrew", "/usr/local")

	seen := make(map[string]struct{}, len(prefixes))
	for _, prefix := range prefixes {
		if _, dup := seen[prefix]; dup {
			continue
		}
		seen[prefix] = struct{}{}
		if dirExists(path.Join(prefix, "Caskroom", "vivapad")) {
			return homebrew
		}
	}
	return ManagedInfo{}
}

func detectWindowsManaged(execPath, resolvedPath, scoopDir, scoopGlobalDir string) ManagedInfo {
	scoop := ManagedInfo{
		Managed: true,
		Manager: "Scoop",
		Command: scoopUpgradeCommand,
	}

	roots := make([]string, 0, 2)
	for _, rawRoot := range []string{scoopDir, scoopGlobalDir} {
		if norm := strings.ToLower(strings.TrimRight(normalizeSlashPath(rawRoot), "/")); norm != "" && norm != "." {
			roots = append(roots, norm)
		}
	}

	for _, raw := range []string{execPath, resolvedPath} {
		norm := strings.ToLower(normalizeSlashPath(raw))
		if norm == "" {
			continue
		}
		if strings.Contains(norm, "/apps/vivapad/") || strings.HasSuffix(norm, "/apps/vivapad") {
			return scoop
		}
		if strings.Contains(norm, "/scoop/shims/vivapad") {
			return scoop
		}
		for _, root := range roots {
			if strings.HasPrefix(norm, root+"/apps/vivapad/") || strings.HasPrefix(norm, root+"/shims/vivapad") {
				return scoop
			}
		}
	}
	return ManagedInfo{}
}

// ManagedError preserves actionable instructions through wrapped update errors.
type ManagedError struct {
	Info ManagedInfo
	Err  error
}

func (e *ManagedError) Error() string {
	if e.Info.Command != "" {
		return fmt.Sprintf("Use your system package manager (%s) to update VivaPad: %v", e.Info.Command, e.Err)
	}
	return fmt.Sprintf("Use your system package manager to update VivaPad: %v", e.Err)
}
func (e *ManagedError) Unwrap() error { return e.Err }

// ManagedUpgradeCommand returns the complete, copyable command without parsing
// localized error messages or discarding it in the UI's error summarizer.
func ManagedUpgradeCommand(err error) string {
	var managed *ManagedError
	if errors.As(err, &managed) {
		return managed.Info.Command
	}
	return ""
}

const debManualUpgradeCommand = "# Download the latest .deb for your architecture from\n# https://github.com/caichangqing1120/vivapad/releases/latest\nsudo apt install ./vivapad_*.deb"

// dpkg ownership alone does not imply an APT repository provides this package.
// Only recommend APT upgrade when its candidate actually has a repository source.
func linuxDEBManaged(policy string) ManagedInfo {
	info := ManagedInfo{Managed: true, Manager: "dpkg (.deb)", Command: debManualUpgradeCommand}
	candidate, current := "", ""
	for _, line := range strings.Split(policy, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "Candidate:" {
			candidate = fields[1]
			continue
		}
		if len(fields) == 3 && fields[0] == "***" {
			current = fields[1]
			continue
		}
		if len(fields) == 2 {
			if _, err := strconv.Atoi(fields[1]); err == nil {
				current = fields[0]
				continue
			}
		}
		if candidate != "" && candidate != "(none)" && current == candidate && len(fields) >= 3 {
			if _, err := strconv.Atoi(fields[0]); err == nil && fields[len(fields)-1] == "Packages" {
				info.Manager = "APT"
				info.Command = "sudo apt update && sudo apt install --only-upgrade vivapad"
				return info
			}
		}
	}
	return info
}
