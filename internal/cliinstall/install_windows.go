//go:build windows

package cliinstall

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// DefaultDir returns %LOCALAPPDATA%\VivaPad\bin on Windows.
func DefaultDir() (string, error) {
	base := os.Getenv("LOCALAPPDATA")
	if strings.TrimSpace(base) == "" {
		cfg, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		base = cfg
	}
	return filepath.Join(base, "VivaPad", "bin"), nil
}

// Install creates vp.cmd in targetDir forwarding arguments to execPath
// and ensures targetDir is added to the Windows user PATH.
func Install(targetDir, execPath string) (Result, error) {
	return InstallWithOptions(Options{TargetDir: targetDir, ExecPath: execPath})
}

// InstallWithOptions creates vp.cmd and persists targetDir into HKCU\Environment\Path.
func InstallWithOptions(opts Options) (Result, error) {
	if strings.TrimSpace(opts.ExecPath) == "" {
		return Result{}, fmt.Errorf("cliinstall: executable path is empty")
	}
	dir, err := normalizeDir(opts.TargetDir)
	if err != nil {
		return Result{}, err
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return Result{}, err
	}
	cmdPath := filepath.Join(dir, "vp.cmd")
	quoted := strings.ReplaceAll(opts.ExecPath, `"`, `""`)
	script := fmt.Sprintf("@echo off\r\n\"%s\" %%*\r\n", quoted)
	if err := os.WriteFile(cmdPath, []byte(script), 0644); err != nil {
		return Result{}, err
	}
	// Also emit a POSIX shim for Git Bash / MSYS / WSL-style shells using the same bin dir.
	if err := os.WriteFile(filepath.Join(dir, "vp"), []byte(posixShimScript(opts.ExecPath)), 0755); err != nil {
		return Result{}, err
	}

	res := Result{CommandPath: cmdPath}
	if pathContainsDir(dir) {
		res.AlreadyInPath = true
		return res, nil
	}

	added, err := ensureWindowsUserPath(dir)
	prependProcessPath(dir)
	if err != nil {
		res.ConfigError = err.Error()
		return res, nil
	}
	if added {
		res.PathConfigured = true
		res.UpdatedProfiles = []string{`HKCU\Environment\Path`}
	} else {
		res.AlreadyInPath = true
	}
	return res, nil
}
