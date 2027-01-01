package domain

import (
	"cmp"
	"slices"
	"strings"
)

const replaceLetter = 'i'

type option int

const (
	optUnknown option = iota
	optFlag
	optValue
	optAttached
	optSplit
	optLookup
	optFolder
	optMayFolder
	optFolderOrProgram
	optReplace
	optScript
	optTarget
	optTopFolder
	optRecords
	optProfiles
	optMakes
	optPacks
	optSources
	optAdds
	optNamed
	optNamesFile
	optExtras
	optWholePaths
	optCode
	optCheck
	optTells
	optEach
	optMany
	optAssign
	optMethod
	optField
	optBody
	optClear
	optUnset
	optPattern
	optPatternFile
	optLists
	optRecurses
	optInverts
	optLiteral
	optExtended
	optAnyCase
	optSkipsFolder
	optSkipsFile
	optOnlyFiles
	optGlob
	optHidden
	optUnrestricted
	optKeeps
	optScreen
	optStoredName
	optSuffix
	optUnpacks
	optRemoves
	optPasses
	optJoins
	optRewrites
	optPair
	optLinks
	optKinds
	optRuns
	optAbsolute
	optDetails
	optSpells
)

var valueOptions = []option{optValue, optSplit, optFolder, optReplace, optScript, optTarget, optRecords, optProfiles, optCode, optEach, optAssign, optMethod, optField, optBody, optUnset, optPattern, optPatternFile, optSkipsFolder, optSkipsFile, optOnlyFiles, optGlob, optSuffix, optRewrites, optAdds, optNamesFile, optKinds, optRuns, optSpells}

type options struct {
	short map[byte]option
	long  map[string]option
	exact bool

	dashed bool

	dashedNames []string
}

type given struct {
	kind  option
	value string
	after int
}

type arguments struct {
	operands []string
	options  []given
}

func table[K comparable](kinds map[option][]K) map[K]option {
	out := map[K]option{}
	for kind, keys := range kinds {
		for _, k := range keys {
			out[k] = kind
		}
	}
	return out
}

func (o options) read(words []string, i int) ([]given, int) {
	word := words[i]
	name, ok := strings.CutPrefix(word, "--")
	if !ok && (o.dashed || slices.Contains(o.dashedNames, strings.TrimPrefix(word, "-"))) {
		name, ok = strings.CutPrefix(word, "-")
	}
	if ok {
		name, value, attached := strings.Cut(name, "=")
		kind := o.named(name)
		switch {
		case kind == optReplace && value == "":
			return []given{{kind: kind, value: foundPath}}, 1
		case attached && kind == optUnknown:
			return []given{{kind: optFlag}}, 1
		case attached:
			return []given{{kind: kind, value: value}}, 1
		case slices.Contains(valueOptions, kind):
			return []given{{kind: kind, value: wordAt(words, i+1)}}, 2
		case kind == optPair:
			return []given{{kind: kind}}, 3
		}
		return []given{{kind: kind}}, 1
	}
	for _, name := range o.dashedNames {
		value, joined := strings.CutPrefix(word, "-"+name)
		if joined && o.short[name[0]] == optAttached {
			return []given{{kind: o.named(name), value: value}}, 1
		}
	}
	var found []given
	for j := 1; j < len(word); j++ {
		kind, rest := o.short[word[j]], word[j+1:]
		switch {
		case kind == optAttached && word[j] == replaceLetter && o.short['I'] == optReplace:
			return append(found, given{kind: optReplace, value: cmp.Or(rest, foundPath)}), 1
		case kind == optAttached:
			return append(found, given{kind: optFlag}), 1
		case kind == optFolderOrProgram && rest == "":
			return append(found, given{kind: optMayFolder}, given{kind: optUnknown}), 1
		case kind == optFolderOrProgram:
			return append(found, given{kind: optMayFolder, value: rest}), 1
		case kind == optMayFolder:
			return append(found, given{kind: kind, value: rest}), 1
		case !slices.Contains(valueOptions, kind):
			found = append(found, given{kind: kind})
		case rest == "", kind == optCode && o.onlyCode(rest):
			return append(found, given{kind: kind, value: wordAt(words, i+1)}), 2
		default:
			return append(found, given{kind: kind, value: rest}), 1
		}
	}
	return found, 1
}

func (o options) separated(words []string) []string {
	var out []string
	for i, word := range words {
		if word == "--" {
			return append(out, words[i:]...)
		}
		if name, value, joined := o.joined(word); joined {
			out = append(out, name, value)
			continue
		}
		out = append(out, word)
	}
	return out
}

func (o options) joined(word string) (name, value string, joined bool) {
	text := opening(word)
	if !Unread(word) || len(text) < 2 || text[0] != '-' {
		return "", "", false
	}
	if long, ok := strings.CutPrefix(text, "--"); ok {
		long, value, attached := strings.Cut(long, "=")
		return "--" + long, UnreadWord(value), attached && !strings.ContainsAny(long, expansionChars) && slices.Contains(valueOptions, o.named(long))
	}
	for i := 1; i+1 < len(text) && strings.IndexByte(expansionChars, text[i]) < 0; i++ {
		if slices.Contains(valueOptions, o.short[text[i]]) {
			return text[:i+1], UnreadWord(text[i+1:]), true
		}
	}
	return "", "", false
}

func (o options) named(name string) option {
	if kind, ok := o.long[name]; ok {
		return kind
	}
	found := optUnknown
	for long, kind := range o.long {
		if o.exact || !strings.HasPrefix(long, name) {
			continue
		}
		if found != optUnknown && found != kind {
			return optUnknown
		}
		found = kind
	}
	return found
}

func (o options) onlyCode(letters string) bool {
	for i := range len(letters) {
		if o.short[letters[i]] != optCode {
			return false
		}
	}
	return true
}

func (o options) arguments(words []string) arguments {
	var out arguments
	for i := 0; i < len(words); {
		word := words[i]
		if word == "--" {
			out.operands = append(out.operands, words[i+1:]...)
			break
		}
		if len(word) < 2 || word[0] != '-' {
			out.operands = append(out.operands, word)
			i++
			continue
		}
		found, width := o.read(words, i)
		for _, option := range found {
			option.after = len(out.operands)
			out.options = append(out.options, option)
		}
		i += width
	}
	return out
}

func (a arguments) has(kind option) bool {
	return slices.ContainsFunc(a.options, func(g given) bool { return g.kind == kind })
}

func (a arguments) last(kind option) string {
	for _, g := range slices.Backward(a.options) {
		if g.kind == kind {
			return g.value
		}
	}
	return ""
}

func (a arguments) values(kind option) []string {
	var out []string
	for _, g := range a.options {
		if g.kind == kind {
			out = append(out, g.value)
		}
	}
	return out
}

func (o options) withDashes(words []string) []string {
	if len(words) == 0 || Unread(words[0]) || strings.HasPrefix(words[0], "-") {
		return words
	}
	var out []string
	rest := words[1:]
	for i := range len(words[0]) {
		letter := words[0][i]
		out = append(out, "-"+string(letter))
		if slices.Contains(valueOptions, o.short[letter]) && len(rest) > 0 {
			out, rest = append(out, rest[0]), rest[1:]
		}
	}
	return append(out, rest...)
}

func wordAt(words []string, i int) string {
	if i < len(words) {
		return words[i]
	}
	return ""
}

func shortened(arg, long string) bool {
	name, _, _ := strings.Cut(opening(arg), "=")
	return len(name) > len("--") && strings.HasPrefix(long, name)
}
