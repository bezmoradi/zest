package ports

import "github.com/bezmoradi/zest/internal/core/permission/domain"

type AllowlistStore interface {
	Current() domain.Allowlist
	Path() string
	Add(entries []domain.Entry) (int, error)
}
