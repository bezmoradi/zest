package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
)

type HookRunner interface {
	Run(ctx context.Context, hook domain.Hook, in domain.HookInput) (domain.HookRun, error)
}
