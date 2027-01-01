package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
)

type OwnCommands interface {
	RunOwnCommand(ctx context.Context, command domain.OwnCommand) (domain.Outcome, error)
}
