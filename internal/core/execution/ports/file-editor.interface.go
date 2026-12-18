package ports

import "github.com/bezmoradi/zest/internal/core/execution/domain"

type FileEditor interface {
	Locate(root, path string) (domain.FileLocation, error)
	Read(loc domain.FileLocation, limit int64) (domain.FileState, error)
	Write(plan domain.EditPlan, tag string) (notes []string, err error)
	RemoveLeftover(path, tag string) error
}
