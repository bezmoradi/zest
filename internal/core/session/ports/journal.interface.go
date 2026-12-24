package ports

import "github.com/bezmoradi/zest/internal/core/session/domain"

type Journal interface {
	Append(entry domain.Entry) (int64, error)
	AppendSync(entry domain.Entry) error
	Close() error
}
