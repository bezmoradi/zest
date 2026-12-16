package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
)

type Reviewer interface {
	Review(ctx context.Context, req domain.ReviewRequest) domain.ReviewEnd
	StopReviewRow(id int) bool
}
