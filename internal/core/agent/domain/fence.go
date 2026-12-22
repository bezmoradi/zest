package domain

import (
	"regexp"
	"strings"
)

const (
	maxBlockIndent  = 3
	maxMarkerSpaces = 4
	minBreakMarks   = 3
	tabStop         = 4
)

var (
	fenceStart = regexp.MustCompile("^(`{3,}|~{3,})(.*)$")
	listMarker = regexp.MustCompile(`^([-+*]|[0-9]{1,9}[.)])( +|$)`)
	blockStart = regexp.MustCompile(`^(?:#{1,6}(?: |$)|>|\||(?:[-+*]|[0-9]{1,9}[.)])(?: |$))`)
)

type listItem struct {
	edge    int
	content int
}

type fence struct {
	mark  string
	items []listItem
	blank bool
}

func (f *fence) holds(line string) bool {
	line = withoutTabs(line)
	indent := indentOf(line)
	rest := line[indent:]
	if rest == "" {
		f.blank = true
		return f.open()
	}
	f.leaveItems(rest, indent)
	f.blank = false
	if f.open() {
		if indent-f.content() <= maxBlockIndent && closesFence(rest, f.mark) {
			f.mark = ""
		}
		return true
	}
	for indent-f.content() <= maxBlockIndent {
		width := markerWidth(rest)
		if width == 0 {
			f.mark, _ = opensFence(rest)
			break
		}
		f.items = append(f.items, listItem{edge: indent, content: indent + width})
		indent += width
		rest = strings.TrimLeft(rest[min(width, len(rest)):], " ")
	}
	return f.open()
}

func (f *fence) leaveItems(rest string, indent int) {
	mark, _ := opensFence(rest)
	starts := f.blank || mark != "" || startsBlock(rest)
	for starts && len(f.items) > 0 && indent <= f.items[len(f.items)-1].edge {
		f.items = f.items[:len(f.items)-1]
		f.mark = ""
	}
}

func (f *fence) content() int {
	if len(f.items) == 0 {
		return 0
	}
	return f.items[len(f.items)-1].content
}

func (f *fence) open() bool {
	return f.mark != ""
}

func markerWidth(rest string) int {
	m := listMarker.FindStringSubmatch(rest)
	if m == nil || isBreak(rest) {
		return 0
	}
	spaces := len(m[2])
	if spaces == 0 || spaces > maxMarkerSpaces || len(m[0]) == len(rest) {
		spaces = 1
	}
	return len(m[1]) + spaces
}

func startsBlock(rest string) bool {
	return blockStart.MatchString(rest) || isBreak(rest)
}

func isBreak(rest string) bool {
	marks := strings.ReplaceAll(rest, " ", "")
	return len(marks) >= minBreakMarks && strings.Trim(marks, marks[:1]) == "" && strings.Contains("-*_", marks[:1])
}

func opensFence(rest string) (mark, info string) {
	m := fenceStart.FindStringSubmatch(rest)
	if m == nil || m[1][0] == '`' && strings.Contains(m[2], "`") {
		return "", ""
	}
	return m[1], m[2]
}

func closesFence(rest, mark string) bool {
	run := strings.TrimRight(rest, " \t")
	return len(run) >= len(mark) && strings.Trim(run, mark[:1]) == ""
}

func withFenceClosed(text string) string {
	var code fence
	for line := range strings.SplitSeq(text, "\n") {
		code.holds(strings.TrimSuffix(line, "\r"))
	}
	if !code.open() {
		return text
	}
	return text + "\n" + strings.Repeat(" ", code.content()) + code.mark
}

func itemField(label, text, indent string) string {
	f := fieldText{indent: indent}
	f.text.WriteString(indent + label)
	for line := range strings.SplitSeq(text, "\n") {
		f.add(strings.TrimSuffix(line, "\r"))
	}
	f.endCode()
	f.endProse()
	return f.text.String()
}

type fieldText struct {
	text   strings.Builder
	indent string
	prose  []string
	mark   string
	depth  int
}

func (f *fieldText) add(line string) {
	plain := withoutTabs(line)
	column := indentOf(plain)
	rest := plain[column:]
	if f.mark != "" {
		if column <= f.depth+maxBlockIndent && closesFence(rest, f.mark) {
			f.endCode()
			return
		}
		f.codeLine(withoutColumns(line, f.depth))
		return
	}
	lead := column
	for width := markerWidth(plain[lead:]); width > 0 && lead+width < len(plain); width = markerWidth(plain[lead:]) {
		lead += width
		lead += indentOf(plain[lead:])
	}
	mark, info := opensFence(plain[lead:])
	if mark == "" {
		f.prose = append(f.prose, line)
		return
	}
	f.prose = append(f.prose, plain[column:lead])
	f.endProse()
	f.mark, f.depth = mark, lead
	f.codeLine(mark + info)
}

func (f *fieldText) codeLine(line string) {
	if line != "" {
		f.text.WriteString(f.indent + line)
	}
	f.text.WriteString("\n")
}

func (f *fieldText) endCode() {
	if f.mark != "" {
		f.codeLine(f.mark)
		f.mark = ""
	}
}

func (f *fieldText) endProse() {
	line := OneLine(strings.Join(f.prose, "\n"))
	f.prose = nil
	switch {
	case line == "" && f.atLineStart():
		return
	case line == "":
	case f.atLineStart():
		f.text.WriteString(f.indent + escapeMarks(line, blockStartMark(line)))
	default:
		f.text.WriteString(" " + escapeMarks(line, noBlockMark))
	}
	f.text.WriteString("\n")
}

func (f *fieldText) atLineStart() bool {
	return strings.HasSuffix(f.text.String(), "\n")
}

func blockStartMark(line string) int {
	if !startsBlock(withoutTabs(line)) {
		return noBlockMark
	}
	return len(line) - len(strings.TrimLeft(line, "0123456789"))
}

func withoutTabs(line string) string {
	if !strings.Contains(line, "\t") {
		return line
	}
	var b strings.Builder
	for i := range len(line) {
		if line[i] == '\t' {
			b.WriteString(strings.Repeat(" ", tabStop-b.Len()%tabStop))
		} else {
			b.WriteByte(line[i])
		}
	}
	return b.String()
}

func withoutColumns(line string, columns int) string {
	column := 0
	for i := range len(line) {
		switch {
		case column >= columns || line[i] != ' ' && line[i] != '\t':
			return strings.Repeat(" ", max(column-columns, 0)) + line[i:]
		case line[i] == '\t':
			column += tabStop - column%tabStop
		default:
			column++
		}
	}
	return ""
}

func indentOf(line string) int {
	return len(line) - len(strings.TrimLeft(line, " "))
}
