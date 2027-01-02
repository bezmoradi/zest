package ports

import (
	"context"
	"time"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
)

type OwnShell interface {
	RunOwn(ctx context.Context, command string, limit time.Duration) (domain.Outcome, error)
}
