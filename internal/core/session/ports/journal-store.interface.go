package ports

import "github.com/bezmoradi/zest/internal/core/session/domain"

type JournalStore interface {
	Create(header domain.Header) (Journal, error)
	Open(id string) (domain.Loaded, Journal, error)
	Peek(id string) (domain.Loaded, error)
	List() ([]domain.Summary, error)
	Remove(id string) error
	RemoveIf(id string, due func(domain.Summary) bool) (bool, error)
}
