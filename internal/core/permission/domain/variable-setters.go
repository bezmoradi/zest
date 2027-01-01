package domain

import (
	"regexp"
	"slices"
	"strings"
)

const (
	LastStarted = unreadMark + "$!"

	keywordOption = "keyword"
	declareFlags  = "AFafgiprtx"
	arrayOfRead   = 'a'
	optionSigns   = "+-"
)

type setter struct {
	flags  string
	valued string
}

var (
	variableSetters = map[string]setter{
		"declare":   {flags: declareFlags},
		"export":    {flags: "fnp"},
		"getopts":   {},
		"local":     {flags: declareFlags},
		"mapfile":   {flags: "t", valued: "Ocdnsu"},
		"read":      {flags: "ers", valued: "Nadinptu"},
		"readarray": {flags: "t", valued: "Ocdnsu"},
		"readonly":  {flags: "Aafp"},
		"typeset":   {flags: declareFlags},
		"unset":     {flags: "fnv"},
	}
	variableName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	oneQuoted    = regexp.MustCompile(`^"[^"@*]*"$`)
	neverOption  = regexp.MustCompile(`(?:\\[a-z]|[ .,:;!/%=])"?$`)
)

func SetsClearly(words []string) bool {
	args := words[1:]
	switch words[0] {
	case "bind", "compgen", "complete", "enable", "fc":
		return false
	case "alias", "let":
		return !slices.ContainsFunc(args, Unread)
	case "wait":
		return !slices.ContainsFunc(args, func(word string) bool { return Unread(word) && inputQuotes.Replace(word) != LastStarted })
	case "set", "shopt":
		return keepsWords(args)
	case "printf":
		first := wordAt(args, 0)
		target, sets := strings.CutPrefix(first, "-v")
		switch {
		case Unread(first):
			start := opening(first)
			return strings.IndexAny(start, loneDash+expansionChars) != 0 && start != "" || neverOption.MatchString(first)
		case target == "":
			target = wordAt(args, 1)
		}
		return !sets || variableName.MatchString(target)
	case "test", "[":
		at := slices.Index(args, "-v")
		return at < 0 || variableName.MatchString(wordAt(args, at+1))
	}
	known, sets := variableSetters[words[0]]
	return !sets || known.understands(args)
}

func keepsWords(args []string) bool {
	for _, word := range args {
		if word == "--" {
			return true
		}
		if Unread(word) || word == keywordOption || shortFlag(word, 'k', "") {
			return false
		}
	}
	return true
}

func (s setter) understands(args []string) bool {
	for i := 0; i < len(args); i++ {
		word := args[i]
		if Unread(word) || strings.ContainsAny(word, GlobChars) {
			return false
		}
		if len(word) < 2 || strings.IndexByte(optionSigns, word[0]) < 0 || word == "--" {
			continue
		}
		at := strings.IndexFunc(word[1:], func(letter rune) bool { return !strings.ContainsRune(s.flags, letter) })
		switch {
		case at < 0:
			continue
		case strings.IndexByte(s.valued, word[1+at]) < 0:
			return false
		case word[1+at] != arrayOfRead && 2+at == len(word) && i+1 < len(args) && (!Unread(args[i+1]) || oneQuoted.MatchString(Written(args[i+1]))):
			i++
		}
	}
	return true
}
