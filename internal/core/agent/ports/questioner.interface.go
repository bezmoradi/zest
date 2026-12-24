package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
)

type Questioner interface {
	AskQuestion(ctx context.Context, q domain.DoorQuestion) (string, error)
}
