package domain

import (
	"slices"
	"strings"
)

const positionalNames = "0123456789@*"

type Listed struct {
	Name   string
	Text   bool
	Stages [][]string
}

func ListedText(written string, stages [][]string) Listed {
	return Listed{Name: inputQuotes.Replace(written), Text: true, Stages: stages}
}

func (l Listed) Key() string {
	var b strings.Builder
	b.WriteString(l.Name)
	for _, stage := range l.Stages {
		b.WriteString("\n" + strings.Join(stage, "\x02"))
	}
	return b.String()
}

func (l Listed) below(target string) (rest string, starts bool) {
	bare := inputQuotes.Replace(Written(target))
	if l.Text {
		return strings.CutPrefix(bare, l.Name)
	}
	name, opens := strings.CutPrefix(bare, "$")
	name, braced := strings.CutPrefix(name, "{")
	switch {
	case !opens || name == "":
		return "", false
	case l.Name != PositionalValues:
		if name, starts = strings.CutPrefix(name, l.Name); !starts || name != "" && isNameRune(rune(name[0])) {
			return "", false
		}
	case strings.IndexByte(positionalNames, name[0]) < 0:
		return "", false
	default:
		name = name[1:]
	}
	if braced {
		_, name, starts = strings.Cut(name, "}")
		return name, starts
	}
	return name, true
}

func (l Listed) isIn(word string) bool {
	if l.Text {
		return strings.Contains(inputQuotes.Replace(Written(word)), l.Name)
	}
	return NamesVariable(word, l.Name)
}

func (c Context) startingAtFound(target string) (string, bool) {
	if strings.HasPrefix(inputQuotes.Replace(Written(target)), foundPath) {
		return target, true
	}
	for _, l := range c.Listed {
		if l.Stages != nil {
			continue
		}
		if rest, starts := l.below(target); starts {
			return foundPath + rest, true
		}
	}
	return "", false
}

func (c Context) passes(args []string, upstream [][]string) Context {
	var given []Listed
	for _, l := range c.Listed {
		if slices.ContainsFunc(args, l.isIn) {
			given = append(given, Listed{Name: PositionalValues, Stages: l.Stages})
		}
	}
	if c.Found && slices.ContainsFunc(args, func(arg string) bool { return strings.HasPrefix(Written(arg), foundPath) }) {
		given = append(given, Listed{Name: PositionalValues})
	}
	if len(upstream) > 0 {
		if len(c.Replaced) == 0 || slices.ContainsFunc(args, c.HoldsReplaced) {
			given = append(given, Listed{Name: PositionalValues, Stages: upstream})
		}
		for _, text := range c.Replaced {
			given = append(given, Listed{Name: text, Text: true, Stages: upstream})
		}
	}
	c.Listed = slices.Concat(c.Listed, given)
	return c
}

func (s Spot) changedListHold(targets []string, listed []Listed, call Call) Hold {
	for _, l := range listed {
		if l.Stages == nil {
			continue
		}
		for _, target := range targets {
			rest, starts := l.below(target)
			if !starts {
				continue
			}
			if hold := s.changedListedHold(foundPath+rest, l, call); hold.Asks() {
				return hold
			}
		}
	}
	return Hold{}
}

func (s Spot) changedListedHold(target string, l Listed, call Call) Hold {
	key := l.Key() + "\x00" + target + call.Key()
	if hold, judged := s.lists[key]; judged {
		return hold
	}
	hold := Hold{}
	switch list, known := s.listedFiles(l.Stages); {
	case known && list.unclear:
		if hold = s.hold(HoldFoundChange, shown(l.Stages[0])); !hold.Asks() {
			hold = s.startWritesHold(target, list.find.starts, call)
		}
	case known:
		if hold = s.startWritesHold(target, list.find.starts, call); !hold.Asks() {
			hold = s.changedInGitHold(list, call)
		}
	}
	s.lists[key] = hold
	return hold
}

func (s Spot) fedListed(args []string, call Call) ([]string, []Listed) {
	if call.Args.Kind == InputNone || len(call.Upstream) == 0 {
		return args, call.Listed
	}
	listed := slices.Clone(call.Listed)
	if len(call.Replaced) == 0 {
		return append(slices.Clone(args), foundPath), append(listed, Listed{Name: foundPath, Text: true, Stages: call.Upstream})
	}
	for _, text := range call.Replaced {
		listed = append(listed, Listed{Name: text, Text: true, Stages: call.Upstream})
	}
	return args, listed
}

func (s Spot) listedHold(name string, call Call) Hold {
	if name == keepsContent {
		return Hold{}
	}
	args, listed := s.fedListed(call.Words[1:], call)
	if len(listed) == 0 {
		return Hold{}
	}
	return s.changedListHold(slices.Collect(changedTargets(name, args)), listed, call)
}
