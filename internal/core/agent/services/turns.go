package services

import "context"

type turns struct {
	taken chan struct{}
}

func newTurns() *turns {
	return &turns{taken: make(chan struct{}, 1)}
}

func (t *turns) take(ctx context.Context) bool {
	select {
	case t.taken <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

func (t *turns) takeIfFree() bool {
	select {
	case t.taken <- struct{}{}:
		return true
	default:
		return false
	}
}

func (t *turns) give() {
	<-t.taken
}
