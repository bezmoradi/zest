package tui

import (
	"strconv"
	"strings"
)

const (
	maxBlockIndent  = 3
	codeIndentWidth = 4
	maxMarkerSpaces = 4
	maxListDigits   = 9
	maxHeadingLevel = 6
	minFenceLength  = 3
	minBreakMarks   = 3
	minNestedWidth  = 4
	quoteBar        = "│ "
	bulletGlyph     = "•"
)

type fenceBlock struct {
	mark   byte
	length int
	indent int
	lang   string
	lines  []string
	closed bool
}

func openFence(line string) (mdBlock, bool) {
	indent := indentOf(line)
	if indent > maxBlockIndent {
		return nil, false
	}
	rest := line[indent:]
	if rest == "" || (rest[0] != '`' && rest[0] != '~') {
		return nil, false
	}
	mark := rest[0]
	length := len(rest) - len(strings.TrimLeft(rest, string(mark)))
	info := strings.TrimSpace(rest[length:])
	if length < minFenceLength || (mark == '`' && strings.Contains(info, "`")) {
		return nil, false
	}
	lang, _, _ := strings.Cut(info, " ")
	return &fenceBlock{mark: mark, length: length, indent: indent, lang: lang}, true
}

func (b *fenceBlock) take(line string) bool {
	if b.closed {
		return false
	}
	indent := indentOf(line)
	if rest := strings.TrimRight(line[indent:], " "); indent <= maxBlockIndent && len(rest) >= b.length && strings.Trim(rest, string(b.mark)) == "" {
		b.closed = true
		return true
	}
	b.lines = append(b.lines, dropIndent(line, b.indent))
	return true
}

func (b *fenceBlock) render(th theme, width int) []string {
	return codeRows(b.lang, b.lines, b.closed, th, width)
}

type indentedCodeBlock struct {
	lines []string
}

func openIndentedCode(line string) (mdBlock, bool) {
	if indentOf(line) < codeIndentWidth {
		return nil, false
	}
	return &indentedCodeBlock{lines: []string{line[codeIndentWidth:]}}, true
}

func (b *indentedCodeBlock) take(line string) bool {
	switch {
	case isBlank(line):
		b.lines = append(b.lines, "")
	case indentOf(line) >= codeIndentWidth:
		b.lines = append(b.lines, line[codeIndentWidth:])
	default:
		return false
	}
	return true
}

func (b *indentedCodeBlock) render(th theme, width int) []string {
	lines := b.lines
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return codeRows("", lines, true, th, width)
}

type headingBlock struct {
	text string
}

func openHeading(line string) (mdBlock, bool) {
	indent := indentOf(line)
	if indent > maxBlockIndent {
		return nil, false
	}
	rest := line[indent:]
	level := len(rest) - len(strings.TrimLeft(rest, "#"))
	if level < 1 || level > maxHeadingLevel {
		return nil, false
	}
	rest = rest[level:]
	if rest != "" && rest[0] != ' ' {
		return nil, false
	}
	text := strings.TrimSpace(rest)
	if trimmed := strings.TrimRight(text, "#"); trimmed == "" || strings.HasSuffix(trimmed, " ") {
		text = strings.TrimSpace(trimmed)
	}
	return &headingBlock{text: text}, true
}

func (b *headingBlock) take(string) bool {
	return false
}

func (b *headingBlock) render(th theme, width int) []string {
	return wrapRuns(inlineRuns(b.text, th.heading, th), width)
}

type thematicBreakBlock struct{}

func openThematicBreak(line string) (mdBlock, bool) {
	indent := indentOf(line)
	if indent > maxBlockIndent || indent == len(line) || !strings.ContainsRune("-*_", rune(line[indent])) {
		return nil, false
	}
	marks := strings.ReplaceAll(strings.TrimRight(line[indent:], " "), " ", "")
	if len(marks) < minBreakMarks || strings.Trim(marks, marks[:1]) != "" {
		return nil, false
	}
	return thematicBreakBlock{}, true
}

func (thematicBreakBlock) take(string) bool {
	return false
}

func (thematicBreakBlock) render(th theme, width int) []string {
	return []string{th.rule.Render(strings.Repeat(ruleChar, width))}
}

type quoteBlock struct {
	lines []string
}

func quoteContent(line string) (string, bool) {
	indent := indentOf(line)
	if indent > maxBlockIndent || !strings.HasPrefix(line[indent:], ">") {
		return "", false
	}
	rest := line[indent+1:]
	return strings.TrimPrefix(rest, " "), true
}

func openQuote(line string) (mdBlock, bool) {
	content, ok := quoteContent(line)
	if !ok {
		return nil, false
	}
	return &quoteBlock{lines: []string{content}}, true
}

func (b *quoteBlock) take(line string) bool {
	content, ok := quoteContent(line)
	if ok {
		b.lines = append(b.lines, content)
	}
	return ok
}

