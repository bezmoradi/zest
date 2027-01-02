package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
)

type KnownRules interface {
	Update(ctx context.Context, configFile string, next func(known domain.Known) domain.Rules) error
}
