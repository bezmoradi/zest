package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/screen/domain"
)

type ResultDrawer interface {
	View(ctx context.Context, v domain.Viewed) (domain.ViewReply, error)
}

type AnswerDrawer interface {
	Look(ctx context.Context, q domain.LookQuestion) (domain.LookReply, error)
}
