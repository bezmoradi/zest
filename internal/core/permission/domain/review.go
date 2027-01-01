package domain

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"
)

const (
	ReviewUnread  = "Zest can't read all of it, and a review runs only what Zest can read: write it more simply, as plain commands"
	refusedSecret = "a file whose name looks secret"
	refusedKept   = "it can change Zest's own files, its program or your `~/.agents`"
	refusedOwn    = "it names, searches or takes as input Zest's own config and state folders, which a review doesn't read"
	refusedAway   = "outside the project, which a review in read-only mode doesn't read"
)

type ReviewAccess int

const (
	NoReview ReviewAccess = iota
	ReviewRunsCommands
	ReviewReadsOnly
)

func (a Action) RefusedInReview(access ReviewAccess, s Survey) string {
	switch a.Kind {
	case ActionCommand:
		return cmp.Or(s.ReviewRefusal, s.ReviewAsks)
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

func (s Survey) ReviewRefuses(ask Asklist, spot Spot, filledIn bool) (refused, asks string) {
	if s.unreadAnywhere() {
		return ReviewUnread, ""
	}
	spot.filledIn = filledIn
	spot.renamed = s.Any(func(step Step) bool {
		return slices.ContainsFunc(step.Commands, func(call Call) bool { return slices.Contains(commandChangers, ProgramKey(call.Words[0])) })
	})
	spot.namedOwn = filledIn && spot.guarding(spot.Places.Own).namesKeptIn(s)
	spot.named = spot.namedOwn || filledIn && spot.guarding(spot.Places.Program, spot.Places.Agents).namesKeptIn(s)
	if why := cmp.Or(spot.changesZest(s)); why != "" {
		return why, ""
	}
	if filledIn && s.Any(func(step Step) bool { return spot.hidesCommand(step, ask) }) || spot.ranOut() {
		return ReviewUnread, ""
	}
	return "", s.askedFor(ask, filledIn)
}

func (s Survey) unreadAnywhere() bool {
	all := slices.Collect(s.all())
	some := func(marked func(one Survey) bool) bool { return slices.ContainsFunc(all, marked) }
	return some(func(one Survey) bool { return one.Unreadable || one.TooDeep || one.Exhausted }) ||
		some(func(one Survey) bool { return one.HoldsText }) && some(func(one Survey) bool { return one.EvaluatesText })
}

func (s Survey) askedFor(ask Asklist, filledIn bool) string {
	why := ""
	s.Any(func(step Step) bool {
		why = ask.why(step.Words())
		if why == "" && filledIn && slices.ContainsFunc(step.Commands, func(call Call) bool {
			return slices.ContainsFunc(ask.Entries, func(e Entry) bool { return e.mayCover(call) })
		}) {
			why = ReviewUnread
		}
		return why != ""
	})
	return why
}

func (s Spot) hidesCommand(step Step, ask Asklist) bool {
	s.scripts = step.surveys()
	return slices.ContainsFunc(step.Scripts, func(script Script) bool { return script.Unread }) || slices.ContainsFunc(step.Commands, func(call Call) bool {
		program := call.Words[0]
		_, name := filepath.Split(inputQuotes.Replace(Written(program)))
		hidden := len(ask.Entries) > 0 || name == "" || strings.ContainsAny(name, expansionChars+")}")
		return Unread(program) && hidden && !call.scriptOfUV() || slices.Contains(slices.Concat(shells, sourcers, folderChangers), ProgramKey(program)) && s.commandHold(ProgramKey(program), call).Asks()
	})
}

func (e Entry) mayCover(call Call) bool {
	listed, words := withFoldedProgram(e.Words), withFoldedProgram(call.Words)
	if Unread(call.Words[0]) && !call.scriptOfUV() {
		return true
	}
	if len(listed) == 0 || listed[0] != words[0] {
		return false
	}
	for i, word := range words[1:] {
		if i+1 >= len(listed) {
			return false
		}
		if Unread(word) {
			return true
		}
		if word != listed[i+1] {
			return false
		}
	}
	return len(words) <= len(listed) && call.Args.Kind != InputNone && call.Args.Text == ""
}

func (s Spot) changesZest(read Survey) (changes, reads string) {
	for _, step := range read.Steps {
		for _, call := range step.Commands {
			if hold := s.reachedZestHold(call); hold.Asks() {
				return hold.Why(), ""
			}
			changes, readsHere := s.keptHold(call, step)
			if changes != "" {
				return changes, ""
			}
			reads = cmp.Or(reads, readsHere)
		}
		for _, inner := range step.Inner {
			changes, readsInside := s.changesZest(inner)
			if changes != "" {
				return changes, ""
			}
			reads = cmp.Or(reads, readsInside)
		}
	}
	taken := func(spot Spot, w Write) bool {
		return spot.named && Unread(w.Path) || slices.ContainsFunc(spot.braced(w.Path), func(path string) bool {
			return spot.spellsKept(path) || spot.reachesKept(path, w.Place, w.Globs)
		})
	}
	for _, w := range read.Writes {
		if taken(s.guarding(s.Places.Own, s.Places.Program, s.Places.Agents), w) {
			return about(refusedKept, Tilde(w.Path, s.Places.Home)), ""
		}
	}
	s.named = s.namedOwn
	for _, w := range read.Reads {
		if taken(s.guarding(s.Places.Own), w) {
			reads = cmp.Or(reads, about(refusedOwn, Tilde(w.Path, s.Places.Home)))
		}
	}
	return "", reads
}
