package domain

import (
	"slices"
	"strings"
)

const (
	zestProgram      = "zest"
	zestConfigOption = "--config"
	zestHelp         = "help"
	zestUnreadWhy    = "a zest command with a word Zest can't read"
	changesRulesWhy  = "it changes Zest's own config or permissions"
)

type zestAction struct {
	group string
	verbs []string
	why   string
}

var (
	configVerbs = []string{"set", "unset", "add", "remove"}

	zestActions = []zestAction{
		{group: "permissions", why: changesRulesWhy},
		{group: "config", verbs: configVerbs, why: changesRulesWhy},
		{group: "update", why: "it replaces the zest program"},
		{group: "key", verbs: []string{"rm"}, why: "it deletes your saved API key"},
		{group: "key", verbs: []string{"login"}, why: "it signs in to an account"},
		{group: "key", verbs: []string{"logout"}, why: "it signs out of your account"},
		{group: "sessions", verbs: []string{"rm"}, why: "it deletes a saved session"},
		{group: "mcp", verbs: []string{"login"}, why: "it signs in to an MCP server"},
		{group: "mcp", verbs: []string{"logout"}, why: "it deletes the sign-in of an MCP server"},
	}
	selfGrantEntries = zestActionEntries()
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

func SelfGrantHold(calls [][]string) string {
	for _, words := range calls {
		if why := selfGrantWhy(words); why != "" {
			return HoldOn(autopilotAsks+why, shown(words))
		}
	}
	return ""
}

func (s Spot) reachedZestHold(call Call) string {
	words := slices.Clone(call.Words)
	switch {
	case ProgramKey(words[0]) == zestProgram:
	case s.leadsToZest(call):
		words[0] = zestProgram
		if hold := alwaysAskHold([][]string{words}); hold != "" {
			return hold
		}
	default:
		return ""
	}
	if call.Args.Kind != InputNone && call.Args.Text == "" {
		words = append(words, UnreadWord(foundPath))
	}
	if why := selfGrantWhy(words); why != "" {
		return HoldOn(autopilotAsks+why, call.shown(call.Words))
	}
	return ""
}

func (s Spot) leadsToZest(call Call) bool {
	program := call.Words[0]
	return s.onDisk != nil && strings.Contains(program, "/") && slices.ContainsFunc(s.placed([]string{program}, call), func(path string) bool {
		return ProgramKey(s.real(path)) == zestProgram
	})
}

func selfGrantWhy(words []string) string {
	if len(words) == 0 || ProgramKey(words[0]) != zestProgram {
		return ""
	}
	_, args, help := configNamed(words[1:])
	unread := slices.ContainsFunc(words[1:], Unread)
	if !unread && (help || len(args) == 0 || args[0] == zestHelp) {
		return ""
	}
	for _, a := range zestActions {
		if a.reached(args) {
			return a.why
		}
	}
	if unread {
		return zestUnreadWhy
	}
	return ""
}

func (a zestAction) reached(args []string) bool {
	return wordAt(args, 0) == a.group && (a.verbs == nil || slices.ContainsFunc(args[1:], func(word string) bool { return slices.Contains(a.verbs, word) }))
}
