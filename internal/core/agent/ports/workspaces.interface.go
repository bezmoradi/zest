package ports

import "context"

type Workspace struct {
	Tools        ToolRegistry
	OS           string
	ShellPath    string
	ShellVersion string
}

type Workspaces interface {
	For(ctx context.Context, root string) (Workspace, error)
}
