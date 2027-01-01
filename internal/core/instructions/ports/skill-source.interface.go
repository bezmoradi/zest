package ports

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/instructions/domain"
)

type SkillSource interface {
	SameFolder(a, b string) bool
	Scan(ctx context.Context, dir, confineTo string) (domain.SkillScan, error)
	Read(ctx context.Context, folder, file string, limit int) (domain.Content, error)
	Files(ctx context.Context, folder string) (domain.FileList, error)
}
