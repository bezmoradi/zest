package read

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

const MaxProjectFiles = 20_000

func ProjectFiles(ctx context.Context, root, userExcludes string, tracked func(root string) ([]string, error), guarded []string, found func(string)) (cut bool, err error) {
	t := &Tool{cfg: Config{Guarded: guarded}}
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return false, fmt.Errorf("listing the project's files: %w", err)
	}
	opened, err := os.OpenRoot(real)
	if err != nil {
		return false, fmt.Errorf("listing the project's files: %w", err)
	}
	names := t.guardedNames()
	folders := append(t.guardedPlaces(), ownProcessFolders()...)
	run := &searchRun{
		root:         opened,
		base:         real,
		userExcludes: userExcludes,
		tracked:      tracked,
		start:        ".",
		inside:       true,
		found:        found,
		guarded: func(rel string) bool {
			p := filepath.Join(real, filepath.FromSlash(rel))
			return heldByName(names, p) || ownProcess(p)
		},
		guardedFolder: func(info fs.FileInfo) bool { return sameAsAny(info, folders) },
	}
	walkErr := run.walkFrom(ctx)
	if errors.Is(walkErr, errWalkStopped) {
		cut, walkErr = true, nil
	}
	if err := errors.Join(walkErr, opened.Close()); err != nil {
		return false, fmt.Errorf("listing the project's files: %w", err)
	}
	return cut, nil
}
