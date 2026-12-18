package domain

type WebKind int

const (
	WebSearch WebKind = iota + 1
	WebFetch
)

func (k WebKind) String() string {
	switch k {
	case WebSearch:
		return "search"
	case WebFetch:
		return "fetch"
	}
	return "unknown"
}

type WebCall struct {
	ID           string
	Kind         WebKind
	Target       string
	Error        string
	CostMicroUSD int64
}
