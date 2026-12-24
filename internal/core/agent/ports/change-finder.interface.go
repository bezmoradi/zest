package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
)

type ChangeFinder interface {
	Find(ctx context.Context, root string) (domain.ReviewChange, error)
	Nowhere(change domain.ReviewChange, sessionRoot string, findings []domain.MergedFinding) (map[int]string, error)
	Moved(ctx context.Context, change domain.ReviewChange) (head string, changed []string, err error)
}
