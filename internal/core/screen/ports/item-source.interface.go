package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/screen/domain"
)

type ItemSource interface {
	Ask(ctx context.Context, q domain.Question) (domain.Reply, error)
}
