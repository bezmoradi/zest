package domain

type ActionKind int

const (
	ActionCommand ActionKind = iota + 1
	ActionEdit
	ActionSkill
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

type Action struct {
	Kind    ActionKind
	Tool    string
	Command string
	Edit    EditChange
	Skill   SkillRead
}
