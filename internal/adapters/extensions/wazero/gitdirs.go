package wazero

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"

	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const gitFileFlags = unix.O_RDONLY | unix.O_NONBLOCK | unix.O_CLOEXEC

type openFolder struct {
	permission.GitFiles
	fd   int
	path string
}

func (w *walk) gitDirs(realRoot string, files permission.GitFiles) (dirs []string, unclear error) {
	look := func(folder string, files permission.GitFiles) {
		found, err := permission.GitFoldersAt(folder, files)
		dirs, unclear = append(dirs, found...), errors.Join(unclear, err)
	}
	top, errno := asBelow(realRoot, w.top.real)
	if errno != 0 {
		return nil, errno
	}
	for folder := top; folder != realRoot && inside(realRoot, folder); {
		folder = filepath.Dir(folder)
		look(folder, files)
	}
	for i, fd := range w.fds {
		folder := filepath.Join(append([]string{top}, w.names[:i]...)...)
		look(folder, openFolder{GitFiles: files, fd: fd, path: folder})
	}
	return dirs, unclear
}

func (o openFolder) Kind(path string) (fs.FileMode, bool, error) {
	if filepath.Dir(path) != o.path {
		return o.GitFiles.Kind(path)
	}
	var st unix.Stat_t
	err := unix.Fstatat(o.fd, filepath.Base(path), &st, unix.AT_SYMLINK_NOFOLLOW)
	link := err == nil && st.Mode&unix.S_IFMT == unix.S_IFLNK
	if link {
		err = unix.Fstatat(o.fd, filepath.Base(path), &st, 0)
	}
	if errors.Is(err, unix.ENOTDIR) {
		err = fmt.Errorf("%w: %w", fs.ErrNotExist, err)
	}
	if err != nil {
		return 0, link, err
	}
	return statOf(&st).Mode, link, nil
}

func (o openFolder) Text(path string, limit int64) (_ string, err error) {
	if filepath.Dir(path) != o.path {
		return o.GitFiles.Text(path, limit)
	}
	fd, err := unix.Openat(o.fd, filepath.Base(path), gitFileFlags, 0)
	if err != nil {
		return "", err
	}
	f := os.NewFile(uintptr(fd), path)
	defer func() { err = errors.Join(err, f.Close()) }()
	content, err := io.ReadAll(io.LimitReader(f, limit))
	return string(content), err
}
