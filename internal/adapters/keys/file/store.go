package file

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/bezmoradi/zest/internal/adapters/privatefile"
	"github.com/bezmoradi/zest/internal/core/keys/domain"
	"github.com/bezmoradi/zest/internal/core/keys/ports"
)

const (
	maxBytes      = 4096
	byteOrderMark = "\ufeff"
)

type Store struct {
	path string
	file *privatefile.File
}

var _ ports.KeyWriter = (*Store)(nil)

func New(dir, name string) *Store {
	path := filepath.Join(dir, name)
	limit := privatefile.Limit{Bytes: maxBytes, Words: fmt.Sprintf("%d bytes, so it can't hold just a key", maxBytes)}
	return &Store{path: path, file: privatefile.New(path, "the key file", limit)}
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

func (s *Store) Save(_ context.Context, key domain.StorableKey) error {
	value, err := key.Reveal()
	if err != nil {
		return err
	}
	return s.file.Replace([]byte(value + "\n"))
}

func (s *Store) Remove(context.Context) error {
	found, err := s.file.Remove()
	if err == nil && !found {
		return domain.Missing("there is no key file at " + s.path)
	}
	return err
}

func (s *Store) RemoveLeftovers() (int, error) {
	return s.file.RemoveLeftovers()
}
