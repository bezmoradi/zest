package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
)

type CommitReader interface {
	Mark(dir string) (domain.CommitMark, error)
	Added(ctx context.Context, dir string, since domain.CommitMark) ([]string, error)
}
