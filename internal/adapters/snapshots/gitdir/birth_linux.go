package gitdir

import (
	"errors"
	"io/fs"
	"strconv"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

func bornAt(fs.FileInfo) int64 {
	return 0
}

func bornOf(path string, _ fs.FileInfo) (int64, error) {
	var found unix.Statx_t
	err := unix.Statx(unix.AT_FDCWD, path, unix.AT_SYMLINK_NOFOLLOW, unix.STATX_BTIME, &found)
	switch {
	case errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EPERM):
		return 0, nil
	case err != nil:
		return 0, &fs.PathError{Op: "statx", Path: path, Err: err}
	case found.Mask&unix.STATX_BTIME == 0:
		return 0, nil
	}
	return time.Unix(found.Btime.Sec, int64(found.Btime.Nsec)).UnixNano(), nil
}

func markOf(path string, info fs.FileInfo) (string, error) {
	var disk syscall.Statfs_t
	if err := syscall.Statfs(path, &disk); err != nil {
		return "", &fs.PathError{Op: "statfs", Path: path, Err: err}
	}
	id := disk.Fsid.X__val
	mark := strconv.FormatUint(uint64(uint32(id[0]))<<32|uint64(uint32(id[1])), 16)
	born, err := bornOf(path, info)
	if err != nil || born == 0 {
		return mark, err
	}
	return mark + "." + strconv.FormatInt(born, 10), nil
}

func changedAt(info fs.FileInfo) int64 {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0
	}
	return stat.Ctim.Nano()
}
