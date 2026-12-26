package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

type Provider interface {
	Name() string
	Server() domain.Server
	Stream(ctx context.Context, req domain.Request, onText domain.OnText) (domain.Response, error)
	Compact(ctx context.Context, req domain.Request, focus string) (domain.Response, error)
	ContextWindow(model string) int64
	CompactionTrigger(model string) int64
	OutputLimit(model string, asked int) int
	WebTools() []string
	Effort() string
	AwaitsServerTool(messages []domain.Message) bool
}
