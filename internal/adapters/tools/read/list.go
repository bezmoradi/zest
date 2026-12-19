package read

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

const maxProjectFiles = 20_000

func ProjectFiles(ctx context.Context, root string, guarded []string) ([]string, error) {
	t := &Tool{cfg: Config{Guarded: guarded}}
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, fmt.Errorf("listing the project's files: %w", err)
	}
	opened, err := os.OpenRoot(real)
	if err != nil {
		return nil, fmt.Errorf("listing the project's files: %w", err)
	}
	folders := append(t.guardedFolders(), ownProcessFolders()...)
	run := &searchRun{
		root:    opened,
		base:    real,
		start:   ".",
		inside:  true,
		listing: true,
		guarded: func(rel string) bool {
			p := filepath.Join(real, filepath.FromSlash(rel))
			return t.guardedByName(p) || ownProcess(p)
		},
		guardedFolder: func(info fs.FileInfo) bool { return sameAsAny(info, folders) },
	}
	walkErr := run.walkFrom(ctx)
	if errors.Is(walkErr, errWalkStopped) {
		walkErr = nil
	}
	if err := errors.Join(walkErr, opened.Close()); err != nil {
		return nil, fmt.Errorf("listing the project's files: %w", err)
	}
	return run.listed, nil
}
