package read

import (
	"io/fs"
	"syscall"

	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const hardLinkedOutside = " has " + permission.HardLinkReason

func hardLinked(info fs.FileInfo) bool {
	if info == nil || !info.Mode().IsRegular() {
		return false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	return !ok || st.Nlink > 1
}
