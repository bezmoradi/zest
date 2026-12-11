package ports

import "context"

type SkillCommands interface {
	Expand(ctx context.Context, name, arguments string) (string, error)
}
