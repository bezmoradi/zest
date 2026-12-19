package domain

type Hint string

const (
	HintNetwork       Hint = "uses the network"
	HintDeletes       Hint = "deletes files"
	HintWritesOutside Hint = "writes outside the project"
	HintProjectCode   Hint = "runs project code"
)

type Classification struct {
	Simple         bool
	Words          []string
	Hints          []Hint
	PathTrap       string
	Calls          [][]string
	Unreadable     bool
	DeletesOutside bool
	Paths          []string
	Writes         []string
	Trees          []string
	Passed         []string
	Links          []string
	HardLinks      []string
	Shadowed       []string
	DeletesUnseen  bool
	GitNested      bool
	RealRoot       string
	UnclearWord    bool
	Unclear        string
}
