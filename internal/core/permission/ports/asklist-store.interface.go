package ports

import "github.com/bezmoradi/zest/internal/core/permission/domain"

type AsklistStore interface {
	Asklist() domain.Asklist
}
