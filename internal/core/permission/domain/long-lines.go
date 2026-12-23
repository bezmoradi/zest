package domain

import (
	"fmt"
	"strings"
)

const (
	longLine        = 1000
	textAround      = 200
	NotShownMark    = "…"
	headerMark      = "@@"
	contextLineMark = " "
)

func ShortenLongLines(diff []string) []string {
	out := make([]string, 0, len(diff))
	for i := 0; i < len(diff); {
		if i < diffHeaderLines || strings.HasPrefix(diff[i], headerMark) {
			out = append(out, diff[i])
			i++
			continue
		}
		if !isChange(diff[i]) {
			out = append(out, shortContext(diff[i])...)
			i++
			continue
		}
		end := i
		for end < len(diff) && isChange(diff[end]) {
			end++
		}
		out = append(out, shortChange(diff[i:end])...)
		i = end
	}
	return out
}

func shortContext(line string) []string {
	text, ok := strings.CutPrefix(line, contextLineMark)
	runes := []rune(text)
	if !ok || len(runes) <= longLine {
		return []string{line}
	}
	return []string{
		contextLineMark + string(runes[:textAround]) + NotShownMark,
		NotShownMark + " " + GroupDigits(len(runes)-textAround) + " more characters of this line aren't shown: nothing in it changes",
	}
}

func shortChange(block []string) []string {
	firstRemoved, lastRemoved := edges(block, '-')
	firstAdded, lastAdded := edges(block, '+')
	if firstRemoved < 0 || firstAdded < 0 {
		return block
	}
	lines := map[int][]rune{}
	for _, i := range []int{firstRemoved, lastRemoved, firstAdded, lastAdded} {
		lines[i] = []rune(block[i][1:])
	}
	before := sameStart(lines[firstRemoved], lines[firstAdded])
	after := min(sameEnd(lines[lastRemoved], lines[lastAdded]), sameEndRoom(lines, firstRemoved, lastRemoved, before), sameEndRoom(lines, firstAdded, lastAdded, before))
	before = omitted(before, lines[firstRemoved], lines[firstAdded])
	after = omitted(after, lines[lastRemoved], lines[lastAdded])
	if before == 0 && after == 0 {
		return block
	}
	out := make([]string, 0, len(block)+1)
	for i, line := range block {
		start, end := 0, 0
		if i == firstRemoved || i == firstAdded {
			start = before
		}
		if i == lastRemoved || i == lastAdded {
			end = after
		}
		if start+end > 0 {
			line = line[:1] + cutMark(start) + string(lines[i][start:len(lines[i])-end]) + cutMark(end)
		}
		out = append(out, line)
	}
	return append(out, notShown(before, after))
}

func edges(block []string, mark byte) (first, last int) {
	first, last = -1, -1
	for i, line := range block {
		if line[0] != mark {
			continue
		}
		if first < 0 {
			first = i
		}
		last = i
	}
	return first, last
}

func sameStart(a, b []rune) int {
	n := 0
	for n < min(len(a), len(b)) && a[n] == b[n] {
		n++
	}
	return n
}

func sameEnd(a, b []rune) int {
	n := 0
	for n < min(len(a), len(b)) && a[len(a)-1-n] == b[len(b)-1-n] {
		n++
	}
	return n
}

func sameEndRoom(lines map[int][]rune, first, last, before int) int {
	if first == last {
		return len(lines[last]) - before
	}
	return len(lines[last])
}

func omitted(same int, a, b []rune) int {
	if max(len(a), len(b)) <= longLine || same <= 2*textAround {
		return 0
	}
	return same - textAround
}

func cutMark(cut int) string {
	if cut == 0 {
		return ""
	}
	return NotShownMark
}

func notShown(before, after int) string {
	var where string
	switch {
	case after == 0:
		where = GroupDigits(before) + " characters before the change aren't shown"
	case before == 0:
		where = GroupDigits(after) + " characters after the change aren't shown"
	default:
		where = GroupDigits(before) + " characters before the change and " + GroupDigits(after) + " after it aren't shown"
	}
	return NotShownMark + " " + where + ": they stay as they are"
}

func GroupDigits[N int | uint64](n N) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
