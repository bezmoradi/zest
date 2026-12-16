package domain

import (
	"fmt"
	"time"

	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

type HookEvent string

const (
	HookTurnEnd    HookEvent = "turn_end"
	HookBeforeTool HookEvent = "before_tool"
)

const MaxHookSendBacks = 3

type Hook struct {
	Event   HookEvent
	Command []string
	Timeout time.Duration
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
	Truncated   bool
	Output      string
}

func (r HookRun) Ran() bool {
	return r.Status == HookPassed || r.Status == HookFailed
}

func (r HookRun) Describe() string {
	switch r.Status {
	case HookPassed:
		return "passed"
	case HookFailed:
		return fmt.Sprintf("failed: exit code %d", r.ExitCode)
	case HookTimedOut:
		return "couldn't run: timed out after " + FormatDuration(r.Hook.Timeout)
	case HookNotStarted:
		return "couldn't run: its program didn't start"
	case HookKilled:
		return "couldn't run: ended by signal " + r.Signal
	case HookCancelled:
		return "cancelled"
	}
	return "unknown status"
}

func (r HookRun) Warning() string {
	return fmt.Sprintf("warning: %s %s, so the model wasn't sent back to work; fix the hook or its config", r.Hook, r.Describe())
}

func (r HookRun) SendBack(try int) string {
	return fmt.Sprintf("The %s hook %s failed, so Zest sent you back to work (%d of %d). Its result:\n%s",
		r.Hook.Event, r.Hook.Line(), try, MaxHookSendBacks, r.Output)
}

func (r HookRun) Blocked() string {
	return fmt.Sprintf("Not run (denied): %s blocked this call, so it never ran. The hook's result:\n%s", r.Hook, r.Output)
}

func (r HookRun) Detail() string {
	return r.Hook.String() + " " + r.Describe()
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
