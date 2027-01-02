package tui

import (
	"strings"

	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

type work struct {
	what    []span
	joint   string
	elapsed string
	keys    string
}

func (l *look) said(kind screen.Kind, slot screen.Slot, text string) span {
	return span{text, l.pattern(kind, slot).words}
}

func (l *look) workSpans(w work) []span {
	texts := map[screen.Slot][]span{
		screen.What:    w.what,
		screen.Elapsed: {l.said(screen.Working, screen.Elapsed, w.elapsed)},
		screen.Keys:    {l.said(screen.Working, screen.Keys, w.keys)},
	}
	var out []span
	var last screen.Slot
	for _, slot := range l.orders[screen.Working] {
		if len(texts[slot]) == 0 {
			continue
		}
		switch {
		case last == screen.What && slot == screen.Elapsed:
			out = append(out, l.said(screen.Working, screen.What, w.joint))
		case last != "":
			out = append(out, span{separator, l.th.rule})
		}
		out = append(out, texts[slot]...)
		last = slot
	}
	return out
}

func (m *model) besideDots(dots string, rows []string) []string {
	lead := dots + " "
	indent := strings.Repeat(" ", cellWidth(lead))
	rows = barred(indent, rows)
	rows[0] = m.th.accent.Render(lead) + strings.TrimPrefix(rows[0], indent)
	return rows
}

func (m *model) workingLines(dots, what, joint, elapsed string) []string {
	w := work{joint: joint, elapsed: elapsed, keys: keysStopRun}
	if m.builderAtWork() {
		w.keys = keysStopAnswer
	}
	if what != "" {
		w.what = []span{m.look.said(screen.Working, screen.What, what)}
	}
	return m.besideDots(dots, wrapSpans(m.look.workSpans(w), m.width-cellWidth(dots+" ")))
}

func (m *model) hintRows(text string) []string {
	return m.look.messageLines(screen.Hint, m.width, []cell{{text, asValue}})
}

func (m *model) waitingRow(label string, q queuedPrompt) string {
	first, _, _ := strings.Cut(m.prose(q.shown), "\n")
	row := m.look.pattern(screen.Waiting, screen.Label)
	if m.look.orders[screen.Waiting][0] == screen.Words {
		label = separator + strings.TrimSuffix(label, ": ")
		room := m.width - len(row.indent) - cellWidth(label)
		return fit(row.indent+spans(m.look.said(screen.Waiting, screen.Words, fit(first, max(room, 1))), span{label, row.words}), m.width)
	}
	return fit(row.indent+spans(span{label, row.words}, m.look.said(screen.Waiting, screen.Words, first)), m.width)
}

func (m *model) waitingRest(text string) string {
	row := m.look.pattern(screen.Waiting, screen.Rest)
	return row.words.Render(fit(row.indent+text, m.width))
}
