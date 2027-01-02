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
	optMayAttach
	optReplace
	optScript
	optCode
	optEach
	optPasses
	optJoins
	optRuns
	optProgram
)

var valueOptions = []option{optValue, optSplit, optReplace, optScript, optCode, optEach, optRuns}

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
		case kind == optProgram && rest == "":
			return append(found, given{kind: optUnknown}), 1
		case kind == optProgram, kind == optMayAttach:
			return append(found, given{kind: kind, value: rest}), 1
		case !slices.Contains(valueOptions, kind):
			found = append(found, given{kind: kind})
		case rest == "":
			return append(found, given{kind: kind, value: wordAt(words, i+1)}), 2
		default:
			return append(found, given{kind: kind, value: rest}), 1
		}
	}
	return found, 1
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
		out.options = append(out.options, found...)
		i += width
	}
	return out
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
