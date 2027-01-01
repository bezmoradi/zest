package domain

type Status struct {
	Folder          string
	Model           string
	Effort          string
	HasEffortLevels bool
	Context         Context
	Cost            Cost
	Shells          int
	DraftKept       bool
	Builder         Builder
}

type Builder struct {
	State       string
	Took        string
	Cost        string
	Corrections int
	Keys        string
	FewerKeys   string
}

type Context struct {
	Shown      bool
	Percent    int64
	NearlyFull bool
}

type Cost struct {
	Unknown bool
	Plan    string
	Session string
	Run     string
	Limit   string
}
