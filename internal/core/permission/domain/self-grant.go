package domain

import "slices"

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

func selfGrantHolds() []string {
	var out []string
	for _, a := range zestActions {
		if hold := autopilotAsks + a.why; !slices.Contains(out, hold) {
			out = append(out, hold)
		}
	}
	return append(out, autopilotAsks+zestUnreadWhy)
}

func SelfGrantHold(calls [][]string) string {
	for _, words := range calls {
		if why := selfGrantWhy(words); why != "" {
			return HoldOn(autopilotAsks+why, shown(words))
		}
	}
	return ""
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
