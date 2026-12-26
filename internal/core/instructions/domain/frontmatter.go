package domain

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

const byteOrderMark = "\uFEFF"

var (
	errNoFrontmatter = errors.New("it doesn't start with front matter between --- lines")
	errUnclosed      = errors.New("its front matter has no closing --- line")
	errInvalidYAML   = errors.New("its front matter isn't valid YAML")
)

type Frontmatter struct {
	Name                   string
	Description            string
	DisableModelInvocation string
	Keys                   []string
}

type yamlLine struct {
	number int
	text   string
}

func ParseFrontmatter(text string) (Frontmatter, string, error) {
	lines := strings.SplitAfter(strings.TrimPrefix(text, byteOrderMark), "\n")
	if !fence(lines[0]) {
		return Frontmatter{}, "", errNoFrontmatter
	}
	var front []yamlLine
	for i := 1; i < len(lines); i++ {
		if fence(lines[i]) {
			fm, err := parseFrontmatter(front)
			if err != nil {
				return Frontmatter{}, "", err
			}
			return fm, strings.TrimSpace(strings.Join(lines[i+1:], "")), nil
		}
		front = append(front, yamlLine{number: i + 1, text: strings.TrimRight(lines[i], "\r\n")})
	}
	return Frontmatter{}, "", errUnclosed
}

func fence(line string) bool {
	return strings.TrimRight(line, " \t\r\n") == "---"
}

func yamlError(l yamlLine, format string, args ...any) error {
	return fmt.Errorf("%w: line %d: %s", errInvalidYAML, l.number, fmt.Sprintf(format, args...))
}

func parseFrontmatter(lines []yamlLine) (Frontmatter, error) {
	var fm Frontmatter
	seen := map[string]bool{}
	for i := 0; i < len(lines); {
		l := lines[i]
		if blank(l.text) {
			i++
			continue
		}
		if indented(l.text) {
			return Frontmatter{}, yamlError(l, "an indented line with no key above it")
		}
		key, rest, ok := strings.Cut(l.text, ":")
		if !ok || !validKey(key) || (rest != "" && rest[0] != ' ' && rest[0] != '\t') {
			return Frontmatter{}, yamlError(l, "expected a key, a colon and a value")
		}
		if seen[key] {
			return Frontmatter{}, yamlError(l, "the key %s appears twice", key)
		}
		seen[key] = true
		fm.Keys = append(fm.Keys, key)
		j := i + 1
		for j < len(lines) && (blank(lines[j].text) || indented(lines[j].text)) {
			j++
		}
		cont := lines[i+1 : j]
		for _, c := range cont {
			if strings.ContainsRune(leading(c.text), '\t') {
				return Frontmatter{}, yamlError(c, "a tab in the indentation")
			}
		}
		switch key {
		case "name", "description", disableModelInvocation:
			value, err := text(l, strings.TrimLeft(rest, " \t"), cont)
			if err != nil {
				return Frontmatter{}, err
			}
			switch key {
			case "name":
				fm.Name = strings.TrimSpace(value)
			case "description":
				fm.Description = value
			default:
				fm.DisableModelInvocation = strings.TrimSpace(value)
			}
		}
		i = j
	}
	return fm, nil
}

func blank(s string) bool {
	t := strings.TrimLeft(s, " \t")
	return t == "" || strings.HasPrefix(t, "#")
}

func indented(s string) bool {
	return strings.HasPrefix(s, " ") || strings.HasPrefix(s, "\t")
}

func leading(s string) string {
	return s[:len(s)-len(strings.TrimLeft(s, " \t"))]
}

func validKey(key string) bool {
	if key == "" {
		return false
	}
	for _, r := range key {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-' && r != '_' && r != '.' {
			return false
		}
	}
	return true
}

func text(l yamlLine, v string, cont []yamlLine) (string, error) {
	switch {
	case v == "" || strings.HasPrefix(v, "#"):
		return plainLines(l, "", cont)
	case v[0] == '|' || v[0] == '>':
		return blockScalar(l, v, cont)
	case v[0] == '"' || v[0] == '\'':
		quoted, err := quotedScalar(l, v)
		if err != nil {
			return "", err
		}
		if c, ok := firstContent(cont); ok {
			return "", yamlError(c, "an indented line after a quoted value")
		}
		return quoted, nil
	case strings.ContainsRune("[{&*!%@`", rune(v[0])), v == "-", strings.HasPrefix(v, "- "):
		return "", yamlError(l, "the value isn't plain text")
	}
	return plainLines(l, v, cont)
}

