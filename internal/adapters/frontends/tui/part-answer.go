package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

func (m *model) answerWidth() int {
	return max(m.width-m.look.pattern(screen.Answer, screen.Blocks).taken(), 1)
}

func (m *model) answerLines(first bool, lines []string) []string {
	row := m.look.pattern(screen.Answer, screen.Blocks)
	if !first {
		return row.below().around(lines, row.words)
	}
	if opensIndented(lines) {
		return append([]string{row.indent + spans(span{row.lead, row.mark})}, row.below().around(lines, row.words)...)
	}
	return row.around(lines, row.words)
}

func opensIndented(lines []string) bool {
	return len(lines) > 0 && strings.HasPrefix(ansi.Strip(lines[0]), " ")
}

func (m *model) commitBlocks(blocks []mdBlock, first bool, mark string) {
	m.commit(func() string {
		lines := renderBlocks(blocks, m.look, m.answerWidth(), true)
		if mark != "" {
			lines = append(lines, spans(span{mark, m.th.warning}))
		}
		return "\n" + strings.Join(m.answerLines(first, lines), "\n")
	})
}

func (m *model) pastAnswerLines(blocks []mdBlock) []string {
	lines := renderBlocks(blocks, m.look, m.answerWidth(), true)
	return m.answerLines(true, m.resumedLines(lines, spans(span{ellipsis, m.th.muted})))
}

func (l *look) words(kind screen.Kind, text string, width int) []string {
	row := l.pattern(kind, screen.Words).within(width)
	return row.nested(wrapRuns(l.inlineRuns(text, row.words), width-row.taken()))
}

func (l *look) line(kind screen.Kind, width int) string {
	row := l.pattern(kind, "").within(width)
	return row.indent + spans(span{strings.Repeat(row.lead, max(width-len(row.indent), 0)), row.mark})
}

func (r patternRow) within(width int) patternRow {
	if width-r.taken() < minIndentedWidth {
		r.indent = ""
	}
	return r
}

func (l *look) nested(kind screen.Kind, width int, draw func(width int) []string) []string {
	row := l.pattern(kind, screen.Blocks).within(width)
	inner := width - row.taken()
	if inner >= minNestedWidth {
		return row.nested(draw(inner))
	}
	if row.each || row.lead == "" {
		return draw(width)
	}
	return append([]string{spans(span{row.lead, row.mark})}, draw(width)...)
}

func (l *look) numbered(number string, width int, draw func(width int) []string) []string {
	row := l.pattern(screen.Numbered, screen.Number)
	row.lead, row.mark = number, row.words
	inner := width - row.taken()
	if inner >= minNestedWidth {
		return row.nested(draw(inner))
	}
	return append(wrapSpans([]span{{number, row.mark}}, width), draw(width)...)
}

func (r patternRow) nested(rows []string) []string {
	if r.indent == "" && r.lead == "" {
		return rows
	}
	if len(rows) == 0 && r.lead != "" && !r.each {
		rows = []string{""}
	}
	out := make([]string, len(rows))
	for i, row := range rows {
		if i == 1 {
			r = r.below()
		}
		switch {
		case row != "":
			out[i] = r.indent + spans(r.leads()) + row
		case r.lead != "":
			out[i] = r.indent + spans(span{r.lead, r.mark})
		}
	}
	return out
}

func (l *look) inText(kind screen.Kind, slot screen.Slot, around lipgloss.Style) lipgloss.Style {
	return l.pattern(kind, slot).words.Inherit(around)
}

func (l *look) codeBlock(width int, draw func(width int) []string) []string {
	row := l.pattern(screen.CodeBlock, screen.Lines)
	inner := width - row.taken()
	if inner < minCodeWidth {
		return draw(max(width, 1))
	}
	return row.nested(draw(inner))
}

func (l *look) code(class syntaxClass, text string) span {
	style := l.pattern(screen.CodeBlock, screen.Lines).words
	switch class {
	case keywordCode:
		style = l.th.keyword
	case nameCode:
		style = l.th.name
	case stringCode:
		style = l.th.str
	case numberCode:
		style = l.th.number
	case commentCode:
		style = l.th.comment
	case deletedCode:
		style = l.th.removed
	}
	return span{text, style}
}

func (l *look) colorsCode() bool {
	return !l.th.noColor && !l.th.plainCode
}

func (l *look) tableStyle(slot screen.Slot) lipgloss.Style {
	return l.pattern(screen.Table, slot).words
}

func (l *look) headBeside(name string) []run {
	return []run{styledRun(name+":", l.tableStyle(screen.Head), nil), styledRun(" ", l.tableStyle(screen.Cells), nil)}
}

func (l *look) tableRow(slot screen.Slot, cells []string) string {
	between := l.pattern(screen.Table, slot).between
	return strings.TrimRight(strings.Join(cells, spans(span{" " + between.text + " ", between.style})), " ")
}

func (l *look) tableLine(widths []int) string {
	row := l.pattern(screen.Table, "")
	var line strings.Builder
	for i, width := range widths {
		if i > 0 {
			line.WriteString(spans(span{row.lead, row.mark}, row.between, span{row.lead, row.mark}))
		}
		line.WriteString(spans(span{strings.Repeat(row.lead, width), row.mark}))
	}
	return line.String()
}

func (l *look) marksCode(code, around lipgloss.Style) bool {
	return l.th.noColor || sameLook(code, around)
}

func styledRun(text string, style lipgloss.Style, links []webLink) run {
	return run{span: span{text, style}, links: links}
}

func (s span) drawn(text string) string {
	return s.style.Render(text)
}

func (r run) render(text string, at int) string {
	var b strings.Builder
	drawn := 0
	for _, link := range r.links {
		from, to := max(link.from-at, drawn), min(link.to-at, len(text))
		if from >= to {
			continue
		}
		if from > drawn {
			b.WriteString(r.style.Render(text[drawn:from]))
		}
		b.WriteString(r.style.Hyperlink(link.target, linkID(link.target)).Render(text[from:to]))
		drawn = to
	}
	if drawn < len(text) {
		b.WriteString(r.style.Render(text[drawn:]))
	}
	return b.String()
}
