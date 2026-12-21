package ports

import "github.com/bezmoradi/zest/internal/core/session/domain"

type Reservation interface {
	Create(header domain.Header, copied []domain.Entry) (Journal, error)
	Release() error
}
