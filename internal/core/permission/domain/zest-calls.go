package domain

import (
	"slices"
	"strconv"
	"strings"
)

const (
	zestProgram      = "zest"
	zestConfigOption = "--config"
	zestHelp         = "help"
	extensionGroup   = "extension"
	themeGroup       = "theme"
	permissionsGroup = "permissions"
	configGroup      = "config"
)

type zestAction struct {
	group string
	verbs []string
	quiet string
}

var (
	helpFlags   = []string{"--help", "-help", "-h"}
	configVerbs = []string{"set", "unset", "add", "remove"}
	themeVerbs  = []string{"add", "use", "remove"}

	zestActions = []zestAction{
		{group: permissionsGroup, quiet: "list"},
		{group: configGroup, verbs: configVerbs},
		{group: themeGroup, verbs: themeVerbs},
		{group: "update"},
		{group: "key", verbs: []string{"rm", "login", "logout"}},
		{group: "sessions", verbs: []string{"rm"}},
		{group: "mcp", verbs: []string{"on", "off", "login", "logout"}},
		{group: extensionGroup, quiet: "list"},
	}
	zestChanges = zestActionEntries()
)

func zestActionEntries() []Entry {
	var out []Entry
	for _, a := range zestActions {
		if a.verbs == nil {
			out = append(out, PrefixEntry(zestProgram, a.group))
		}
		for _, verb := range a.verbs {
			out = append(out, PrefixEntry(zestProgram, a.group, verb))
		}
	}
	return out
}

func (c Call) changesZest() bool {
	if ProgramKey(c.Words[0]) != zestProgram {
		return false
	}
	file, args, help := configNamed(c.Words[1:])
	if file != "" || c.Args.unseen() || slices.ContainsFunc(c.Words[1:], Unread) {
		return true
	}
	return !help && len(args) > 0 && args[0] != zestHelp && slices.ContainsFunc(zestActions, func(a zestAction) bool { return a.reached(args) })
}

func (a zestAction) reached(args []string) bool {
	switch {
	case wordAt(args, 0) != a.group:
		return false
	case a.verbs == nil:
		return a.quiet == "" || wordAt(args, 1) != a.quiet
	}
	return slices.ContainsFunc(args[1:], func(word string) bool { return slices.Contains(a.verbs, word) })
}

func configNamed(words []string) (file string, args []string, help bool) {
	for i := 0; i < len(words); i++ {
		word := words[i]
		if word == "--" {
			return file, append(args, words[i+1:]...), help
		}
		option, value, attached := strings.Cut(Written(word), "=")
		switch {
		case option == zestConfigOption && attached && Unread(word):
			file = UnreadWord(value)
		case option == zestConfigOption && attached:
			file = value
		case option == zestConfigOption && i+1 < len(words):
			i++
			file = words[i]
		case helpOption(option):
			help = !attached || switchedOn(value)
		case !strings.HasPrefix(option, optionMark):
			args = append(args, word)
		}
	}
	return file, args, help
}

func helpOption(option string) bool {
	letters, short := strings.CutPrefix(option, optionMark)
	return slices.Contains(helpFlags, option) || short && letters != "" && strings.Trim(letters, "h") == ""
}

func switchedOn(value string) bool {
	on, err := strconv.ParseBool(value)
	return err == nil && on
}
