package gitdir

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"time"
)

const (
	ignoreFile      = ".gitignore"
	pipeSearchAfter = 2 * time.Second
)

type ignorePipeError struct{ path string }

func (e *ignorePipeError) Error() string {
	return e.path + " is a named pipe, so git waits for something to write its ignore rules into it; delete it, then try again"
}

func (r *Repo) stopAtIgnorePipe(ctx context.Context) (context.Context, func()) {
	ctx, cancel := context.WithCancelCause(ctx)
	search := time.AfterFunc(pipeSearchAfter, func() {
		path, err := r.ignorePipe(ctx)
		if err != nil {
			r.left(r.id, err)
		}
		if path != "" {
			cancel(&ignorePipeError{path: path})
		}
	})
	return ctx, func() {
		search.Stop()
		cancel(nil)
	}
}

func (r *Repo) ignorePipe(ctx context.Context) (string, error) {
	found := ""
	err := filepath.WalkDir(r.root, func(path string, d fs.DirEntry, err error) error {
		switch {
		case ctx.Err() != nil:
			return fs.SkipAll
		case errors.Is(err, fs.ErrPermission) || errors.Is(err, fs.ErrNotExist):
			return nil
		case err != nil:
			return err
		case d.IsDir() && d.Name() == gitFolder:
			return fs.SkipDir
		case d.Name() == ignoreFile && d.Type()&fs.ModeNamedPipe != 0:
			rel, err := filepath.Rel(r.root, path)
			if err != nil {
				return err
			}
			found = filepath.ToSlash(rel)
			return fs.SkipAll
		}
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("looking for a named pipe among the ignore files: %w", err)
	}
	return found, nil
}
