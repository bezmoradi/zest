package osroot

import (
	"io/fs"
	"syscall"
)

type identity struct {
	device uint64
	inode  uint64
	links  uint64
	group  uint32
}

func identify(fi fs.FileInfo) identity {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return identity{}
	}
	return identity{device: st.Dev, inode: st.Ino, links: linkCount(st.Nlink), group: st.Gid}
}

func linkCount[T uint32 | uint64](count T) uint64 {
	return uint64(count)
}
