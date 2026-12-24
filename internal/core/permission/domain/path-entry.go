package domain

import "strings"

func ExpandPathEntry(entry string, homeOf func(user string) (string, bool)) string {
	rest, ok := strings.CutPrefix(entry, "~")
	if !ok {
		return entry
	}
	name, tail, slash := strings.Cut(rest, "/")
	home, found := homeOf(name)
	if !found {
		return entry
	}
	if !slash {
		return home
	}
	return strings.TrimSuffix(home, "/") + "/" + tail
}
