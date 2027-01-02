package services

import (
	"context"
	"errors"

	"github.com/bezmoradi/zest/internal/core/session/domain"
	"github.com/bezmoradi/zest/internal/core/session/ports"
)

var (
	errSnapshotsAtHome     = errors.New("the session root is your home folder or holds it, so Zest takes no snapshots: they would copy files such as your SSH keys and cloud credentials into its state folder; start Zest in a project folder")
	errSnapshotsInZestHome = errors.New("the session root is inside Zest's own folders, so Zest takes no snapshots: they would copy its session journals, logs and the snapshots themselves; start Zest in a project folder")
)

type RootGuards struct {
	HoldsHome func(root string) bool
	InsideOwn func(root string) bool
}

type rootGuard struct {
	ports.SnapshotStore
	guards RootGuards
}

func GuardRoot(store ports.SnapshotStore, guards RootGuards) ports.SnapshotStore {
	return rootGuard{SnapshotStore: store, guards: guards}
}

func (g rootGuard) For(sessionID, root string) ports.Snapshots {
	if g.guards.HoldsHome(root) {
		return snapshotsOff{reason: errSnapshotsAtHome}
	}
	if g.guards.InsideOwn(root) {
		return snapshotsOff{reason: errSnapshotsInZestHome}
	}
	return g.SnapshotStore.For(sessionID, root)
}

type snapshotsOff struct {
	reason error
}

func (s snapshotsOff) Take(context.Context) (string, error) {
	return "", s.reason
}

func (s snapshotsOff) Plan(context.Context, domain.Undoable) (domain.UndoPlan, error) {
	return domain.UndoPlan{}, s.reason
}

func (s snapshotsOff) Undo(context.Context, domain.UndoPlan, bool, domain.UndoProgress) (domain.UndoRecord, error) {
	return domain.UndoRecord{}, s.reason
}

func (s snapshotsOff) Changed(context.Context, string, string) ([]domain.ChangedFile, error) {
	return nil, s.reason
}

func (s snapshotsOff) ChangedSince(context.Context, string, []string) (string, error) {
	return "", s.reason
}

func (s snapshotsOff) Diff(context.Context, string, string, string) (string, error) {
	return "", s.reason
}

func (s snapshotsOff) FileDiffs(context.Context, string, string) ([]domain.FileDiff, error) {
	return nil, s.reason
}

func (s snapshotsOff) NotCovered(context.Context, domain.Undoable) ([]string, error) {
	return nil, s.reason
}

func (s snapshotsOff) Repository(context.Context) (string, error) {
	return "", s.reason
}

func (snapshotsOff) LeftOut() []string {
	return nil
}
