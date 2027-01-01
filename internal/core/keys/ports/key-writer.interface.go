package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/keys/domain"
)

type KeyWriter interface {
	KeyStore
	Save(ctx context.Context, key domain.StorableKey) error
	Remove(ctx context.Context) error
}
