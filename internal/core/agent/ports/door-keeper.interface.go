package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
)

type DoorKeeper interface {
	Exec(ctx context.Context, scope domain.DoorScope, x domain.DoorExec) (domain.DoorExecResult, error)
	File(ctx context.Context, scope domain.DoorScope, f domain.DoorFile) (domain.DoorFileAnswer, error)
	Record(ctx context.Context, scope domain.DoorScope, use domain.DoorUse) error
}
