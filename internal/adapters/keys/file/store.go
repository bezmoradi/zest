package file

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/bezmoradi/zest/internal/adapters/privatefile"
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
	file     *privatefile.File
	leftover string
}

var _ ports.KeyWriter = (*Store)(nil)

func New(dir, name string) *Store {
	path := filepath.Join(dir, name)
	limit := privatefile.Limit{Bytes: maxBytes, Words: fmt.Sprintf("%d bytes, so it can't hold just a key", maxBytes)}
	return &Store{path: path, file: privatefile.New(path, "the key file", limit), leftover: "." + name + "-*"}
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

func (s *Store) Load(context.Context) (domain.Key, error) {
	data, found, err := s.file.Read()
	if _, refused := errors.AsType[*privatefile.RefusedError](err); refused {
		return domain.Key{}, domain.Refused(err.Error())
	}
	if err != nil {
		return domain.Key{}, err
	}
	if !found {
		return domain.Key{}, domain.Missing("there is no key file at " + s.path)
	}
	key, err := domain.NewKey(strings.TrimSpace(strings.TrimPrefix(string(data), byteOrderMark)))
	if err != nil {
		return domain.Key{}, domain.Refused(fmt.Sprintf("the key file %s: %v", s.path, err))
	}
	return key, nil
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
