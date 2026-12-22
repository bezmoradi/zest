package terminal

import (
	"regexp"
	"strings"
)

var hangingIndent = regexp.MustCompile(`^ *(?:[^ :]+: +)?`)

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
	return WrapWords(lead, line[len(lead):], strings.Repeat(" ", width(lead)), cols, width)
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
