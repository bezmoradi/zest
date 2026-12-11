package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
)

type PolicyRecorder interface {
	RecordPolicy(ctx context.Context, change domain.PolicyChange) error
}
