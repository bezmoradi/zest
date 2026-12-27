package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
)

type AgentFiles interface {
	Load(ctx context.Context, name string) (domain.AgentFile, error)
}
