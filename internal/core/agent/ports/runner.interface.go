package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
)

type Runner interface {
	Run(ctx context.Context, prompt domain.Prompt) domain.RunEnd
	Retry(ctx context.Context) domain.RunEnd
	Wake(ctx context.Context) domain.RunEnd
	WakeRefusal() string
	Compact(ctx context.Context, focus string) domain.RunEnd
	CanSend(prompt domain.Prompt) error
	CanRetry() error
	CanCompact() error
	Steer(prompt domain.Prompt) bool
}
