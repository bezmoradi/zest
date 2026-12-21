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
	indent := strings.Repeat(" ", width(lead))
	trailing := ""
	if strings.HasSuffix(line, " ") {
		trailing = " "
	}
	var rows []string
	row := lead
	for word := range strings.FieldsSeq(line[len(lead):]) {
		switch {
		case row == lead || row == indent:
			row += word
		case width(row)+1+width(word) <= cols:
			row += " " + word
		default:
			rows = append(rows, row)
			row = indent + word
		}
	}
	rows = append(rows, row+trailing)
	return strings.Join(rows, "\n")
}
