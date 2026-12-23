package domain

import (
	"slices"
	"strings"
	"unicode"
)

const namedClassMarks = ":.="

type globReading struct {
	anyCase bool
	asGit   bool
}

type globText struct {
	globReading

	text    []rune
	classes map[int]charClass
	walked  []bool
	closers map[rune][]int32
}

type charClass struct {
	members []func(r rune) bool
	negated bool
	width   int
}

var (
	shellClasses = map[string]func(r rune) bool{
		"alpha": unicode.IsLetter,
		"digit": unicode.IsDigit,
		"alnum": func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) },
		"space": unicode.IsSpace,
	}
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
	return globReading{asGit: true, anyCase: anyCase}.over(eachByte(pattern)).matches(eachByte(name))
}

func MatchShellGlob(pattern []rune, name string, anyCase bool) bool {
	return globReading{anyCase: anyCase}.over(pattern).matches([]rune(name))
}

func eachByte(text string) []rune {
	out := make([]rune, len(text))
	for i := range len(text) {
		out[i] = rune(text[i])
	}
	return out
}

func (as globReading) over(text []rune) *globText {
	return &globText{globReading: as, text: text, classes: map[int]charClass{}, closers: map[rune][]int32{}}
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
	switch {
	case letter == '?':
		return 1, true
	case letter == '[':
		if class := g.class(at); class.width > 0 {
			return class.width, class.holds(r) || g.anyCase && !g.asGit && (class.holds(unicode.ToLower(r)) || class.holds(unicode.ToUpper(r)))
		}
		if g.asGit {
			return 1, false
		}
	case letter == '\\' && g.asGit:
		return 2, at+1 < len(g.text) && g.text[at+1] == r
	case g.asGit:
		return 1, letter == r || g.anyCase && asciiLower(letter) == r
	}
	return 1, letter == r || g.anyCase && unicode.ToLower(letter) == unicode.ToLower(r)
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
			if member == nil && g.asGit {
				return charClass{}
			}
			if member == nil {
				member, out.negated = anyRune, false
				out.members = nil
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
		out.members = append(out.members, between(low, high))
		switch {
		case g.asGit:
			out.members = append(out.members, between(low, low))
			if g.anyCase && low != high {
				out.members = append(out.members, foldedInto(between(low, high)))
			}
		case !out.negated && low != high:
			out.members = append(out.members, func(r rune) bool {
				return between(low, high)(unicode.ToLower(r)) || between(low, high)(unicode.ToUpper(r))
			})
		}
	}
	if at < len(g.text) {
		out.width = at + 1 - start
	}
	return out
}

func (g *globText) member(at *int) rune {
	if g.asGit && g.text[*at] == '\\' && *at+1 < len(g.text) {
		*at++
	}
	*at++
	return g.text[*at-1]
}

func (as globReading) named(name string) func(r rune) bool {
	switch {
	case !as.asGit:
		return shellClasses[name]
	case as.anyCase && name == "upper":
		return asciiLetter
	default:
		return gitClasses[name]
	}
}

func (g *globText) namedClass(start int) (name string, width int) {
	if start+1 >= len(g.text) || g.text[start] != '[' || !strings.ContainsRune(namedClassMarks, g.text[start+1]) || g.asGit && g.text[start+1] != ':' {
		return "", 0
	}
	mark, from := g.text[start+1], start+len("[:")
	end := g.closer(mark, from)
	if g.asGit && end < len(g.text) {
		end--
		if end < from || g.text[end] != mark {
			return "", 0
		}
	}
	if end >= len(g.text) {
		return "", 0
	}
	return string(g.text[from:end]), end + len(":]") - start
}

func (g *globText) closer(mark rune, from int) int {
	next, known := g.closers[mark]
	if !known {
		next = make([]int32, len(g.text)+1)
		next[len(g.text)] = int32(len(g.text))
		for at := len(g.text) - 1; at >= 0; at-- {
			next[at] = next[at+1]
			if g.asGit && g.text[at] == ']' || !g.asGit && g.text[at] == mark && at+1 < len(g.text) && g.text[at+1] == ']' {
				next[at] = int32(at)
			}
		}
		g.closers[mark] = next
	}
	return int(next[from])
}

func anyRune(rune) bool {
	return true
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
