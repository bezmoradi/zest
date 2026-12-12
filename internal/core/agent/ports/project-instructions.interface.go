package ports

import "context"

type ProjectInstructions interface {
	Load(ctx context.Context, root string) (string, error)
}
