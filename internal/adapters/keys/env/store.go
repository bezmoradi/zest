package env

import (
	"context"
	"fmt"
	"os"

	"github.com/bezmoradi/zest/internal/core/keys/domain"
	"github.com/bezmoradi/zest/internal/core/keys/ports"
)

type Store struct {
	varName string
}

var _ ports.KeyStore = (*Store)(nil)

func New(varName string) *Store {
	return &Store{varName: varName}
}

func (s *Store) Source() string {
	return "env"
}

func (s *Store) Load(context.Context) (domain.Key, error) {
	if s.varName == "" {
		return domain.Key{}, fmt.Errorf("no environment variable is configured for the API key: %w", domain.ErrKeyMissing)
	}
	value, ok := os.LookupEnv(s.varName)
	if !ok || value == "" {
		return domain.Key{}, fmt.Errorf("environment variable %s is not set or empty: %w", s.varName, domain.ErrKeyMissing)
	}
	key, err := domain.NewKey(value)
	if err != nil {
		return domain.Key{}, fmt.Errorf("environment variable %s: %w", s.varName, err)
	}
	return key, nil
}
