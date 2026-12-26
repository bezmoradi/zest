package domain

import (
	"fmt"
	"slices"
	"strings"
)

const (
	maxNamedGitKeys   = 5
	maxGitKeyRunes    = 80
	gitConfigNotice   = "the repository's git config sets %s, which Zest doesn't know to be harmless, so this allowlisted git command asks first: git can run a program a setting names"
	gitConfigReadFail = "Zest couldn't read the repository's git config, so this allowlisted git command asks first: %v"
)

type gitKey struct {
	section    string
	subsection bool
	name       string
}

var harmlessGitKeys = []gitKey{
	{section: "core", name: "repositoryformatversion"},
	{section: "core", name: "bare"},
	{section: "core", name: "filemode"},
	{section: "core", name: "logallrefupdates"},
	{section: "core", name: "ignorecase"},
	{section: "core", name: "precomposeunicode"},
	{section: "core", name: "symlinks"},
	{section: "remote", subsection: true, name: "url"},
	{section: "remote", subsection: true, name: "fetch"},
	{section: "branch", subsection: true, name: "remote"},
	{section: "branch", subsection: true, name: "merge"},
	{section: "user", name: "name"},
	{section: "user", name: "email"},
	{section: "gc", name: "auto"},
}

func GitCommand(words []string) bool {
	return len(words) > 0 && ProgramKey(words[0]) == "git"
}

func HarmlessGitKey(key string) bool {
	first := strings.IndexByte(key, '.')
	last := strings.LastIndexByte(key, '.')
	if first <= 0 || last == len(key)-1 {
		return false
	}
	k := gitKey{
		section:    strings.ToLower(key[:first]),
		subsection: last > first,
		name:       strings.ToLower(key[last+1:]),
	}
	return slices.Contains(harmlessGitKeys, k)
}

func GitConfigNotice(keys []string) string {
	var unknown []string
	seen := map[string]bool{}
	for _, k := range keys {
		if HarmlessGitKey(k) || seen[k] {
			continue
		}
		seen[k] = true
		unknown = append(unknown, k)
	}
	if len(unknown) == 0 {
		return ""
	}
	named := make([]string, 0, maxNamedGitKeys)
	for _, k := range unknown[:min(len(unknown), maxNamedGitKeys)] {
		named = append(named, shortKey(k))
	}
	list := strings.Join(named, ", ")
	if more := len(unknown) - len(named); more > 0 {
		list += fmt.Sprintf(" and %d more", more)
	}
	return fmt.Sprintf(gitConfigNotice, list)
}

func GitConfigUnreadNotice(err error) string {
	return fmt.Sprintf(gitConfigReadFail, err)
}

func shortKey(key string) string {
	runes := []rune(key)
	if len(runes) <= maxGitKeyRunes {
		return key
	}
	return string(runes[:maxGitKeyRunes]) + "…"
}
