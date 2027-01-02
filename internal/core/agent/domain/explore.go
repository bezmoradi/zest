package domain

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"
	"time"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	exploreListed       = 4
	ExploreNeverAsks    = "the explore helper never asks"
	ExploreHelperPrefix = "explore-"
)

type ExploreResult struct {
	Helper  string
	Op      permission.HelperOp
	Refused string
	Answer  string
	Calls   []string
	End     RunEnd
	Limits  Limits
	Took    time.Duration
	Cost    conversation.Spent
}

func ExploreHelperNumber(id string) (int, bool) {
	digits, ok := strings.CutPrefix(id, ExploreHelperPrefix)
	if !ok || digits == "" || digits[0] == '0' {
		return 0, false
	}
	n, err := strconv.Atoi(digits)
	if err != nil || n < 1 {
		return 0, false
	}
	return n, true
}

func CompareExploreHelpers(a, b string) int {
	na, _ := ExploreHelperNumber(a)
	nb, _ := ExploreHelperNumber(b)
	return cmp.Compare(na, nb)
}

func ExploreHelperClosed(id string) string {
	return id + " is closed, so it takes no more questions; ask explore without helper to start a new helper"
}

func ExploreHelperUnknown(id string) string {
	return "there is no explore helper " + id + "; ask explore without helper to start one"
}

func ExploreHelpersClosedNotice(ids []string) string {
	if len(ids) == 1 {
		return "closed the explore helper " + ids[0] + " as the run ended"
	}
	return "closed the explore helpers " + conversation.JoinAnd(ids) + " as the run ended"
}

func (r ExploreResult) Footer() string {
	return fmt.Sprintf("[%s stays open: send it a follow-up with helper %q and a question, and close it with close %q once you have what you need]", r.Helper, r.Helper, r.Helper)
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
	if r.Op == permission.HelperClose {
		return r.Helper + " closed"
	}
	what := r.Helper + " answered"
	if r.End.Reason == EndLimit {
		what = r.Helper + " stopped at " + HelperLimitName(r.End.Limit, r.Limits)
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
	return fmt.Sprintf("[the explore helper stopped at %s before it finished; this is what it found so far]", HelperLimitName(r.End.Limit, r.Limits))
}
