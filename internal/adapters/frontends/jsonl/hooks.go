package jsonl

import (
	"fmt"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
)

var hookStatuses = map[domain.HookStatus]string{
	domain.HookPassed:     "passed",
	domain.HookFailed:     "failed",
	domain.HookTimedOut:   "timed_out",
	domain.HookNotStarted: "not_started",
	domain.HookKilled:     "killed",
	domain.HookCancelled:  "cancelled",
	domain.HookAsked:      "asked",
}

type hookRunRecord struct {
	header
	Event     string   `json:"event"`
	ActionID  string   `json:"action_id,omitempty"`
	Command   []string `json:"command"`
	Status    string   `json:"status"`
	ExitCode  *int     `json:"exit_code,omitempty"`
	Truncated bool     `json:"truncated"`
	Output    string   `json:"output"`
}

func (s *Sink) hookRun(ev domain.Event) error {
	run := ev.Hook
	status, ok := hookStatuses[run.Status]
	if !ok {
		return fmt.Errorf("jsonl: hook run has unknown status %d", run.Status)
	}
	command := make([]string, len(run.Hook.Command))
	for i, a := range run.Hook.Command {
		command[i] = s.exact(a)
	}
	rec := hookRunRecord{
		header:    s.head("hook_run", ev),
		Event:     string(run.Hook.Event),
		ActionID:  s.exact(ev.CallID),
		Command:   command,
		Status:    status,
		Truncated: run.Truncated,
		Output:    s.clean(run.Output),
	}
	if run.HasExitCode {
		code := run.ExitCode
		rec.ExitCode = &code
	}
	return s.write(rec)
}
