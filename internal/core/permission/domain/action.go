package domain

type ActionKind int

const (
	ActionCommand ActionKind = iota + 1
)

type Action struct {
	Kind    ActionKind
	Tool    string
	Command string
}
