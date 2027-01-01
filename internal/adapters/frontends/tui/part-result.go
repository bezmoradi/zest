package tui

import (
	"slices"
	"strings"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

type shownOutput struct {
	onlyDrawn bool
	earlier   int
	lines     []string
	saved     string
	hidden    int
}

type ownOutput struct {
	notes  []string
	lines  []string
	most   int
	hidden int
}

func (m *model) outcomeLines(text string, how kind) []string {
	if how != asDone {
		return ownOutcomeLines(m.th, m.width, text, how)
	}
	row := m.look.pattern(screen.Result, screen.Outcome)
	return row.around(m.th.proseRows(text, m.width-row.taken(), row.words), m.th.plain)
}

func (m *model) commitOutcome(text string, how kind) {
	view := m.takeDrawing()
	m.commitWithView(view, func() []string { return append(m.outcomeLines(text, how), m.viewLines(view)...) })
}

func (m *model) commitOutput(text string, how kind, output shownOutput) {
	view := m.takeDrawing()
	if output.onlyDrawn && view == nil {
		return
	}
	m.commitWithView(view, func() []string {
		if output.onlyDrawn && !view.draws() {
			return nil
		}
		shown := output
		if view.draws() {
			shown.earlier, shown.lines = 0, nil
		}
		return slices.Concat(m.outcomeLines(text, how), m.viewLines(view), m.outputLines(shown))
	})
}

func (v *resultView) draws() bool {
	return v != nil && v.records != nil
}

func (m *model) viewLines(view *resultView) []string {
	if !view.draws() {
		return nil
	}
	shown := make([]screen.Record, 0, len(view.records))
	for _, r := range view.records {
		shown = append(shown, screen.Record{Name: m.revealLine(r.Name), Values: m.revealValues(r.Values), Text: m.revealValues(r.Text)})
	}
	t := newTable(m.th.inReport(), m.width, shown)
	t.whole = true
	var out []string
	for _, r := range shown {
		for _, line := range t.draw(r, false) {
			out = append(out, belowMark+m.th.muted.Render(glyphHook)+" "+strings.TrimPrefix(line, rowLead))
		}
	}
	return out
}

func (m *model) revealValues(given []screen.Value) []screen.Value {
	values := slices.Clone(given)
	for i := range values {
		values[i].Text = m.revealLine(values[i].Text)
	}
	return values
}

func (m *model) outputLines(output shownOutput) []string {
	var out []string
	if output.earlier > 0 {
		row := m.look.pattern(screen.Output, screen.Earlier)
		out = row.around([]string{agentdomain.CountOf(output.earlier, "earlier line", "earlier lines")}, row.words)
	}
	row := m.look.pattern(screen.Output, screen.Lines)
	for _, line := range output.lines {
		out = append(out, row.around([]string{fit(line, m.width-row.taken())}, row.words)...)
	}
	if output.saved != "" {
		label, path := m.look.pattern(screen.Output, screen.Saved), m.look.pattern(screen.Output, screen.Path)
		words := []span{{"saved in full in ", label.words}, {m.reveal(shortPath(output.saved, m.home)), path.words}}
		out = append(out, label.around(wrapSpans(words, m.width-label.taken()), m.th.plain)...)
	}
	return append(out, m.hiddenLines(output.hidden)...)
}

func (m *model) commitOwnOutput(text string, how kind, output ownOutput) {
	m.commitLines(func() []string { return m.ownOutputLines(text, how, output) })
}

func (m *model) ownOutputLines(text string, how kind, output ownOutput) []string {
	out := m.outcomeLines(text, how)
	row := m.look.pattern(screen.OwnOutput, screen.Notes)
	for _, note := range output.notes {
		out = append(out, row.around(wrapSpans(m.th.prose(note, row.words), m.width-row.taken()), m.th.plain)...)
	}
	row = m.look.pattern(screen.OwnOutput, screen.Lines)
	var rows []string
	for _, line := range output.lines {
		rows = append(rows, wrapLines(line, m.width-row.taken())...)
	}
	if output.most > 0 && len(rows) > output.most {
		rows = append(rows[:output.most], ellipsis)
	}
	out = append(out, row.around(rows, row.words)...)
	if len(rows) == 0 {
		return out
	}
	return append(out, m.hiddenLines(output.hidden)...)
}
