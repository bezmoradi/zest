package domain

import "time"

const (
	judgingSteps = 1_000_000
	lookingTime  = 2 * time.Second
)

type Effort struct {
	left    int
	lookEnd time.Time
	stopped <-chan struct{}
}

func NewEffort(stopped <-chan struct{}) *Effort {
	return &Effort{left: judgingSteps, stopped: stopped}
}

func (e *Effort) Spend(steps int) bool {
	if e == nil {
		return true
	}
	select {
	case <-e.stopped:
		e.left = 0
	default:
		e.left = max(0, e.left-steps)
	}
	return e.left > 0
}

func (e *Effort) Spent() bool {
	return e != nil && e.left == 0
}

func (e *Effort) MayLook() bool {
	if e == nil {
		return true
	}
	now := time.Now()
	if e.lookEnd.IsZero() {
		e.lookEnd = now.Add(lookingTime)
	}
	return now.Before(e.lookEnd)
}
