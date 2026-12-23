package domain

import (
	"path/filepath"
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
