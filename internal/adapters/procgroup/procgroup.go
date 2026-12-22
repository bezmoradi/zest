package procgroup

import (
	"errors"
	"fmt"
	"syscall"
	"time"
)

const (
	killWait     = 500 * time.Millisecond
	pollInterval = 20 * time.Millisecond
)

func Alive(pgid int) (bool, error) {
	err := syscall.Kill(-pgid, 0)
	switch {
	case err == nil, endingOrForbidden(err):
		return true, nil
	case errors.Is(err, syscall.ESRCH):
		return false, nil
	}
	return false, fmt.Errorf("checking process group %d: %w", pgid, err)
}

func Terminate(pgid int) error {
	err := syscall.Kill(-pgid, syscall.SIGTERM)
	if errors.Is(err, syscall.ESRCH) || endingOrForbidden(err) {
		return nil
	}
	return err
}

func Kill(pgid int) error {
	deadline := time.Now().Add(killWait)
	err := syscall.Kill(-pgid, syscall.SIGKILL)
	for endingOrForbidden(err) && time.Now().Before(deadline) {
		time.Sleep(pollInterval)
		err = syscall.Kill(-pgid, syscall.SIGKILL)
	}
	if errors.Is(err, syscall.ESRCH) {
		return nil
	}
	return err
}

func endingOrForbidden(err error) bool {
	return errors.Is(err, syscall.EPERM)
}
