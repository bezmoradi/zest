package domain

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const (
	tempProgram = "mktemp"
	tempMark    = "XXX"
)

var (
	TempPlaces  = []string{"PATH", "TMPDIR"}
	tempSetters = map[string]string{
		"compgen": "", "declare": "", "float": "", "getln": "", "getopts": "", "integer": "", "local": "", "pcre_match": "", "print": "v", "private": "", "set": "A", "strftime": "", "sysread": "",
		"typeset": "", "vared": "", "wait": "p", "zcurses": "", "zformat": "", "zparseopts": "", "zregexparse": "", "zselect": "", "zstat": "", "zstyle": "", "zsystem": "", "ztcp": "",
	}
	shellChangers = []string{".", "source", "autoload", "disable", "emulate", "enable", "hash", "zmodload"}
	namedVariable = regexp.MustCompile(`\$\{?([A-Za-z_]\w*|[0-9@*])`)
	tempFlags     = map[string]bool{"d": true, "directory": true, "q": true, "quiet": true}
)

type TempFile struct {
	Paths  []string
	Folder bool
	Below  string
}

func MakesTempFile(words []string) bool {
	return len(words) > 0 && words[0] == tempProgram
}

func ResetsVariables(words []string) (names []string, all bool) {
	if Unread(words[0]) || slices.Contains(shellChangers, words[0]) {
		return nil, true
	}
	letter, sets := tempSetters[words[0]]
	if !sets || letter != "" && !slices.ContainsFunc(words[1:], func(word string) bool { return strings.HasPrefix(Written(word), "-") && strings.Contains(word, letter) }) {
		return nil, false
	}
	for _, word := range words[1:] {
		if Unread(word) {
			return nil, true
		}
		names = append(names, strings.FieldsFunc(word, func(r rune) bool { return !isNameRune(r) })...)
	}
	return names, false
}

func isNameRune(r rune) bool {
	return r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
}

func ReadTempFile(words []string) (TempFile, bool) {
	var out TempFile
	place, template := "", ""
	args := words[1:]
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if Unread(arg) || strings.ContainsAny(arg, GlobChars) {
			return TempFile{}, false
		}
		if long, ok := strings.CutPrefix(arg, "--"); ok {
			name, value, _ := strings.Cut(long, "=")
			switch {
			case tempFlags[name] && name == long:
				out.Folder = out.Folder || name == "directory"
			case name == "tmpdir":
				place = value
			case name != "suffix" || strings.Contains(value, "/"):
				return TempFile{}, false
			}
			continue
		}
		if !strings.HasPrefix(arg, "-") {
			if template != "" || !strings.Contains(filepath.Base(arg), tempMark) {
				return TempFile{}, false
			}
			template = arg
			continue
		}
		for letters := arg[1:]; letters != ""; letters = letters[1:] {
			letter := letters[:1]
			if tempFlags[letter] {
				out.Folder = out.Folder || letter == "d"
				continue
			}
			value := letters[1:]
			if value == "" && i+1 < len(args) {
				i++
				value = args[i]
			}
			switch {
			case value == "", Unread(value), strings.ContainsAny(value, GlobChars), letter != "p" && letter != "t", letter == "t" && strings.Contains(value, "/"):
				return TempFile{}, false
			case letter == "p":
				place = value
			}
			break
		}
	}
	if template != "" {
		out.Paths = append(out.Paths, template)
	}
	if place != "" {
		out.Paths = append(out.Paths, filepath.Join(place, template, tempMark))
	}
	return out, true
}

func (t TempFile) Relative() bool {
	return slices.ContainsFunc(t.Paths, func(path string) bool { return !filepath.IsAbs(path) })
}

func (t TempFile) Deep() bool {
	return strings.Count(t.Below, "/") > 1
}

func MakesLinks(words []string) bool {
	return ProgramKey(words[0]) == "ln"
}

func (t TempFile) Reaches(rest string) (TempFile, bool) {
	if rest == "" {
		return t, true
	}
	t.Below = rest
	return t, t.Folder && rest[0] == '/' && !entersFolder(rest) && !strings.ContainsAny(rest, GlobChars+expansionChars+`\`) && !climbs(rest)
}

func (s Spot) tempHold(temp TempFile, call Call) (string, bool) {
	if temp.Below != "" && s.Exists != nil && s.Exists(temp.Below) {
		return "", false
	}
	return s.deletes(temp.Paths, call, nil), true
}

type Move struct {
	Into string
	From []string
}

func Moves(effort *Effort, words []string) []Move {
	var out []Move
	for _, command := range Reach(effort, Call{Words: words}).Commands {
		name, args := ProgramKey(command.Words[0]), command.Words[1:]
		if name != "mv" && name != "rsync" {
			continue
		}
		given := writerReadings[name][0].joinedArguments(args)
		into, from := given.destination()
		if into == "" || name == "rsync" && !given.has(optSources) {
			continue
		}
		if command.Args.Kind != InputNone {
			from = append(slices.Clone(from), AddedWord(foundPath))
		}
		if command.Found && ProgramKey(words[0]) == "find" && slices.Contains(from, foundPath) {
			from = append(slices.DeleteFunc(slices.Clone(from), func(source string) bool { return source == foundPath }), readFind(words[1:]).starts...)
		}
		out = append(out, Move{Into: into, From: from})
	}
	return out
}

func NamedVariables(word string) []string {
	if !Unread(word) {
		return nil
	}
	var out []string
	for _, found := range namedVariable.FindAllStringSubmatch(Written(word), -1) {
		out = append(out, found[1])
	}
	return out
}

func NamesVariable(word, name string) bool {
	if !Unread(word) {
		return false
	}
	_, rest, found := strings.Cut(Written(word), "$")
	if name == PositionalValues {
		for ; found; _, rest, found = strings.Cut(rest, "$") {
			if opened := strings.TrimPrefix(rest, "{"); opened != "" && strings.IndexByte(positionalNames, opened[0]) >= 0 {
				return true
			}
		}
		return false
	}
	for ; found; _, rest, found = strings.Cut(rest, "$") {
		after, named := strings.CutPrefix(strings.TrimPrefix(rest, "{"), name)
		if named && (after == "" || !isNameRune(rune(after[0]))) {
			return true
		}
	}
	return false
}

func BelowVariable(word string) (name string, ok bool) {
	rest, found := strings.CutPrefix(inputQuotes.Replace(Written(word)), "$")
	if !found || !Unread(word) {
		return "", false
	}
	if inside, braced := strings.CutPrefix(rest, "{"); braced {
		name, rest, ok = strings.Cut(inside, "}")
	} else {
		at := strings.IndexFunc(rest, func(r rune) bool { return !isNameRune(r) })
		if at < 0 {
			at = len(rest)
		}
		name, rest, ok = rest[:at], rest[at:], true
	}
	return name, ok && (rest == "" || rest[0] == '/') && !climbs(rest)
}
