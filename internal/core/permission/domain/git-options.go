package domain

import (
	"slices"
	"strings"
)

type gitSyntax struct {
	values   string
	attached string
	long     []string
}

type gitOption struct {
	name    string
	value   string
	words   []string
	missing bool
}

type gitWords struct {
	options  []gitOption
	operands []string
	paths    bool
}

const gitNegation = "--no-"

var (
	gitGroups    = []string{"lfs", "subtree"}
	gitOwnValues = []string{"-C", "-c", "--git-dir", "--work-tree", "--namespace", "--super-prefix", "--config-env", "--list-cmds", "--attr-source"}
	gitSyntaxes  = map[string]gitSyntax{
		"apply":          {values: "Cp", long: []string{"--build-fake-ancestor", gitFolderOption, "--exclude", "--include", "--whitespace"}},
		"archive":        {values: "o"},
		"branch":         {values: "u", long: []string{"--format", "--points-at", "--set-upstream-to", "--sort"}},
		"checkout":       {values: "bB", long: []string{"--conflict", "--orphan"}},
		"checkout-index": {long: []string{"--prefix", "--stage"}},
		"clean":          {values: "e", long: []string{"--exclude"}},
		"clone":          {values: "bcjou", long: []string{"--branch", "--bundle-uri", "--config", "--depth", "--filter", "--jobs", "--origin", "--ref-format", "--reference", "--reference-if-able", "--revision", "--separate-git-dir", "--server-option", "--shallow-exclude", "--shallow-since", "--template", "--upload-pack", "--upstream-remote-name"}},
		"config":         {values: "ft", long: append([]string{"--file"}, gitConfigValueFlags...)},
		"difftool":       {values: "tx", attached: "GOSU", long: []string{"--extcmd", "--tool"}},
		"format-patch":   {values: "ov", attached: "BCGMOSUl"},
		"grep":           {values: "ABCefm", attached: "O"},
		gitMergesFile:    {values: "L", long: []string{"--diff-algorithm", "--marker-size"}},
		gitRemoves:       {long: []string{gitPathsFrom}},
		"rebase":         {values: "CXsx", attached: "Sr", long: []string{"--exec", "--onto", "--strategy", "--strategy-option", "--whitespace"}},
		"restore":        {values: "s", long: []string{"--conflict", "--source"}},
		"submodule":      {values: "b", long: []string{"--branch", "--depth", "--name", "--ref-format", "--reference"}},
		"subtree":        {values: "Pbm", long: []string{"--annotate", "--branch", "--message", "--onto", "--prefix"}},
		"switch":         {values: "cC", long: []string{"--conflict", "--create", "--force-create", "--orphan"}},
		gitTrees:         {values: "bB", long: []string{"--reason"}},
	}
)

func gitOwnOptions(args []string) ([]gitOption, int) {
	var out []gitOption
	i := 0
	for i < len(args) && args[i] != "--" {
		word, ok := optionWord(args[i], gitSyntax{})
		if !ok {
			break
		}
		name, value, attached := cutValue(args[i], word)
		width := 1
		if !attached && slices.Contains(gitOwnValues, name) {
			value, width = wordAt(args, i+1), 2
		}
		end := min(i+width, len(args))
		out = append(out, gitOption{name: name, value: value, words: args[i:end], missing: i+width > len(args)})
		i = end
	}
	return out, i
}

func readGit(sub string, args []string) gitWords {
	syntax := gitSyntaxes[sub]
	var out gitWords
	for i := 0; i < len(args); i++ {
		word := args[i]
		if word == "--" {
			out.paths = true
			out.operands = append(out.operands, args[i+1:]...)
			break
		}
		text, ok := optionWord(word, syntax)
		if !ok {
			out.operands = append(out.operands, word)
			continue
		}
		found, awaits := syntax.read(text)
		if last := &found[len(found)-1]; Unread(word) {
			last.value = UnreadWord(last.value)
		}
		if awaits {
			i++
			last := &found[len(found)-1]
			last.value, last.missing = wordAt(args, i), i >= len(args)
		}
		out.options = append(out.options, found...)
	}
	return out
}

func optionWord(word string, syntax gitSyntax) (string, bool) {
	text := opening(word)
	if len(text) < 2 || text[0] != '-' {
		return "", false
	}
	if !Unread(word) {
		return text, true
	}
	name := text
	if at := strings.IndexAny(text, expansionChars); at >= 0 {
		name = text[:at]
	}
	if strings.HasPrefix(text, "--") {
		return text, strings.Contains(name, "=")
	}
	return text, len(name) > 1 && strings.ContainsAny(name[1:], syntax.values+syntax.attached)
}

func cutValue(word, text string) (name, value string, attached bool) {
	name, value, attached = strings.Cut(text, "=")
	if Unread(word) {
		value = UnreadWord(value)
	}
	return name, value, attached
}

func (s gitSyntax) read(word string) (found []gitOption, awaits bool) {
	if strings.HasPrefix(word, "--") {
		name, value, attached := strings.Cut(word, "=")
		awaits = !attached && slices.ContainsFunc(append([]string{gitOutputOption}, s.long...), func(long string) bool { return shortened(name, long) })
		return []gitOption{{name: name, value: value}}, awaits
	}
	for i := 1; i < len(word); i++ {
		option := gitOption{name: "-" + word[i:i+1]}
		takes := strings.IndexByte(s.values, word[i]) >= 0
		if takes || strings.IndexByte(s.attached, word[i]) >= 0 {
			option.value = word[i+1:]
			return append(found, option), takes && option.value == ""
		}
		found = append(found, option)
	}
	return found, false
}

func beforeVerb(words []string) []string {
	if len(words) > 2 && words[0] == "git" && slices.Contains(gitGroups, words[1]) && strings.HasPrefix(words[2], loneDash) {
		return words[:2]
	}
	return words
}

func withVerbFirst(words []string) []string {
	syntax := gitSyntaxes[words[0]]
	for i := 1; i < len(words); i++ {
		text, option := optionWord(words[i], syntax)
		if !option {
			return slices.Concat(words[:1], words[i:])
		}
		if _, awaits := syntax.read(text); awaits {
			i++
		}
	}
	return words
}

func (o gitOption) is(names ...string) bool {
	return slices.ContainsFunc(names, func(name string) bool { return o.name == name || shortened(o.name, name) })
}

func (g gitWords) has(names ...string) bool {
	return slices.ContainsFunc(g.options, func(o gitOption) bool { return o.is(names...) })
}

func (g gitWords) keeps(names ...string) bool {
	kept := false
	for _, o := range g.options {
		kept = o.is(names...) || kept && !o.takesBack(names)
	}
	return kept
}

func (o gitOption) takesBack(names []string) bool {
	return slices.ContainsFunc(names, func(name string) bool {
		long, ok := strings.CutPrefix(name, "--")
		return ok && shortened(o.name, gitNegation+long)
	})
}

func (g gitWords) given(names ...string) []gitOption {
	return slices.DeleteFunc(slices.Clone(g.options), func(o gitOption) bool { return !o.is(names...) })
}
