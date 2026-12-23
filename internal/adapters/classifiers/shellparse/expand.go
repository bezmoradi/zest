package shellparse

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	anyFolders     = "**"
	runesPerStep   = 8
	entriesAtATime = 1000
)

var classMembers = map[string]func(r rune) bool{
	"alpha": unicode.IsLetter,
	"digit": unicode.IsDigit,
	"alnum": func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) },
	"space": unicode.IsSpace,
}

type expansion struct {
	settings domain.GlobSettings
	effort   *domain.Effort
	found    []string
	cut      bool
}

func expandPattern(pattern string, settings domain.GlobSettings, effort *domain.Effort) (found []string, whole bool) {
	e := expansion{settings: settings, effort: effort}
	root := filepath.VolumeName(pattern) + string(filepath.Separator)
	e.from(root, strings.Split(strings.TrimPrefix(pattern, root), string(filepath.Separator)))
	return e.found, !e.cut
}

func (e *expansion) from(folder string, parts []string) {
	literal := slices.IndexFunc(parts, func(part string) bool { return strings.ContainsAny(part, domain.GlobChars) })
	if literal < 0 {
		e.found = append(e.found, filepath.Join(append([]string{folder}, parts...)...))
		return
	}
	folder = filepath.Join(append([]string{folder}, parts[:literal]...)...)
	part, rest := []rune(parts[literal]), parts[literal+1:]
	deep := e.settings.Recursive && parts[literal] == anyFolders
	if deep && len(rest) > 0 {
		e.from(folder, rest)
	}
	e.entries(folder, func(entry os.DirEntry) {
		name := entry.Name()
		if !e.effort.Spend(1+len(part)/runesPerStep) || !e.matches(part, name) {
			return
		}
		path := filepath.Join(folder, name)
		switch {
		case deep && entry.IsDir():
			if len(rest) == 0 {
				e.found = append(e.found, path)
			}
			e.from(path, parts[literal:])
		case deep && len(rest) > 0:
		case len(rest) == 0:
			e.found = append(e.found, path)
		default:
			e.from(path, rest)
		}
	})
}

func (e *expansion) entries(folder string, visit func(entry os.DirEntry)) {
	if e.cut || !e.effort.MayLook() {
		e.cut = true
		return
	}
	f, err := os.Open(folder)
	if err != nil {
		return
	}
	var all []os.DirEntry
	for err == nil && e.effort.Spend(1) && e.effort.MayLook() {
		var some []os.DirEntry
		some, err = f.ReadDir(entriesAtATime)
		all = append(all, some...)
	}
	e.cut = err == nil
	if f.Close() != nil {
		return
	}
	slices.SortFunc(all, func(a, b os.DirEntry) int { return cmp.Compare(a.Name(), b.Name()) })
	for _, entry := range all {
		if e.cut || e.effort.Spent() {
			return
		}
		visit(entry)
	}
}

func (e *expansion) matches(pattern []rune, name string) bool {
	if strings.HasPrefix(name, ".") && !e.settings.Hidden && pattern[0] != '.' {
		return false
	}
	text := []rune(name)
	at, star, resume := 0, -1, 0
	for i := 0; i < len(text); {
		if at < len(pattern) && pattern[at] == '*' {
			star, resume = at, i
			at++
			continue
		}
		if at < len(pattern) {
			if width, ok := e.matchesOne(pattern[at:], text[i]); ok {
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

func (e *expansion) matchesOne(pattern []rune, r rune) (width int, ok bool) {
	switch pattern[0] {
	case '?':
		return 1, true
	case '[':
		if holds, width := bracket(pattern); width > 0 {
			return width, holds(r) || e.settings.AnyCase && (holds(unicode.ToLower(r)) || holds(unicode.ToUpper(r)))
		}
	}
	return 1, pattern[0] == r || e.settings.AnyCase && unicode.ToLower(pattern[0]) == unicode.ToLower(r)
}

func bracket(pattern []rune) (holds func(r rune) bool, width int) {
	at := 1
	negated := at < len(pattern) && (pattern[at] == '!' || pattern[at] == '^')
	if negated {
		at++
	}
	var members []func(r rune) bool
	for first := true; at < len(pattern) && (first || pattern[at] != ']'); first = false {
		if member, width := namedClass(pattern[at:]); width > 0 {
			if member == nil {
				negated, members = false, []func(rune) bool{anyRune}
				at += width
				continue
			}
			members = append(members, member)
			at += width
			continue
		}
		low, high := pattern[at], pattern[at]
		at++
		if at+1 < len(pattern) && pattern[at] == '-' && pattern[at+1] != ']' {
			high = pattern[at+1]
			at += 2
		}
		members = append(members, between(low, high, !negated && low != high))
	}
	if at >= len(pattern) {
		return nil, 0
	}
	return func(r rune) bool {
		return slices.ContainsFunc(members, func(holds func(rune) bool) bool { return holds(r) }) != negated
	}, at + 1
}

func anyRune(rune) bool {
	return true
}

func between(low, high rune, eitherCase bool) func(r rune) bool {
	return func(r rune) bool {
		in := func(r rune) bool { return low <= r && r <= high }
		return in(r) || eitherCase && (in(unicode.ToLower(r)) || in(unicode.ToUpper(r)))
	}
}

func namedClass(pattern []rune) (member func(r rune) bool, width int) {
	if len(pattern) < 2 || pattern[0] != '[' || !strings.ContainsRune(":.=", pattern[1]) {
		return nil, 0
	}
	for end := 2; end+1 < len(pattern); end++ {
		if pattern[end] == pattern[1] && pattern[end+1] == ']' {
			return classMembers[string(pattern[1:end])[1:]], end + 2
		}
	}
	return nil, 0
}
