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
	name  string
	value string
}

type gitWords struct {
	options  []gitOption
	operands []string
}

var (
	gitGroups    = []string{"lfs", "subtree"}
	gitOwnValues = []string{"-C", "-c", "--git-dir", "--work-tree", "--namespace", "--super-prefix", "--config-env", "--list-cmds", "--attr-source"}
	gitSyntaxes  = map[string]gitSyntax{
		"config":  {values: "ft", long: []string{"--file", "--blob", "--type", "--default", "--comment", "--value", "--url"}},
		"rebase":  {values: "CXsx", attached: "Sr", long: []string{"--exec", "--onto", "--strategy", "--strategy-option", "--whitespace"}},
		"subtree": {values: "Pbm", long: []string{"--annotate", "--branch", "--message", "--onto", "--prefix"}},
	}
	gitConfigReads  = []string{"--get", "--get-all", "--get-regexp", "--get-urlmatch", "--get-color", "--get-colorbool", "-l", "--list"}
	gitConfigWrites = []string{"--add", "--replace-all", "--unset", "--unset-all", "--rename-section", "--remove-section", "-e", "--edit"}
	gitConfigVerbs  = map[string]bool{"get": false, "list": false, "set": true, "unset": true, "edit": true, "rename-section": true, "remove-section": true}
	gitConfigSafe   = []string{"advice", "branch", "color", "column", "commit", "fetch", "pull", "push", "rerere", "status", "user"}
)

func afterGitOptions(args []string) int {
	i := 0
	for i < len(args) && args[i] != "--" {
		word, ok := optionWord(args[i], gitSyntax{})
		if !ok {
			break
		}
		i++
		if slices.Contains(gitOwnValues, word) {
			i++
		}
	}
	return min(i, len(args))
}

func readGit(sub string, args []string) gitWords {
	syntax := gitSyntaxes[sub]
	var out gitWords
	for i := 0; i < len(args); i++ {
		word := args[i]
		if word == "--" {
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
			last.value = wordAt(args, i)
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

func (s gitSyntax) read(word string) (found []gitOption, awaits bool) {
	if strings.HasPrefix(word, "--") {
		name, value, attached := strings.Cut(word, "=")
		awaits = !attached && slices.ContainsFunc(s.long, func(long string) bool { return shortened(name, long) })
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
	if len(words) > 2 && words[0] == "git" && slices.Contains(gitGroups, words[1]) && strings.HasPrefix(words[2], optionMark) {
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

func (g gitWords) given(names ...string) []gitOption {
	return slices.DeleteFunc(slices.Clone(g.options), func(o gitOption) bool { return !o.is(names...) })
}

func shortened(arg, long string) bool {
	name, _, _ := strings.Cut(opening(arg), "=")
	return len(name) > len("--") && strings.HasPrefix(long, name)
}

func opensGitConfig(args []string) bool {
	given := readGit("config", args)
	keys := given.operands
	writes, named := gitConfigVerbs[wordAt(keys, 0)]
	switch {
	case named && !writes, !named && given.has(gitConfigReads...) && !given.has(gitConfigWrites...):
		return false
	case named:
		keys = keys[1:]
	}
	section, _, dotted := strings.Cut(strings.ToLower(wordAt(keys, 0)), ".")
	return !dotted || !slices.Contains(gitConfigSafe, section)
}
