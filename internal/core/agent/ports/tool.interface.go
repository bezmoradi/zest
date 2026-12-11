package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

type Tool interface {
	Name() string
	Spec() conversation.ToolSpec
	Prepare(ctx context.Context, callID string, input []byte) (domain.PreparedCall, error)
	Execute(ctx context.Context, call domain.PreparedCall, hooks domain.ExecHooks) (domain.Outcome, error)
}
