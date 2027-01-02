package domain

import (
	"context"
	"sync/atomic"
)

type Turns struct {
	taken   chan struct{}
	waiting atomic.Int64
}

func NewTurns() *Turns {
	return &Turns{taken: make(chan struct{}, 1)}
}

func (t *Turns) Take(ctx context.Context) (waited bool, err error) {
	select {
	case t.taken <- struct{}{}:
		return false, nil
	default:
	}
	t.waiting.Add(1)
	defer t.waiting.Add(-1)
	select {
	case t.taken <- struct{}{}:
		return true, nil
	case <-ctx.Done():
		return true, ctx.Err()
	}
}

func (t *Turns) Give() {
	<-t.taken
}

func (t *Turns) Waiting() int {
	if t == nil {
		return 0
	}
	return int(t.waiting.Load())
}
