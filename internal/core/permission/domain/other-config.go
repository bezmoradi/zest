package domain

import (
	"cmp"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const zestHomeVariable = "ZEST_HOME"

var (
	movesConfig = []*regexp.Regexp{
		regexp.MustCompile(`(?:^|[^A-Za-z0-9_$\{]|(?:^|[^$])\{)(?:HOME|ZEST_HOME|XDG_CONFIG_HOME)(?:[^A-Za-z0-9_]|$)`),
		regexp.MustCompile("\\b(?:export|declare|typeset|local|readonly|read|unset|getopts|mapfile|readarray|let|eval|printf\\s+-v|wait\\s+-\\w*p)\\b[^;&|\\n]*?\\s[$`]"),
		regexp.MustCompile("\\b(?:declare|typeset|local)\\s+-\\w*n[^;&|\\n]*[$`]"),
		regexp.MustCompile("\\benv(?:\\s+(?:-[uCP]\\s+\\S+|-\\S*|\\w+=\\S*))*?\\s+(?:[$`]|-\\s|-[0v]*i|--ignore-e)"),
		regexp.MustCompile(`\bexec(?:\s+[^\s;&|]+)*?\s+-l?c|(?:^|[;&|\n])\s*(?:source|\.)\s`),
	}

	configChanges = map[string][]string{
		configGroup:      configVerbs,
		themeGroup:       themeVerbs,
		permissionsGroup: {"add", "remove"},
		extensionGroup:   {"add", "pin", "on", "off", "remove"},
	}
	folderChangers = []string{"cd", "pushd", "popd"}
)

type ConfigFiles struct {
	Session  string
	Commands string
}

type changedConfigs struct {
	others  []string
	session bool
	unclear bool
}

func (p Places) OtherConfig(survey Survey, a Action, root string) string {
	if p.Config.Session == "" {
		return ""
	}
	text := quotesOut.Replace(a.Command)
	moved := slices.ContainsFunc(movesConfig, func(way *regexp.Regexp) bool { return way.MatchString(text) }) || survey.Any(func(step Step) bool {
		return slices.ContainsFunc(step.Commands, func(call Call) bool { return commandWrappers[ProgramKey(call.Words[0])].account })
	})
	left := survey.changesFolder()
	var found changedConfigs
	survey.Any(func(step Step) bool {
		for _, call := range step.Commands {
			if file, changes, certain := call.changedConfig(); changes {
				unclear := !certain || file == "" && moved || Unread(file) || file != "" && !filepath.IsAbs(file) && left
				found.add(p, file, unclear, cmp.Or(a.Dir, root), root)
			}
		}
		return false
	})
	return found.line(ShownEditPath(p.Config.Session, root, p.Home))
}

func (s Survey) changesFolder() bool {
	return s.Any(func(step Step) bool {
		return slices.ContainsFunc(step.Commands, func(call Call) bool { return slices.Contains(folderChangers, ProgramKey(call.Words[0])) })
	})
}

func (c Call) changedConfig() (file string, changes, certain bool) {
	if ProgramKey(c.Words[0]) != zestProgram {
		return "", false, false
	}
	file, args, help := configNamed(c.Words[1:])
	changes, certain = changesConfig(args)
	return file, changes && !help, certain
}

func (c *changedConfigs) add(p Places, file string, unclear bool, folder, root string) {
	switch {
	case unclear:
		c.unclear = true
		return
	case file == "":
		file = p.Config.Commands
	case !filepath.IsAbs(file):
		file = filepath.Join(folder, file)
	}
	shown := ShownEditPath(file, root, p.Home)
	switch {
	case p.sameFile(file, p.Config.Session):
		c.session = true
	case !slices.Contains(c.others, shown):
		c.others = append(c.others, shown)
	}
}

func (p Places) sameFile(a, b string) bool {
	if foldedPath(a) == foldedPath(b) {
		return true
	}
	below, found := p.respelled(a, []string{filepath.Dir(b)})
	return found && foldedPath(below) == foldedPath(b)
}

func (c changedConfigs) line(session string) string {
	switch {
	case len(c.others) == 0 && !c.unclear:
		return ""
	case len(c.others) == 0:
		return "it may change another config file than the one this session uses, " + session
	}
	last := len(c.others) - 1
	files := c.others[last]
	if last > 0 {
		files = strings.Join(c.others[:last], ", ") + " and " + files
	}
	if c.unclear {
		files += ", and maybe others"
	}
	if c.session {
		return "it changes " + files + ", besides the config file this session uses, " + session
	}
	return "it changes " + files + ", not the config file this session uses, " + session
}

func changesConfig(args []string) (changes, certain bool) {
	certain = true
	for i, group := range args[:max(len(args)-1, 0)] {
		verb := args[i+1]
		changers, known := configChanges[Written(group)]
		switch {
		case known:
			return Unread(verb) || slices.Contains(changers, verb), certain && !Unread(verb)
		case Unread(group) && slices.ContainsFunc(slices.Collect(maps.Values(configChanges)), func(verbs []string) bool { return slices.Contains(verbs, verb) }):
			return true, false
		}
		certain = certain && !Unread(group)
	}
	return false, true
}
