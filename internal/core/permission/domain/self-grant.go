package domain

import "slices"

const (
	selfGrantWhy     = "it changes Zest's own config or permissions"
	HoldSelfGrant    = autopilotAsks + selfGrantWhy
	zestProgram      = "zest"
	zestConfigOption = "--config"
)

var (
	selfGrantConfigVerbs = []string{"set", "unset", "add", "remove"}
	selfGrantEntries     = []Entry{
		PrefixEntry(zestProgram, "permissions"),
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
	if slices.ContainsFunc(args, Unread) {
		return true
	}
	for i, a := range args {
		switch Written(a) {
		case "permissions":
			return true
		case "config":
			if slices.ContainsFunc(args[i+1:], func(w string) bool { return slices.Contains(selfGrantConfigVerbs, Written(w)) }) {
				return true
			}
		}
	}
	return false
}
