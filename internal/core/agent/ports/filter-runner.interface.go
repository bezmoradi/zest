package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
)

type FilterRunner interface {
	Filter(ctx context.Context, scope domain.DoorScope, doors DoorKeeper, e domain.ActiveExtension, in domain.FilterInput) (domain.FilterReply, error)
}
