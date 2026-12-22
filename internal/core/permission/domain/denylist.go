package domain

import (
	"slices"
	"strconv"
	"strings"
)

const MaxShellDepth = 4

var DenyNestingDetail = "more than " + strconv.Itoa(MaxShellDepth) + " nested shell strings"

const DenyEffortDetail = "a command too long or too nested to check"

var ownPrograms = []string{"gcc", "gunzip", "gzip"}

var gnuTools = []string{
	"cp", "dd", "env", "find", "install", "ln", "mv", "nice", "nohup", "rm", "rmdir", "sed", "shred", "tee", "time", "timeout", "truncate", "unlink", "xargs",
}

type Denylist struct {
	Entries []Entry
}

func (d Denylist) Match(calls [][]string) (Entry, bool) {
	return matchCalls(d.Entries, calls)
}

func matchCalls(entries []Entry, calls [][]string) (Entry, bool) {
	folded := make([]Entry, len(entries))
	for i, e := range entries {
		folded[i] = Entry{Words: withFoldedProgram(e.Words), Prefix: e.Prefix}
	}
	for _, words := range calls {
		named := withFoldedProgram(words)
		if at := slices.IndexFunc(folded, func(e Entry) bool { return e.Matches(named) || e.Matches(withoutHomebrewName(named)) }); at >= 0 {
			return entries[at], true
		}
	}
	return Entry{}, false
}

func withoutHomebrewName(words []string) []string {
	if len(words) == 0 || slices.Contains(ownPrograms, words[0]) {
		return words
	}
	tool, ok := strings.CutPrefix(words[0], "g")
	if !ok || tool == "" {
		return words
	}
	return append([]string{tool}, words[1:]...)
}

func withFoldedProgram(words []string) []string {
	if len(words) == 0 {
		return words
	}
	program := ProgramKey(words[0])
	rest := words[1:]
	switch program {
	case "git":
		rest = gitSubcommand(rest)
	case zestProgram:
		rest = zestSubcommand(rest)
	}
	return append([]string{program}, rest...)
}

func ProgramKey(word string) string {
	program := FoldName(programName(word))
	if trimmed, ok := strings.CutSuffix(program, ".exe"); ok && trimmed != "" {
		program = trimmed
	}
	if tool, ok := strings.CutPrefix(program, "g"); ok && slices.Contains(gnuTools, tool) {
		return tool
	}
	return program
}

func zestSubcommand(words []string) []string {
	for len(words) > 0 && strings.HasPrefix(words[0], "-") && words[0] != "--" {
		option := words[0]
		words = words[1:]
		if option == zestConfigOption && len(words) > 0 {
			words = words[1:]
		}
	}
	return words
}

var gitOptionsWithValue = []string{"-C", "-c", "--git-dir", "--work-tree", "--namespace", "--super-prefix", "--config-env", "--list-cmds", "--attr-source"}

func gitSubcommand(words []string) []string {
	for len(words) > 0 && strings.HasPrefix(words[0], "-") && words[0] != "--" {
		option := words[0]
		words = words[1:]
		if slices.Contains(gitOptionsWithValue, option) && len(words) > 0 {
			words = words[1:]
		}
	}
	return words
}

func GitSubcommandAt(words []string) int {
	if len(words) == 0 {
		return 0
	}
	return len(words) - len(gitSubcommand(words[1:]))
}
