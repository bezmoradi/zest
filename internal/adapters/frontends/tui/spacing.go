package tui

import (
	"slices"
	"strings"

	"charm.land/lipgloss/v2"

	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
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
	ends := len(strings.TrimRight(text, permission.Blanks+string(permission.MarkedTab)))
	if ends == len(text) && !strings.ContainsAny(text, "\t"+string(permission.MarkedTab)) {
		return spacedLine{text: text}
	}
	line := spacedLine{pads: map[int]string{}}
	var b strings.Builder
	column := 0
	for i, r := range text {
		switch {
		case r == permission.MarkedTab || r == '\t':
			if r == permission.MarkedTab || i >= ends {
				line.marks = append(line.marks, spaceMark{b.Len(), permission.TabMark})
			}
			line.pads[b.Len()] = permission.TabMark
			pad := tabWidth - column%tabWidth
			for n := 1; n < pad; n++ {
				line.pads[b.Len()+n] = ""
			}
			b.WriteString(strings.Repeat(" ", pad))
			column += pad
			continue
		case r == ' ' && i >= ends:
			line.marks = append(line.marks, spaceMark{b.Len(), permission.SpaceMark})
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
			glyph = permission.SpaceMark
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
		if last := len(parts) - 1; last >= 0 && m.at == done {
			parts[last].text += m.glyph
		} else {
			parts = append(parts, span{row[done:m.at], style}, span{m.glyph, mark})
		}
		done = m.at + 1
	}
	return append(parts, span{row[done:], style})
}
