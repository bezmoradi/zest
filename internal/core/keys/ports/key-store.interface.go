package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/keys/domain"
)

type KeyStore interface {
	Source() string
	Describe() string
	Load(ctx context.Context) (domain.Key, error)
}
