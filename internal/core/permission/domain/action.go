package domain

import "time"

type ActionKind int

const (
	ActionCommand ActionKind = iota + 1
	ActionEdit
	ActionSkill
	ActionMCP
	ActionRead
	ActionSearch
	ActionExplore
	ActionShell
	ActionNotes
)

type Location int

const (
	LocationInside Location = iota + 1
	LocationOutside
	LocationProtected
)

type EditChange struct {
	Path     string
	Target   string
	Location Location
	Create   bool
	Diff     string
	OldText  string
	NewText  string
}

type SkillRead struct {
	Name string
	File string
}

type MCPCall struct {
	Server      string
	Tool        string
	Arguments   string
	Fingerprint string
}

type FileRead struct {
	Path     string
	Shown    string
	Real     string
	Linked   bool
	Location Location
	Offset   int
	Limit    int
}

type SearchQuery struct {
	Pattern string
	Name    string
}

type ShellOp struct {
	Operation string
	ID        string
	Wait      time.Duration
}

func (s ShellOp) WaitSeconds() int {
	return int(s.Wait / time.Second)
}

const (
	ShellOutput = "output"
	ShellStop   = "stop"
)

type Action struct {
	Kind       ActionKind
	Tool       string
	Command    string
	Background bool
	Shell      ShellOp
	Edit       EditChange
	Skill      SkillRead
	MCP        MCPCall
	Read       FileRead
	Search     SearchQuery
	Question   string
	Notes      string
}
