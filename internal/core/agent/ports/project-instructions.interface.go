package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
)

type ProjectInstructions interface {
	Load(ctx context.Context, root string, maxBytes int) domain.Instructions
	Folders(ctx context.Context, root string, folders []string, maxBytes, used int) domain.Instructions
}
