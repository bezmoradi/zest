package ports

import "github.com/bezmoradi/zest/internal/core/agent/domain"

type EventSink interface {
	Emit(ev domain.Event) error
}
