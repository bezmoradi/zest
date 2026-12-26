package ports

import (
	"context"
	"time"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
)

type CommandUses interface {
	Load() (domain.CommandUses, error)
	Count(ctx context.Context, name string, at time.Time) (domain.CommandUses, error)
}
