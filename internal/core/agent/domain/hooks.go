package domain

import (
	"fmt"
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
)

type HookRun struct {
	Hook        Hook
	CallID      string
	Status      HookStatus
	ExitCode    int
	HasExitCode bool
	Signal      string
	NotFound    bool
	Truncated   bool
	Output      string
}

func (r HookRun) Ran() bool {
	return r.Status == HookPassed || r.Status == HookFailed
}

func (r HookRun) Describe() string {
	switch {
	case r.Status == HookPassed:
		return "passed"
	case r.Status == HookFailed:
		return fmt.Sprintf("failed: exit code %d", r.ExitCode)
	case r.Status == HookTimedOut:
		return "couldn't run: timed out after " + FormatDuration(r.Hook.Timeout)
	case r.Status == HookNotStarted && r.NotFound:
		return "couldn't run: its program wasn't found"
	case r.Status == HookNotStarted:
		return "couldn't run: its program couldn't start"
	case r.Status == HookKilled:
		return "couldn't run: ended by signal " + r.Signal
	case r.Status == HookCancelled:
		return "cancelled"
	}
	return "unknown status"
}

func (r HookRun) Summary() string {
	reason := r.firstOutputLine()
	if r.Status != HookFailed || reason == "" {
		return r.Describe()
	}
	return r.Describe() + " · " + reason
}

func (r HookRun) firstOutputLine() string {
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
		return ""
	}
	if line := firstNonBlank(lines[stderrAt], lines[stderrAt+1:]); line != "" {
		return line
	}
	return firstNonBlank(lines[stdoutAt], lines[stdoutAt+1:stderrAt])
}

func firstNonBlank(header string, body []string) string {
	if strings.HasSuffix(header, ": empty") {
		return ""
	}
	for _, line := range body {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func (r HookRun) Warning() string {
	consequence := "the model wasn't sent back to work"
	if r.Hook.Event == HookAfterTool {
		consequence = "nothing checked this call's result"
	}
	return fmt.Sprintf("warning: %s %s, so %s; fix the hook or its config", r.Hook, r.Describe(), consequence)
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

func FormatDuration(d time.Duration) string {
	if d%time.Second == 0 {
		return fmt.Sprintf("%d s", d/time.Second)
	}
	return d.String()
}
