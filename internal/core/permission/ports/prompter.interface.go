package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
)

type Prompter interface {
	Ask(ctx context.Context, req domain.ApprovalRequest) (domain.Answer, error)
	Report(ctx context.Context, effect domain.Effect) error
}
