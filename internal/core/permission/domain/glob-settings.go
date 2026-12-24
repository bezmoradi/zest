package domain

import (
	"slices"
	"strings"
)

const globIgnore = "GLOBIGNORE"

type GlobSettings struct {
	Hidden    bool
	Recursive bool
	AnyCase   bool
}

var (
	hiddenSettings    = []string{"dotglob", "globdots"}
	recursiveSettings = []string{"globstar"}
	anyCaseSettings   = []string{"nocaseglob"}
	settingBuiltins   = []string{"shopt", "setopt", "set"}
)

func (g GlobSettings) With(other GlobSettings) GlobSettings {
	return GlobSettings{Hidden: g.Hidden || other.Hidden, Recursive: g.Recursive || other.Recursive, AnyCase: g.AnyCase || other.AnyCase}
}

func GlobSettingsIn(words []string) GlobSettings {
	if !slices.Contains(settingBuiltins, words[0]) {
		return GlobSettings{}
	}
	return globSettingsNamed(words[1:])
}

func GlobSettingsFrom(variable string) GlobSettings {
	if ShellSettings(variable) {
		return GlobSettings{Hidden: true, Recursive: true, AnyCase: true}
	}
	return GlobSettings{Hidden: variable == globIgnore}
}

func globSettingsNamed(words []string) GlobSettings {
	var out GlobSettings
	for _, word := range words {
		name := strings.ToLower(strings.ReplaceAll(word, "_", ""))
		unread := Unread(word)
		out = out.With(GlobSettings{
			Hidden:    unread || slices.Contains(hiddenSettings, name),
			Recursive: unread || slices.Contains(recursiveSettings, name),
			AnyCase:   unread || slices.Contains(anyCaseSettings, name),
		})
	}
	return out
}
