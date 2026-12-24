package gitdir

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"time"

	"github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	ignoreFile      = ".gitignore"
	pipeSearchAfter = 2 * time.Second
	settingsTimeout = time.Second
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

type silentRepositoryError struct{ path string }

func (e *silentRepositoryError) Error() string {
	return "git doesn't answer in the repository " + e.path
}

func (r *Repo) stopAtSilentRepository(ctx context.Context, gitPath string) (context.Context, func()) {
	ctx, cancel := context.WithCancelCause(ctx)
	search := time.AfterFunc(pipeSearchAfter, func() {
		path, err := r.silentRepository(ctx, gitPath)
		if err != nil {
			r.left(r.id, err)
		}
		if path != "" {
			cancel(&silentRepositoryError{path: path})
		}
	})
	return ctx, func() {
		search.Stop()
		cancel(nil)
	}
}

func (r *Repo) silentRepository(ctx context.Context, gitPath string) (string, error) {
	refused := r.LeftOut()
	found := ""
	err := filepath.WalkDir(r.root, func(path string, d fs.DirEntry, err error) error {
		switch {
		case ctx.Err() != nil:
			return fs.SkipAll
		case errors.Is(err, fs.ErrPermission) || errors.Is(err, fs.ErrNotExist):
			return nil
		case err != nil:
			return err
		case !d.IsDir():
			return nil
		case d.Name() == gitFolder:
			return fs.SkipDir
		case path == r.root:
			return nil
		}
		rel, err := filepath.Rel(r.root, path)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		if slices.Contains(refused, name) {
			return fs.SkipDir
		}
		if git, err := lstatIn(path, gitFolder); err != nil || git == nil {
			return nil
		}
		if !r.answersIn(ctx, gitPath, path) {
			found = name
			return fs.SkipAll
		}
		return fs.SkipDir
	})
	if err != nil {
		return "", fmt.Errorf("looking for a repository in which git doesn't answer: %w", err)
	}
	return found, nil
}

func (r *Repo) answersIn(ctx context.Context, gitPath, folder string) bool {
	limited, cancel := withLimit(ctx, settingsTimeout)
	defer cancel()
	g := &git{path: gitPath, root: folder, environ: projectEnviron(r.env)}
	_, err := g.run(limited, nil, "config", "--includes", "--list")
	_, late := errors.AsType[*domain.TookTooLongError](err)
	return !late || ctx.Err() != nil
}
