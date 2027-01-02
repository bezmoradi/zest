package contain

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"syscall"
)

type Disk struct{}

func (Disk) Kind(path string) (fs.FileMode, bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, syscall.ELOOP) {
		return 0, false, fmt.Errorf("%w: %w", fs.ErrNotExist, err)
	}
	link := err == nil && info.Mode()&fs.ModeSymlink != 0
	if link {
		info, err = os.Stat(path)
	}
	if errors.Is(err, syscall.ENOTDIR) {
		err = fmt.Errorf("%w: %w", fs.ErrNotExist, err)
	}
	if err != nil {
		return 0, link, err
	}
	return info.Mode(), link, nil
}

func (Disk) Text(path string, limit int64) (_ string, err error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	content, err := io.ReadAll(io.LimitReader(f, limit))
	return string(content), err
}

func (Disk) Follow(path string) (string, error) {
	at := walkLinks(separator, strings.Split(path, separator))
	return firmlinked(at.Path), at.Unclear
}
