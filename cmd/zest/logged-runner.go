package main

import (
	"context"

	"github.com/bezmoradi/zest/internal/adapters/journals/jsonl"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
)

const journalDeletedNotice = "this session's file was deleted: it goes on, but it can't be opened again"

type deletedWatch struct {
	store   *jsonl.Store
	sink    agentports.EventSink
	logger  contracts.Logger
	session string
	seen    bool
	warned  bool
}

func (w *deletedWatch) check(ctx context.Context, recorded bool) {
	if w.warned {
		return
	}
	saved, err := w.store.Exists(w.session)
	if err != nil {
		w.logger.Error(ctx, "checking the session's file failed", "session", w.session, "error", err.Error())
		return
	}
	w.seen = w.seen || saved || recorded
	if saved || !w.seen {
		return
	}
	w.warned = true
	w.logger.Warn(ctx, "the session's file was deleted while the session was open", "session", w.session)
	if err := w.sink.Emit(agentdomain.Event{Kind: agentdomain.EventNotice, Text: journalDeletedNotice}); err != nil {
		w.logger.Error(ctx, "showing that the session's file was deleted failed", "session", w.session, "error", err.Error())
	}
}

type loggedRunner struct {
	runner  agentports.Runner
	logger  contracts.Logger
	session string
	checks  runChecks
}

func (r loggedRunner) Run(ctx context.Context, prompt agentdomain.Prompt) agentdomain.RunEnd {
	r.logger.Info(ctx, "run started", "session", r.session, "images", len(prompt.Images))
	sendable := r.runner.CanSend(prompt) == nil
	end := r.runner.Run(ctx, prompt)
	return r.ended(ctx, "run ended", end, sendable && end.Unsaved == "")
}

func (r loggedRunner) Retry(ctx context.Context) agentdomain.RunEnd {
	r.logger.Info(ctx, "retry started", "session", r.session)
	return r.ended(ctx, "retry ended", r.runner.Retry(ctx), false)
}

func (r loggedRunner) Wake(ctx context.Context) agentdomain.RunEnd {
	r.logger.Info(ctx, "woken by a watched background shell", "session", r.session)
	return r.ended(ctx, "woken run ended", r.runner.Wake(ctx), false)
}

func (r loggedRunner) WakeRefusal() string {
	return r.runner.WakeRefusal()
}

func (r loggedRunner) Compact(ctx context.Context, focus string) agentdomain.RunEnd {
	r.logger.Info(ctx, "compaction started", "session", r.session)
	end := r.runner.Compact(ctx, focus)
	return r.ended(ctx, "compaction ended", end, end.Reason == agentdomain.EndFinished)
}

func (r loggedRunner) CanRetry() error {
	return r.runner.CanRetry()
}

func (r loggedRunner) CanSend(prompt agentdomain.Prompt) error {
	return r.runner.CanSend(prompt)
}

func (r loggedRunner) CanCompact() error {
	return r.runner.CanCompact()
}

func (r loggedRunner) Steer(prompt agentdomain.Prompt) bool {
	return r.runner.Steer(prompt)
}

type loggedAside struct {
	runner agentports.BuilderAside
	run    loggedRunner
}

func (a loggedAside) BuilderWork() agentdomain.BuilderWork {
	return a.runner.BuilderWork()
}

func (a loggedAside) StopBuilder() bool {
	stopped := a.runner.StopBuilder()
	a.run.logger.Info(context.Background(), "builder stopped by the user", "session", a.run.session, "was_at_work", stopped)
	return stopped
}

func (a loggedAside) ReportRefusal() string {
	return a.runner.ReportRefusal()
}

func (a loggedAside) Report(ctx context.Context) agentdomain.RunEnd {
	a.run.logger.Info(ctx, "woken by the builder's report", "session", a.run.session)
	return a.run.ended(ctx, "the report's run ended", a.runner.Report(ctx), false)
}

func (r loggedRunner) ended(ctx context.Context, what string, end agentdomain.RunEnd, recorded bool) agentdomain.RunEnd {
	logRunEnd(ctx, r.logger, what, r.session, end)
	r.checks.after(ctx, recorded)
	return end
}
