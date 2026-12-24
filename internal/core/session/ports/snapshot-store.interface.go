package ports

type SnapshotStore interface {
	For(sessionID, root string) Snapshots
	Remove(sessionID string) error
	IDs() ([]string, error)
}
