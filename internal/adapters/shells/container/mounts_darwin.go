package container

import (
	"fmt"

	"golang.org/x/sys/unix"
)

const runtimeLeavesOutSubmounts = false

func mountPoints() ([]string, error) {
	n, err := unix.Getfsstat(nil, unix.MNT_NOWAIT)
	if err != nil {
		return nil, fmt.Errorf("read the mount table: %w", err)
	}
	stats := make([]unix.Statfs_t, n)
	n, err = unix.Getfsstat(stats, unix.MNT_NOWAIT)
	if err != nil {
		return nil, fmt.Errorf("read the mount table: %w", err)
	}
	points := make([]string, 0, n)
	for _, st := range stats[:n] {
		points = append(points, unix.ByteSliceToString(st.Mntonname[:]))
	}
	return points, nil
}
