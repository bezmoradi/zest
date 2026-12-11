package files

import (
	"errors"
	"fmt"
	"io"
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

func (Reader) ReadImage(path string, limit int64) ([]byte, error) {
	full, err := expand(path)
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(full, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	data, readErr := read(f, limit)
	if closeErr := f.Close(); readErr == nil && closeErr != nil {
		return nil, closeErr
	}
	return data, readErr
}

func read(f *os.File, limit int64) ([]byte, error) {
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
	if info.Size() > limit {
		return nil, fmt.Errorf("%w (%s, more than %s)", conversation.ErrFileTooBig, conversation.FormatSize(int(info.Size())), conversation.FormatSize(int(limit)))
	}
	rest, err := io.ReadAll(io.LimitReader(f, limit+1-int64(n)))
	if err != nil {
		return nil, err
	}
	data := append(head[:n], rest...)
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%w (it grew past %s while Zest read it)", conversation.ErrFileTooBig, conversation.FormatSize(int(limit)))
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
