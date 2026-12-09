//go:build windows

package extension

import (
	"os/exec"
	"unsafe"

	"golang.org/x/sys/windows"
)

type processHandle struct {
	cmd *exec.Cmd
	job windows.Handle
}

func configureProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &windows.SysProcAttr{
		CreationFlags: windows.CREATE_NO_WINDOW,
	}
}

func startProcess(cmd *exec.Cmd) (processHandle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err == nil {
		var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
		info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
		if _, serr := windows.SetInformationJobObject(
			job,
			windows.JobObjectExtendedLimitInformation,
			uintptr(unsafe.Pointer(&info)),
			uint32(unsafe.Sizeof(info)),
		); serr != nil {
			_ = windows.CloseHandle(job)
			job = 0
		}
	}
	if err := cmd.Start(); err != nil {
		if job != 0 {
			_ = windows.CloseHandle(job)
		}
		return processHandle{}, err
	}
	if job != 0 {
		ph, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
		if err == nil {
			err = windows.AssignProcessToJobObject(job, ph)
			_ = windows.CloseHandle(ph)
		}
		if err != nil {
			_ = windows.CloseHandle(job)
			job = 0 // An unattached job cannot terminate the invocation.
		}
	}
	return processHandle{cmd: cmd, job: job}, nil
}

func killProcessTree(h processHandle) {
	if h.job != 0 {
		if err := windows.TerminateJobObject(h.job, 1); err == nil {
			return
		}
	}
	if h.cmd != nil && h.cmd.Process != nil {
		_ = h.cmd.Process.Kill()
	}
}

func cleanupProcessHandle(h processHandle) {
	if h.job != 0 {
		_ = windows.CloseHandle(h.job)
	}
}
