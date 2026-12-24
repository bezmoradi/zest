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

const gitFileFlags = unix.O_RDONLY | unix.O_NOFOLLOW | unix.O_NONBLOCK | unix.O_CLOEXEC

func (w *walk) gitDirs(realRoot string) ([]string, error) {
	var dirs []string
	for folder := w.top.real; folder != realRoot && inside(realRoot, folder); {
		folder = filepath.Dir(folder)
		fd, err := unix.Open(folder, walkFlags, 0)
		if err != nil {
			return nil, fmt.Errorf("opening %s: %w", folder, err)
		}
		found, err := gitDirsAt(fd, folder)
		if errno := closeFD(fd, 0); err == nil && errno != 0 {
			err = fmt.Errorf("closing %s: %w", folder, errno)
		}
		if err != nil {
			return nil, err
		}
		dirs = append(dirs, found...)
	}
	for i, fd := range w.fds {
		folder := filepath.Join(append([]string{w.top.real}, w.names[:i]...)...)
		found, err := gitDirsAt(fd, folder)
		if err != nil {
			return nil, err
		}
		dirs = append(dirs, found...)
	}
	return dirs, nil
}

func gitDirsAt(fd int, folder string) ([]string, error) {
	var dirs []string
	target, err := gitFileTarget(fd)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", filepath.Join(folder, ".git"), err)
	}
	if target != "" {
		if !filepath.IsAbs(target) {
			target = filepath.Join(folder, target)
		}
		dirs = append(dirs, filepath.Clean(target))
		real, err := filepath.EvalSymlinks(target)
		switch {
		case err == nil:
			dirs = append(dirs, real)
		case !errors.Is(err, fs.ErrNotExist):
			return nil, fmt.Errorf("resolving the gitdir %s: %w", target, err)
		}
	}
	held, err := holdsRepository(fd)
	if err != nil {
		return nil, fmt.Errorf("looking for a repository in %s: %w", folder, err)
	}
	if held {
		dirs = append(dirs, folder)
	}
	return dirs, nil
}

func absent(err error) bool {
	return errors.Is(err, unix.ENOENT) || errors.Is(err, unix.ENOTDIR) || errors.Is(err, unix.ELOOP)
}

func gitFileTarget(dir int) (_ string, err error) {
	fd, err := unix.Openat(dir, ".git", gitFileFlags, 0)
	if absent(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	f := os.NewFile(uintptr(fd), ".git")
	defer func() { err = errors.Join(err, f.Close()) }()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > permission.GitFileLimit {
		return "", nil
	}
	content, err := io.ReadAll(io.LimitReader(f, permission.GitFileLimit))
	if err != nil {
		return "", err
	}
	target, _ := permission.GitDirLine(string(content))
	return target, nil
}

func holdsRepository(dir int) (bool, error) {
	for _, name := range []string{"HEAD", "objects", "refs"} {
		var st unix.Stat_t
		err := unix.Fstatat(dir, name, &st, 0)
		if absent(err) || (err == nil && name == "HEAD" && st.Mode&unix.S_IFMT != unix.S_IFREG) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
	}
	return true, nil
}
