package domain

import "time"

const (
	SnapshotTimeLimit        = 5 * time.Second
	snapshotSizeLimit  int64 = 200 << 20
	copiedForUndoLimit int64 = 10 << 20
)

func SnapshotFits(size int64) error {
	if size > snapshotSizeLimit {
		return &TooBigError{Limit: snapshotSizeLimit}
	}
	return nil
}

func CopiedForUndo(size int64) bool { return size <= copiedForUndoLimit }
