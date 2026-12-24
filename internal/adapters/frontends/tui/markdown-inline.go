package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
)

const maxSchemeLength = 32

func inlineRuns(text string, style lipgloss.Style, th theme) []run {
	var out []run
	var plain strings.Builder
	unclosed := map[string]bool{}
	flush := func() {
		if plain.Len() > 0 {
			out = append(out, run{span: span{plain.String(), style}, links: webLinks(plain.String())})
			plain.Reset()
		}
	}
	for i := 0; i < len(text); {
		c := text[i]
		switch c {
		case '\\':
			if i+1 < len(text) && isASCIIPunct(text[i+1]) {
				plain.WriteByte(text[i+1])
				i += 2
				continue
			}
		case '`':
			if content, n, ok := codeSpan(text[i:]); ok {
				flush()
				if th.noColor {
					content = "`" + content + "`"
				}
				out = append(out, run{span: span{content, th.code.Inherit(style)}, verbatim: true})
				i += n
				continue
			}
			n := runLength(text[i:], '`')
			plain.WriteString(text[i : i+n])
			i += n
			continue
		case '!':
			if _, _, n, ok := inlineLink(text[i+1:]); ok {
				plain.WriteString(text[i : i+1+n])
				forgetIfCode(unclosed, text[i:i+1+n])
				i += 1 + n
				continue
			}
		case '[':
			if label, url, n, ok := inlineLink(text[i:]); ok {
				flush()
				out = append(out, linkRuns(label, url, style, th)...)
				forgetIfCode(unclosed, text[i:i+n])
				i += n
				continue
			}
		case '<':
			if url, n, ok := autolink(text[i:]); ok {
				flush()
				out = append(out, run{span: span{url, style}, links: addressLink(url, 0)})
				forgetIfCode(unclosed, text[i:i+n])
				i += n
				continue
			}
		case '*', '_':
			if inner, n, strong, ok := emphasis(text, i, unclosed); ok {
				flush()
				inherited := th.emphasis.Inherit(style)
				if strong {
					inherited = th.strong.Inherit(style)
				}
				out = append(out, inlineRuns(inner, inherited, th)...)
				i += n
				continue
			}
			n := runLength(text[i:], c)
			plain.WriteString(text[i : i+n])
			i += n
			continue
		}
		plain.WriteByte(c)
		i++
	}
	flush()
	return out
}

func linkRuns(label, url string, style lipgloss.Style, th theme) []run {
	if label == "" || label == url {
		return []run{{span: span{url, style}, links: addressLink(url, 0)}}
	}
	out := inlineRuns(label, style, th)
	return append(out, run{span: span{" ", style}}, run{span: span{"(" + url + ")", th.muted}, links: addressLink(url, len("("))})
}

func isASCIIPunct(c byte) bool {
	return strings.IndexByte("!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~", c) >= 0
}

func runLength(text string, c byte) int {
	n := 0
	for n < len(text) && text[n] == c {
		n++
	}
	return n
}

func codeSpan(text string) (string, int, bool) {
	open := runLength(text, '`')
	for i := open; i < len(text); {
		if text[i] != '`' {
			i++
			continue
		}
		n := runLength(text[i:], '`')
		if n == open {
			content := strings.ReplaceAll(text[open:i], "\n", " ")
			if len(content) >= 2 && content[0] == ' ' && content[len(content)-1] == ' ' && strings.TrimSpace(content) != "" {
				content = content[1 : len(content)-1]
			}
			return content, i + n, true
		}
		i += n
	}
	return "", 0, false
}

func inlineLink(text string) (string, string, int, bool) {
	if text == "" || text[0] != '[' {
		return "", "", 0, false
	}
	end := closingBracket(text)
	if end < 0 || end+1 >= len(text) || text[end+1] != '(' {
		return "", "", 0, false
	}
	label := text[1:end]
	i := end + 2
	i += len(text[i:]) - len(strings.TrimLeft(text[i:], " "))
	var url string
	if i < len(text) && text[i] == '<' {
		closeAt := strings.IndexAny(text[i:], ">\n")
		if closeAt < 0 || text[i+closeAt] != '>' {
			return "", "", 0, false
		}
		url, i = text[i+1:i+closeAt], i+closeAt+1
	} else {
		start, depth := i, 0
		for i < len(text) && text[i] != ' ' && text[i] != '\n' && (text[i] != ')' || depth > 0) {
			switch text[i] {
			case '(':
				depth++
			case ')':
				depth--
			}
			i++
		}
		url = text[start:i]
	}
	i += len(text[i:]) - len(strings.TrimLeft(text[i:], " \n"))
	if i < len(text) && (text[i] == '"' || text[i] == '\'') {
		closeAt := strings.IndexByte(text[i+1:], text[i])
		if closeAt < 0 {
			return "", "", 0, false
		}
		i += closeAt + 2
		i += len(text[i:]) - len(strings.TrimLeft(text[i:], " \n"))
	}
	if i >= len(text) || text[i] != ')' {
		return "", "", 0, false
	}
	return label, url, i + 1, true
}

func closingBracket(text string) int {
	depth := 0
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '\\':
			i++
		case '`':
			if _, n, ok := codeSpan(text[i:]); ok {
				i += n - 1
			}
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func autolink(text string) (string, int, bool) {
	end := strings.IndexAny(text[1:], "> \n<") + 1
	if end <= 0 || text[end] != '>' {
		return "", 0, false
	}
	url := text[1:end]
	scheme, _, found := strings.Cut(url, ":")
	if !found || len(scheme) < 2 || len(scheme) > maxSchemeLength || !isSchemeName(scheme) {
		return "", 0, false
	}
	return url, end + 1, true
}

func isSchemeName(s string) bool {
	for i := range len(s) {
		c := s[i]
		letter := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		other := (c >= '0' && c <= '9') || c == '+' || c == '.' || c == '-'
		if !letter && (i == 0 || !other) {
			return false
		}
	}
	return true
}

func forgetIfCode(unclosed map[string]bool, link string) {
	if strings.Contains(link, "`") {
		clear(unclosed)
	}
}

func emphasis(text string, at int, unclosed map[string]bool) (string, int, bool, bool) {
	c := text[at]
	run := runLength(text[at:], c)
	if !opensEmphasis(text, at, run) {
		return "", 0, false, false
	}
	for size := min(run, 2); size > 0; size-- {
		start := at + size
		marker := text[at:start]
		if unclosed[marker] {
			continue
		}
		if end, ok := closingDelimiter(text, start, c, size); ok {
			return text[start:end], end + size - at, size == 2, true
		}
		unclosed[marker] = true
	}
	return "", 0, false, false
}

func opensEmphasis(text string, at, run int) bool {
	next := at + run
	if next >= len(text) || isSpace(text[next]) {
		return false
	}
	return text[at] != '_' || at == 0 || !isWordByte(text[at-1])
}

func closingDelimiter(text string, from int, c byte, size int) (int, bool) {
	for i := from; i < len(text); {
		switch text[i] {
		case '\\':
			i += 2
			continue
		case '`':
			if _, n, ok := codeSpan(text[i:]); ok {
				i += n
				continue
			}
			i += runLength(text[i:], '`')
			continue
		case c:
			run := runLength(text[i:], c)
			end := i + run
			closes := i > from && !isSpace(text[i-1]) && (c != '_' || end >= len(text) || !isWordByte(text[end]))
			if closes && (run == size || (size == 2 && run > 2)) {
				return end - size, true
			}
			i = end
			continue
		}
		i++
	}
	return 0, false
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\n'
}

func isWordByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c >= 0x80
}
