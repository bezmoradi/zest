package tui

import (
	"slices"
	"strings"

	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const belowMark = "  "

type message struct {
	draw func() string
	view *resultView
}

func (w message) waits() bool { return w.view != nil && !w.view.decided }

type messageMark struct {
	glyph string
	kind  kind
}

var (
	noMark   = messageMark{}
	doneMark = messageMark{glyphDone, asDone}
)

func (k messageMark) row(th theme) patternRow {
	if k.glyph == "" {
		return patternRow{indent: belowMark}
	}
	return patternRow{lead: k.glyph, mark: k.kind.style(th, false).Bold(true)}
}

func messageLines(th theme, width int, mark messageMark, lines ...[]cell) []string {
	th = th.of(mark.kind)
	return mark.row(th).cellLines(th, width, lines...)
}

func (r patternRow) cellLines(th theme, width int, lines ...[]cell) []string {
	var out []string
	for i, line := range lines {
		if i > 0 {
			r = r.below()
		}
		out = append(out, r.around(keyRows(styledCells(th, line, false), th.muted, width-r.taken()), th.plain)...)
	}
	return out
}

func (l *look) messageLines(kind screen.Kind, width int, lines ...[]cell) []string {
	row, th := l.pattern(kind, screen.Words), l.th
	th.plain = row.words
	return row.cellLines(th, width, lines...)
}

func (l *look) noteLines(width int, text string) []string {
	return l.messageLines(screen.Note, width, []cell{{text, asDetail}})
}

func (m *model) commitLines(draw func() []string) {
	m.commitWithView(nil, draw)
}

func (m *model) commitWithView(view *resultView, draw func() []string) {
	m.commitMessage(message{draw: func() string { return strings.Join(draw(), "\n") }, view: view})
}

func (m *model) takePrintable() []message {
	until := slices.IndexFunc(m.queue, message.waits)
	if until < 0 {
		until = len(m.queue)
	}
	printable := m.queue[:until]
	m.queue = slices.Clone(m.queue[until:])
	return printable
}

func (m *model) messagesOf(draw func()) []func() string {
	before := m.queue
	m.queue = nil
	draw()
	said := make([]func() string, 0, len(m.queue))
	for _, message := range m.queue {
		said = append(said, message.draw)
	}
	m.queue = before
	return said
}

func (m *model) commitDone(lines ...[]cell) {
	if warns(lines) {
		m.commitOwnDone(lines)
		return
	}
	m.commitLines(func() []string { return m.look.messageLines(screen.Done, m.width, lines...) })
}

func (m *model) commitDoneText(text string) {
	m.commitLines(func() []string {
		row := m.look.pattern(screen.Done, screen.Words)
		var out []string
		for line := range strings.SplitSeq(text, "\n") {
			words := strings.TrimLeft(line, " ")
			indent := strings.Repeat(" ", len(line)-len(words))
			out = append(out, row.around(barred(indent, wrapLines(words, m.width-row.taken()-len(indent))), row.words)...)
			row = row.below()
		}
		return out
	})
}

func (m *model) commitInfo(lines ...[]cell) {
	if warns(lines) {
		m.commitOwnInfo(lines)
		return
	}
	m.commitLines(func() []string { return m.fixedLook.messageLines(screen.Note, m.width, lines...) })
}

func (m *model) commitTip(text string) {
	if m.layout.Hides(screen.GuideTip, false) {
		return
	}
	m.commitLines(func() []string { return m.look.noteLines(m.width, text) })
}

func (m *model) commitNote(text string, how kind) {
	m.commitInfo([]cell{{text, how}})
}

func noteLines(th theme, width int, text string) []string {
	return messageLines(th, width, noMark, []cell{{text, asDetail}})
}

func (th theme) cellSpans(c cell, selected bool) []span {
	style := c.kind.style(th, selected)
	if c.kind&exact != 0 {
		return []span{{c.text, style}}
	}
	return th.of(c.kind).prose(c.text, style)
}

func styledCells(th theme, cells []cell, selected bool) []span {
	parts := make([]span, 0, len(cells))
	for _, c := range cells {
		parts = append(parts, th.cellSpans(c, selected)...)
	}
	return parts
}
