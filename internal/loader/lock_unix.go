//go:build unix

package loader

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func tryTrackerLock(f *os.File) error {
	err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if errors.Is(err, unix.EWOULDBLOCK) {
		return ErrTrackerBusy
	}
	return err
}
