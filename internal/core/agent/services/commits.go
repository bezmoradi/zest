package services

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

type committing struct {
	watched bool
	dir     string
	since   domain.CommitMark
	err     error
}

func (rn *run) watchCommits(a *admittedCall) committing {
	if rn.deps.Commits == nil || a.background || a.prepared.Action.Kind != permission.ActionCommand || a.decision.Source != permission.SourceAutopilot {
		return committing{}
	}
	dir := permission.ApprovalRequest{Action: a.prepared.Action, SessionRoot: rn.cfg.SessionRoot}.RunsIn()
	since, err := rn.deps.Commits.Mark(dir)
	return committing{watched: true, dir: dir, since: since, err: err}
}

func (rn *run) nameCommitted(callID string, c committing) *halt {
	if !c.watched {
		return nil
	}
	added, err := []string(nil), c.err
	if err == nil {
		added, err = rn.deps.Commits.Added(context.WithoutCancel(rn.ctx), c.dir, c.since)
	}
	notice := domain.CommittedSecrets(added, rn.cfg.HiddenKeys())
	if err != nil {
		notice = domain.CommittedUnread(domain.HideKeysInError(err, rn.cfg.HiddenKeys()))
	}
	if notice == "" {
		return nil
	}
	if err := rn.emit(domain.Event{Kind: domain.EventNotice, CallID: callID, Text: notice}); err != nil {
		return &halt{end: outputError(err), rest: domain.NotRunInterrupted}
	}
	return nil
}
