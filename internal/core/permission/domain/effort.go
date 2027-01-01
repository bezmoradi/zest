package domain

import "time"

const (
	judgingSteps = 1_000_000
	lookingTime  = 2 * time.Second
	lookingSlice = 100 * time.Millisecond
)

type Effort struct {
	left    int
	stopped <-chan struct{}
	looks   *looks
}

func NewEffort(stopped <-chan struct{}) *Effort {
	return &Effort{left: judgingSteps, stopped: stopped, looks: &looks{left: lookingTime}}
}

func (e *Effort) Fresh() *Effort {
	return &Effort{left: judgingSteps, stopped: e.stopped, looks: e.looks}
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

func (e *Effort) MayLook(place string) bool {
	if e == nil {
		return true
	}
	if e.looks.over || e.looks.left <= 0 {
		e.endLooks(place)
		return false
	}
	return true
}