func firstContent(cont []yamlLine) (yamlLine, bool) {
	for _, c := range cont {
		if !blank(c.text) {
			return c, true
		}
	}
	return yamlLine{}, false
}

func plainLines(l yamlLine, first string, cont []yamlLine) (string, error) {
	words := []string{stripComment(first)}
	for _, c := range cont {
		t := strings.TrimSpace(c.text)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		if words[0] == "" && len(words) == 1 && (strings.HasPrefix(t, "- ") || t == "-" || strings.Contains(t, ": ") || strings.HasSuffix(t, ":")) {
			return "", yamlError(c, "the value of the key on line %d isn't plain text", l.number)
		}
		words = append(words, stripComment(t))
	}
	joined := strings.TrimSpace(strings.Join(words, " "))
	switch joined {
	case "~", "null", "Null", "NULL":
		return "", nil
	}
	return joined, nil
}

func stripComment(s string) string {
	for i := 1; i < len(s); i++ {
		if s[i] == '#' && (s[i-1] == ' ' || s[i-1] == '\t') {
			return strings.TrimSpace(s[:i])
		}
	}
	if strings.HasPrefix(s, "#") {
		return ""
	}
	return strings.TrimSpace(s)
}

func blockScalar(l yamlLine, header string, cont []yamlLine) (string, error) {
	folded := header[0] == '>'
	chomp := byte(0)
	indent := 0
	indicators := stripComment(header[1:])
	for i := 0; i < len(indicators); i++ {
		c := indicators[i]
		switch {
		case (c == '-' || c == '+') && chomp == 0:
			chomp = c
		case c >= '1' && c <= '9' && indent == 0:
			indent = int(c - '0')
		default:
			return "", yamlError(l, "an unknown block scalar indicator %q", string(c))
		}
	}
	if indent == 0 {
		for _, c := range cont {
			if strings.TrimSpace(c.text) != "" {
				indent = len(leading(c.text))
				break
			}
		}
	}
	var out []string
	for _, c := range cont {
		if strings.TrimSpace(c.text) == "" {
			out = append(out, "")
			continue
		}
		if len(leading(c.text)) < indent {
			return "", yamlError(c, "a line indented less than the block above it")
		}
		out = append(out, c.text[indent:])
	}
	var b strings.Builder
	for i, line := range out {
		switch {
		case i == 0:
		case !folded, line == "", out[i-1] == "":
			b.WriteString("\n")
		default:
			b.WriteString(" ")
		}
		b.WriteString(line)
	}
	value := strings.TrimRight(b.String(), "\n")
	if chomp != '-' && value != "" {
		value += "\n"
	}
	return value, nil
}

func quotedScalar(l yamlLine, v string) (string, error) {
	quote := v[0]
	var b strings.Builder
	for i := 1; i < len(v); i++ {
		c := v[i]
		switch {
		case c == quote && quote == '\'' && i+1 < len(v) && v[i+1] == '\'':
			b.WriteByte('\'')
			i++
		case c == quote:
			if stripComment(v[i+1:]) != "" {
				return "", yamlError(l, "text after the closing quote")
			}
			return b.String(), nil
		case c == '\\' && quote == '"':
			r, size, err := escape(v[i+1:])
			if err != nil {
				return "", yamlError(l, "%v", err)
			}
			b.WriteString(r)
			i += size
		default:
			b.WriteByte(c)
		}
	}
	return "", yamlError(l, "a quoted value with no closing quote on its line")
}

var simpleEscapes = map[byte]string{
	'0': "\x00", 'a': "\a", 'b': "\b", 't': "\t", '\t': "\t", 'n': "\n", 'v': "\v", 'f': "\f", 'r': "\r", 'e': "\x1b",
	' ': " ", '"': "\"", '/': "/", '\\': "\\", 'N': "\u0085", '_': " ", 'L': " ", 'P': " ",
}

func escape(s string) (string, int, error) {
	if s == "" {
		return "", 0, errors.New("a backslash at the end of a quoted value")
	}
	if r, ok := simpleEscapes[s[0]]; ok {
		return r, 1, nil
	}
	digits := map[byte]int{'x': 2, 'u': 4, 'U': 8}[s[0]]
	if digits == 0 || len(s) < 1+digits {
		return "", 0, fmt.Errorf("an unknown escape \\%c", s[0])
	}
	n, err := strconv.ParseUint(s[1:1+digits], 16, 32)
	if err != nil || !utf8.ValidRune(rune(n)) {
		return "", 0, fmt.Errorf("an invalid escape \\%s", s[:1+digits])
	}
	return string(rune(n)), 1 + digits, nil
}
