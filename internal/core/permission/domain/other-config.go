package domain

import (
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/bezmoradi/zest/internal/core/permission/domain/asks"
)

const (
	homeVariable       = "HOME"
	zestHomeVariable   = "ZEST_HOME"
	configHomeVariable = "XDG_CONFIG_HOME"

	editorCommand = "acp"
	editorSetup   = "setup"
	versionOption = "--version"
)

var (
	HoldOtherRules    = asks.ZestRules.Reason("it starts Zest with another config file")
	HoldMayOtherRules = asks.ZestRules.Reason("it may start Zest with another config file")
	HoldOtherHome     = asks.ZestRules.Reason("it may start Zest with another config folder, so without your permission rules")
)

var shellCommands = []string{"agents", "completion", "config", extensionGroup, zestHelp, "key", "mcp", "permissions", "sessions", "skills", themeGroup, "update", "version"}

var configVariables = []string{homeVariable, zestHomeVariable, configHomeVariable}

var configChanges = map[string][]string{
	"config":       configVerbs,
	themeGroup:     themeVerbs,
	"permissions":  {"add", "remove", "on", "off"},
	extensionGroup: {"add", "pin", "on", "off", "remove"},
}

type ConfigFiles struct {
	Session  string
	Commands string
}

type changedConfigs struct {
	others  []string
	session bool
	unclear bool
}

func (s Spot) OtherConfig(survey Survey) string {
	session := s.Places.Config.Session
	if session == "" {
		return ""
	}
	var found changedConfigs
	survey.Any(func(step Step) bool {
		for _, call := range step.Commands {
			s.addConfig(&found, call)
		}
		return false
	})
	return found.line(s.shownConfig(session))
}

func (s Spot) addConfig(found *changedConfigs, call Call) {
	if ProgramKey(call.Words[0]) != zestProgram {
		return
	}
	file, args, help := configNamed(call.Words[1:])
	if help {
		return
	}
	named := file != ""
	changes, certain := changesConfig(args)
	if !changes {
		return
	}
	switch {
	case !certain, !named && call.Values.Changes(configVariables...), named && (Unread(file) || !filepath.IsAbs(file) && call.AfterCd):
		found.unclear = true
		return
	case !named:
		file = s.Places.Config.Commands
	case !filepath.IsAbs(file):
		file = filepath.Join(s.Root, file)
	}
	shown := s.shownConfig(file)
	switch {
	case same(s.real(file), s.real(s.Places.Config.Session)):
		found.session = true
	case !slices.Contains(found.others, shown):
		found.others = append(found.others, shown)
	}
}

func (s Spot) otherRulesHold(call Call) Hold {
	words := call.Words[1:]
	file, _, help := configNamed(words)
	switch {
	case help || !startsSession(words):
		return Hold{}
	case file == "" && !call.Values.Changes(configVariables...):
		return Hold{}
	case file == "":
		return s.hold(HoldOtherHome, call.shown(call.Words))
	case Unread(file), !filepath.IsAbs(file) && call.AfterCd:
		return s.hold(HoldMayOtherRules, call.shown(call.Words))
	}
	path := file
	if !filepath.IsAbs(path) {
		path = filepath.Join(s.Root, path)
	}
	if slices.ContainsFunc([]string{s.Places.Config.Session, s.Places.Config.Commands}, func(own string) bool { return own != "" && same(s.real(path), s.real(own)) }) {
		return Hold{}
	}
	return s.hold(HoldOtherRules, Tilde(file, s.Places.Home))
}

func startsSession(words []string) bool {
	for i := 0; i < len(words); i++ {
		word := Written(words[i])
		option, _, attached := strings.Cut(word, "=")
		switch {
		case option == zestConfigOption:
			if !attached {
				i++
			}
		case option == versionOption:
			return false
		case strings.HasPrefix(word, "-"):
			return true
		case word == editorCommand:
			return !slices.Contains(words[i+1:], editorSetup)
		default:
			return Unread(words[i]) || !slices.Contains(shellCommands, word)
		}
	}
	return true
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

func (s Spot) real(file string) string {
	if s.onDisk == nil {
		return file
	}
	if real, ok := s.RealPath(file); ok {
		return real
	}
	return file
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
		case !strings.HasPrefix(option, "-"):
			args = append(args, word)
		}
	}
	return file, args, help
}

func helpOption(option string) bool {
	letters, short := strings.CutPrefix(option, "-")
	return slices.Contains(helpFlags, option) || short && letters != "" && strings.Trim(letters, "h") == ""
}

func switchedOn(value string) bool {
	on, err := strconv.ParseBool(value)
	return err == nil && on
}

func (s Spot) shownConfig(file string) string {
	return ShownEditPath(file, s.Root, s.Places.Home)
}
