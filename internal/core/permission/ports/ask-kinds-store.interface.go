package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/permission/domain/asks"
)

type AskKindsStore interface {
	AskKinds() asks.Set
	StopAsking(ctx context.Context, kind asks.Kind) error
	Path() string
}
