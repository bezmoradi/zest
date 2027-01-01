package domain

import (
	"path/filepath"
	"slices"
	"strings"
	"unicode"
)

const SkillPlace = "put a skill's folder, holding its SKILL.md, in "

type SkillEntry struct {
	Name        string
	Scope       string
	Folder      string
	Description string
	CommandOnly bool
	Command     bool
	Shadows     bool
	NameOwner   string
}

func (e SkillEntry) BuiltIn() bool {
	return e.Folder == ""
}

func (e SkillEntry) Whose() string {
	if e.BuiltIn() {
		return "built into Zest"
	}
	return whose(e.Scope)
}

func skillClash(name, owner string, commandOnly bool) string {
	clash := name + ": /" + name + " is " + owner + ", so this skill can't be started with it"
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
	LongestName   int
}

func (s Skills) NoneInstalled() bool {
	return !slices.ContainsFunc(s.Entries, func(e SkillEntry) bool { return !e.BuiltIn() })
}

func (s Skills) WhereToPut() string {
	return SkillPlace + eitherFolder(s.UserFolder, s.ProjectFolder)
}

func (s Skills) Notes(e SkillEntry) []string {
	var notes []string
	if e.CommandOnly {
		notes = append(notes, "command only")
	}
	if e.BuiltIn() {
		return notes
	}
	in := s.ProjectFolder
	if e.Scope == userScope {
		in = s.UserFolder
	}
	if folder, err := filepath.Rel(in, e.Folder); err == nil && folder != e.Name {
		notes = append(notes, "folder "+folder)
	}
	return notes
}

func (s Skills) ListedName(shown string) string {
	quoted := strings.ContainsFunc(shown, func(r rune) bool { return r == '"' || unicode.IsSpace(r) })
	if quoted {
		shown = strings.ReplaceAll(shown, `"`, `\"`)
	}
	if runes := []rune(shown); len(runes) > s.LongestName {
		shown = string(runes[:s.LongestName]) + "…"
	}
	if quoted {
		return `"` + shown + `"`
	}
	return shown
}

func (s Skills) Clashes() []string {
	var clashes []string
	for _, e := range s.Entries {
		if e.NameOwner != "" {
			clashes = append(clashes, skillClash(e.Name, e.NameOwner, e.CommandOnly))
		}
	}
	return clashes
}

func (s Skills) Whose(name string) string {
	for _, e := range s.Entries {
		switch {
		case e.Name != name || !e.Shadows:
		case e.BuiltIn():
			return " (built in; the project's is ignored)"
		default:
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
