package gitdir

import (
	"io/fs"
	"strconv"
	"syscall"
)

func bornAt(fs.FileInfo) int64 {
	return 0
}

func markOf(path string, _ fs.FileInfo) (string, error) {
	var disk syscall.Statfs_t
	if err := syscall.Statfs(path, &disk); err != nil {
		return "", &fs.PathError{Op: "statfs", Path: path, Err: err}
	}
	id := disk.Fsid.X__val
	return strconv.FormatUint(uint64(uint32(id[0]))<<32|uint64(uint32(id[1])), 16), nil
}

func changedAt(info fs.FileInfo) int64 {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0
	}
	return stat.Ctim.Nano()
}
