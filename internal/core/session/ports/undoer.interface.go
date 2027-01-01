package ports

import (
	"context"
	"time"

	"github.com/bezmoradi/zest/internal/core/session/domain"
)

type Undoer interface {
	UndoOff() error
	AutopilotWithoutUndo() string
	LastDiff(ctx context.Context) (domain.TaskDiff, error)
	PlanUndo(ctx context.Context) (domain.UndoPlan, error)
	Undo(ctx context.Context, plan domain.UndoPlan, overwrite bool, tell domain.UndoProgress) (domain.UndoRecord, error)
	Since(t time.Time) []domain.Undoable
	UndoSince(ctx context.Context, t time.Time) (domain.UndoneSince, error)
}
