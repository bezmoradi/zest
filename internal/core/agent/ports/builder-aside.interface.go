package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
)

type BuilderAside interface {
	BuilderWork() domain.BuilderWork
	StopBuilder() bool
	Report(ctx context.Context) domain.RunEnd
	ReportRefusal() string
}
