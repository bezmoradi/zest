package ports

import "github.com/bezmoradi/zest/internal/core/permission/domain"

type DenylistStore interface {
	Denylist() domain.Denylist
}
