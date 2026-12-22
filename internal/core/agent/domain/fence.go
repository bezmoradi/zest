package domain

import (
	"regexp"
	"strings"
)

var fenceLine = regexp.MustCompile("^([ \t]*)(`{3,}|~{3,})(.*)$")

type fence struct {
	indent string
	mark   string
}

func (f *fence) holds(line string) bool {
	m := fenceLine.FindStringSubmatch(line)
	switch {
	case f.mark == "" && (m == nil || m[2][0] == '`' && strings.Contains(m[3], "`")):
		return false
	case f.mark == "":
		f.indent, f.mark = m[1], m[2]
	case m != nil && strings.HasPrefix(m[2], f.mark) && strings.TrimSpace(m[3]) == "":
		f.mark = ""
	}
	return true
}

func (f *fence) open() bool {
	return f.mark != ""
}

func withFenceClosed(text string) string {
	var code fence
	for line := range strings.SplitSeq(text, "\n") {
		code.holds(strings.TrimSuffix(line, "\r"))
	}
	if !code.open() {
		return text
	}
	return text + "\n" + code.indent + code.mark
}

func itemField(label, text, indent string) string {
	var s strings.Builder
	s.WriteString(indent + label)
	var code fence
	var prose []string
	flush := func() {
		if line := proseLine(strings.Join(prose, "\n")); line != "" {
			if strings.HasSuffix(s.String(), "\n") {
				s.WriteString(indent + line)
			} else {
				s.WriteString(" " + line)
			}
			s.WriteString("\n")
		}
		prose = nil
	}
	for line := range strings.SplitSeq(withFenceClosed(strings.TrimSpace(text)), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if !code.open() {
			if !code.holds(line) {
				prose = append(prose, line)
				continue
			}
			flush()
			if !strings.HasSuffix(s.String(), "\n") {
				s.WriteString("\n")
			}
		} else {
			code.holds(line)
		}
		if line = strings.TrimPrefix(line, code.indent); line != "" {
			s.WriteString(indent + line)
		}
		s.WriteString("\n")
	}
	flush()
	return s.String()
}
