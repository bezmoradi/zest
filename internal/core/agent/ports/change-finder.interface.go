package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
)

type ChangeFinder interface {
	IsFile(root, path string) bool
	IsThere(root, path string) bool
	Find(ctx context.Context, root string, target domain.ReviewTarget) (domain.ReviewChange, error)
	Nowhere(change domain.ReviewChange, sessionRoot string, findings []domain.ReviewFinding) (map[int]string, error)
	Moved(ctx context.Context, change domain.ReviewChange) (head string, changed []string, err error)
}
