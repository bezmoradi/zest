package main

import (
	"errors"
	"os/exec"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/snapshots/gitdir"
	sessionports "github.com/bezmoradi/zest/internal/core/session/ports"
	sessionservices "github.com/bezmoradi/zest/internal/core/session/services"
)

func newSnapshots(cfg configs.Config) sessionports.SnapshotStore {
	return sessionservices.GuardHome(gitdir.NewStore(cfg.Paths.Snapshots(), commandEnv(cfg), zestFolders(cfg.Paths), snapshotGit), rootHoldsHome)
}

func snapshotGit(root string) (string, error) {
	path, trap, err := trustedGit(root)
	if trap != "" {
		return "", errors.New(trap + "; Zest takes no snapshots in this session")
	}
	if errors.Is(err, exec.ErrNotFound) {
		return "", gitdir.ErrNoGit
	}
	if err != nil {
		return "", err
	}
	return path, nil
}
