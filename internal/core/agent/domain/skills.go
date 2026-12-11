package domain

type SkillEntry struct {
	Name   string
	Scope  string
	Folder string
}

type Skills struct {
	List          string
	Entries       []SkillEntry
	Notices       []string
	UserFolder    string
	ProjectFolder string
}
