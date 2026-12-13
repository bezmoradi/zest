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
	return identity{device: uint64(st.Dev), inode: st.Ino, links: uint64(st.Nlink), group: st.Gid}
}
