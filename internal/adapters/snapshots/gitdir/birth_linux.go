package gitdir

import (
	"errors"
	"io/fs"
	"runtime"
	"strconv"
	"syscall"
	"unsafe"
)

const (
	statxOnAmd64      uintptr = 332
	statxElsewhere    uintptr = 291
	statxNoFollow     uintptr = 0x100
	statxBirth                = 0x800
	statxBeforeBirth          = 76
	statxAfterBirth           = 160
	fromCurrentFolder         = -100
)

type statxResult struct {
	told        uint32
	_           [statxBeforeBirth]byte
	bornSeconds int64
	bornNanos   uint32
	_           uint32
	_           [statxAfterBirth]byte
}

func bornAt(fs.FileInfo) int64 {
	return 0
}

func bornOf(path string, _ fs.FileInfo) (int64, error) {
	name, err := syscall.BytePtrFromString(path)
	if err != nil {
		return 0, &fs.PathError{Op: "statx", Path: path, Err: err}
	}
	call := statxElsewhere
	if runtime.GOARCH == "amd64" {
		call = statxOnAmd64
	}
	from := fromCurrentFolder
	var found statxResult
	_, _, failed := syscall.Syscall6(call, uintptr(from), uintptr(unsafe.Pointer(name)), statxNoFollow, statxBirth, uintptr(unsafe.Pointer(&found)), 0)
	switch {
	case errors.Is(failed, syscall.ENOSYS) || errors.Is(failed, syscall.EPERM):
		return 0, nil
	case failed != 0:
		return 0, &fs.PathError{Op: "statx", Path: path, Err: failed}
	case found.told&statxBirth == 0:
		return 0, nil
	}
	born := syscall.Timespec{Sec: found.bornSeconds, Nsec: int64(found.bornNanos)}
	return born.Nano(), nil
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
