package main

import (
	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/snapshots/gitdir"
	sessionports "github.com/bezmoradi/zest/internal/core/session/ports"
)

func newSnapshots(paths configs.Paths) sessionports.SnapshotStore {
	return gitdir.NewStore(paths.Snapshots(), rootHoldsHome)
}
