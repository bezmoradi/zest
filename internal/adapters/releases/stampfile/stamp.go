package stampfile

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/bezmoradi/zest/internal/core/releases/ports"
)

const (
	Name       = "release-check"
	maxSize    = 64
	fileMode   = 0o600
	folderMode = 0o700
)

var ErrUnreadable = errors.New("the release-check stamp doesn't hold a time")

type Stamp struct {
	dir string
}

var _ ports.CheckStamp = (*Stamp)(nil)

func New(dir string) *Stamp {
	return &Stamp{dir: dir}
}

func (s *Stamp) path() string {
	return filepath.Join(s.dir, Name)
}

func (s *Stamp) Last() (time.Time, bool, error) {
	f, err := os.Open(s.path())
	if errors.Is(err, os.ErrNotExist) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	if err != nil {
		return time.Time{}, false, err
	}
	text := strings.TrimSuffix(string(data), "\n")
	if len(data) > maxSize || text == "" || strings.Trim(text, "0123456789") != "" {
		return time.Time{}, false, ErrUnreadable
	}
	seconds, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return time.Time{}, false, ErrUnreadable
	}
	return time.Unix(seconds, 0), true, nil
}

func (s *Stamp) Record(at time.Time) error {
	if err := os.MkdirAll(s.dir, folderMode); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.dir, "."+Name+"-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }()
	if _, err := fmt.Fprintf(tmp, "%d\n", at.Unix()); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(fileMode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, s.path())
}
