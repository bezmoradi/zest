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
		info, err := os.Lstat(filepath.Join(dir, ".git"))
		if err == nil {
			if dir != sessionRoot && !ownedByUser(info) {
				return sessionRoot, fmt.Errorf("the git repository at %s belongs to another user", dir)
			}
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return sessionRoot, nil
		}
		dir = parent
	}
}

func (Source) Read(_ context.Context, loc domain.Location, limit int) (domain.Content, error) {
	root, err := os.OpenRoot(loc.Base)
	if err != nil {
		return domain.Content{}, err
	}
	defer func() { _ = root.Close() }()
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
			return domain.Content{}, domain.ErrOutside
		}
		if link {
			return domain.Content{}, errors.New("it is a symbolic link to a file that doesn't exist")
		}
		return domain.Content{}, err
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		return domain.Content{}, err
	}
	if !st.Mode().IsRegular() {
		return domain.Content{}, domain.ErrNotRegular
	}
	if sys, ok := st.Sys().(*syscall.Stat_t); ok && sys.Nlink > 1 {
		return domain.Content{}, domain.ErrHardLinked
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		return domain.Content{}, err
	}
	if len(data) > limit {
		return domain.Content{Data: data[:limit], Truncated: true}, nil
	}
	return domain.Content{Data: data}, nil
}

func ownedByUser(info fs.FileInfo) bool {
	sys, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(sys.Uid) == os.Getuid()
}
