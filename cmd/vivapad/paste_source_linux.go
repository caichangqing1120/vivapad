//go:build linux

package main

import (
	"context"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
)

func nativeClipboardSource(format clipboardSourceFormat, limit int) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	if os.Getenv("WAYLAND_DISPLAY") != "" {
		if wlPaste, err := exec.LookPath("wl-paste"); err == nil {
			typesOut, err := exec.CommandContext(ctx, wlPaste, "--list-types").Output()
			if err != nil {
				return nil, errNoClipboardSource
			}
			offered := strings.Fields(string(typesOut))
			for _, target := range format.targets() {
				if slices.Contains(offered, target) {
					return readBoundedCommandOutput(ctx, limit, wlPaste, "--no-newline", "--type", target)
				}
			}
			return nil, errNoClipboardSource
		}
	}

	if xclip, err := exec.LookPath("xclip"); err == nil {
		typesOut, err := exec.CommandContext(ctx, xclip, "-selection", "clipboard", "-t", "TARGETS", "-o").Output()
		if err != nil {
			return nil, errNoClipboardSource
		}
		offered := strings.Fields(string(typesOut))
		for _, target := range format.targets() {
			if slices.Contains(offered, target) {
				return readBoundedCommandOutput(ctx, limit, xclip, "-selection", "clipboard", "-t", target, "-o")
			}
		}
		return nil, errNoClipboardSource
	}

	return nil, app.ErrUnsupported
}

func readBoundedCommandOutput(parent context.Context, limit int, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	data, readErr := io.ReadAll(io.LimitReader(stdout, int64(limit)+1))
	if len(data) > limit {
		cancel()
		_ = cmd.Wait()
		return nil, errClipboardSourceTooLarge
	}
	waitErr := cmd.Wait()
	if readErr != nil {
		return nil, readErr
	}
	if waitErr != nil || len(data) == 0 {
		return nil, errNoClipboardSource
	}
	return data, nil
}
