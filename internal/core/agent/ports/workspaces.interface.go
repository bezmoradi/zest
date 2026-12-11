package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
)

type Workspace struct {
	Tools        ToolRegistry
	OS           string
	ShellPath    string
	ShellVersion string
	Skills       domain.Skills
}

type Workspaces interface {
	For(ctx context.Context, root string) (Workspace, error)
}
