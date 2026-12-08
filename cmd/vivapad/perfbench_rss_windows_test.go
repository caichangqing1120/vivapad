//go:build windows

package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

type processMemoryCounters struct {
	CB                         uint32
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
}

var (
	perfKernel32DLL         = windows.NewLazySystemDLL("kernel32.dll")
	perfPsapiDLL            = windows.NewLazySystemDLL("psapi.dll")
	procK32GetProcMemInfo   = perfKernel32DLL.NewProc("K32GetProcessMemoryInfo")
	procPsapiGetProcMemInfo = perfPsapiDLL.NewProc("GetProcessMemoryInfo")
)

// sampleProcessRSSMB returns the current process working set size (RSS equivalent) in MiB
// via Win32 GetProcessMemoryInfo, falling back to Go runtime HeapInuse/Sys if unavailable.
func sampleProcessRSSMB() float64 {
	var pmc processMemoryCounters
	pmc.CB = uint32(unsafe.Sizeof(pmc))
	handle := windows.CurrentProcess()
	for _, proc := range []*windows.LazyProc{procK32GetProcMemInfo, procPsapiGetProcMemInfo} {
		if err := proc.Find(); err != nil {
			continue
		}
		r1, _, _ := proc.Call(uintptr(handle), uintptr(unsafe.Pointer(&pmc)), uintptr(pmc.CB))
		if r1 != 0 && pmc.WorkingSetSize > 0 {
			return float64(pmc.WorkingSetSize) / (1024 * 1024)
		}
	}
	return fallbackMemStatsMB()
}
