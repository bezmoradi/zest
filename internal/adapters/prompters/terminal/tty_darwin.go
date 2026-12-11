package terminal

import (
	"fmt"
	"time"

	"golang.org/x/sys/unix"
)

const (
	flushRead  = 1
	selectSize = 1024
)

func discardInput(fd int) error {
	return unix.IoctlSetPointerInt(fd, unix.TIOCFLUSH, flushRead)
}

func waitReadable(fd int, timeout time.Duration) (bool, error) {
	if fd < 0 || fd >= selectSize {
		return false, fmt.Errorf("terminal descriptor %d is out of range for select", fd)
	}
	var set unix.FdSet
	set.Set(fd)
	tv := unix.NsecToTimeval(timeout.Nanoseconds())
	n, err := unix.Select(fd+1, &set, nil, nil, &tv)
	if err != nil || n == 0 {
		return false, err
	}
	return set.IsSet(fd), nil
}
