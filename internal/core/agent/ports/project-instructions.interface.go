package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
)

type ProjectInstructions interface {
	Load(ctx context.Context, root string) domain.Instructions
	Folders(ctx context.Context, root string, folders []string, used int) domain.Instructions
}
