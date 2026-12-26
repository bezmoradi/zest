package tui

import (
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
)

const (
	reportLead        = "  "
	reportIndent      = "    "
	reportGap         = 2
	reportWrapFloor   = 10
	reportStackFloor  = 20
	reportStackIndent = "      "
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
	titles  []string
	closing string
	last    string
	oneLine bool
	alignTo []reportRow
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

func (m *model) showLongReport(title string, reports func() []report) {
	items := func() [][]string {
		var items [][]string
		for _, r := range reports() {
			items = append(items, m.reportItems(r)...)
		}
		return items[1:]
	}
	bottom, _ := m.bottomLines()
	if len(slices.Concat(items()...)) < m.height-len(bottom) {
		m.commitReport(reports()...)
		return
	}
	m.detail = &detailView{
		title: sideMargin + title,
		count: len(items()),
		draw: func() []detailRow {
			var rows []detailRow
			for i, item := range items() {
				for _, line := range item {
					rows = append(rows, detailRow{line: i, text: line})
				}
			}
			return rows
		},
	}
}

func (m *model) reportLines(r report) []string {
	return slices.Concat(m.reportItems(r)...)
}

func (m *model) reportItems(r report) [][]string {
	th := m.th
	var heading []string
	for _, line := range wrapSpans([]span{{r.heading, th.strong}}, m.width-len(reportLead)) {
		heading = append(heading, reportLead+line)
	}
	out := [][]string{{""}, heading}
	widths := columnWidths(slices.Concat(r.groups, [][]reportRow{r.alignTo}))
	first := true
	for i, group := range r.groups {
		if len(group) == 0 {
			continue
		}
		if !first {
			out = append(out, []string{""})
		}
		first = false
		if i < len(r.titles) && r.titles[i] != "" {
			out = append(out, m.reportText(r.titles[i], th.warning))
		}
		right := rightWidth(group)
		for _, row := range group {
			out = append(out, m.rowLines(row, widths, right, r.oneLine))
		}
	}
	if r.closing != "" {
		out = append(out, m.reportText(r.closing, th.muted))
	}
	if r.last != "" {
		out = append(out, m.reportText(r.last, th.warning))
	}
	return out
}

func (m *model) reportText(text string, style lipgloss.Style) []string {
	var out []string
	for _, line := range wrapLines(text, m.width-len(reportIndent)) {
		out = append(out, spans(span{reportIndent, m.th.plain}, span{line, style}))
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
	if !oneLine && m.width-columnsEnd(widths) < reportStackFloor {
		return m.stackedRowLines(lead, row)
	}
	for i, c := range row.cols {
		pad := strings.Repeat(" ", widths[i]-cellWidth(c.text)+reportGap)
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

func columnsEnd(widths []int) int {
	end := len(reportIndent)
	for _, w := range widths {
		end += w + reportGap
	}
	return end
}

func (m *model) stackedRowLines(lead []span, row reportRow) []string {
	texts := make([]string, 0, len(row.cols))
	for _, c := range row.cols {
		texts = append(texts, c.text)
	}
	style := m.th.plain
	if len(row.cols) > 0 {
		style = row.cols[0].style
	}
	var out []string
	indent := strings.Repeat(" ", len(reportIndent))
	width := m.width - len(reportIndent)
	joined := strings.Join(texts, " ")
	keys := []string{joined}
	if cellWidth(joined) > width {
		keys = texts
	}
	for i, key := range keys {
		line := fit(key, width)
		if i == 0 {
			out = append(out, spans(append(lead, span{line, style})...))
			continue
		}
		out = append(out, indent+style.Render(line))
	}
	for _, line := range wrapLines(spans(row.value...), m.width-len(reportStackIndent)) {
		out = append(out, reportStackIndent+line)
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
				widths[i] = max(widths[i], cellWidth(c.text))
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
		width += cellWidth(p.text)
	}
	return width
}
