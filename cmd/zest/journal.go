package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/journals/jsonl"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	agentservices "github.com/bezmoradi/zest/internal/core/agent/services"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
	sessionports "github.com/bezmoradi/zest/internal/core/session/ports"
)

func newJournalStore(cfg configs.Config, sanitizer contracts.Sanitizer, stderr io.Writer, left func(sessionID string, err error)) (*jsonl.Store, error) {
	store, err := jsonl.NewStore(cfg.Paths.Sessions(), cfg.Paths.Reviews(), cfg.Paths.Originals(), newSnapshots(cfg, always(cfg), left))
	if err != nil {
		return nil, fmt.Errorf("opening the sessions folder: %w", err)
	}
	if warning := store.NetworkWarning(); warning != "" {
		if err := printNotice(stderr, "warning: "+sanitizer.Sanitize(warning)); err != nil {
			return nil, err
		}
	}
	return store, nil
}

func resumeNotes(opened sessionports.Opened, sanitizer contracts.Sanitizer) []string {
	var notes []string
	id := sanitizer.Reveal(opened.Loaded.Header.SessionID)
	if opened.Loaded.DroppedBytes > 0 {
		notes = append(notes, fmt.Sprintf("session %s: drops an incomplete last line (%s) before its next record; a crash or a failed write, such as on a full disk, cut it off",
			id, agentdomain.CountOf(opened.Loaded.DroppedBytes, "byte", "bytes")))
	}
	if hook, ok := opened.Loaded.InterruptedHook(); ok {
		notes = append(notes, fmt.Sprintf("session %s: the %s hook %s was running when Zest stopped; it may still be running, and what it did is unknown",
			id, hook.Event, sanitizer.Sanitize(strings.Join(hook.Command, " "))))
	}
	if opened.Loaded.LastRunInterrupted() {
		notes = append(notes, fmt.Sprintf("session %s: its last run was interrupted before it finished", id))
	}
	return notes
}

const shownActionRunes = 60

func callLabel(e session.Entry, sanitizer contracts.Sanitizer) string {
	what := "a call of the tool " + e.Action.Tool
	switch {
	case e.Action.Kind == session.ActionCommand:
		what = "the command " + `"` + session.FirstLine(e.Action.Command, shownActionRunes) + `"`
	case e.Action.Kind == session.ActionEdit:
		what = "the edit of " + e.Action.Path
	case e.Action.Tool == "":
		what = "a call that was still being prepared"
	}
	return whose(e.ParentCallID, e.Agent) + sanitizer.Reveal(what)
}

func whose(parentCallID, agent string) string {
	switch {
	case agent == session.AgentBuilder:
		return "the builder: "
	case agent == session.AgentOfUser:
		return "an agent of `/agent`: "
	case parentCallID != "":
		return "a `/review` reviewer: "
	}
	return ""
}

func recoveredNotes(opened sessionports.Opened, report session.RecoveryReport, sanitizer contracts.Sanitizer) []string {
	id := sanitizer.Reveal(opened.Loaded.Header.SessionID)
	var notes []string
	for _, e := range report.Recovered {
		if e.Recovery.Pending {
			continue
		}
		notes = append(notes, fmt.Sprintf("session %s: %s: %s%s", id, callLabel(opened.Loaded.Recovered(e), sanitizer), recoveredStatus(e.Recovery.Result), recoveredChanges(e, sanitizer)))
	}
	return notes
}

