package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/session/domain"
)

type Snapshots interface {
	Take(ctx context.Context) (string, error)
	Plan(ctx context.Context, target domain.Undoable) (domain.UndoPlan, error)
	Undo(ctx context.Context, plan domain.UndoPlan, overwrite bool, tell domain.UndoProgress) (domain.UndoRecord, error)
	Changed(ctx context.Context, from, to string) ([]domain.ChangedFile, error)
	ChangedSince(ctx context.Context, from string, names []string) (string, error)
	Diff(ctx context.Context, from, to, path string) (string, error)
	FileDiffs(ctx context.Context, from, to string) ([]domain.FileDiff, error)
	NotCovered(ctx context.Context, target domain.Undoable) ([]string, error)
	Repository(ctx context.Context) (string, error)
	LeftOut() []string
}
