package read

import (
	"io/fs"
	"syscall"
)

const hardLinkedOutside = " has more than one hard link, so it may be a file outside the project under another name"

func hardLinked(info fs.FileInfo) bool {
	if info == nil || !info.Mode().IsRegular() {
		return false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	return !ok || uint64(st.Nlink) > 1
}