func printRecovery(opened sessionports.Opened, report session.RecoveryReport, sanitizer contracts.Sanitizer, stderr io.Writer) (bool, error) {
	for _, note := range recoveredNotes(opened, report, sanitizer) {
		if err := printNotice(stderr, note); err != nil {
			return false, err
		}
	}
	b := report.Blocked
	if b == nil {
		return true, nil
	}
	id := sanitizer.Reveal(opened.Loaded.Header.SessionID)
	var msg strings.Builder
	fmt.Fprintf(&msg, "zest: session %s: %sthis command may still be running in process group %d:\n", id, whose(b.ParentCallID, b.Agent), b.Launch.PGID)
	for line := range strings.SplitSeq(sanitizer.Reveal(b.Action.Command), "\n") {
		fmt.Fprintf(&msg, "    %s\n", line)
	}
	if b.Identity == "unconfirmed" {
		msg.WriteString("zest: that process group still exists, but Zest can't confirm it is the same process: its leader is gone or was started at another time.\n")
	}
	msg.WriteString("zest: Zest didn't stop it and ran nothing. Resume this session interactively to wait for it, stop it, or carry on with its outcome unknown.\n")
	if _, err := io.WriteString(stderr, msg.String()); err != nil {
		return false, fmt.Errorf("writing a notice to stderr: %w", err)
	}
	return false, nil
}

func emitRecovered(sink agentports.EventSink, report session.RecoveryReport) error {
	for _, e := range report.Recovered {
		if e.Recovery.Pending {
			continue
		}
		call := agentdomain.RecoveredCall{CallID: e.CallID, ParentCallID: e.ParentCallID}
		switch r := e.Recovery.Result; r.Status {
		case session.ResultCompleted:
			call.Status = agentdomain.RecoveryCompleted
		case session.ResultNotRun:
			call.Status, call.NotRun = agentdomain.RecoveryNotRun, r.NotRun
		case session.ResultOutcomeUnknown:
			call.Status = agentdomain.RecoveryOutcomeUnknown
		default:
			return fmt.Errorf("call %s was recovered with the unexpected status %q", e.CallID, r.Status)
		}
		if err := sink.Emit(agentdomain.Event{Kind: agentdomain.EventRecovery, Recovery: call}); err != nil {
			return fmt.Errorf("writing output: %w", err)
		}
	}
	return nil
}

func emitBlocked(sink agentports.EventSink, opened sessionports.Opened, report session.RecoveryReport) error {
	h := opened.Loaded.Header
	info := agentdomain.SessionInfo{ID: h.SessionID, Model: opened.Loaded.Model(), Provider: h.Provider, Root: h.Root, ZestVersion: zestVersion}
	if err := sink.Emit(agentdomain.Event{Kind: agentdomain.EventSessionStarted, Session: info}); err != nil {
		return fmt.Errorf("writing output: %w", err)
	}
	if err := emitRecovered(sink, report); err != nil {
		return err
	}
	b := report.Blocked
	running := agentdomain.RecoveredCall{CallID: b.CallID, ParentCallID: b.ParentCallID, Status: agentdomain.RecoveryStillRunning, PGID: b.Launch.PGID}
	if err := sink.Emit(agentdomain.Event{Kind: agentdomain.EventRecovery, Recovery: running}); err != nil {
		return fmt.Errorf("writing output: %w", err)
	}
	end := agentdomain.RunEnd{
		Reason:   agentdomain.EndError,
		ExitCode: agentdomain.ExitError,
		Message:  fmt.Sprintf("the command of call %s may still be running in process group %d; Zest ran nothing", b.CallID, b.Launch.PGID),
	}
	if err := sink.Emit(agentdomain.Event{Kind: agentdomain.EventRunEnd, End: end}); err != nil {
		return fmt.Errorf("writing output: %w", err)
	}
	return nil
}

func recoveredChanges(e session.Entry, sanitizer contracts.Sanitizer) string {
	r := e.Recovery
	switch {
	case r.ChangedUnknown != "":
		return "; Zest couldn't snapshot the project to see what it changed: " + sanitizer.Reveal(r.ChangedUnknown)
	case e.Snapshot == "":
		return ""
	case len(r.Changed) == 0:
		return "; no file in the project changed since its task started"
	}
	return "; files changed since its task started: " + sanitizer.Reveal(strings.Join(r.Changed, ", "))
}

