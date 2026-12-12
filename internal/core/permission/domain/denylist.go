package domain

import "strconv"

const MaxShellDepth = 4

var DenyNestingDetail = "more than " + strconv.Itoa(MaxShellDepth) + " nested shell strings"

type Denylist struct {
	Entries []Entry
}

func (d Denylist) Match(calls [][]string) (Entry, bool) {
	for _, words := range calls {
		named := withProgramName(words)
		for _, e := range d.Entries {
			if (Entry{Words: withProgramName(e.Words), Prefix: e.Prefix}).Matches(named) {
				return e, true
			}
		}
	}
	return Entry{}, false
}

func withProgramName(words []string) []string {
	if len(words) == 0 {
		return words
	}
	return append([]string{programName(words[0])}, words[1:]...)
}
