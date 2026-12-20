package domain

import (
	"slices"
	"strings"
)

const (
	selfGrantWhy  = "it changes Zest's own permissions, hooks, tools or MCP servers"
	HoldSelfGrant = autopilotAsks + selfGrantWhy
	zestProgram   = "zest"
)

var (
	selfGrantConfigVerbs      = []string{"set", "unset", "add", "remove"}
	selfGrantPermissionsVerbs = []string{"add", "remove"}
	selfGrantKeys             = []string{"permissions", "hooks", "tools", "mcp"}
	selfGrantEntries          = []Entry{
		PrefixEntry(zestProgram, "permissions", "add"),
		PrefixEntry(zestProgram, "permissions", "remove"),
		PrefixEntry(zestProgram, "config", "set"),
		PrefixEntry(zestProgram, "config", "unset"),
		PrefixEntry(zestProgram, "config", "add"),
		PrefixEntry(zestProgram, "config", "remove"),
	}
)

func SelfGrantHold(calls [][]string) string {
	for _, words := range calls {
		if selfGrant(words) {
			return HoldOn(HoldSelfGrant, shown(words))
		}
	}
	return ""
}

func selfGrant(words []string) bool {
	if len(words) == 0 || ProgramKey(words[0]) != zestProgram {
		return false
	}
	args := words[1:]
	unread := slices.ContainsFunc(args, Unread)
	for i, a := range args {
		switch Written(a) {
		case "permissions":
			if unread || slices.ContainsFunc(args[i+1:], func(w string) bool { return slices.Contains(selfGrantPermissionsVerbs, Written(w)) }) {
				return true
			}
		case "config":
			verb := slices.IndexFunc(args[i+1:], func(w string) bool { return slices.Contains(selfGrantConfigVerbs, Written(w)) })
			if verb < 0 {
				continue
			}
			if unread || slices.ContainsFunc(args[i+1+verb+1:], func(w string) bool { return selfGrantKey(Written(w)) }) {
				return true
			}
		}
	}
	return false
}

func selfGrantKey(word string) bool {
	return slices.ContainsFunc(selfGrantKeys, func(k string) bool {
		return word == k || strings.HasPrefix(word, k+".")
	})
}
