package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/journals/jsonl"
	"github.com/bezmoradi/zest/internal/adapters/shells/local"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/contracts"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
	sessionports "github.com/bezmoradi/zest/internal/core/session/ports"
	sessionservices "github.com/bezmoradi/zest/internal/core/session/services"
)

type resumed struct {
	header  session.Header
	journal sessionports.Journal
	loaded  session.Loaded
}

func newJournalStore(paths configs.Paths, sanitizer contracts.Sanitizer, stderr io.Writer) (*jsonl.Store, error) {
	store, err := jsonl.NewStore(paths.Sessions())
	if err != nil {
		return nil, err
	}
	if warning := store.NetworkWarning(); warning != "" {
		_, _ = fmt.Fprintf(stderr, "zest: warning: %s\n", sanitizer.Sanitize(warning))
	}
	return store, nil
}

func openForResume(store sessionports.JournalStore, opts options, cwd string) (resumed, int, error) {
	id := opts.resume
	if opts.cont {
		latest, err := sessionservices.Latest(store, cwd)
		if errors.Is(err, session.ErrNotFound) {
			return resumed{}, agentdomain.ExitError, fmt.Errorf("no session to continue for %s", cwd)
		}
		if err != nil {
			return resumed{}, agentdomain.ExitError, err
		}
		id = latest
	}
	if !session.ValidSessionID(id) {
		return resumed{}, agentdomain.ExitUsage, usageError{fmt.Sprintf("%q is not a valid session ID", id)}
	}
	loaded, journal, err := store.Open(id)
	if err != nil {
		return resumed{}, agentdomain.ExitError, err
	}
	header := loaded.Header
	if opts.model != "" && opts.model != header.Model {
		_ = journal.Close()
		return resumed{}, agentdomain.ExitUsage, usageError{fmt.Sprintf(
			"session %s uses the model %s, and a session's model is fixed, so --model %s can't be used to resume it",
			id, header.Model, opts.model)}
	}
	return resumed{header: header, journal: journal, loaded: loaded}, agentdomain.ExitSuccess, nil
}

func recoverSession(ctx context.Context, r resumed, sanitizer contracts.Sanitizer, stderr io.Writer) (sessionservices.RecoveryReport, bool, error) {
	id := sanitizer.Reveal(r.header.SessionID)
	if r.loaded.DroppedBytes > 0 {
		_, _ = fmt.Fprintf(stderr, "zest: session %s: dropped an incomplete last line (%d bytes), which a crash cut off while it was being written\n", id, r.loaded.DroppedBytes)
	}
	report, err := sessionservices.Recover(ctx, sessionservices.RecoveryConfig{
		Journal:   r.journal,
		Inspector: local.NewInspector(0),
	}, r.loaded.Entries)
	if err != nil {
		return report, false, fmt.Errorf("recovering session %s: %w", id, err)
	}
	for _, e := range report.Recovered {
		if e.Recovery.Pending {
			continue
		}
		_, _ = fmt.Fprintf(stderr, "zest: session %s: call %s: %s\n", id, sanitizer.Reveal(e.CallID), recoveredStatus(e.Recovery.Result))
	}
	if b := report.Blocked; b != nil {
		var msg strings.Builder
		fmt.Fprintf(&msg, "zest: session %s: the command of call %s may still be running in process group %d:\n", id, sanitizer.Reveal(b.CallID), b.Launch.PGID)
		for line := range strings.SplitSeq(sanitizer.Reveal(b.Action.Command), "\n") {
			fmt.Fprintf(&msg, "    %s\n", line)
		}
		if b.Identity == "unconfirmed" {
			msg.WriteString("zest: that process group still exists, but Zest can't confirm it is the same process: its leader is gone or was started at another time.\n")
		}
		msg.WriteString("zest: Zest didn't stop it and ran nothing. Resume this session interactively to wait for it, stop it, or carry on with its outcome unknown.\n")
		_, _ = io.WriteString(stderr, msg.String())
		return report, false, nil
	}
	return report, true, nil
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

func configSnapshot(cfg configs.Config, yes bool) session.Entry {
	settings := []session.Setting{
		{Name: "model", Value: cfg.Model},
		{Name: "provider", Value: cfg.Provider},
		{Name: "base_url", Value: redactURL(cfg.BaseURL)},
		{Name: "max_output_tokens", Value: strconv.Itoa(cfg.MaxOutputTokens)},
		{Name: "max_turns", Value: strconv.Itoa(cfg.MaxTurns)},
		{Name: "max_tool_calls", Value: strconv.Itoa(cfg.MaxToolCalls)},
		{Name: "max_run_cost_usd", Value: agentdomain.FormatMicroUSD(cfg.MaxRunCostMicroUSD)},
		{Name: "shell", Value: cfg.Shell},
		{Name: "shell_timeout", Value: cfg.ShellTimeout.String()},
		{Name: "max_output_bytes", Value: strconv.Itoa(cfg.MaxOutputBytes)},
		{Name: "retention_days", Value: strconv.Itoa(cfg.RetentionDays)},
		{Name: "yes", Value: strconv.FormatBool(yes)},
	}
	return session.Entry{Type: session.RecordConfigSnapshot, Config: settings}
}

func redactURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "(not a valid URL)"
	}
	if u.User != nil {
		u.User = url.User("redacted")
	}
	if u.RawQuery != "" {
		u.RawQuery = "redacted"
	}
	u.Fragment = ""
	return u.String()
}

func applyRetention(ctx context.Context, store sessionports.JournalStore, cfg configs.Config, keep string, logger contracts.Logger, stderr io.Writer) {
	deleted, err := sessionservices.Retain(store, cfg.RetentionDays, time.Now(), keep)
	for _, id := range deleted {
		logger.Info(ctx, "session deleted by retention", "session", id, "retention_days", cfg.RetentionDays)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "zest: warning: retention: %v\n", err)
	}
}
