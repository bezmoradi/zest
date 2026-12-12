package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/releases/domain"
)

type AssetSource interface {
	Asset(ctx context.Context, release domain.Version, name string, limit int64) ([]byte, error)
}
