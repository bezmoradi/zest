package agentsmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"github.com/bezmoradi/zest/internal/core/instructions/domain"
	"github.com/bezmoradi/zest/internal/core/instructions/ports"
)

type Source struct{}

var _ ports.InstructionSource = Source{}

func New() Source {
	return Source{}
}

func (Source) ProjectRoot(_ context.Context, sessionRoot string) (string, error) {
	for dir := sessionRoot; ; {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return sessionRoot, nil
		}
		dir = parent
	}
}

func (Source) Read(_ context.Context, loc domain.Location, limit int) (_ domain.Content, err error) {
	root, err := os.OpenRoot(loc.Base)
	if errors.Is(err, fs.ErrNotExist) {
		return domain.Content{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Content{}, err
	}
	defer closeChecked(root, loc.Base, &err)
	exact, err := hasExactName(root, loc.Rel)
	if err != nil {
		return domain.Content{}, err
	}
	if !exact {
		return domain.Content{}, domain.ErrNotFound
	}
	info, err := root.Lstat(loc.Rel)
	if errors.Is(err, fs.ErrNotExist) {
		return domain.Content{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Content{}, err
	}
	link := info.Mode()&fs.ModeSymlink != 0
	if !link && !info.Mode().IsRegular() {
		return domain.Content{}, domain.ErrNotRegular
	}
	f, err := root.OpenFile(loc.Rel, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOCTTY, 0)
	if err != nil {
		if link && !errors.Is(err, fs.ErrNotExist) {
			return domain.Content{}, outside(root, loc)
		}
		if link {
			return domain.Content{}, errors.New("it is a symbolic link to a file that doesn't exist")
		}
		return domain.Content{}, domain.PlainReadError(err)
	}
	defer closeChecked(f, loc.Rel, &err)
	st, err := f.Stat()
	if err != nil {
		return domain.Content{}, err
	}
	if !st.Mode().IsRegular() {
		return domain.Content{}, domain.ErrNotRegular
	}
	real, err := filepath.EvalSymlinks(loc.Path())
	if err != nil {
		return domain.Content{}, err
	}
	if now, err := os.Stat(real); err != nil || !os.SameFile(now, st) {
		return domain.Content{}, errors.New("it changed while it was read")
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		return domain.Content{}, err
	}
	if len(data) > limit {
		return domain.Content{Data: data[:limit], Truncated: true, Real: real}, nil
	}
	return domain.Content{Data: data, Real: real}, nil
}

func hasExactName(root *os.Root, rel string) (bool, error) {
	entries, err := fs.ReadDir(root.FS(), filepath.ToSlash(filepath.Dir(rel)))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	name := filepath.Base(rel)
	for _, e := range entries {
		if e.Name() == name {
			return true, nil
		}
	}
	return false, nil
}

func closeChecked(c io.Closer, what string, err *error) {
	if cerr := c.Close(); cerr != nil {
		*err = errors.Join(*err, fmt.Errorf("closing %s: %w", what, cerr))
	}
}

type outsideError struct{ text string }

func (e outsideError) Error() string { return e.text }

func (e outsideError) Unwrap() error { return domain.ErrOutside }

func outside(root *os.Root, loc domain.Location) error {
	target, err := root.Readlink(loc.Rel)
	if err == nil && filepath.IsAbs(target) {
		return outsideError{fmt.Sprintf("it is a symbolic link to the absolute path %s, and Zest follows only a relative link that stays inside %s", target, loc.Base)}
	}
	return outsideError{"it is a symbolic link that leads outside " + loc.Base}
}
