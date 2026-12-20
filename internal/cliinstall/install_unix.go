//go:build !windows

package cliinstall

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// DefaultDir returns ~/.local/bin on Unix platforms.
func DefaultDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "bin"), nil
}

// Install installs an executable `vp` launcher in targetDir pointing to execPath
// and configures the user's shell PATH profile when needed.
func Install(targetDir, execPath string) (Result, error) {
	return InstallWithOptions(Options{TargetDir: targetDir, ExecPath: execPath})
}

// InstallWithOptions installs `vp` and automatically ensures its directory is on PATH.
func InstallWithOptions(opts Options) (Result, error) {
	if strings.TrimSpace(opts.ExecPath) == "" {
		return Result{}, fmt.Errorf("cliinstall: executable path is empty")
	}
	home := strings.TrimSpace(opts.HomeDir)
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil && strings.TrimSpace(opts.TargetDir) == "" {
			return Result{}, err
		}
	}
	dir := strings.TrimSpace(opts.TargetDir)
	if dir == "" {
		if home == "" {
			var err error
			dir, err = DefaultDir()
			if err != nil {
				return Result{}, err
			}
		} else {
			dir = filepath.Join(home, ".local", "bin")
		}
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return Result{}, err
	}
	linkPath := filepath.Join(dir, "vp")
	_ = os.Remove(linkPath)
	if runtime.GOOS == "darwin" {
		script := unixLauncherScript(opts.ExecPath, true)
		if werr := os.WriteFile(linkPath, []byte(script), 0755); werr != nil {
			return Result{}, werr
		}
	} else if err := os.Symlink(opts.ExecPath, linkPath); err != nil {
		script := posixShimScript(opts.ExecPath)
		if werr := os.WriteFile(linkPath, []byte(script), 0755); werr != nil {
			return Result{}, werr
		}
	}

	res := Result{CommandPath: linkPath}
	if pathContainsDir(dir) {
		res.AlreadyInPath = true
		return res, nil
	}

	shell := strings.TrimSpace(opts.Shell)
	if shell == "" {
		shell = os.Getenv("SHELL")
	}
	updated, alreadyConfigured, err := ensureUnixShellPath(home, dir, shell)
	prependProcessPath(dir)
	if len(updated) > 0 {
		res.PathConfigured = true
		res.UpdatedProfiles = updated
	} else if alreadyConfigured {
		res.AlreadyInPath = true
	} else if err != nil {
		res.ConfigError = err.Error()
	}
	return res, nil
}
