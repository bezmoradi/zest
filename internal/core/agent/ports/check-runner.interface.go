package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
)

type CheckRunner interface {
	Check(ctx context.Context, scope domain.DoorScope, e domain.ActiveExtension, in domain.CheckInput) (domain.CheckReply, error)
}
