//go:build darwin || linux || freebsd || openbsd || netbsd || dragonfly

package recovery

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func lockLightFile(file *os.File) error {
	err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN) {
		return ErrLightLocked
	}
	return err
}
