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

func groupAlive(pgid int) bool {
	reapAdopted(pgid)
	err := syscall.Kill(-pgid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func reapAdopted(pgid int) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return
	}
	self := strconv.Itoa(os.Getpid())
	group := strconv.Itoa(pgid)
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid == pgid {
			continue
		}
		fields, err := statFields(pid)
		if err != nil || len(fields) < 3 {
			continue
		}
		if fields[0] == "Z" && fields[1] == self && fields[2] == group {
			var status unix.WaitStatus
			_, _ = unix.Wait4(pid, &status, unix.WNOHANG, nil)
		}
	}
}

type adoptee struct {
	pid  int
	pgrp int
}

func killAdopted(live map[int]struct{}, reap bool) {
	own := unix.Getpgrp()
	deadline := time.Now().Add(killWait)
	for {
		found := adopted(live)
		if len(found) == 0 {
			return
		}
		for _, p := range found {
			if p.pgrp > 1 && p.pgrp != own {
				_ = unix.Kill(-p.pgrp, unix.SIGKILL)
			}
			_ = unix.Kill(p.pid, unix.SIGKILL)
		}
		if !reap {
			return
		}
		for _, p := range found {
			reapProcess(p.pid, deadline)
		}
		if time.Now().After(deadline) {
			return
		}
	}
}

func adopted(live map[int]struct{}) []adoptee {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	self := os.Getpid()
	parent := strconv.Itoa(self)
	ownSession, err := unix.Getsid(0)
	if err != nil {
		return nil
	}
	session := strconv.Itoa(ownSession)
	var found []adoptee
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid == self {
			continue
		}
		if _, ok := live[pid]; ok {
			continue
		}
		fields, err := statFields(pid)
		if err != nil || len(fields) < 4 || fields[1] != parent || fields[3] == session {
			continue
		}
		pgrp, err := strconv.Atoi(fields[2])
		if err != nil {
			continue
		}
		found = append(found, adoptee{pid: pid, pgrp: pgrp})
	}
	return found
}

func reapProcess(pid int, deadline time.Time) {
	for {
		var status unix.WaitStatus
		got, err := unix.Wait4(pid, &status, unix.WNOHANG, nil)
		if got == pid || (err != nil && !errors.Is(err, unix.EINTR)) {
			return
		}
		if time.Now().After(deadline) {
			return
		}
		time.Sleep(pollInterval)
	}
}
