package tui

import (
	"strings"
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
	keyCap  int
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
	out := []string{""}
	for _, line := range wrapSpans([]span{{r.heading, th.strong}}, m.width-len(reportLead)) {
		out = append(out, reportLead+line)
	}
	widths := columnWidths(r.groups, r.keyCap)
	first := true
	for i, group := range r.groups {
		if len(group) == 0 {
			continue
		}
		if !first {
			out = append(out, "")
		}
		first = false
		if i < len(r.titles) && r.titles[i] != "" {
			for _, line := range wrapLines(r.titles[i], m.width-len(reportIndent)) {
				out = append(out, spans(span{reportIndent, th.plain}, span{line, th.warning}))
			}
		}
		right := rightWidth(group)
		for _, row := range group {
			out = append(out, m.rowLines(row, widths, right, r.oneLine)...)
		}
	}
	if r.closing != "" {
		for _, line := range wrapLines(r.closing, m.width-len(reportIndent)) {
			out = append(out, spans(span{reportIndent, th.plain}, span{line, th.muted}))
		}
	}
	if r.last != "" {
		for _, line := range wrapLines(r.last, m.width-len(reportIndent)) {
			out = append(out, spans(span{reportIndent, th.plain}, span{line, th.warning}))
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
	if !oneLine && m.width-columnsEnd(widths) < reportStackFloor {
		return m.stackedRowLines(lead, row)
	}
	if len(row.cols) == 1 && cellWidth(row.cols[0].text) > widths[0] {
		return m.wideRowLines(lead, row, start+widths[0]+reportGap)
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
	keys := wrapChoices(joined, width)
	if len(texts) > 1 && cellWidth(joined) > width {
		keys = nil
		for _, text := range texts {
			keys = append(keys, wrapChoices(text, width)...)
		}
	}
	for i, line := range keys {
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

func columnWidths(groups [][]reportRow, keyCap int) []int {
	var widths []int
	for _, group := range groups {
		for _, row := range group {
			for i, c := range row.cols {
				if i == len(widths) {
					widths = append(widths, 0)
				}
				if w := cellWidth(c.text); i > 0 || keyCap == 0 || w <= keyCap {
					widths[i] = max(widths[i], w)
				}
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

func (m *model) wideRowLines(lead []span, row reportRow, start int) []string {
	key := row.cols[0]
	var out []string
	indent := strings.Repeat(" ", len(reportIndent))
	for i, line := range wrapChoices(key.text, m.width-len(reportIndent)) {
		if i == 0 {
			out = append(out, spans(append(lead, span{line, key.style})...))
			continue
		}
		out = append(out, indent+key.style.Render(line))
	}
	pad := strings.Repeat(" ", start)
	for _, line := range wrapLines(spans(row.value...), max(m.width-start, reportWrapFloor)) {
		out = append(out, pad+line)
	}
	return out
}
