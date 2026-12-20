//go:build !darwin && !linux && !windows

package largefile

import (
	"fmt"
	"os"
)

func readChangeStampNative(_ *os.File, info os.FileInfo) (changeStamp, error) {
	return changeStamp{}, fmt.Errorf("change time unavailable for %s", info.Name())
}
