package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
)

type Workspace struct {
	Tools         ToolRegistry
	OS            string
	ShellPath     string
	ShellVersion  string
	Skills        domain.Skills
	SkillCommands SkillCommands
	Hooks         []domain.Hook
	HookRunner    HookRunner
	ExploreTools  ToolRegistry
	ReviewTools   ToolRegistry
	Watch         ShellWatch
}

type Workspaces interface {
	For(ctx context.Context, root string) (Workspace, error)
}
