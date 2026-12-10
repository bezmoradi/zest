package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/execution/domain"
)

type ProcessInspector interface {
	Inspect(launch domain.Launch) (domain.ProcessState, error)
	Terminate(ctx context.Context, launch domain.Launch) error
}
