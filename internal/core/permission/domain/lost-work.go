package domain

import (
	"slices"
	"strings"
)

var losses = []string{HoldGitReset, HoldGitClean, HoldGitDiscard, HoldGitStash, HoldGitBranch, HoldDeleteIgnored, HoldDeleteRepository}

func LosesWork(hold string) bool {
	return slices.ContainsFunc(losses, func(loss string) bool { return strings.HasPrefix(hold, loss) })
}

func (s Spot) LostWork(step Step) string {
	s.scripts = step.surveys()
	for _, call := range step.Commands {
		if hold := s.lostBy(call); LosesWork(hold) {
			return hold
		}
	}
	return ""
}

func (s Spot) lostBy(call Call) string {
	name, args := ProgramKey(call.Words[0]), call.Words[1:]
	switch {
	case name == "git":
		return s.gitHold(args, call)
	case deletesOnly(name, args):
		return s.removedHold(operands(args), removesFolders(name, args), call)
	case name == "find":
		f := readFind(args)
		return s.findDeletesHold(f, s.startedBy(f.expr), call)
	case name == "rsync":
		return s.syncedHold(args, call)
	}
	return ""
}
