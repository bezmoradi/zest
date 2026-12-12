package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

const (
	reportLead      = "  "
	reportIndent    = "    "
	reportGap       = 2
	reportWrapFloor = 10
)

type reportRow struct {
	mark  span
	cols  []span
	value []span
	right bool
}

type report struct {
	heading string
	groups  [][]reportRow
	closing string
	oneLine bool
}

func (m *model) commitReport(reports ...report) {
	m.commit(func() string {
		var out []string
		for _, r := range reports {
			out = append(out, m.reportLines(r)...)
		}
		return strings.Join(out, "\n")
	})
}

func (m *model) reportLines(r report) []string {
	th := m.th
	out := []string{"", fit(spans(span{reportLead, th.plain}, span{r.heading, th.strong}), m.width)}
	widths := columnWidths(r.groups)
	first := true
	for _, group := range r.groups {
		if len(group) == 0 {
			continue
		}
		if !first {
			out = append(out, "")
		}
		first = false
		right := rightWidth(group)
		for _, row := range group {
			out = append(out, m.rowLines(row, widths, right, r.oneLine)...)
		}
	}
	if r.closing != "" {
		out = append(out, "")
		for _, line := range wrapLines(r.closing, m.width-len(reportIndent)) {
			out = append(out, spans(span{reportIndent, th.plain}, span{line, th.muted}))
		}
	}
	return out
}

func (m *model) rowLines(row reportRow, widths []int, right int, oneLine bool) []string {
	mark := row.mark
	if mark.text == "" {
		mark = span{reportLead, m.th.plain}
	}
	lead := []span{{reportLead, m.th.plain}, mark}
	start := len(reportIndent)
	for i, c := range row.cols {
		pad := strings.Repeat(" ", widths[i]-ansi.StringWidth(c.text)+reportGap)
		lead = append(lead, span{c.text + pad, c.style})
		start += widths[i] + reportGap
	}
	value := row.value
	if row.right {
		value = append([]span{{strings.Repeat(" ", right-spansWidth(row.value)), m.th.plain}}, value...)
	}
	if oneLine || m.width-start < reportWrapFloor {
		return []string{fit(spans(append(lead, value...)...), m.width)}
	}
	lines := wrapLines(spans(value...), m.width-start)
	out := []string{spans(lead...) + lines[0]}
	indent := strings.Repeat(" ", start)
	for _, line := range lines[1:] {
		out = append(out, indent+line)
	}
	return out
}

func columnWidths(groups [][]reportRow) []int {
	var widths []int
	for _, group := range groups {
		for _, row := range group {
			for i, c := range row.cols {
				if i == len(widths) {
					widths = append(widths, 0)
				}
				widths[i] = max(widths[i], ansi.StringWidth(c.text))
			}
		}
	}
	return widths
}

func rightWidth(group []reportRow) int {
	width := 0
	for _, row := range group {
		if row.right {
			width = max(width, spansWidth(row.value))
		}
	}
	return width
}

func spansWidth(parts []span) int {
	width := 0
	for _, p := range parts {
		width += ansi.StringWidth(p.text)
	}
	return width
}
