package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
)

type Runner interface {
	Run(ctx context.Context, prompt string) domain.RunEnd
	Retry(ctx context.Context) domain.RunEnd
	Compact(ctx context.Context) domain.RunEnd
	CanRetry() error
	CanCompact() error
}
