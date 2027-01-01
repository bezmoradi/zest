package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/screen/domain"
)

type Suggester interface {
	Suggest(ctx context.Context, q domain.SuggestQuestion) (domain.SuggestReply, error)
}
