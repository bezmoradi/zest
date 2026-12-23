package domain

type Survey struct {
	Classification

	Steps      []Step
	Hold       string
	LostWork   string
	AlwaysAsks string
	Original   bool
	Exhausted  bool

	OtherConfig string
}

type Step struct {
	Reached

	Inner []Survey
}

func (s Survey) Any(is func(step Step) bool) bool {
	for _, step := range s.Steps {
		if is(step) {
			return true
		}
		for _, inner := range step.Inner {
			if inner.Any(is) {
				return true
			}
		}
	}
	return false
}
