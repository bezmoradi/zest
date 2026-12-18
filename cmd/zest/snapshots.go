package main

import (
	"errors"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/snapshots/gitdir"
	sessionports "github.com/bezmoradi/zest/internal/core/session/ports"
)

func newSnapshots(paths configs.Paths) sessionports.SnapshotStore {
	return gitdir.NewStore(paths.Snapshots(), rootHoldsHome, snapshotGit)
}

func snapshotGit(root string) (string, error) {
	path, trap, err := trustedGit(root)
	if trap != "" {
		return "", errors.New(trap + "; Zest takes no snapshots in this session")
	}
	if err != nil {
		return "", gitdir.ErrNoGit
	}
	return path, nil
}
