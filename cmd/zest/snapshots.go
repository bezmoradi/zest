package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/contain"
	"github.com/bezmoradi/zest/internal/adapters/shells/container"
	"github.com/bezmoradi/zest/internal/adapters/snapshots/gitdir"
	"github.com/bezmoradi/zest/internal/core/contracts"
	sessionports "github.com/bezmoradi/zest/internal/core/session/ports"
	sessionservices "github.com/bezmoradi/zest/internal/core/session/services"
)

func logLeftFiles(ctx context.Context, logger contracts.Logger) func(string, error) {
	return func(sessionID string, err error) {
		logger.Warn(context.WithoutCancel(ctx), "a snapshot or an undo left something to clear up", "session", sessionID, "error", err.Error())
	}
}

func takesNone(string, error) {}

func newSnapshots(cfg configs.Config, left func(sessionID string, err error)) sessionports.SnapshotStore {
	own := zestFolders(cfg.Paths)
	return sessionservices.GuardRoot(gitdir.NewStore(cfg.Paths.Snapshots(), commandEnv(cfg), own, container.QuarantinePrefix, snapshotGit, left), sessionservices.RootGuards{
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

func snapshotGit(ctx context.Context, root string) (string, error) {
	path, trap, err := trustedGit(ctx, root)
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
