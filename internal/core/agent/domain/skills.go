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
	Shadows     bool
}

func SkillClash(name string, commandOnly bool) string {
	clash := name + ": /" + name + " is Zest's own command, so this skill can't be started with it"
	if commandOnly {
		return clash + ", and as a command only, nothing can start it"
	}
	return clash + "; the model can still load it"
}

type Skills struct {
	List          string
	Entries       []SkillEntry
	Notices       []string
	UserFolder    string
	ProjectFolder string
}

func (s Skills) Whose(name string) string {
	for _, e := range s.Entries {
		if e.Name == name && e.Shadows {
			return " (yours; the project's is ignored)"
		}
	}
	return ""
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
