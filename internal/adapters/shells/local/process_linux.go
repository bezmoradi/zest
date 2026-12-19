package local

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const clockTicks = 100

const startTimeExact = false

func setupProcess() error {
	return unix.Prctl(unix.PR_SET_CHILD_SUBREAPER, 1, 0, 0, 0)
}

func processStartTime(pid int) (time.Time, error) {
	fields, err := statFields(pid)
	if err != nil {
		return time.Time{}, err
	}
	if len(fields) < 20 {
		return time.Time{}, fmt.Errorf("short /proc/%d/stat", pid)
	}
	ticks, err := strconv.ParseInt(fields[19], 10, 64)
	if err != nil {
		return time.Time{}, fmt.Errorf("parse start time of %d: %w", pid, err)
	}
	boot, err := bootTime()
	if err != nil {
		return time.Time{}, err
	}
	return boot.Add(time.Duration(ticks) * time.Second / clockTicks), nil
}

func bootTime() (time.Time, error) {
	data, err := os.ReadFile("/proc/stat")
	if err != nil {
		return time.Time{}, err
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		value, ok := strings.CutPrefix(line, "btime ")
		if !ok {
			continue
		}
		sec, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err != nil {
			return time.Time{}, fmt.Errorf("parse boot time: %w", err)
		}
		return time.Unix(sec, 0), nil
	}
	return time.Time{}, errors.New("boot time not found in /proc/stat")
}

func statFields(pid int) ([]string, error) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return nil, err
	}
	_, rest, ok := bytes.CutLast(data, []byte(")"))
	if !ok {
		return nil, fmt.Errorf("malformed /proc/%d/stat", pid)
	}
	return strings.Fields(string(rest)), nil
}

func groupAlive(pgid int) (bool, error) {
	reapErr := reapAdopted(pgid)
	err := syscall.Kill(-pgid, 0)
	switch {
	case err == nil, errors.Is(err, syscall.EPERM):
		return true, reapErr
	case errors.Is(err, syscall.ESRCH):
		return false, reapErr
	}
	return false, errors.Join(fmt.Errorf("checking process group %d: %w", pgid, err), reapErr)
}

func reapAdopted(pgid int) error {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return fmt.Errorf("listing processes in /proc: %w", err)
	}
	self := strconv.Itoa(os.Getpid())
	group := strconv.Itoa(pgid)
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid == pgid {
			continue
		}
		fields, skip, err := liveStat(pid)
		if err != nil {
			return err
		}
		if skip {
			continue
		}
		if fields[0] == "Z" && fields[1] == self && fields[2] == group {
			var status unix.WaitStatus
			if _, err := unix.Wait4(pid, &status, unix.WNOHANG, nil); err != nil && !errors.Is(err, unix.ECHILD) {
				return fmt.Errorf("reaping process %d: %w", pid, err)
			}
		}
	}
	return nil
}

func liveStat(pid int) ([]string, bool, error) {
	fields, err := statFields(pid)
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ESRCH) || errors.Is(err, os.ErrPermission) {
		return nil, true, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("reading the state of process %d: %w", pid, err)
	}
	if len(fields) < 4 {
		return nil, false, fmt.Errorf("short /proc/%d/stat", pid)
	}
	return fields, false, nil
}

type adoptee struct {
	pid  int
	pgrp int
}

func killAdopted(reap, sessionEnds bool) error {
	if reap {
		if err := reapOrphanZombies(); err != nil {
			return err
		}
	}
	own := unix.Getpgrp()
	deadline := time.Now().Add(killWait)
	var errs []error
	for {
		found, err := adopted(sessionEnds)
		if err != nil {
			return errors.Join(append(errs, err)...)
		}
		if len(found) == 0 {
			return errors.Join(errs...)
		}
		for _, p := range found {
			if p.pgrp > 1 && p.pgrp != own {
				errs = append(errs, kill(-p.pgrp))
			}
			errs = append(errs, kill(p.pid))
		}
		if !reap {
			return errors.Join(errs...)
		}
		for _, p := range found {
			errs = append(errs, reapProcess(p.pid, deadline))
		}
		if time.Now().After(deadline) {
			return errors.Join(errs...)
		}
	}
}

