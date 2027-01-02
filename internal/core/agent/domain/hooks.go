package domain

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

type HookEvent string

const (
	HookTurnEnd    HookEvent = "turn_end"
	HookBeforeTool HookEvent = "before_tool"
	HookAfterTool  HookEvent = "after_tool"
)

var HookEvents = []HookEvent{HookTurnEnd, HookBeforeTool, HookAfterTool}

const MaxHookSendBacks = 3

const HookAskCode = 199

const maxHookReason = 500

type Hook struct {
	Event    HookEvent
	Command  []string
	Timeout  time.Duration
	Tools    []string
	Parallel bool
}

func (h Hook) RunsFor(in HookInput) bool {
	return h.Event == in.Event && (len(h.Tools) == 0 || slices.Contains(h.Tools, in.Tool))
}

func (h Hook) Same(other Hook) bool {
	return h.Event == other.Event && h.Timeout == other.Timeout && h.Parallel == other.Parallel && slices.Equal(h.Command, other.Command) && slices.Equal(h.Tools, other.Tools)
}

func (h Hook) String() string {
	return fmt.Sprintf("the %s hook %s", h.Event, h.Line())
}

func (h Hook) Line() string {
	return execution.CommandLine(h.Command)
}

type HookInput struct {
	Event       HookEvent
	SessionID   string
	SessionRoot string
	CallID      string
	Tool        string
	ToolInput   []byte
	Action      permission.Action
	Extension   string
}

type HookStatus int

const (
	HookPassed HookStatus = iota + 1
	HookFailed
	HookTimedOut
	HookNotStarted
	HookKilled
	HookCancelled
	HookAsked
)

type HookRun struct {
	Hook        Hook
	CallID      string
	Status      HookStatus
	ExitCode    int
	HasExitCode bool
	Signal      string
	Why         string
	Truncated   bool
	Output      string
}

func (r HookRun) Ran() bool {
	return r.Status == HookPassed || r.Status == HookFailed || r.Status == HookAsked
}

func (r HookRun) Judged() HookRun {
	if r.Hook.Event == HookBeforeTool && r.Status == HookFailed && r.ExitCode == HookAskCode {
		r.Status = HookAsked
	}
	return r
}

func (r HookRun) Question() string {
	return r.Hook.String() + " " + r.Describe()
}

func (r HookRun) asks() string {
	words := []rune(strings.Join(strings.Fields(strings.Join(r.printed(), " ")), " "))
	switch {
	case len(words) == 0:
		return "asks about this call and gives no reason"
	case len(words) > maxHookReason:
		return "asks: " + string(words[:maxHookReason]) + "…"
	}
	return "asks: " + string(words)
}

func (r HookRun) Describe() string {
	switch r.Status {
	case HookPassed:
		return "passed"
	case HookFailed:
		return fmt.Sprintf("failed: exit code %d", r.ExitCode)
	case HookTimedOut:
		return "couldn't run: timed out after " + FormatDuration(r.Hook.Timeout) + ", the limit in its timeout_seconds"
	case HookNotStarted:
		return "couldn't run: " + r.Why
	case HookKilled:
		return "couldn't run: ended by signal " + r.Signal
	case HookCancelled:
		return "cancelled"
	case HookAsked:
		return r.asks()
	}
	return "unknown status"
}

func (r HookRun) Summary() string {
	printed := r.printed()
	if r.Status != HookFailed || len(printed) == 0 {
		return r.Describe()
	}
	return r.Describe() + " · " + printed[0]
}

func (r HookRun) printed() []string {
	lines := strings.Split(r.Output, "\n")
	stdoutAt, stderrAt := -1, -1
	for i, line := range lines {
		switch {
		case stdoutAt < 0 && IsStreamHeader(line, "stdout"):
			stdoutAt = i
		case stdoutAt >= 0 && IsStreamHeader(line, "stderr"):
			stderrAt = i
		}
	}
	if stdoutAt < 0 || stderrAt < 0 {
		return nil
	}
	if printed := nonBlank(lines[stderrAt], lines[stderrAt+1:]); len(printed) > 0 {
		return printed
	}
	return nonBlank(lines[stdoutAt], lines[stdoutAt+1:stderrAt])
}

func nonBlank(header string, body []string) []string {
	if strings.HasSuffix(header, ": empty") {
		return nil
	}
	var out []string
	for _, line := range body {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func (r HookRun) Warning() string {
	consequence := "the model wasn't sent back to work"
	if r.Hook.Event == HookAfterTool {
		consequence = "nothing checked this call's result"
	}
	fix := "fix the hook or its config"
	if r.Status == HookTimedOut {
		fix = "make the hook faster, or raise that limit in the config file"
	}
	return fmt.Sprintf("warning: %s %s, so %s; %s", r.Hook, r.Describe(), consequence, fix)
}

var printedDenial = regexp.MustCompile(`"(permissionDecision"\s*:\s*"(deny|ask)|decision"\s*:\s*"(block|deny))"`)

func (r HookRun) IgnoredDecision() string {
	if r.Hook.Event != HookBeforeTool || r.Status != HookPassed || !printedDenial.MatchString(r.Output) {
		return ""
	}
	return fmt.Sprintf("warning: %s printed a decision as JSON and exited 0, so the call went on: Zest reads only the exit code, where %d asks the user and any other but 0 blocks the call", r.Hook, HookAskCode)
}

func (r HookRun) NothingToSay() bool {
	return r.Status == HookPassed && r.IgnoredDecision() == ""
}

func (r HookRun) Detail() string {
	return r.Hook.String() + " " + r.Describe()
}

func HookSendBack(failed []HookRun, try int) string {
	return joinHookRuns(failed, "\n\n", func(r HookRun) string {
		return fmt.Sprintf("The %s hook %s failed, so Zest sent you back to work (%d of %d). Its result:\n%s",
			r.Hook.Event, r.Hook.Line(), try, MaxHookSendBacks, r.Output)
	})
}

func HookBlocked(failed []HookRun) string {
	return joinHookRuns(failed, "\n\n", func(r HookRun) string {
		return fmt.Sprintf("Not run (denied): %s blocked this call, so it never ran. The hook's result:\n%s", r.Hook, r.Output)
	})
}

func HookQuestions(asked []HookRun) []string {
	questions := make([]string, len(asked))
	for i, r := range asked {
		questions[i] = r.Question()
	}
	return questions
}

func HookAfterFailed(failed []HookRun) string {
	return joinHookRuns(failed, "\n\n", func(r HookRun) string {
		return fmt.Sprintf("%s failed after this call ran; the call's result above stands. The hook's result:\n%s", r.Hook, r.Output)
	})
}

func HookDetail(failed []HookRun) string {
	return joinHookRuns(failed, "; ", HookRun.Detail)
}

func joinHookRuns(runs []HookRun, sep string, line func(HookRun) string) string {
	parts := make([]string, len(runs))
	for i, r := range runs {
		parts[i] = line(r)
	}
	return strings.Join(parts, sep)
}

func HookLimitEnd(h Hook) RunEnd {
	return RunEnd{
		Reason:  EndError,
		Message: fmt.Sprintf("%s still failed after Zest sent the model back %d times, so the run stops here", h, MaxHookSendBacks),
	}
}

func UnfinishedChecksEnd(unfinished []HookRun) RunEnd {
	return RunEnd{
		Reason:  EndError,
		Message: HookDetail(unfinished) + ", so the run fails: a check that didn't finish hasn't passed",
	}
}

func FormatDuration(d time.Duration) string {
	if d%time.Second == 0 {
		return fmt.Sprintf("%d s", d/time.Second)
	}
	return d.String()
}
