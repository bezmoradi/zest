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

func (s *Store) Describe() string {
	return "$" + s.varName
}

func (s *Store) Load(context.Context) (domain.Key, error) {
	if s.varName == "" {
		return domain.Key{}, domain.Missing("no environment variable is configured for the API key")
	}
	value, ok := os.LookupEnv(s.varName)
	if !ok {
		return domain.Key{}, domain.Missing(fmt.Sprintf("$%s is not set", s.varName))
	}
	if value == "" {
		return domain.Key{}, domain.Missing(fmt.Sprintf("$%s is empty", s.varName))
	}
	key, err := domain.NewKey(value)
	if err != nil {
		return domain.Key{}, fmt.Errorf("environment variable %s: %w", s.varName, err)
	}
	return key, nil
}
