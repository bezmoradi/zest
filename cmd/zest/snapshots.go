package main

import (
	"errors"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/snapshots/gitdir"
	sessionports "github.com/bezmoradi/zest/internal/core/session/ports"
	sessionservices "github.com/bezmoradi/zest/internal/core/session/services"
)

func newSnapshots(cfg configs.Config) sessionports.SnapshotStore {
	return sessionservices.GuardHome(gitdir.NewStore(cfg.Paths.Snapshots(), commandEnv(cfg), snapshotGit), rootHoldsHome)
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