func kill(pid int) error {
	if err := unix.Kill(pid, unix.SIGKILL); err != nil && !errors.Is(err, unix.ESRCH) {
		return fmt.Errorf("stopping a process Zest's commands left behind (%d): %w", pid, err)
	}
	return nil
}

func adopted(sessionEnds bool) ([]adoptee, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, fmt.Errorf("listing processes in /proc: %w", err)
	}
	self := os.Getpid()
	parent := strconv.Itoa(self)
	ownSession, err := unix.Getsid(0)
	if err != nil {
		return nil, fmt.Errorf("finding Zest's own session: %w", err)
	}
	session := strconv.Itoa(ownSession)
	var found []adoptee
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid == self {
			continue
		}
		if _, ok := shells[pid]; ok {
			continue
		}
		fields, skip, err := liveStat(pid)
		if err != nil {
			return nil, err
		}
		if skip || fields[1] != parent || fields[3] == session {
			continue
		}
		pgrp, err := strconv.Atoi(fields[2])
		if err != nil {
			return nil, fmt.Errorf("reading the process group of process %d: %w", pid, err)
		}
		sid, err := strconv.Atoi(fields[3])
		if err != nil {
			return nil, fmt.Errorf("reading the session of process %d: %w", pid, err)
		}
		if !leftover(pgrp, sid, sessionEnds) {
			continue
		}
		found = append(found, adoptee{pid: pid, pgrp: pgrp})
	}
	return found, nil
}

func leftover(pgrp, sid int, sessionEnds bool) bool {
	_, liveGroup := shells[pgrp]
	_, liveSession := shells[sid]
	if liveGroup || liveSession {
		return false
	}
	_, fromShell := started[sid]
	return fromShell || sessionEnds || len(background) == 0
}

func reapOrphanZombies() error {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return fmt.Errorf("listing processes in /proc: %w", err)
	}
	self := strconv.Itoa(os.Getpid())
	ownGroup := strconv.Itoa(unix.Getpgrp())
	ownSession, err := unix.Getsid(0)
	if err != nil {
		return fmt.Errorf("finding Zest's own session: %w", err)
	}
	session := strconv.Itoa(ownSession)
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		fields, skip, err := liveStat(pid)
		if err != nil {
			return err
		}
		if skip || fields[0] != "Z" || fields[1] != self || fields[3] != session || fields[2] == ownGroup || fields[2] == entry.Name() {
			continue
		}
		var status unix.WaitStatus
		if _, err := unix.Wait4(pid, &status, unix.WNOHANG, nil); err != nil && !errors.Is(err, unix.ECHILD) {
			return fmt.Errorf("reaping process %d: %w", pid, err)
		}
	}
	return nil
}

func reapProcess(pid int, deadline time.Time) error {
	for {
		var status unix.WaitStatus
		got, err := unix.Wait4(pid, &status, unix.WNOHANG, nil)
		switch {
		case got == pid, errors.Is(err, unix.ECHILD):
			return nil
		case err != nil && !errors.Is(err, unix.EINTR):
			return fmt.Errorf("reaping process %d: %w", pid, err)
		}
		if time.Now().After(deadline) {
			return nil
		}
		time.Sleep(pollInterval)
	}
}

func newPipe() ([2]int, error) {
	var fds [2]int
	err := unix.Pipe2(fds[:], unix.O_CLOEXEC)
	return fds, err
}

const batchOutput = true

func growPipe(fd, size int) (bool, error) {
	if _, err := unix.FcntlInt(uintptr(fd), unix.F_SETPIPE_SZ, size); err != nil {
		return false, err
	}
	return true, nil
}
