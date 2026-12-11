package ports

import "context"

type GitConfig interface {
	RepositoryKeys(ctx context.Context, dir string) ([]string, error)
}
