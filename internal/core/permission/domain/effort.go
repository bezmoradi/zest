package domain

const judgingSteps = 1_000_000

type Effort struct {
	left    int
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
