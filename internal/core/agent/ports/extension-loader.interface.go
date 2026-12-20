package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
)

type ExtensionLoader interface {
	Load(ctx context.Context, name, module, pin string) (domain.LoadedExtension, error)
}
