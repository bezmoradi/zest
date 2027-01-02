package files

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/bezmoradi/zest/internal/core/agent/ports"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const sniffBytes = 16

type Reader struct{}

var _ ports.ImageFiles = Reader{}

func (Reader) ReadImage(path string) ([]byte, error) {
	full, err := expand(path)
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(full, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, unopened(err)
	}
	data, readErr := read(f)
	if closeErr := f.Close(); readErr == nil && closeErr != nil {
		return nil, closeErr
	}
	return data, readErr
}

func unopened(err error) error {
	switch {
	case errors.Is(err, syscall.ENOTDIR), errors.Is(err, syscall.ENAMETOOLONG), errors.Is(err, syscall.EBADF):
		return fs.ErrNotExist
	case errors.Is(err, syscall.ELOOP), errors.Is(err, syscall.ENXIO), errors.Is(err, syscall.EOPNOTSUPP):
		return conversation.ErrNotFile
	}
	return err
}

func read(f *os.File) ([]byte, error) {
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, conversation.ErrNotFile
	}
	head := make([]byte, sniffBytes)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if conversation.SniffImage(head[:n]) == "" {
		return nil, conversation.ErrNotImage
	}
	if err := conversation.CheckImageFile(info.Size()); err != nil {
		return nil, err
	}
	rest, err := io.ReadAll(io.LimitReader(f, conversation.MaxImageFileBytes+1-int64(n)))
	if err != nil {
		return nil, err
	}
	data := append(head[:n], rest...)
	if err := conversation.CheckImageRead(data); err != nil {
		return nil, err
	}
	return data, nil
}

func expand(path string) (string, error) {
	rest, ok := strings.CutPrefix(path, "~/")
	if !ok {
		return path, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("finding the home folder for ~: %w", err)
	}
	return filepath.Join(home, rest), nil
}
