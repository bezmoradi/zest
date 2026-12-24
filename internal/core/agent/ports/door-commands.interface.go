package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
)

type DoorCommands interface {
	Run(ctx context.Context, c domain.DoorCommand) (domain.DoorCommandResult, error)
}
