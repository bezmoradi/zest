package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
)

type DoorKeeper interface {
	Exec(ctx context.Context, scope domain.DoorScope, x domain.DoorExec) (domain.DoorExecResult, error)
	Record(ctx context.Context, scope domain.DoorScope, use domain.DoorUse) error
}
