package domain

type Survey struct {
	Classification

	Steps      []Step
	Hold       Hold
	LostWork   Hold
	AlwaysAsks string
	Original   bool
	Exhausted  bool
	Unseen     bool

	OtherConfig   string
	ReviewRefusal string
	ReviewAsks    string
}

func (s Survey) Listable() bool {
	return s.Simple && s.PathTrap == ""
}

type Step struct {
	Reached

	Inner []Survey
}

func (s Step) surveys() map[string]Survey {
	out := make(map[string]Survey, len(s.Inner))
	for i, inner := range s.Inner {
		out[s.Scripts[i].Text] = inner
	}
	return out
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
