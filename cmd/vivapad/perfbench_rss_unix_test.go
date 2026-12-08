//go:build unix

package main

import (
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// sampleProcessRSSMB returns the current process resident set size in MiB.
// On Linux it reads /proc/self/statm for current VmRSS (falling back to Getrusage Maxrss).
// On macOS and other Unix platforms it uses syscall.Getrusage Maxrss (bytes on Darwin, KiB elsewhere).
func sampleProcessRSSMB() float64 {
	if runtime.GOOS == "linux" {
		if rssBytes, ok := readLinuxStatmRSSBytes(); ok && rssBytes > 0 {
			return float64(rssBytes) / (1024 * 1024)
		}
	}
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err == nil && ru.Maxrss > 0 {
		rssBytes := float64(ru.Maxrss)
		if runtime.GOOS != "darwin" {
			// On Linux and BSDs, ru_maxrss is reported in KiB.
			rssBytes *= 1024
		}
		return rssBytes / (1024 * 1024)
	}
	return fallbackMemStatsMB()
}

func readLinuxStatmRSSBytes() (int64, bool) {
	raw, err := os.ReadFile("/proc/self/statm")
	if err != nil {
		return 0, false
	}
	return parseLinuxStatmRSSBytes(string(raw), os.Getpagesize())
}

func parseLinuxStatmRSSBytes(content string, pageSize int) (int64, bool) {
	if pageSize <= 0 {
		return 0, false
	}
	fields := strings.Fields(content)
	if len(fields) < 2 {
		return 0, false
	}
	pages, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil || pages <= 0 {
		return 0, false
	}
	return pages * int64(pageSize), true
}

func TestParseLinuxStatmRSSBytes(t *testing.T) {
	got, ok := parseLinuxStatmRSSBytes("12000 8192 2048 100 0 4096 0\n", 4096)
	if !ok || got != 8192*4096 {
		t.Fatalf("parseLinuxStatmRSSBytes = (%d, %v), want (%d, true)", got, ok, 8192*4096)
	}
	if _, ok := parseLinuxStatmRSSBytes("invalid", 4096); ok {
		t.Fatal("expected parseLinuxStatmRSSBytes to reject malformed input")
	}
}
