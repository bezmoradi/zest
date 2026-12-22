package tui

import (
	"maps"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
)

const (
	glyphTab        = "→"
	shownTab        = '\x0e'
	blanks          = " \t"
	diffHeaderLines = 2
)

type spaceMark struct {
	at    int
	glyph string
}

type spacedLine struct {
	text  string
	marks []spaceMark
	pads  map[int]string
}

func spacedText(text string) spacedLine {
	ends := len(strings.TrimRight(text, blanks+string(shownTab)))
	if ends == len(text) && !strings.ContainsAny(text, "\t"+string(shownTab)) {
		return spacedLine{text: text}
	}
	line := spacedLine{pads: map[int]string{}}
	var b strings.Builder
	column := 0
	for i, r := range text {
		switch {
		case r == shownTab || r == '\t':
			if r == shownTab || i >= ends {
				line.marks = append(line.marks, spaceMark{b.Len(), glyphTab})
			}
			line.pads[b.Len()] = glyphTab
			pad := tabWidth - column%tabWidth
			for n := 1; n < pad; n++ {
				line.pads[b.Len()+n] = ""
			}
			b.WriteString(strings.Repeat(" ", pad))
			column += pad
			continue
		case r == ' ' && i >= ends:
			line.marks = append(line.marks, spaceMark{b.Len(), glyphSpace})
		}
		b.WriteRune(r)
		column += cellWidth(string(r))
	}
	line.text = b.String()
	return line
}

func (l *spacedLine) rowMarks(start int, row string, continued, broken bool) []spaceMark {
	var marks []spaceMark
	for len(l.marks) > 0 && l.marks[0].at < start+len(row) {
		marks = append(marks, spaceMark{l.marks[0].at - start, l.marks[0].glyph})
		l.marks = l.marks[1:]
	}
	lead, tail := 0, len(row)
	if continued {
		lead = len(row) - len(strings.TrimLeft(row, " "))
	}
	if broken {
		tail = max(len(strings.TrimRight(row, " ")), lead)
	}
	add := func(i int) {
		glyph, tab := l.pads[start+i]
		if !tab {
			glyph = glyphSpace
		}
		if glyph != "" {
			marks = append(marks, spaceMark{i, glyph})
		}
	}
	for i := range lead {
		add(i)
	}
	for i := tail; i < len(row); i++ {
		add(i)
	}
	return marks
}

func markedSpans(row string, marks []spaceMark, style, mark lipgloss.Style) []span {
	slices.SortStableFunc(marks, func(a, b spaceMark) int { return a.at - b.at })
	var parts []span
	done := 0
	for _, m := range marks {
		if m.at < done {
			continue
		}
		parts = append(parts, span{row[done:m.at], style}, span{m.glyph, mark})
		done = m.at + 1
	}
	return append(parts, span{row[done:], style})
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

func showTabs(line string) string {
	return strings.ReplaceAll(line, "\t", string(shownTab))
}

func showDiffSpacing(lines []string) []string {
	out := slices.Clone(lines)
	for i := diffHeaderLines; i < len(lines); {
		start := i
		var removed, added []string
		for ; i < len(lines) && strings.ContainsAny(firstByte(lines[i]), `-+\`); i++ {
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
				out[j] = showTabs(lines[j])
			}
		}
		if i == start {
			out[i] = strings.TrimRight(lines[i], blanks)
			i++
		}
	}
	return out
}

func firstByte(line string) string {
	if line == "" {
		return ""
	}
	return line[:1]
}
