package domain

import (
	"slices"
	"strings"

	"github.com/bezmoradi/zest/internal/core/permission/domain/asks"
)

const (
	zestProgram      = "zest"
	zestConfigOption = "--config"
	zestHelp         = "help"
	extensionGroup   = "extension"
	themeGroup       = "theme"
)

type zestAction struct {
	group  string
	verbs  []string
	quiet  string
	reason asks.Reason
}

var (
	zestUnread        = asks.ZestRules.Reason("a zest command with a word Zest can't read")
	changesRules      = asks.ZestRules.Reason("it changes Zest's own config or permissions")
	changesExtensions = asks.ZestRules.Reason("it changes your extensions")

	configVerbs = []string{"set", "unset", "add", "remove"}
	themeVerbs  = []string{"add", "use", "remove"}

	zestActions = []zestAction{
		{group: "permissions", quiet: "list", reason: changesRules},
		{group: "config", verbs: configVerbs, reason: changesRules},
		{group: themeGroup, verbs: themeVerbs, reason: changesRules},
		{group: "update", reason: asks.ZestRules.Reason("it replaces the zest program")},
		{group: "key", verbs: []string{"rm"}, reason: asks.ZestRules.Reason("it deletes your saved API key")},
		{group: "key", verbs: []string{"login"}, reason: asks.ZestRules.Reason("it signs in to an account")},
		{group: "key", verbs: []string{"logout"}, reason: asks.ZestRules.Reason("it signs out of your account")},
		{group: "sessions", verbs: []string{"rm"}, reason: asks.ZestRules.Reason("it deletes a saved session")},
		{group: "mcp", verbs: []string{"on", "off"}, reason: changesRules},
		{group: "mcp", verbs: []string{"login"}, reason: asks.ZestRules.Reason("it signs in to an MCP server")},
		{group: "mcp", verbs: []string{"logout"}, reason: asks.ZestRules.Reason("it deletes the sign-in of an MCP server")},
		{group: extensionGroup, quiet: "list", reason: changesExtensions},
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

func (s Spot) selfGrantHold(calls [][]string) Hold {
	for _, words := range calls {
		if why, held := selfGrant(words); held {
			return s.hold(why, shown(words))
		}
	}
	return Hold{}
}

func (s Spot) reachedZestHold(call Call) Hold {
	words := slices.Clone(call.Words)
	switch {
	case ProgramKey(words[0]) == zestProgram:
	case s.leadsToZest(call):
		words[0] = zestProgram
	default:
		return Hold{}
	}
	if call.Args.Kind != InputNone && call.Args.Text == "" {
		words = append(words, UnreadWord(foundPath))
	}
	if why, held := selfGrant(words); held {
		return s.hold(why, call.shown(call.Words))
	}
	return s.otherRulesHold(call)
}

func (s Spot) leadsToZest(call Call) bool {
	program := call.Words[0]
	return s.onDisk != nil && strings.Contains(program, "/") && slices.ContainsFunc(s.placed([]string{program}, call), func(path string) bool {
		return ProgramKey(s.real(path)) == zestProgram
	})
}

func selfGrant(words []string) (why asks.Reason, held bool) {
	if len(words) == 0 || ProgramKey(words[0]) != zestProgram {
		return asks.Reason{}, false
	}
	_, args, help := configNamed(words[1:])
	unread := slices.ContainsFunc(words[1:], Unread)
	if !unread && (help || len(args) == 0 || args[0] == zestHelp) {
		return asks.Reason{}, false
	}
	for _, a := range zestActions {
		if a.reached(args) {
			return a.reason, true
		}
	}
	if unread {
		return zestUnread, true
	}
	return asks.Reason{}, false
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
