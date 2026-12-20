//go:build darwin || linux

package largefile

import (
	"fmt"
	"os"
	"syscall"
)

func readChangeStampNative(_ *os.File, info os.FileInfo) (changeStamp, error) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return changeStamp{}, fmt.Errorf("unsupported stat data for %s", info.Name())
	}
	stamp := unixChangeStamp(stat)
	if stamp.seconds == 0 && stamp.nanoseconds == 0 {
		return changeStamp{}, fmt.Errorf("change time unavailable for %s", info.Name())
	}
	stamp.size = info.Size()
	return stamp, nil
}