func (b *quoteBlock) render(th theme, width int) []string {
	inner := width - len([]rune(quoteBar))
	if inner < minNestedWidth {
		return renderBlocks(parseBlocks(b.lines), th, width, true)
	}
	return prefixRows(renderBlocks(parseBlocks(b.lines), th, inner, true), quoteBar, quoteBar, th.muted)
}

type listMarker struct {
	indent  int
	ordered bool
	kind    byte
	number  int
	content int
	text    string
}

func parseListMarker(line string) (listMarker, bool) {
	indent := indentOf(line)
	if indent > maxBlockIndent {
		return listMarker{}, false
	}
	rest := line[indent:]
	m := listMarker{indent: indent}
	width := 1
	switch {
	case rest != "" && strings.ContainsRune("-+*", rune(rest[0])):
		m.kind = rest[0]
	default:
		digits := len(rest) - len(strings.TrimLeft(rest, "0123456789"))
		if digits == 0 || digits > maxListDigits || digits == len(rest) || (rest[digits] != '.' && rest[digits] != ')') {
			return listMarker{}, false
		}
		number, err := strconv.Atoi(rest[:digits])
		if err != nil {
			return listMarker{}, false
		}
		m.ordered, m.kind, m.number, width = true, rest[digits], number, digits+1
	}
	after := rest[width:]
	spaces := len(after) - len(strings.TrimLeft(after, " "))
	switch {
	case after == "" || spaces == len(after):
		spaces = 1
	case spaces == 0:
		return listMarker{}, false
	case spaces > maxMarkerSpaces:
		spaces = 1
	}
	m.content = indent + width + spaces
	m.text = strings.TrimLeft(after, " ")
	return m, true
}

type listItem struct {
	marker listMarker
	lines  []string
}

type listBlock struct {
	items []*listItem
	blank bool
}

func openList(line string) (mdBlock, bool) {
	m, ok := parseListMarker(line)
	if !ok {
		return nil, false
	}
	return &listBlock{items: []*listItem{{marker: m, lines: []string{m.text}}}}, true
}

func (b *listBlock) take(line string) bool {
	item := b.items[len(b.items)-1]
	first := b.items[0].marker
	if isBlank(line) {
		b.blank = true
		item.lines = append(item.lines, "")
		return true
	}
	if indentOf(line) > item.marker.indent {
		b.blank = false
		item.lines = append(item.lines, dropIndent(line, item.marker.content))
		return true
	}
	if m, ok := parseListMarker(line); ok && m.ordered == first.ordered && m.kind == first.kind {
		b.blank = false
		b.items = append(b.items, &listItem{marker: m, lines: []string{m.text}})
		return true
	}
	if b.blank || interruptsParagraph(line) {
		return false
	}
	item.lines = append(item.lines, strings.TrimLeft(line, " "))
	return true
}

func (b *listBlock) render(th theme, width int) []string {
	var out []string
	first := b.items[0].marker
	for i, item := range b.items {
		label := bulletGlyph
		if first.ordered {
			label = strconv.Itoa(first.number+i) + string(first.kind)
		}
		lead := label + " "
		pad := strings.Repeat(" ", len([]rune(lead)))
		inner := width - len(pad)
		if inner < minNestedWidth {
			out = append(out, wrapSpans([]span{{label, th.muted}}, width)...)
			out = append(out, renderBlocks(parseBlocks(item.lines), th, width, false)...)
			continue
		}
		rows := renderBlocks(parseBlocks(item.lines), th, inner, false)
		if len(rows) == 0 {
			rows = []string{""}
		}
		out = append(out, prefixRows(rows, lead, pad, th.muted)...)
	}
	return out
}

type tableBlock struct {
	lines []string
}

func isTableLine(line string) bool {
	indent := indentOf(line)
	return indent <= maxBlockIndent && strings.HasPrefix(line[indent:], "|")
}

func openTable(line string) (mdBlock, bool) {
	if !isTableLine(line) {
		return nil, false
	}
	return &tableBlock{lines: []string{line}}, true
}

func (b *tableBlock) take(line string) bool {
	if !isTableLine(line) {
		return false
	}
	b.lines = append(b.lines, line)
	return true
}

type paragraphBlock struct {
	lines []string
}

func openParagraph(line string) (mdBlock, bool) {
	return &paragraphBlock{lines: []string{strings.TrimSpace(line)}}, true
}

func (b *paragraphBlock) take(line string) bool {
	if isBlank(line) || interruptsParagraph(line) {
		return false
	}
	b.lines = append(b.lines, strings.TrimSpace(line))
	return true
}

func (b *paragraphBlock) render(th theme, width int) []string {
	return wrapRuns(inlineRuns(strings.Join(b.lines, "\n"), th.plain, th), width)
}
