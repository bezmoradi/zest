package gitdir

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"time"
)

const (
	ignoreFile      = ".gitignore"
	pipeSearchAfter = 2 * time.Second
	usualAnswer     = 250 * time.Millisecond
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

func (r *Repo) stopAtSilentRepository(ctx context.Context, g *git) (context.Context, func()) {
	ctx, cancel := context.WithCancelCause(ctx)
	search := time.AfterFunc(pipeSearchAfter, func() {
		path, err := r.silentRepository(ctx, g)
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

func (r *Repo) silentRepository(ctx context.Context, g *git) (string, error) {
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
		answers, err := r.answersIn(ctx, g, path)
		if err != nil {
			return err
		}
		if !answers {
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

func (r *Repo) answersIn(ctx context.Context, g *git, folder string) (bool, error) {
	asking, cancel := context.WithCancel(ctx)
	defer cancel()
	answered := make(chan error, 1)
	go func() {
		answered <- listSettings(asking, &git{path: g.path, root: folder, environ: projectEnviron(r.env())})
	}()
	if isDoneIn(answered, usualAnswer) {
		return true, nil
	}
	if err := listSettings(ctx, g); err != nil && ctx.Err() == nil {
		return false, fmt.Errorf("finding out how fast git answers: %w", err)
	}
	return isDoneIn(answered, settingsTimeout) || ctx.Err() != nil, nil
}

func listSettings(ctx context.Context, g *git) error {
	_, err := g.run(ctx, nil, "config", "--includes", "--list")
	return err
}

func isDoneIn(done <-chan error, wait time.Duration) bool {
	select {
	case err := <-done:
		return !errors.Is(err, context.Canceled)
	case <-time.After(wait):
		return false
	}
}
