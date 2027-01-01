package domain

import (
	"slices"

	"github.com/bezmoradi/zest/internal/core/permission/domain/asks"
)

var losses = []asks.Reason{HoldGitReset, HoldGitClean, HoldGitDiscard, HoldGitStash, HoldGitBranch, HoldDeleteIgnored, HoldDeleteRepository, HoldDeleteCommits}

func LosesWork(hold Hold) bool {
	return slices.Contains(losses, hold.reason)
}

func (s Spot) LostWork(step Step) Hold {
	s.scripts = step.surveys()
	for _, call := range step.Commands {
		if hold := s.lostBy(call); LosesWork(hold) {
			return hold
		}
	}
	return Hold{}
}

func (s Spot) lostBy(call Call) Hold {
	name, args := ProgramKey(call.Words[0]), call.Words[1:]
	switch {
	case name == "git":
		return s.gitHold(args, call)
	case deletesOnly(name, args):
		return s.removedHold(s.fromStart(operands(args), call), removesFolders(name, args), call)
	case name == "find":
		f := readFind(args)
		return s.findDeletesHold(f, s.startedBy(f), call)
	case slices.Contains(fdPrograms, name):
		return s.fdHold(call)
	case name == "rsync":
		return s.syncedHold(args, call)
	}
	return Hold{}
}
