package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/contain"
	"github.com/bezmoradi/zest/internal/adapters/snapshots/gitdir"
	sessionports "github.com/bezmoradi/zest/internal/core/session/ports"
	sessionservices "github.com/bezmoradi/zest/internal/core/session/services"
)

func newSnapshots(cfg configs.Config) sessionports.SnapshotStore {
	own := zestFolders(cfg.Paths)
	return sessionservices.GuardRoot(gitdir.NewStore(cfg.Paths.Snapshots(), commandEnv(cfg), own, snapshotGit), sessionservices.RootGuards{
		HoldsHome: rootHoldsHome,
		InsideOwn: func(root string) bool { return rootInsideAny(root, own) },
	})
}

func rootInsideAny(root string, dirs []string) bool {
	roots := []string{filepath.Clean(root)}
	if real, ok := contain.RealPath(root); ok && real != roots[0] {
		roots = append(roots, real)
	}
	for _, dir := range dirs {
		if slices.ContainsFunc(roots, func(r string) bool { return contain.Within(dir, r) }) {
			return true
		}
		if info, err := os.Stat(dir); err == nil && info.IsDir() && contain.UnderByIdentity(root, info) {
			return true
		}
	}
	return false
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
