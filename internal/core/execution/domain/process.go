package domain

type ProcessState int

const (
	ProcessGone ProcessState = iota + 1
	ProcessSame
	ProcessUnconfirmed
)

func (s ProcessState) String() string {
	switch s {
	case ProcessGone:
		return "gone"
	case ProcessSame:
		return "same"
	case ProcessUnconfirmed:
		return "unconfirmed"
	}
	return "unknown"
}

func ValidLaunch(l Launch) bool {
	return l.PGID > 1 && !l.StartTime.IsZero()
}
