package main

import (
	"errors"
	"os/exec"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/classifiers/shellparse"
	"github.com/bezmoradi/zest/internal/adapters/snapshots/gitdir"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	sessionports "github.com/bezmoradi/zest/internal/core/session/ports"
)

func newSnapshots(paths configs.Paths) sessionports.SnapshotStore {
	return gitdir.NewStore(paths.Snapshots(), rootHoldsHome, snapshotGit)
}

func snapshotGit(root string) (string, error) {
	if trap := shellparse.New().Classify(permission.Script{Text: "git"}, root).PathTrap; trap != "" {
		return "", errors.New(trap + ", so Zest takes no snapshots in this session")
	}
	path, err := exec.LookPath("git")
	if err != nil {
		return "", gitdir.ErrNoGit
	}
	return path, nil
}
