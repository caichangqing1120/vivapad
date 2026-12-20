package largefile

import (
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

type windowsBasicFileInfo struct {
	creationTime, lastAccessTime, lastWriteTime, changedTime int64
	fileAttributes, padding                                  uint32
}

func readChangeStampNative(handle *os.File, info os.FileInfo) (changeStamp, error) {
	var basic windowsBasicFileInfo
	err := windows.GetFileInformationByHandleEx(windows.Handle(handle.Fd()), windows.FileBasicInfo,
		(*byte)(unsafe.Pointer(&basic)), uint32(unsafe.Sizeof(basic)))
	if err != nil {
		return changeStamp{}, err
	}
	if basic.changedTime == 0 {
		// FAT32/exFAT and some SMB redirectors do not provide a change time.
		// Degrade to last-write time plus size instead of refusing to save; the
		// caller pairs this stamp with a head/tail content sample baseline.
		if basic.lastWriteTime == 0 {
			return changeStamp{}, fmt.Errorf("change time unavailable for %s", info.Name())
		}
		return changeStamp{seconds: basic.lastWriteTime, size: info.Size(), degraded: true}, nil
	}
	return changeStamp{seconds: basic.changedTime, size: info.Size()}, nil
}
