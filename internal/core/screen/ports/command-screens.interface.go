package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/screen/domain"
)

type CommandScreens interface {
	Open(ctx context.Context, q domain.CommandQuestion) (domain.CommandReply, error)
}
