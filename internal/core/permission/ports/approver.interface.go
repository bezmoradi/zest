package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
)

type Approver interface {
	Decide(ctx context.Context, req domain.ApprovalRequest) (domain.Decision, error)
}
