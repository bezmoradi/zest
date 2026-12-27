package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
)

type Reviewer interface {
	Review(ctx context.Context, req domain.ReviewRequest) domain.PanelEnd
	StopReviewRow(id int) bool
}
