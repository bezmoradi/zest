package file

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/bezmoradi/zest/internal/core/keys/domain"
	"github.com/bezmoradi/zest/internal/core/keys/ports"
)

const (
	maxBytes = 4096
	private  = 0o600
)

const byteOrderMark = "\ufeff"

type Store struct {
	path     string
	leftover string
}

var _ ports.KeyWriter = (*Store)(nil)

func New(dir, name string) *Store {
	return &Store{path: filepath.Join(dir, name), leftover: "." + name + "-*"}
}

func (s *Store) Source() string {
	return "file"
}

func (s *Store) Folder() string {
	return filepath.Dir(s.path)
}

func (s *Store) Describe() string {
	return "the key file " + s.path
}

func (s *Store) Load(context.Context) (_ domain.Key, err error) {
	f, err := os.OpenFile(s.path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return domain.Key{}, domain.Missing("there is no key file at " + s.path)
		case errors.Is(err, syscall.ELOOP):
			return domain.Key{}, domain.Refused(fmt.Sprintf("the key file %s is a symbolic link; Zest reads only a regular file", s.path))
		}
		return domain.Key{}, fmt.Errorf("reading the key file: %w", err)
	}
	defer func() {
		if cerr := f.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("closing the key file: %w", cerr))
		}
	}()
	if err := s.checkPrivate(f); err != nil {
		return domain.Key{}, err
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return domain.Key{}, fmt.Errorf("reading the key file: %w", err)
	}
	if len(data) > maxBytes {
		return domain.Key{}, domain.Refused(fmt.Sprintf("the key file %s is larger than %d bytes, so it can't hold just a key", s.path, maxBytes))
	}
	key, err := domain.NewKey(strings.TrimSpace(strings.TrimPrefix(string(data), byteOrderMark)))
	if err != nil {
		return domain.Key{}, domain.Refused(fmt.Sprintf("the key file %s: %v", s.path, err))
	}
	return key, nil
}

func (s *Store) checkPrivate(f *os.File) error {
	info, err := f.Stat()
	if err != nil {
		return fmt.Errorf("reading the key file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return domain.Refused(fmt.Sprintf("the key file %s is not a regular file", s.path))
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return domain.Refused(fmt.Sprintf("can't tell who owns the key file %s", s.path))
	}
	if uid := os.Getuid(); int64(stat.Uid) != int64(uid) {
		return domain.Refused(fmt.Sprintf("the key file %s belongs to user ID %d, not to you (user ID %d)", s.path, stat.Uid, uid))
	}
	if perm := info.Mode().Perm(); perm&0o077 != 0 {
		return domain.Refused(fmt.Sprintf("the key file %s can be read or changed by other users (mode %04o); chmod 600 makes it private", s.path, perm))
	}
	return nil
}

func (s *Store) Save(_ context.Context, key domain.Key) error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("creating the folder for the key file: %w", err)
	}
	if _, err := s.RemoveLeftovers(); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, s.leftover)
	if err != nil {
		return fmt.Errorf("writing the key file: %w", err)
	}
	werr := fillKey(tmp, key)
	if cerr := tmp.Close(); cerr != nil {
		werr = errors.Join(werr, cerr)
	}
	if werr != nil {
		return errors.Join(fmt.Errorf("writing the key file: %w", werr), removeCopy(tmp.Name()))
	}
	if err := os.Rename(tmp.Name(), s.path); err != nil {
		return errors.Join(fmt.Errorf("writing the key file: %w", err), removeCopy(tmp.Name()))
	}
	return syncDir(dir)
}

func fillKey(tmp *os.File, key domain.Key) error {
	if err := tmp.Chmod(private); err != nil {
		return err
	}
	if _, err := tmp.WriteString(key.Reveal() + "\n"); err != nil {
		return err
	}
	return tmp.Sync()
}

func removeCopy(name string) error {
	if err := os.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("removing the unfinished copy of the key %s: %w", name, err)
	}
	return nil
}

func (s *Store) Remove(context.Context) error {
	info, err := os.Lstat(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return domain.Missing("there is no key file at " + s.path)
	}
	if err != nil {
		return fmt.Errorf("removing the key file: %w", err)
	}
	if info.IsDir() {
		return fmt.Errorf("%s is a folder, not a key file", s.path)
	}
	if err := os.Remove(s.path); err != nil {
		return fmt.Errorf("removing the key file: %w", err)
	}
	return syncDir(filepath.Dir(s.path))
}

func (s *Store) RemoveLeftovers() (int, error) {
	dir := s.Folder()
	names, err := fs.Glob(os.DirFS(dir), s.leftover)
	if err != nil {
		return 0, fmt.Errorf("looking for leftover copies of the key: %w", err)
	}
	removed := 0
	for _, name := range names {
		name = filepath.Join(dir, name)
		info, err := os.Lstat(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return removed, fmt.Errorf("checking a leftover copy of the key: %w", err)
		}
		if info.IsDir() {
			continue
		}
		if err := os.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return removed, fmt.Errorf("removing a leftover copy of the key: %w", err)
		}
		removed++
	}
	if removed == 0 {
		return 0, nil
	}
	return removed, syncDir(dir)
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("syncing the key file's folder: %w", err)
	}
	serr := d.Sync()
	if serr != nil {
		serr = fmt.Errorf("syncing the key file's folder: %w", serr)
	}
	if cerr := d.Close(); cerr != nil {
		serr = errors.Join(serr, fmt.Errorf("closing the key file's folder: %w", cerr))
	}
	return serr
}
