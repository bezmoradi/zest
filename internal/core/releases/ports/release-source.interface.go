package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/releases/domain"
)

type ReleaseSource interface {
	Latest(ctx context.Context) (domain.Release, error)
}
