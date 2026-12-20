package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/session/domain"
)

type Opened struct {
	Loaded  domain.Loaded
	Journal Journal
}

type Sessions interface {
	Find(req domain.FindRequest) (Opened, error)
	Create(header domain.Header, snapshot []domain.Setting) (Journal, error)
	Fork(header domain.Header, entries []domain.Entry) (Opened, error)
	Recover(ctx context.Context, opened Opened, chooser RecoveryChooser) (domain.RecoveryReport, error)
	Retain(keep string) (domain.Retained, error)
}
