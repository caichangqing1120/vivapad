//go:build !darwin && !linux && !freebsd && !openbsd && !netbsd && !dragonfly && !windows

package recovery

import "os"

func lockLightFile(*os.File) error { return ErrLightLocked }
