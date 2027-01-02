package domain

import "slices"

const (
	ReviewUnread  = "Zest can't read all of it, and a review runs only what Zest can read: write it more simply, as plain commands"
	refusedSecret = "a file whose name looks secret"
	refusedAgents = "it names your `~/.agents` folder, which a review doesn't touch"
	refusedAway   = "outside the project, which a review in read-only mode doesn't read"
)

type ReviewAccess int

const (
	NoReview ReviewAccess = iota
	ReviewRunsCommands
	ReviewReadsOnly
)

func (a Action) RefusedInReview(access ReviewAccess, s Survey, ask Asklist) string {
	switch a.Kind {
	case ActionCommand:
		return s.refusedInReview(ask)
	case ActionRead, ActionSearch:
		switch {
		case a.Read.Secret():
			return refusedSecret
		case access == ReviewReadsOnly && a.Read.Location == LocationOutside:
			return refusedAway
		}
		return ""
	}
	return "a review has no such tool"
}

func (s Survey) refusedInReview(ask Asklist) string {
	switch {
	case s.unread():
		return ReviewUnread
	case s.AlwaysAsks != "":
		return s.AlwaysAsks
	case s.NamesAgents:
		return refusedAgents
	case s.Any(func(step Step) bool { return step.hides(ask) }):
		return ReviewUnread
	}
	return ""
}

func (s Survey) unread() bool {
	return s.Unreadable || s.TooDeep || s.Exhausted || slices.ContainsFunc(s.Startups, hidesText) || slices.ContainsFunc(s.Steps, func(step Step) bool { return slices.ContainsFunc(step.Inner, Survey.unread) })
}

func (s Step) hides(ask Asklist) bool {
	return s.Unseen || slices.ContainsFunc(s.Scripts, func(script Script) bool { return script.Unread }) || slices.ContainsFunc(s.Commands, func(call Call) bool {
		return Unread(call.Words[0]) || slices.ContainsFunc(ask.Entries, func(e Entry) bool { return e.mayCover(call) })
	})
}

func (e Entry) mayCover(call Call) bool {
	listed, words := withFoldedProgram(e.Words), withFoldedProgram(call.Words)
	if len(listed) == 0 || listed[0] != words[0] {
		return false
	}
	for i, word := range words[1:] {
		switch {
		case i+1 >= len(listed):
			return false
		case Unread(word):
			return true
		case word != listed[i+1]:
			return false
		}
	}
	return len(words) <= len(listed) && call.Args.unseen()
}
