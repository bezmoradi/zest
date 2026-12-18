package domain

type StopKind int

const (
	StopFinished StopKind = iota + 1
	StopToolUse
	StopOutputLimit
	StopContextLimit
	StopRefused
	StopUnexpected
	StopCompacted
	StopCompactionFailed
	StopPaused
)

type StopReason struct {
	Kind   StopKind
	Raw    string
	Detail string
}
