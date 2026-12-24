package ports

import "github.com/bezmoradi/zest/internal/core/session/domain"

type JournalStore interface {
	Reserve(id string) (Reservation, error)
	Open(id string) (domain.Loaded, Journal, error)
	Read(id string) (domain.Loaded, error)
	Peek(id string) (domain.Loaded, error)
	List() ([]domain.Summary, error)
	InUse(id string) (bool, error)
	Remove(id string) error
	RemoveIf(id string, due func(domain.Summary) bool) (bool, error)
	Orphans() ([]string, error)
	RemoveOrphan(id string) (bool, error)
}
