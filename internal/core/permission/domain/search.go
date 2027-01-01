package domain

import "strings"

func (q SearchQuery) Describe(folder string) string {
	var text string
	pattern := `"` + onOneLine(q.Pattern) + `"`
	switch {
	case q.Pattern != "" && q.Name != "":
		text = pattern + " in files named " + q.Name
	case q.Pattern != "":
		text = pattern
	default:
		text = "files named " + q.Name
	}
	if folder != "" && folder != "." {
		text += " under " + folder
	}
	return text
}

func onOneLine(pattern string) string {
	var line strings.Builder
	escaped := false
	for _, character := range pattern {
		switch {
		case character == '\n' && escaped:
			line.WriteByte('n')
		case character == '\n':
			line.WriteString(`\n`)
		default:
			line.WriteRune(character)
		}
		escaped = character == '\\' && !escaped
	}
	return line.String()
}

func (a Action) ReadsFiles() bool {
	return a.Kind == ActionRead || a.Kind == ActionSearch
}
