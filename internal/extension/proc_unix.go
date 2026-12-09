//go:build darwin || linux

package extension

import (
	"os/exec"
	"syscall"
)

type processHandle struct {
	pgid int
}

func configureProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func startProcess(cmd *exec.Cmd) (processHandle, error) {
	if err := cmd.Start(); err != nil {
		return processHandle{}, err
	}
	return processHandle{pgid: cmd.Process.Pid}, nil
}

func killProcessTree(h processHandle) {
	if h.pgid > 0 {
		_ = syscall.Kill(-h.pgid, syscall.SIGKILL)
	}
}

func cleanupProcessHandle(processHandle) {}
