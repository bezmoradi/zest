package gitdir

import (
	"io/fs"
	"syscall"
)

func bornAt(fs.FileInfo) int64 {
	return 0
}

func changedAt(info fs.FileInfo) int64 {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0
	}
	return stat.Ctim.Nano()
}
