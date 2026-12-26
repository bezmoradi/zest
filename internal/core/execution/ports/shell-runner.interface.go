package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/execution/domain"
)

type ShellRunner interface {
	Run(ctx context.Context, opts domain.RunOptions, launched func(domain.Launch) error) (domain.RunResult, error)
}
