package ports

type SnapshotStore interface {
	For(sessionID, root string) Snapshots
}
