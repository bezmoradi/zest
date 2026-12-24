package local

import (
	"errors"
	"fmt"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const (
	startTimeExact = true
	endedState     = 5
)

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

func nextMark() string {
	return ""
}

func killAdopted(*endedCommand) (map[int]string, error) {
	return nil, nil
}

func groupMembers(pgid int) (map[int]string, error) {
	processes, err := unix.SysctlKinfoProcSlice("kern.proc.pgrp", pgid)
	if err != nil {
		return nil, fmt.Errorf("listing the processes of group %d: %w", pgid, err)
	}
	members := map[int]string{}
	for _, p := range processes {
		if p.Proc.P_stat != endedState {
			members[int(p.Proc.P_pid)] = unix.ByteSliceToString(p.Proc.P_comm[:])
		}
	}
	return members, nil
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
