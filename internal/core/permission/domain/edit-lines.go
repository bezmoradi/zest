package domain

import "strings"

func (c EditChange) LinesChanged() (added, removed int) {
	if c.Diff == "" {
		return changedEnds(strings.Split(c.OldText, "\n"), strings.Split(c.NewText, "\n"))
	}
	for i, line := range strings.Split(c.Diff, "\n") {
		switch {
		case i < diffHeaderLines:
		case strings.HasPrefix(line, "+"):
			added++
		case strings.HasPrefix(line, "-"):
			removed++
		}
	}
	return added, removed
}

func changedEnds(before, after []string) (added, removed int) {
	for len(before) > 0 && len(after) > 0 && before[0] == after[0] {
		before, after = before[1:], after[1:]
	}
	for len(before) > 0 && len(after) > 0 && before[len(before)-1] == after[len(after)-1] {
		before, after = before[:len(before)-1], after[:len(after)-1]
	}
	return len(after), len(before)
}
