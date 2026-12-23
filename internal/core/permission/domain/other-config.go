package domain

import (
	"path/filepath"
	"slices"
	"strings"
)

const homeAssigned = "HOME="

var configChangers = []string{"set", "unset", "add", "remove", "pin", "on", "off"}

type ConfigFiles struct {
	Session  string
	Commands string
}

func (s Spot) OtherConfig(commands []Call, command string) string {
	for _, call := range commands {
		if s.Places.Config.Session == "" || !changesConfig(call.Words) {
			continue
		}
		changed := s.configChanged(call, command)
		switch {
		case changed == "":
			return "it may change another config file than the one this session uses, " + s.shownConfig(s.Places.Config.Session)
		case !same(s.real(changed), s.real(s.Places.Config.Session)):
			return "it changes " + s.shownConfig(changed) + ", not the config file this session uses, " + s.shownConfig(s.Places.Config.Session)
		}
	}
	return ""
}

func changesConfig(words []string) bool {
	return len(words) > 1 && ProgramKey(words[0]) == zestProgram && slices.ContainsFunc(words[1:], func(w string) bool { return slices.Contains(configChangers, Written(w)) })
}

func (s Spot) configChanged(call Call, command string) string {
	file, given := configNamed(call.Words[1:])
	switch {
	case !given && strings.Contains(command, homeAssigned):
		return ""
	case !given:
		return s.Places.Config.Commands
	case Unread(file), !filepath.IsAbs(file) && call.AfterCd:
		return ""
	case !filepath.IsAbs(file):
		return filepath.Join(s.Root, file)
	}
	return file
}

func (s Spot) real(file string) string {
	if s.RealPath == nil {
		return file
	}
	if real, ok := s.RealPath(file); ok {
		return real
	}
	return file
}

func configNamed(args []string) (string, bool) {
	for i, a := range args {
		if value, ok := strings.CutPrefix(a, zestConfigOption+"="); ok {
			return value, true
		}
		if a == zestConfigOption && i+1 < len(args) {
			return args[i+1], true
		}
	}
	return "", false
}

func (s Spot) shownConfig(file string) string {
	return ShownEditPath(file, s.Root, s.Places.Home)
}
