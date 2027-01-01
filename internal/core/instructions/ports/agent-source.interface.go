package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/instructions/domain"
)

type AgentSource interface {
	SameFolder(a, b string) bool
	ScanAgents(ctx context.Context, dir, confineTo string) (domain.AgentScan, error)
	Read(ctx context.Context, folder, file string, limit int) (domain.Content, error)
}
