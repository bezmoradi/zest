package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
)

type Runner interface {
	Run(ctx context.Context, prompt string) domain.RunEnd
}
