//go:build linux || darwin || android

package core

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func tryPlatformStoreLock(file *os.File) error {
	for {
		err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		switch {
		case errors.Is(err, unix.EINTR):
			continue
		case errors.Is(err, unix.EWOULDBLOCK):
			return errStoreLockBusy
		default:
			return err
		}
	}
}
