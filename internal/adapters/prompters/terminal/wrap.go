package terminal

import (
	"regexp"
	"strings"
)

var hangingIndent = regexp.MustCompile(`^ *(?:[^ :]+: +)?`)

const (
	wrappedLead = "  ↬ "
	tabStop     = 8
	rowIndent   = "  "
	valueIndent = "    "
)

func wrapRows(text string, cols int, width func(string) int) string {
	if cols <= width(wrappedLead)+1 {
		return text
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = strings.Join(rowsOf(line, cols, width), "\n")
	}
	return strings.Join(lines, "\n")
}

func rowsOf(line string, cols int, width func(string) int) []string {
	if !strings.Contains(line, "\t") && width(line) <= cols {
		return []string{line}
	}
	var rows []string
	row, start, sinceTab := "", 0, ""
	for _, r := range line {
		if r == '\t' {
			start, sinceTab = min(cols, (start+width(sinceTab))/tabStop*tabStop+tabStop), ""
			row += "\t"
			continue
		}
		sinceTab += string(r)
		if start+width(sinceTab) > cols {
			rows = append(rows, row)
			row, start, sinceTab = wrappedLead, width(wrappedLead), string(r)
		}
		row += string(r)
	}
	return append(rows, row)
}

func wrapProse(text string, cols int, width func(string) int) string {
	if cols <= 0 {
		return text
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = wrapLine(line, cols, width)
	}
	return strings.Join(lines, "\n")
}

func wrapLine(line string, cols int, width func(string) int) string {
	if width(line) <= cols {
		return line
	}
	lead := hangingIndent.FindString(line)
	if width(lead) > cols/2 {
		lead = ""
	}
	indent := strings.Repeat(" ", width(lead))
	if indent == rowIndent {
		indent = valueIndent
	}
	return WrapWords(lead, line[len(lead):], indent, cols, width)
}

func WrapWords(lead, text, indent string, cols int, width func(string) int) string {
	var rows []string
	row, start := lead, true
	for text != "" {
		word := strings.TrimLeft(text, " ")
		gap := text[:len(text)-len(word)]
		if word == "" {
			row += gap
			break
		}
		if end := strings.IndexByte(word, ' '); end >= 0 {
			word = word[:end]
		}
		text = text[len(gap)+len(word):]
		if !start && gap != "" && width(row)+len(gap)+width(word) > cols {
			rows = append(rows, row)
			row, gap = indent, gap[1:]
		}
		row += gap + word
		start = false
	}
	return strings.Join(append(rows, row), "\n")
}
