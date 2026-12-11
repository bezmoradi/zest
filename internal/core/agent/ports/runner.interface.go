package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

type Runner interface {
	Run(ctx context.Context, prompt string, images []conversation.Image) domain.RunEnd
	Retry(ctx context.Context) domain.RunEnd
	Compact(ctx context.Context, focus string) domain.RunEnd
	CanRetry() error
	CanCompact() error
}
