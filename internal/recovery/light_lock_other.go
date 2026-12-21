//go:build !darwin && !linux && !freebsd && !openbsd && !netbsd && !dragonfly && !windows

package recovery

import "os"

func lockLightFile(*os.File) error { return ErrLightLocked }

func releaseLightLock(lock *os.File) error { return lock.Close() }
