package domain

import (
	"strings"
	"unicode"
)

type SkillEntry struct {
	Name        string
	Scope       string
	Folder      string
	Description string
	CommandOnly bool
	Command     bool
}

type Skills struct {
	List          string
	Entries       []SkillEntry
	Notices       []string
	UserFolder    string
	ProjectFolder string
}

func (s Skills) Command(line string) (name, arguments string, ok bool) {
	rest, slash := strings.CutPrefix(strings.TrimSpace(line), "/")
	if !slash {
		return "", "", false
	}
	name = rest
	if i := strings.IndexFunc(rest, unicode.IsSpace); i >= 0 {
		name, arguments = rest[:i], strings.TrimSpace(rest[i:])
	}
	for _, e := range s.Entries {
		if e.Command && e.Name == name {
			return name, arguments, true
		}
	}
	return "", "", false
}
