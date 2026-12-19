package local

import (
	"errors"
	"fmt"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const startTimeExact = true

func setupProcess() error {
	return nil
}

func processStartTime(pid int) (time.Time, error) {
	info, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return time.Time{}, err
	}
	if int(info.Proc.P_pid) != pid {
		return time.Time{}, errors.New("process not found")
	}
	start := info.Proc.P_starttime
	return time.Unix(start.Sec, int64(start.Usec)*int64(time.Microsecond)), nil
}

func groupAlive(pgid int) (bool, error) {
	err := syscall.Kill(-pgid, 0)
	switch {
	case err == nil, errors.Is(err, syscall.EPERM):
		return true, nil
	case errors.Is(err, syscall.ESRCH):
		return false, nil
	}
	return false, fmt.Errorf("checking process group %d: %w", pgid, err)
}

func killAdopted(bool, bool) error {
	return nil
}

func newPipe() ([2]int, error) {
	var fds [2]int
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	if err := unix.Pipe(fds[:]); err != nil {
		return fds, err
	}
	unix.CloseOnExec(fds[0])
	unix.CloseOnExec(fds[1])
	return fds, nil
}

const batchOutput = false

func growPipe(int, int) (bool, error) {
	return false, nil
}
