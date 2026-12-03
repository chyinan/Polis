//go:build !windows

package maintenance

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func tryWorkspaceLock(f *os.File) (bool, error) {
	err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if errors.Is(err, unix.EWOULDBLOCK) {
		return true, nil
	}
	return false, err
}

func unlockWorkspace(f *os.File) {
	_ = unix.Flock(int(f.Fd()), unix.LOCK_UN)
}
