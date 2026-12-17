package jsonl

import (
	"errors"
	"fmt"
	"slices"

	"github.com/bezmoradi/zest/internal/core/session/domain"
)

var hookEvents = []string{"turn_end", "before_tool", "after_tool"}

var hookStatuses = []string{
	domain.HookStatusPassed, domain.HookStatusFailed, domain.HookStatusTimedOut,
	domain.HookStatusNotStarted, domain.HookStatusKilled, domain.HookStatusCancelled,
}

func encodeHook(w *wireEntry, e domain.Entry) {
	h := e.Hook
	w.CallID = e.CallID
	if e.Text != "" {
		text := e.Text
		w.Text = &text
	}
	w.Hook = &wireHook{Event: h.Event, Command: h.Command, Status: h.Status, Truncated: h.Truncated, Output: h.Output}
	w.HookID, w.Snapshot = e.HookID, e.Snapshot
	if h.HasExitCode {
		code := h.ExitCode
		w.Hook.ExitCode = &code
	}
}

func decodeHook(w wireEntry, e *domain.Entry) error {
	h := w.Hook
	if h == nil {
		return errors.New("a hook_run record without its hook")
	}
	if !slices.Contains(hookEvents, h.Event) {
		return fmt.Errorf("a hook_run record with an unknown event %q", h.Event)
	}
	if !slices.Contains(hookStatuses, h.Status) {
		return fmt.Errorf("a hook_run record with an unknown status %q", h.Status)
	}
	if len(h.Command) == 0 {
		return errors.New("a hook_run record without its command")
	}
	if w.Text != nil {
		if *w.Text == "" || w.CallID != "" {
			return errors.New("a hook_run record whose text is empty or belongs to a tool call")
		}
		if h.Event != "turn_end" || h.Status != domain.HookStatusFailed {
			return errors.New("a hook_run record with text, which only a failed turn_end hook has")
		}
		e.Text = *w.Text
	}
	e.Hook = domain.HookRecord{Event: h.Event, Command: h.Command, Status: h.Status, Truncated: h.Truncated, Output: h.Output}
	if h.ExitCode != nil {
		e.Hook.ExitCode, e.Hook.HasExitCode = *h.ExitCode, true
	}
	return decodeHookSnapshot(w, e, "hook_run")
}

func decodeHookSnapshot(w wireEntry, e *domain.Entry, record string) error {
	if (w.HookID != "" || w.Snapshot != "") && (e.Hook.Event != "turn_end" || w.CallID != "") {
		return fmt.Errorf("a %s record with a hook_id or snapshot, which only a turn_end hook has", record)
	}
	if w.Snapshot != "" && w.HookID == "" {
		return fmt.Errorf("a %s record with a snapshot but no hook_id", record)
	}
	e.HookID, e.Snapshot = w.HookID, w.Snapshot
	return nil
}

func encodeHookStart(w *wireEntry, e domain.Entry) {
	w.CallID = e.CallID
	w.HookStart = &wireHookStart{Event: e.Hook.Event, Command: e.Hook.Command}
	w.HookID, w.Snapshot = e.HookID, e.Snapshot
}

func decodeHookStart(w wireEntry, e *domain.Entry) error {
	h := w.HookStart
	if h == nil || len(h.Command) == 0 {
		return errors.New("a hook_started record without its hook's command")
	}
	if !slices.Contains(hookEvents, h.Event) {
		return fmt.Errorf("a hook_started record with an unknown event %q", h.Event)
	}
	e.Hook = domain.HookRecord{Event: h.Event, Command: h.Command}
	return decodeHookSnapshot(w, e, "hook_started")
}
