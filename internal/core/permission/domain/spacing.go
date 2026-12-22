package domain

import (
	"maps"
	"slices"
	"strings"
)

const (
	SpaceMark = "·"
	TabMark   = "→"

	MarkedTab = '\x0e'
	Blanks    = " \t"

	diffHeaderLines = 2
)

func MarkSpacingChanges(removed, added []string) (markedRemoved, markedAdded []string) {
	marked := onlySpacingDiffers(removed, added)
	return markLines(removed, marked), markLines(added, marked)
}

func MarkDiffSpacing(lines []string) []string {
	out := slices.Clone(lines)
	for i := diffHeaderLines; i < len(lines); {
		start := i
		var removed, added []string
		for ; i < len(lines) && isChange(lines[i]); i++ {
			switch lines[i][0] {
			case '-':
				removed = append(removed, lines[i][1:])
			case '+':
				added = append(added, lines[i][1:])
			}
		}
		marked := onlySpacingDiffers(removed, added)
		for j := start; j < i; j++ {
			if marked[lines[j][1:]] {
				out[j] = MarkTabs(lines[j])
			}
		}
		if i == start {
			out[i] = strings.TrimRight(lines[i], Blanks)
			i++
		}
	}
	return out
}

func MarkTabs(line string) string {
	return strings.ReplaceAll(line, "\t", string(MarkedTab))
}

func EscapeMarks(text string) string {
	return strings.NewReplacer(SpaceMark, `\u00b7`, TabMark, `\u2192`).Replace(text)
}

func SpacingShown(line string) string {
	kept := strings.TrimRight(line, Blanks+string(MarkedTab))
	end := strings.NewReplacer(" ", SpaceMark, "\t", TabMark, string(MarkedTab), TabMark).Replace(line[len(kept):])
	return strings.ReplaceAll(kept, string(MarkedTab), TabMark+"\t") + end
}

func onlySpacingDiffers(removed, added []string) map[string]bool {
	bare := func(line string) string { return strings.Join(strings.Fields(line), "") }
	same := map[string]map[string]bool{}
	for _, line := range removed {
		key := bare(line)
		if same[key] == nil {
			same[key] = map[string]bool{}
		}
		same[key][line] = true
	}
	paired := map[string]bool{}
	for _, line := range added {
		if key := bare(line); same[key] != nil {
			same[key][line] = true
			paired[key] = true
		}
	}
	marked := map[string]bool{}
	for key := range paired {
		if len(same[key]) > 1 {
			maps.Copy(marked, same[key])
		}
	}
	return marked
}

func markLines(lines []string, marked map[string]bool) []string {
	out := slices.Clone(lines)
	for i, line := range lines {
		if marked[line] {
			out[i] = MarkTabs(line)
		}
	}
	return out
}

func isChange(line string) bool {
	return line != "" && strings.ContainsRune(`-+\`, rune(line[0]))
}
