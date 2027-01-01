package tui

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"syscall"
)

const (
	maxFolderFileBytes = 64 << 10
	onlyRegularFiles   = "; Zest reads only regular files here"
)

var folderFileTooLarge = fmt.Sprintf("it is larger than %d KiB", maxFolderFileBytes>>10)

func readFolderFile(path string) (data []byte, err error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return nil, errors.New("it is a symbolic link" + onlyRegularFiles)
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("it is not a regular file" + onlyRegularFiles)
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer func() {
		if cerr := f.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("closing it failed: %w", cerr))
		}
	}()
	opened, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return nil, errors.New("it is not a regular file" + onlyRegularFiles)
	}
	data, err = io.ReadAll(io.LimitReader(f, maxFolderFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxFolderFileBytes {
		return nil, errors.New(folderFileTooLarge)
	}
	return data, nil
}
