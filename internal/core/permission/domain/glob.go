package domain

import (
	"slices"
	"strings"
	"unicode"
)

type globText struct {
	anyCase bool
	text    []rune
	classes map[int]charClass
	walked  []bool
	closers []int32
}

type charClass struct {
	members []func(r rune) bool
	negated bool
	width   int
}

var (
	gitClasses = map[string]func(r rune) bool{
		"alpha":  asciiLetter,
		"digit":  between('0', '9'),
		"alnum":  func(r rune) bool { return asciiLetter(r) || between('0', '9')(r) },
		"upper":  between('A', 'Z'),
		"lower":  between('a', 'z'),
		"xdigit": func(r rune) bool { return strings.ContainsRune("0123456789abcdefABCDEF", r) },
		"space":  func(r rune) bool { return strings.ContainsRune(" \t\n\v\f\r", r) },
		"blank":  func(r rune) bool { return r == ' ' || r == '\t' },
		"cntrl":  func(r rune) bool { return r < ' ' || r == unicode.MaxASCII },
		"print":  between(' ', '~'),
		"graph":  between('!', '~'),
		"punct":  func(r rune) bool { return between('!', '~')(r) && !asciiLetter(r) && !between('0', '9')(r) },
	}
)

func MatchGitGlob(pattern, name string, anyCase bool) bool {
	return newGlobText(eachByte(pattern), anyCase).matches(eachByte(name))
}

func eachByte(text string) []rune {
	out := make([]rune, len(text))
	for i := range len(text) {
		out[i] = rune(text[i])
	}
	return out
}

func newGlobText(text []rune, anyCase bool) *globText {
	return &globText{anyCase: anyCase, text: text, classes: map[int]charClass{}}
}

func (g *globText) matches(name []rune) bool {
	at, star, resume := 0, -1, 0
	for i := 0; i < len(name); {
		if at < len(g.text) && g.text[at] == '*' {
			star, resume = at, i
			at++
			continue
		}
		if at < len(g.text) {
			if width, ok := g.matchesOne(at, name[i]); ok {
				at += width
				i++
				continue
			}
		}
		if star < 0 {
			return false
		}
		resume++
		at, i = star+1, resume
	}
	return strings.Trim(string(g.text[at:]), "*") == ""
}

func (g *globText) matchesOne(at int, r rune) (width int, ok bool) {
	letter := g.text[at]
	switch letter {
	case '?':
		return 1, true
	case '[':
		if class := g.class(at); class.width > 0 {
			return class.width, class.holds(r)
		}
		return 1, false
	case '\\':
		return 2, at+1 < len(g.text) && g.text[at+1] == r
	}
	return 1, letter == r || g.anyCase && asciiLower(letter) == r
}

func (c charClass) holds(r rune) bool {
	return slices.ContainsFunc(c.members, func(holds func(rune) bool) bool { return holds(r) }) != c.negated
}

func (g *globText) class(start int) charClass {
	known, read := g.classes[start]
	if !read {
		known = g.readClass(start)
		g.classes[start] = known
	}
	return known
}

func (g *globText) readClass(start int) charClass {
	var out charClass
	if g.walked == nil {
		g.walked = make([]bool, len(g.text))
	}
	at := start + 1
	if at < len(g.text) && (g.text[at] == '!' || g.text[at] == '^') {
		out.negated = true
		at++
	}
	for first := true; at < len(g.text) && (first || g.text[at] != ']'); first = false {
		if g.walked[at] {
			return charClass{}
		}
		g.walked[at] = g.text[at] != ']'
		if name, width := g.namedClass(at); width > 0 {
			member := g.named(name)
			if member == nil {
				return charClass{}
			}
			out.members = append(out.members, member)
			at += width
			continue
		}
		low := g.member(&at)
		high := low
		if at+1 < len(g.text) && g.text[at] == '-' && g.text[at+1] != ']' {
			at++
			high = g.member(&at)
		}
		out.members = append(out.members, between(low, high), between(low, low))
		if g.anyCase && low != high {
			out.members = append(out.members, foldedInto(between(low, high)))
		}
	}
	if at < len(g.text) {
		out.width = at + 1 - start
	}
	return out
}

func (g *globText) member(at *int) rune {
	if g.text[*at] == '\\' && *at+1 < len(g.text) {
		*at++
	}
	*at++
	return g.text[*at-1]
}

func (g *globText) named(name string) func(r rune) bool {
	if g.anyCase && name == "upper" {
		return asciiLetter
	}
	return gitClasses[name]
}

func (g *globText) namedClass(start int) (name string, width int) {
	if start+1 >= len(g.text) || g.text[start] != '[' || g.text[start+1] != ':' {
		return "", 0
	}
	from := start + len("[:")
	end := g.closer(from) - 1
	if end < from || end+1 >= len(g.text) || g.text[end] != ':' {
		return "", 0
	}
	return string(g.text[from:end]), end + len(":]") - start
}

func (g *globText) closer(from int) int {
	if g.closers == nil {
		g.closers = make([]int32, len(g.text)+1)
		g.closers[len(g.text)] = int32(len(g.text))
		for at := len(g.text) - 1; at >= 0; at-- {
			g.closers[at] = g.closers[at+1]
			if g.text[at] == ']' {
				g.closers[at] = int32(at)
			}
		}
	}
	return int(g.closers[from])
}

func asciiLetter(r rune) bool {
	return between('a', 'z')(r) || between('A', 'Z')(r)
}

func asciiLower(r rune) rune {
	if between('A', 'Z')(r) {
		return unicode.ToLower(r)
	}
	return r
}

func foldedInto(holds func(r rune) bool) func(r rune) bool {
	return func(r rune) bool { return between('a', 'z')(r) && holds(unicode.ToUpper(r)) }
}

func between(low, high rune) func(r rune) bool {
	return func(r rune) bool { return low <= r && r <= high }
}
