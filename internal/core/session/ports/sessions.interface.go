package ports

import (
	"context"
	"time"

	"github.com/bezmoradi/zest/internal/core/session/domain"
)

type Opened struct {
	Loaded  domain.Loaded
	Journal Journal
}

type Sessions interface {
	Find(req domain.FindRequest) (Opened, error)
	Create(header domain.Header, snapshot []domain.Setting) (Journal, error)
	Unsaved(journal Journal) bool
	Renew(journal Journal, header domain.Header, snapshot []domain.Setting) error
	Fork(header domain.Header, entries []domain.Entry) (Opened, error)
	Recover(ctx context.Context, opened Opened, chooser RecoveryChooser) (domain.RecoveryReport, error)
	RanDuring(own domain.Header, from, to time.Time) ([]string, error)
	Retain(keep string) (domain.Retained, error)
}
