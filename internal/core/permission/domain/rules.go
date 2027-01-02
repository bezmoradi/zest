package domain

import (
	"slices"
	"strings"
)

const (
	onAskList         = " is on your ask list (permissions.ask)"
	uncheckedAskRules = ", so Zest can't check it against your ask list (permissions.ask)"
	anyCommand        = "any command"

	NothingReadsIt = "nothing here can read what the command does"
)

func StartingAsklist() []Entry {
	return []Entry{
		PrefixEntry("sudo"), PrefixEntry("su"), PrefixEntry("doas"), PrefixEntry("pkexec"), PrefixEntry("run0"),
		PrefixEntry("git", "push"), PrefixEntry("npm", "publish"), PrefixEntry("cargo", "publish"), PrefixEntry("docker", "push"), PrefixEntry("gh", "release", "create"),
		PrefixEntry("terraform", "apply"), PrefixEntry("terraform", "destroy"), PrefixEntry("kubectl", "delete"), PrefixEntry("rm", "-rf"), PrefixEntry("rm", "-fr"),
	}
}

type RuleMatch struct {
	Rule      Entry
	Unchecked string
}

func (m RuleMatch) Found() bool {
	return len(m.Rule.Words) > 0 || m.Unchecked != ""
}

func (m RuleMatch) String() string {
	switch {
	case !m.Found():
		return ""
	case m.Unchecked != "":
		return m.Unchecked
	}
	return m.Rule.Typed()
}

func (s Survey) Match(rules []Entry) RuleMatch {
	if len(rules) == 0 {
		return RuleMatch{}
	}
	var out RuleMatch
	s.Any(func(step Step) bool {
		if at, found := matchCalls(rules, step.Words()); found {
			out.Rule = rules[at]
		}
		return out.Found()
	})
	switch {
	case out.Found():
	case s.tooNested():
		out.Unchecked = DenyNestingDetail
	case s.Exhausted:
		out.Unchecked = DenyEffortDetail
	}
	return out
}

func (s Survey) tooNested() bool {
	return s.TooDeep || slices.ContainsFunc(s.Steps, func(step Step) bool { return slices.ContainsFunc(step.Inner, Survey.tooNested) })
}

type Denylist struct {
	Entries []Entry
}

type Asklist struct {
	Entries []Entry
}

func (a Asklist) why(s Survey) string {
	switch match := s.Match(a.Entries); {
	case !match.Found():
		return ""
	case match.Unchecked != "":
		return match.Unchecked + uncheckedAskRules
	default:
		return match.Rule.Typed() + onAskList
	}
}

func (a Asklist) AlwaysAsksWhy(s Survey) string {
	if s.NamesOwn || s.Any(func(step Step) bool { return slices.ContainsFunc(step.Commands, Call.changesZest) }) {
		return changesOwnSettings
	}
	return a.why(s)
}

func (e Entry) SkipsAsking(ask Asklist) string {
	if covered := e.covers(ask); covered != "" {
		return covered
	}
	calls := commandsIn(e.Words)
	_, asked := matchCalls(ask.Entries, calls)
	if asked || slices.ContainsFunc(calls, func(words []string) bool { return Call{Words: words}.changesZest() }) {
		return shown(e.Words)
	}
	return ""
}

func (e Entry) covers(ask Asklist) string {
	if e.Prefix && leavesCommandOpen(e.Words) {
		return anyCommand
	}
	asking := slices.Concat(ask.Entries, zestChanges)
	for _, words := range commandsIn(e.Words) {
		folded := Entry{Words: withFoldedProgram(words), Prefix: e.Prefix}
		if e.Prefix {
			folded.Words = beforeVerb(folded.Words)
		}
		if at := slices.IndexFunc(asking, func(a Entry) bool { return folded.Matches(withFoldedProgram(a.Words)) }); at >= 0 {
			return shown(asking[at].Words)
		}
	}
	return ""
}

func matchCalls(entries []Entry, calls [][]string) (at int, ok bool) {
	folded := make([]Entry, len(entries))
	for i, e := range entries {
		folded[i] = Entry{Words: withFoldedProgram(e.Words), Prefix: e.Prefix}
	}
	for _, words := range calls {
		if len(words) == 0 {
			continue
		}
		program, args := foldedProgram(words)
		if at := slices.IndexFunc(folded, func(e Entry) bool { return e.names(program, args) }); at >= 0 {
			return at, true
		}
	}
	return 0, false
}

func withFoldedProgram(words []string) []string {
	if len(words) == 0 {
		return words
	}
	program, args := foldedProgram(words)
	return append([]string{program}, args...)
}

func foldedProgram(words []string) (string, []string) {
	program := ProgramKey(words[0])
	rest := words[1:]
	switch program {
	case "git":
		rest = rest[afterGitOptions(rest):]
		if len(rest) > 0 && slices.Contains(gitGroups, rest[0]) {
			rest = withVerbFirst(rest)
		}
	case zestProgram:
		rest = zestSubcommand(rest)
	}
	return program, rest
}

func zestSubcommand(words []string) []string {
	for len(words) > 0 && strings.HasPrefix(words[0], optionMark) && words[0] != "--" {
		option := words[0]
		words = words[1:]
		if option == zestConfigOption && len(words) > 0 {
			words = words[1:]
		}
	}
	return words
}
