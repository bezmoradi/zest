package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/contain"
	"github.com/bezmoradi/zest/internal/adapters/shells/container"
	"github.com/bezmoradi/zest/internal/adapters/snapshots/gitdir"
	"github.com/bezmoradi/zest/internal/adapters/tools/read"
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

func newSnapshots(cfg configs.Config, config func() configs.Config, left func(sessionID string, err error)) sessionports.SnapshotStore {
	own := zestFolders(cfg.Paths)
	return sessionservices.GuardRoot(gitdir.NewStore(cfg.Paths.Snapshots(), childEnv(config), ownInside(own), container.QuarantinePrefix, snapshotGit, excludesOf(cfg.Paths), trackedFiles, left), sessionservices.RootGuards{
		HoldsHome: rootHoldsHome,
		InsideOwn: func(root string) bool { return rootInsideAny(root, own) },
	})
}

func ownInside(own []string) func(root string) []string {
	return func(root string) []string {
		var inside []string
		add := func(place string) bool {
			below, found := contain.Respelled(place, []string{root})
			rel, _ := contain.Rel(root, below)
			if rel = filepath.ToSlash(rel); found && rel != "." && !slices.Contains(inside, rel) {
				inside = append(inside, rel)
			}
			return found
		}
		for _, place := range own {
			if !add(place) {
				continue
			}
			if named, ok := contain.RealPathOnDisk(place); ok {
				add(named)
			}
		}
		return inside
	}
}

func excludesOf(paths configs.Paths) func(string) ([]byte, error) {
	return func(root string) ([]byte, error) { return read.GitExcludes(userExcludes(paths), root) }
}

func trackedFiles(root string) ([]string, error) {
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	top, found, err := contain.RepositoryTop(real)
	if err != nil || !found {
		return nil, err
	}
	index, err := read.GitIndex(top)
	if err != nil {
		return nil, err
	}
	names, err := gitdir.TrackedFiles(index)
	if err != nil || top == real {
		return names, err
	}
	below, err := filepath.Rel(top, real)
	if err != nil {
		return nil, err
	}
	var inside []string
	for _, name := range names {
		if rel, ok := strings.CutPrefix(name, filepath.ToSlash(below)+"/"); ok {
			inside = append(inside, rel)
		}
	}
	return inside, nil
}

type undoSetting struct {
	sessionports.SnapshotStore
	config func() configs.Config
}

func (s undoSetting) For(sessionID, root string) sessionports.Snapshots {
	if !s.config().Undo {
		return nil
	}
	return s.SnapshotStore.For(sessionID, root)
}

func always(cfg configs.Config) func() configs.Config {
	return func() configs.Config { return cfg }
}

func sessionSnapshots(cfg configs.Config, config func() configs.Config, left func(sessionID string, err error)) sessionports.SnapshotStore {
	return undoSetting{SnapshotStore: newSnapshots(cfg, config, left), config: config}
}

func rootInsideAny(root string, dirs []string) bool {
	roots := contain.Spellings(filepath.Clean(root))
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
