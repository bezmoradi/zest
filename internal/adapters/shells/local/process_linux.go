package local

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/bezmoradi/zest/internal/adapters/procgroup"
)

const (
	clockTicks   = 100
	killWait     = 500 * time.Millisecond
	markVariable = "ZEST_COMMAND="
)

const startTimeExact = false

var (
	marksGiven  int
	unstoppable = map[int]struct{}{}
)

func setupProcess() error {
	return unix.Prctl(unix.PR_SET_CHILD_SUBREAPER, 1, 0, 0, 0)
}

func processStartTime(pid int) (time.Time, error) {
	fields, err := procgroup.Stat(pid)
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

type adoptee struct {
	pid    int
	pgrp   int
	sid    int
	zombie bool
	own    bool
}

func nextMark() string {
	marksGiven++
	return ownMarks() + strconv.Itoa(marksGiven)
}

func ownMarks() string {
	return markVariable + strconv.Itoa(os.Getpid()) + "."
}

func markOf(pid int) (string, error) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/environ")
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, unix.ESRCH) || errors.Is(err, os.ErrPermission) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("reading which command started process %d: %w", pid, err)
	}
	for variable := range strings.SplitSeq(string(data), "\x00") {
		if strings.HasPrefix(variable, ownMarks()) {
			return variable, nil
		}
	}
	return "", nil
}

func killAdopted(ended *endedCommand) (map[int]string, error) {
	reap := ended != nil
	if reap {
		if err := reapOrphanZombies(); err != nil {
			return nil, err
		}
	}
	own := unix.Getpgrp()
	deadline := time.Now().Add(killWait)
	var errs []error
	stopped := map[int]string{}
	for {
		found, err := adopted(ended)
		if err != nil {
			return stopped, errors.Join(append(errs, err)...)
		}
		if len(found) == 0 {
			return stopped, errors.Join(errs...)
		}
		for _, p := range found {
			if _, refused := unstoppable[p.pid]; refused {
				delete(unstoppable, p.pid)
				continue
			}
			names := map[int]string{}
			if p.own && !p.zombie {
				errs = append(errs, p.nameInto(names, own))
			}
			if p.pgrp > 1 && p.pgrp != own {
				errs = append(errs, kill(-p.pgrp))
			}
			if err := kill(p.pid); err != nil {
				errs = append(errs, err)
				unstoppable[p.pid] = struct{}{}
				continue
			}
			maps.Copy(stopped, names)
		}
		if !reap {
			return stopped, errors.Join(errs...)
		}
		for _, p := range found {
			errs = append(errs, reapProcess(p.pid, deadline))
		}
		if time.Now().After(deadline) {
			return stopped, errors.Join(errs...)
		}
	}
}

func (p *adoptee) nameInto(stopped map[int]string, own int) error {
	if p.pgrp > 1 && p.pgrp != own {
		members, err := groupMembers(p.pgrp)
		maps.Copy(stopped, members)
		return err
	}
	name, err := nameOf(p.pid)
	if name != "" {
		stopped[p.pid] = name
	}
	return err
}

func groupMembers(pgid int) (map[int]string, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, fmt.Errorf("listing processes in /proc: %w", err)
	}
	group := strconv.Itoa(pgid)
	members := map[int]string{}
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		fields, skip, err := procgroup.LiveStat(pid)
		if err != nil {
			return members, err
		}
		if skip || fields[0] == "Z" || fields[2] != group {
			continue
		}
		name, err := nameOf(pid)
		if err != nil {
			return members, err
		}
		if name != "" {
			members[pid] = name
		}
	}
	return members, nil
}

func nameOf(pid int) (string, error) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/comm")
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, unix.ESRCH) || errors.Is(err, os.ErrPermission) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("reading the name of process %d: %w", pid, err)
	}
	return strings.TrimSuffix(string(data), "\n"), nil
}

func kill(pid int) error {
	if err := unix.Kill(pid, unix.SIGKILL); err != nil && !errors.Is(err, unix.ESRCH) {
		return fmt.Errorf("stopping a process Zest's commands left behind (%d): %w", pid, err)
	}
	return nil
}

func adopted(ended *endedCommand) ([]adoptee, error) {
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
		fields, skip, err := procgroup.LiveStat(pid)
		if err != nil {
			return nil, err
		}
		if skip || fields[1] != parent || fields[3] == session {
			continue
		}
		if _, refused := unstoppable[pid]; refused && fields[0] != "Z" {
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
		p := adoptee{pid: pid, pgrp: pgrp, sid: sid, zombie: fields[0] == "Z"}
		left, err := p.leftover(ended)
		if err != nil {
			return nil, err
		}
		if left {
			found = append(found, p)
		}
	}
	return found, nil
}

func (p *adoptee) leftover(ended *endedCommand) (bool, error) {
	_, liveGroup := shells[p.pgrp]
	_, liveSession := shells[p.sid]
	if liveGroup || liveSession {
		return false, nil
	}
	if ended == nil {
		return true, nil
	}
	if _, fromShell := started[p.sid]; fromShell {
		p.own = p.sid == ended.pid
		return true, nil
	}
	if len(background) > 0 {
		return false, nil
	}
	mark, err := markOf(p.pid)
	if err != nil {
		return false, err
	}
	if mark == "" {
		p.own = true
		return len(shells) == 0, nil
	}
	p.own = mark == ended.mark
	return p.own || !slices.Contains(slices.Collect(maps.Values(shells)), mark), nil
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
		fields, skip, err := procgroup.LiveStat(pid)
		if err != nil {
			return err
		}
		if skip || fields[0] != "Z" || fields[1] != self || fields[3] != session || fields[2] == ownGroup || fields[2] == entry.Name() {
			continue
		}
		if err := procgroup.Collect(pid); err != nil {
			return err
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
