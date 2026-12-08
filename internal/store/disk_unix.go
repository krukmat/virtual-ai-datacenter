//go:build darwin || linux

package store

import (
	"errors"
	"os"
	"syscall"
)

const (
	supportsDiskStore = true
	safeOpenFlags     = syscall.O_NOFOLLOW | syscall.O_NONBLOCK
)

func lockDiskFile(file *os.File) error {
	for {
		err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return errDiskStoreBusy
		}
		if !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}
