package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/execution/domain"
)

type BackgroundShells interface {
	Start(ctx context.Context, opts domain.RunOptions, launched func(domain.Launch) error) (domain.BackgroundShell, error)
	Output(id string) (domain.ShellOutput, error)
	Stop(id string) (domain.ShellOutput, error)
	Has(id string) bool
	Done(id string) (<-chan struct{}, error)
	List() []domain.BackgroundShell
}
