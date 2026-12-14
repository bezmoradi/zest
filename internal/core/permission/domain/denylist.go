package domain

import (
	"strconv"
	"strings"
)

const MaxShellDepth = 4

var DenyNestingDetail = "more than " + strconv.Itoa(MaxShellDepth) + " nested shell strings"

type Denylist struct {
	Entries []Entry
}

func (d Denylist) Match(calls [][]string) (Entry, bool) {
	return matchCalls(d.Entries, calls)
}

func matchCalls(entries []Entry, calls [][]string) (Entry, bool) {
	for _, words := range calls {
		named := withFoldedProgram(words)
		for _, e := range entries {
			if (Entry{Words: withFoldedProgram(e.Words), Prefix: e.Prefix}).Matches(named) {
				return e, true
			}
		}
	}
	return Entry{}, false
}

func withFoldedProgram(words []string) []string {
	if len(words) == 0 {
		return words
	}
	program := FoldName(programName(words[0]))
	if trimmed, ok := strings.CutSuffix(program, ".exe"); ok && trimmed != "" {
		program = trimmed
	}
	return append([]string{program}, words[1:]...)
}