func recoveredStatus(r session.Result) string {
	if r.Status == session.ResultOutcomeUnknown {
		return "outcome unknown; it may have run"
	}
	if r.Status == session.ResultNotRun {
		return "not run (" + r.NotRun + ")"
	}
	return string(r.Status)
}

func snapshotSettings(cfg configs.Config, autopilot, readOnly bool) []session.Setting {
	settings := []session.Setting{
		{Name: "model", Value: cfg.Model},
		{Name: "provider", Value: cfg.Provider},
		{Name: "base_url", Value: cfg.BaseURL},
		{Name: "max_output_tokens", Value: strconv.Itoa(cfg.MaxOutputTokens)},
		{Name: "max_turns", Value: snapshotLimit(cfg.MaxTurns)},
		{Name: "max_tool_calls", Value: snapshotLimit(cfg.MaxToolCalls)},
		{Name: "max_run_cost_usd", Value: snapshotCost(cfg.MaxRunCostMicroUSD)},
		{Name: "shell", Value: cfg.Shell},
		{Name: "shell_timeout", Value: cfg.ShellTimeout.String()},
		{Name: "max_output_bytes", Value: strconv.Itoa(cfg.MaxOutputBytes)},
		{Name: "retention_days", Value: snapshotRetention(cfg.RetentionDays)},
		{Name: "compaction", Value: cfg.Compaction},
		{Name: "compact_at_tokens", Value: strconv.Itoa(cfg.CompactAtTokens)},
	}
	if cfg.Effort != "" {
		settings = append(settings, session.Setting{Name: "effort", Value: cfg.Effort})
	}
	return append(settings,
		session.Setting{Name: session.ReadOnlySetting, Value: strconv.FormatBool(readOnly)},
		session.Setting{Name: "autopilot", Value: strconv.FormatBool(autopilot)},
	)
}

func applyRetention(ctx context.Context, sessions sessionports.Sessions, cfg configs.Config, keep string, logger contracts.Logger, stderr io.Writer) error {
	retained, err := sessions.Retain(keep)
	for _, id := range retained.Orphans {
		logger.Info(ctx, "files of a session with no journal deleted", "session", id)
		err = errors.Join(err, removeTrace(cfg.Paths, id))
	}
	for _, id := range retained.Deleted {
		logger.Info(ctx, "session deleted by retention", "session", id, "retention_days", cfg.RetentionDays)
		err = errors.Join(err, removeTrace(cfg.Paths, id))
	}
	if err != nil {
		return printNotice(stderr, fmt.Sprintf("warning: retention: %v", err))
	}
	return nil
}

func withJournalClosed(journal sessionports.Journal, err error) error {
	if cerr := journal.Close(); cerr != nil {
		return errors.Join(err, fmt.Errorf("closing the session journal: %w", cerr))
	}
	return err
}

func closeJournalInto(journal sessionports.Journal, code *int, err *error) {
	*err = withJournalClosed(journal, *err)
	if *err != nil && *code == agentdomain.ExitSuccess {
		*code = agentdomain.ExitError
	}
}

func closeRunnerInto(runner *agentservices.Runner, code *int, err *error) {
	if cerr := runner.Close(); cerr != nil {
		*err = errors.Join(*err, fmt.Errorf("closing the session: %w", cerr))
	}
	if *err != nil && *code == agentdomain.ExitSuccess {
		*code = agentdomain.ExitError
	}
}

func closeJournal(ctx context.Context, journal sessionports.Journal, logger contracts.Logger) {
	if err := journal.Close(); err != nil {
		logger.Error(ctx, "closing the session journal failed", "error", err.Error())
	}
}

func snapshotLimit(n int) string {
	if n == 0 {
		return "off"
	}
	return strconv.Itoa(n)
}

func snapshotCost(microUSD int64) string {
	if microUSD == 0 {
		return "off"
	}
	return conversation.FormatDollars(microUSD)
}

func snapshotRetention(days int) string {
	if days == 0 {
		return "unset"
	}
	return strconv.Itoa(days)
}
