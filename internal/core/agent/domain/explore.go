package domain

import (
	"fmt"
	"strings"
)

const (
	ExploreMaxReplies   = 30
	ExploreMaxToolCalls = 60
	exploreListed       = 4
	ExploreNeverAsks    = "the explore helper never asks"
)

type ExploreResult struct {
	Answer string
	Calls  []string
	End    RunEnd
}

func ExploreSystemPrompt(root string) string {
	var b strings.Builder
	b.WriteString("You are a read-only helper inside Zest, a coding agent in the user's terminal. ")
	b.WriteString("Another model working on the user's task sent you the question in the first message. ")
	fmt.Fprintf(&b, "The project is %s. ", root)
	b.WriteString("Answer the question by looking at the project's files with read and search, the only tools you have: ")
	b.WriteString("you can't change files or run commands, and you read only inside the project. ")
	b.WriteString("Look only as far as the question needs.\n\n")
	b.WriteString("End with one complete answer: the other model sees only your last message, not your tool calls. ")
	b.WriteString("Name the files and line numbers your answer rests on, and say plainly what you couldn't find.")
	return b.String()
}

func ExploreLimits(costLeftMicroUSD int64) Limits {
	return Limits{MaxTurns: ExploreMaxReplies, MaxToolCalls: ExploreMaxToolCalls, MaxRunCostMicroUSD: costLeftMicroUSD}
}

func BeforeToolHooks(hooks []Hook) []Hook {
	var out []Hook
	for _, h := range hooks {
		if h.Event == HookBeforeTool {
			out = append(out, h)
		}
	}
	return out
}

func (r ExploreResult) Summary() string {
	what := "answered"
	if r.End.Reason == EndLimit {
		what = "stopped at " + exploreLimitName(r.End.Limit)
	}
	if len(r.Calls) == 0 {
		return what + " without reading anything"
	}
	shown := r.Calls[:min(len(r.Calls), exploreListed)]
	list := strings.Join(shown, ", ")
	if rest := len(r.Calls) - len(shown); rest > 0 {
		list += fmt.Sprintf(", and %d more", rest)
	}
	calls := "1 call"
	if len(r.Calls) != 1 {
		calls = fmt.Sprintf("%d calls", len(r.Calls))
	}
	return what + " after " + calls + ": " + list
}

func (r ExploreResult) LimitNote() string {
	if r.End.Reason != EndLimit {
		return ""
	}
	return fmt.Sprintf("[the explore helper stopped at %s before it finished; this is what it found so far]", exploreLimitName(r.End.Limit))
}

func exploreLimitName(kind LimitKind) string {
	switch kind {
	case LimitTurns:
		return fmt.Sprintf("its limit of %d replies", ExploreMaxReplies)
	case LimitToolCalls:
		return fmt.Sprintf("its limit of %d tool calls", ExploreMaxToolCalls)
	case LimitCost:
		return "the run's spending limit"
	}
	return "a limit"
}
