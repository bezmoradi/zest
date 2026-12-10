package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/instructions/domain"
)

type InstructionSource interface {
	ProjectRoot(ctx context.Context, sessionRoot string) (string, error)
	Read(ctx context.Context, loc domain.Location, limit int) (domain.Content, error)
}
