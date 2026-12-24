package gitdir

import (
	"io/fs"
	"strconv"
	"syscall"
)

func bornAt(info fs.FileInfo) int64 {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0
	}
	return stat.Birthtimespec.Nano()
}

func bornOf(_ string, info fs.FileInfo) (int64, error) {
	return bornAt(info), nil
}

func markOf(_ string, info fs.FileInfo) (string, error) {
	return strconv.FormatInt(bornAt(info), 10), nil
}

func changedAt(info fs.FileInfo) int64 {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0
	}
	return stat.Ctimespec.Nano()
}
