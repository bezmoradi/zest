package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const (
	noEntry      = -1
	noPathHeader = "--- \n+++ \n"
)

type reportItem struct {
	lines []string
	enter func() tea.Cmd
}

func itemOf(lines ...string) reportItem {
	return reportItem{lines: lines}
}

func (i reportItem) blank() bool {
	return len(i.lines) == 1 && i.lines[0] == ""
}

func (m *model) commitReport(reports ...screen.Report) {
	m.commit(func() string {
		var out []string
		for _, item := range m.reportItems(reports, nil, noEntry) {
			out = append(out, item.lines...)
		}
		return strings.Join(out, "\n")
	})
}

func (m *model) showReport(reports ...screen.Report) {
	m.showStartable(nil, reports...)
}

func (m *model) showStartable(does actions, reports ...screen.Report) {
	items := m.reportItems(reports, does, noEntry)
	height := 0
	for _, item := range items[1:] {
		height += len(item.lines)
	}
	bottom, _ := m.bottomLines()
	choices := slices.ContainsFunc(items, func(i reportItem) bool { return i.enter != nil })
	if !choices && height < m.height-len(bottom) || m.detail != nil {
		m.commitReport(reports...)
		return
	}
	shownInHead, detail := 1, reports[0].Note
	if detail != "" {
		shownInHead++
	}
	m.detail = &detailView{
		detail: detail,
		count:  len(items) - shownInHead,
		draw: func(pick int) ([]detailRow, []stretch) {
			return reportRows(m.reportItems(reports, does, pick)[shownInHead:])
		},
	}
}

func (m *model) groupsOf(report string, rows map[string]screen.Record) []screen.ReportGroup {
	var groups []screen.ReportGroup
	for _, names := range m.layout.RowsOf(report) {
		var group screen.ReportGroup
		for _, name := range names {
			if row, there := rows[name]; there {
				group.Records = append(group.Records, row)
			}
		}
		groups = append(groups, group)
	}
	return groups
}

func reportRows(items []reportItem) ([]detailRow, []stretch) {
	var rows []detailRow
	var entries []stretch
	from, begun := 0, true
	for i, item := range items {
		if !begun && !item.blank() {
			from, begun = len(rows), true
		}
		for _, line := range item.lines {
			rows = append(rows, detailRow{line: i, text: line})
		}
		if item.enter != nil {
			entries = append(entries, stretch{from: from, row: len(rows) - len(item.lines), rowEnd: len(rows), to: len(rows), enter: item.enter})
			begun = false
		}
	}
	if len(entries) > 0 {
		entries[len(entries)-1].to = len(rows)
	}
	return rows, entries
}

func (m *model) reportItems(reports []screen.Report, does actions, picked int) []reportItem {
	var out []reportItem
	entry := 0
	for _, r := range reports {
		th := m.th
		if r.Safety {
			th = th.fixed()
		}
		th = th.inReport()
		var measured []screen.Record
		for _, g := range r.Groups {
			measured = append(measured, g.Records...)
		}
		t := newTable(th, m.width, measured)
		t.whole = true
		out = append(out, itemOf(""))
		head := titleLines(th, m.width, r.Title, r.Note)
		if len(head) > 0 {
			out = append(out, itemOf(head...))
		}
		first := true
		for _, g := range r.Groups {
			if len(g.Records) == 0 && !g.Changes.Shown {
				continue
			}
			if !first || len(head) > 0 && (g.Title != "" || g.Warning != "") {
				out = append(out, itemOf(""))
			}
			first = false
			if g.Title != "" {
				out = append(out, itemOf(titleLines(th, m.width, g.Title, g.Note)...))
			}
			if g.Warning != "" {
				out = append(out, reportNote(th, m.width, g.Warning, asWarning))
			}
			if g.Changes.Shown {
				out = append(out, m.diffItems(g.Changes)...)
			}
			for _, row := range g.Records {
				if does == nil || row.Action == "" {
					out = append(out, itemOf(t.draw(row, false)...))
					continue
				}
				out = append(out, reportItem{lines: t.draw(row, entry == picked), enter: does[row.Action]})
				entry++
			}
		}
		if r.Closing != "" {
			out = append(out, reportNote(th, m.width, r.Closing, asDetail))
		}
		if r.Warning != "" {
			out = append(out, reportNote(th, m.width, r.Warning, asWarning))
		}
	}
	return out
}

func (m *model) diffItems(d screen.Changes) []reportItem {
	var out []reportItem
	var lines []span
	if d.Lines != "" {
		lines = m.diffLines(noPathHeader+d.Lines, "")[strings.Count(noPathHeader, "\n"):]
	}
	for _, line := range lines {
		var rows []string
		for _, row := range m.exactLinesIn(m.width-len(rowLead), span{"", m.th.plain}, line.text, line.style) {
			rows = append(rows, spans(append([]span{row.lead}, row.parts...)...))
		}
		out = append(out, itemOf(barred(rowLead, rows)...))
	}
	if d.Note != "" {
		out = append(out, reportNote(m.th, m.width, d.Note, asWarning))
	}
	return out
}

func reportNote(th theme, width int, text string, how kind) reportItem {
	return itemOf(barred(rowLead, th.of(how).proseRows(text, width-len(rowLead), how.style(th, false)))...)
}
