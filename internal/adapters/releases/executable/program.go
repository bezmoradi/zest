package executable

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/bezmoradi/zest/internal/core/releases/domain"
	"github.com/bezmoradi/zest/internal/core/releases/ports"
)

const tempPattern = ".zest-update-*"

var ErrNotAFile = errors.New("isn't a regular file")

type Program struct {
	path string
}

var _ ports.Program = (*Program)(nil)

func New(path string) (*Program, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	if _, err := regularFile(resolved); err != nil {
		return nil, err
	}
	return &Program{path: resolved}, nil
}

func (p *Program) Path() string {
	return p.path
}

func (p *Program) Folder() string {
	return filepath.Dir(p.path)
}

func (p *Program) CheckWritable() error {
	f, err := os.CreateTemp(p.Folder(), tempPattern)
	if err != nil {
		return fmt.Errorf("%w: %w", domain.ErrNotWritable, err)
	}
	return errors.Join(f.Close(), os.Remove(f.Name()))
}

func (p *Program) Replace(program []byte) error {
	info, err := regularFile(p.path)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(p.Folder(), tempPattern)
	if err != nil {
		return fmt.Errorf("%w: %w", domain.ErrNotWritable, err)
	}
	staged := f.Name()
	if err := writeStaged(f, program, info.Mode().Perm()); err != nil {
		return errors.Join(err, os.Remove(staged))
	}
	if err := os.Rename(staged, p.path); err != nil {
		return errors.Join(err, os.Remove(staged))
	}
	return nil
}

func writeStaged(f *os.File, program []byte, mode os.FileMode) error {
	_, err := f.Write(program)
	if err == nil {
		err = f.Chmod(mode)
	}
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}

func regularFile(path string) (os.FileInfo, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s %w", path, ErrNotAFile)
	}
	return info, nil
}
