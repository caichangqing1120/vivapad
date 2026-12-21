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

// Unlink the sidecar while its inode is still locked. A concurrent
// opener must verify the name after obtaining the lock.
func releaseLightLock(lock *os.File) error {
	return errors.Join(removeLightFile(lock.Name()), lock.Close())
}
