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
	return globReading{asGit: true, anyCase: anyCase}.matches(eachByte(pattern), eachByte(name))
}

func MatchShellGlob(pattern []rune, name string, anyCase bool) bool {
	return globReading{anyCase: anyCase}.matches(pattern, []rune(name))
}

func eachByte(text string) []rune {
	out := make([]rune, len(text))
	for i := range len(text) {
		out[i] = rune(text[i])
	}
	return out
}

func (as globReading) matches(pattern, text []rune) bool {
	at, star, resume := 0, -1, 0
	for i := 0; i < len(text); {
		if at < len(pattern) && pattern[at] == '*' {
			star, resume = at, i
			at++
			continue
		}
		if at < len(pattern) {
			if width, ok := as.matchesOne(pattern[at:], text[i]); ok {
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
	return strings.Trim(string(pattern[at:]), "*") == ""
}

func (as globReading) matchesOne(pattern []rune, r rune) (width int, ok bool) {
	switch {
	case pattern[0] == '?':
		return 1, true
	case pattern[0] == '[':
		if class := as.class(pattern); class.width > 0 {
			return class.width, class.holds(r) || as.anyCase && !as.asGit && (class.holds(unicode.ToLower(r)) || class.holds(unicode.ToUpper(r)))
		}
		if as.asGit {
			return 1, false
		}
	case pattern[0] == '\\' && as.asGit:
		return 2, len(pattern) > 1 && pattern[1] == r
	case as.asGit:
		return 1, pattern[0] == r || as.anyCase && asciiLower(pattern[0]) == r
	}
	return 1, pattern[0] == r || as.anyCase && unicode.ToLower(pattern[0]) == unicode.ToLower(r)
}

func (c charClass) holds(r rune) bool {
	return slices.ContainsFunc(c.members, func(holds func(rune) bool) bool { return holds(r) }) != c.negated
}

func (as globReading) class(pattern []rune) charClass {
	var out charClass
	if len(pattern) == 0 || pattern[0] != '[' {
		return out
	}
	at := 1
	if at < len(pattern) && (pattern[at] == '!' || pattern[at] == '^') {
		out.negated = true
		at++
	}
	for first := true; at < len(pattern) && (first || pattern[at] != ']'); first = false {
		if name, width := namedClass(pattern[at:], as.asGit); width > 0 {
			member := as.named(name)
			if member == nil && as.asGit {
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
		low := as.member(pattern, &at)
		high := low
		if at+1 < len(pattern) && pattern[at] == '-' && pattern[at+1] != ']' {
			at++
			high = as.member(pattern, &at)
		}
		out.members = append(out.members, between(low, high))
		switch {
		case as.asGit:
			out.members = append(out.members, between(low, low))
			if as.anyCase && low != high {
				out.members = append(out.members, foldedInto(between(low, high)))
			}
		case !out.negated && low != high:
			out.members = append(out.members, func(r rune) bool {
				return between(low, high)(unicode.ToLower(r)) || between(low, high)(unicode.ToUpper(r))
			})
		}
	}
	if at < len(pattern) {
		out.width = at + 1
	}
	return out
}

func (as globReading) member(pattern []rune, at *int) rune {
	if as.asGit && pattern[*at] == '\\' && *at+1 < len(pattern) {
		*at++
	}
	*at++
	return pattern[*at-1]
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

func namedClass(pattern []rune, colonsOnly bool) (name string, width int) {
	if len(pattern) < 2 || pattern[0] != '[' || !strings.ContainsRune(namedClassMarks, pattern[1]) || colonsOnly && pattern[1] != ':' {
		return "", 0
	}
	for end := 2; end+1 < len(pattern); end++ {
		if pattern[end] == pattern[1] && pattern[end+1] == ']' {
			return string(pattern[2:end]), end + 2
		}
	}
	return "", 0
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
