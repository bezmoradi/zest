package procgroup

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
)

func collectAdopted(pgid int) error {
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
		fields, skip, err := LiveStat(pid)
		if err != nil {
			return err
		}
		if skip {
			continue
		}
		if fields[0] == "Z" && fields[1] == self && fields[2] == group {
			if err := Collect(pid); err != nil {
				return err
			}
		}
	}
	return nil
}

func Collect(pid int) error {
	if _, err := syscall.Wait4(pid, nil, syscall.WNOHANG, nil); err != nil && !errors.Is(err, syscall.ECHILD) {
		return fmt.Errorf("reaping process %d: %w", pid, err)
	}
	return nil
}

func Stat(pid int) ([]string, error) {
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

func LiveStat(pid int) ([]string, bool, error) {
	fields, err := Stat(pid)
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
