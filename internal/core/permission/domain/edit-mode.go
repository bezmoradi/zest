package domain

type EditMode int

const (
	EditModeAsk EditMode = iota
	EditModeAcceptFlag
	EditModeAccept
)
