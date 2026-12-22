package ports

import "github.com/bezmoradi/zest/internal/core/agent/domain"

type ShellWatch interface {
	Ready() <-chan struct{}
	Take() []domain.ShellNews
	Watching() bool
	Pending() bool
}
