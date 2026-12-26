package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
)

type AgentRunner interface {
	RunAgent(ctx context.Context, req domain.AgentRequest) domain.ReviewEnd
}
