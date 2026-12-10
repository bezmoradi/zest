package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/session/domain"
)

type RecoveryChooser interface {
	Choose(ctx context.Context, call domain.RunningCall) (domain.RecoveryChoice, error)
}
