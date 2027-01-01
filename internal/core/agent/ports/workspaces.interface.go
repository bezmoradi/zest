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
	OwnShell      OwnShell
	Skills        domain.Skills
	SkillCommands SkillCommands
	Agents        domain.Agents
	AgentFiles    AgentFiles
	AgentTools    ToolRegistry
	Hooks         []domain.Hook
	RootSpellings []string
	HookRunner    HookRunner
	ExploreTools  ToolRegistry
	ReviewTools   ToolRegistry
	BuilderTools  ToolRegistry
	BuilderNotes  SessionNotes
	Watch         ShellWatch
	DoorCommands  DoorCommands
	Extensions    []domain.ActiveExtension
}

type Workspaces interface {
	For(ctx context.Context, root string) (Workspace, error)
}
