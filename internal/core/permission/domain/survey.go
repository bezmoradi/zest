package domain

type Hint string

const (
	HintNetwork       Hint = "uses the network"
	HintDeletes       Hint = "deletes files"
	HintWritesOutside Hint = "writes outside the project"
	HintProjectCode   Hint = "runs project code"
)

type Input struct {
	Given  bool
	Text   string
	Partly bool
}

func (i Input) unseen() bool {
	return i.Given && (i.Text == "" || i.Partly)
}

type Call struct {
	Words    []string
	Depth    int
	Stdin    Input
	Args     Input
	Replaced []string
	OneByOne bool
	Read     bool

	Functions *Functions
}

type Script struct {
	Text     string
	Depth    int
	Stdin    Input
	Args     Input
	Replaced []string
	Unread   bool

	Functions *Functions
}

type Functions struct {
	Bodies map[string][]string
	Outer  *Functions
}

func (f *Functions) Named(name string) []string {
	var out []string
	for ; f != nil; f = f.Outer {
		out = append(out, f.Bodies[name]...)
	}
	return out
}

type Classification struct {
	Simple     bool
	QuotedWord bool
	Words      []string
	Hints      []Hint
	PathTrap   string
	Unreadable bool
	TooDeep    bool
	Calls      []Call
	Redirected []string
	Startups   []string
}

type Step struct {
	Reached

	Inner []Survey
}

type Survey struct {
	Classification

	Steps       []Step
	Exhausted   bool
	NamesOwn    bool
	NamesAgents bool
	AlwaysAsks  string
	OtherConfig string
}

func (s Survey) Listable() bool {
	return s.Simple && s.PathTrap == "" && !s.NamesOwn && !s.Exhausted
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
