package services

import (
	"context"
	"errors"

	"github.com/bezmoradi/zest/internal/core/session/domain"
	"github.com/bezmoradi/zest/internal/core/session/ports"
)

var errSnapshotsAtHome = errors.New("the session root is your home folder or holds it, so Zest takes no snapshots: they would copy files such as your SSH keys and cloud credentials into its state folder; start Zest in a project folder")

type homeGuard struct {
	ports.SnapshotStore
	holdsHome func(root string) bool
}

func GuardHome(store ports.SnapshotStore, holdsHome func(root string) bool) ports.SnapshotStore {
	return homeGuard{SnapshotStore: store, holdsHome: holdsHome}
}

func (g homeGuard) For(sessionID, root string) ports.Snapshots {
	if g.holdsHome(root) {
		return snapshotsOff{}
	}
	return g.SnapshotStore.For(sessionID, root)
}

type snapshotsOff struct{}

func (snapshotsOff) Take(context.Context) (string, error) {
	return "", errSnapshotsAtHome
}

func (snapshotsOff) Plan(context.Context, domain.Undoable) (domain.UndoPlan, error) {
	return domain.UndoPlan{}, errSnapshotsAtHome
}

func (snapshotsOff) Undo(context.Context, domain.UndoPlan, bool) (domain.UndoRecord, error) {
	return domain.UndoRecord{}, errSnapshotsAtHome
}

func (snapshotsOff) Changed(context.Context, string, string) ([]string, error) {
	return nil, errSnapshotsAtHome
}
