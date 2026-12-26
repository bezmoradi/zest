package services

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

var errNoAgents = errors.New("/agent isn't available here")

func (r *Runner) RunAgent(ctx context.Context, req domain.AgentRequest) domain.ReviewEnd {
	if r.deps.AgentFiles == nil || r.deps.AgentTools == nil || r.deps.Instructions == nil {
		return domain.ReviewEnd{Refused: errNoAgents.Error()}
	}
	file, err := r.deps.AgentFiles.Load(ctx, req.Name)
	if err != nil {
		return domain.ReviewEnd{Refused: err.Error()}
	}
	r.mu.Lock()
	keys := r.cfg.HiddenKeys()
	brief := domain.Prompt{Text: domain.AgentBrief(req.Name, file, req.Task, time.Now())}
	err = domain.CheckPromptSize(brief, r.overheadTokens(), r.deps.Provider.ContextWindow(r.cfg.Model), r.cfg.Model)
	r.mu.Unlock()
	if err != nil {
		return domain.ReviewEnd{Refused: err.Error()}
	}
	rn, err := r.newRun(ctx)
	if err != nil {
		return domain.ReviewEnd{Refused: err.Error()}
	}
	defer r.endActiveRun()
	req.Task = domain.HideKeysInProse(req.Task, keys)
	brief.Text = domain.HideKeysInProse(brief.Text, keys)
	rn.prompt = "/" + domain.AgentCommand + " " + req.Name + " " + req.Task
	end := rn.runAgent(req, file, brief.Text)
	end.RunEnd = rn.finishTask(end.RunEnd)
	end.ExitCode = domain.ExitCodeFor(end.RunEnd)
	return end
}

func (rn *run) runAgent(req domain.AgentRequest, file domain.AgentFile, brief string) (end domain.ReviewEnd) {
	notices := []string{domain.AgentStart(req.Name, file)}
	if len(file.Unused) > 0 {
		notices = append(notices, domain.AgentUnused(req.Name, file.Unused))
	}
	for _, notice := range notices {
		if err := rn.emit(domain.Event{Kind: domain.EventNotice, Text: notice}); err != nil {
			return domain.ReviewEnd{RunEnd: outputError(err)}
		}
	}
	ctx, cancel := context.WithCancel(rn.ctx)
	defer cancel()
	p := rn.newPanel(ctx, cancel, domain.ReviewProgress{Agent: req.Name, Started: time.Now()})
	label := domain.AgentCommand + " " + req.Name
	p.helper = helperRun{tools: rn.deps.AgentTools, instructions: rn.deps.Instructions, loaded: rn.cfg.Instructions, recordedAs: session.AgentOfUser, beforeChange: rn.coverChange, followsMain: true}
	p.calls = "agent-"
	p.label = func(req *permission.ApprovalRequest, _ string) { req.Agent = label }
	p.commandRan = func() {}
	defer func() { p.tally(&end) }()

	id := p.addRow(domain.AgentRow, req.Name)
	res := p.guardedAgent(id, label, domain.AgentSystem(rn.cfg.System, req.Name), brief, nil, agentTurn{})
	p.finishAgent(id, res, func(row *domain.ReviewRow) {
		if strings.TrimSpace(res.text) == "" {
			row.State, row.Why = domain.RowFailed, "it ended without an answer"
		}
	})
	return p.endAgent(req, p.row(id), res)
}

func (rn *run) coverChange() error {
	if !rn.snapshotsOn() {
		return nil
	}
	notice, err := rn.startTask()
	if err != nil {
		return &outputFailure{err}
	}
	if notice != "" {
		if err := rn.emit(domain.Event{Kind: domain.EventNotice, Text: notice}); err != nil {
			return &outputFailure{err}
		}
	}
	return rn.recordTaskBefore(true)
}

func (p *agentPanel) endAgent(req domain.AgentRequest, row domain.ReviewRow, res agentResult) domain.ReviewEnd {
	rn := p.rn
	p.mu.Lock()
	err, limit := p.err, p.limit
	p.mu.Unlock()
	switch {
	case err != nil:
		return domain.ReviewEnd{Reason: domain.EndError, Message: err.Error()}
	case limit != domain.LimitNone:
		end := rn.limitEnd(limit)
		return p.closeAgent(req, domain.ReviewAtLimit, "", domain.AgentStoppedSummary(req.Name, "stopped: "+end.Message), end)
	case rn.ctx.Err() != nil:
		return p.closeAgent(req, domain.ReviewStopped, "", domain.AgentStoppedSummary(req.Name, "was stopped by you"), domain.CancelledEnd())
	case row.State != domain.RowDone:
		end := res.end
		if end.Reason == domain.EndFinished || end.Reason == domain.EndCancelled {
			end = domain.RunEnd{Reason: domain.EndError}
		}
		end.Message = "the agent " + req.Name + " failed: " + cmp.Or(row.Why, "it was stopped")
		return p.closeAgent(req, domain.ReviewFailed, "", end.Message, end)
	}
	answer := strings.TrimSpace(rn.deps.Sanitizer.Prose(domain.HideKeysInProse(res.text, rn.cfg.HiddenKeys())))
	limited, end := "", domain.RunEnd{Reason: domain.EndFinished}
	if res.end.Reason == domain.EndLimit {
		limited, end = row.Why, res.end
		end.Message = "the agent " + req.Name + " stopped at " + domain.HelperLimitName(res.end.Limit, res.limits)
	}
	rn.usageMu.Lock()
	cost := rn.budget.CostMicroUSD()
	rn.usageMu.Unlock()
	closed := p.closeAgent(req, domain.ReviewFinished, answer, domain.AgentSummary(req.Name, limited, time.Since(p.progress.Started), cost), end)
	if closed.Unsaved == "" {
		rn.attachAgent(domain.AgentAnswer{Name: req.Name, Task: req.Task, Text: answer})
	}
	return closed
}

func (p *agentPanel) closeAgent(req domain.AgentRequest, outcome domain.ReviewOutcome, answer, summary string, end domain.RunEnd) domain.ReviewEnd {
	p.mu.Lock()
	p.progress.Outcome, p.progress.Report, p.progress.Summary = outcome, answer, summary
	snap := p.snapshotLocked()
	p.mu.Unlock()
	record := session.Entry{Type: session.RecordAgent, Text: answer, AgentRun: session.AgentRun{Name: req.Name, Task: req.Task, Outcome: string(outcome)}}
	if err := p.rn.record(record); err != nil {
		return domain.ReviewEnd{RunEnd: journalEnd(err)}
	}
	p.emit(snap)
	p.mu.Lock()
	err := p.err
	p.mu.Unlock()
	if err != nil {
		return domain.ReviewEnd{Reason: domain.EndError, Message: fmt.Sprintf("showing the agent's answer: %v", err)}
	}
	return domain.ReviewEnd{RunEnd: end}
}

func (r *Runner) attachAgent(a domain.AgentAnswer) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pendingAgents = append(r.pendingAgents, a)
}

func (r *Runner) agentsNote() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	notes := make([]string, 0, len(r.pendingAgents))
	for _, a := range r.pendingAgents {
		notes = append(notes, a.Attachment())
	}
	return strings.Join(notes, "\n\n")
}
