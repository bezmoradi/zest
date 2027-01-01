package services

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	permissionports "github.com/bezmoradi/zest/internal/core/permission/ports"
)

type agentPanel struct {
	rn         *run
	ctx        context.Context
	stopAll    context.CancelFunc
	helper     helperRun
	calls      string
	label      func(req *permission.ApprovalRequest)
	commandRan func()

	mu       sync.Mutex
	progress domain.PanelProgress
	seq      int
	cancels  map[int]context.CancelFunc
	stopped  map[int]bool
	texts    map[int]string
	limit    domain.LimitKind
	err      error
	denied   []domain.RefusedCall
	ran      []domain.Unasked

	emitMu  sync.Mutex
	emitted int
}

func (rn *run) newPanel(ctx context.Context, stopAll context.CancelFunc, progress domain.PanelProgress) *agentPanel {
	return &agentPanel{rn: rn, ctx: ctx, stopAll: stopAll, progress: progress, cancels: map[int]context.CancelFunc{}, stopped: map[int]bool{}, texts: map[int]string{}}
}

func (p *agentPanel) addRow(kind domain.PanelRowKind, name string) int {
	p.mu.Lock()
	id := len(p.progress.Rows) + 1
	p.progress.Rows = append(p.progress.Rows, domain.PanelRow{ID: id, Kind: kind, Name: name, State: domain.RowRunning, Doing: domain.DoingThinking, Started: time.Now(), Findings: -1})
	snap := p.snapshotLocked()
	p.mu.Unlock()
	p.emit(snap)
	return id
}

func (p *agentPanel) row(id int) domain.PanelRow {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.progress.Rows[id-1]
}

func (p *agentPanel) update(id int, change func(*domain.PanelRow)) {
	p.mu.Lock()
	row := &p.progress.Rows[id-1]
	before := *row
	change(row)
	if *row == before {
		p.mu.Unlock()
		return
	}
	snap := p.snapshotLocked()
	p.mu.Unlock()
	p.emit(snap)
}

func (p *agentPanel) waiting(id int, w conversation.Wait) {
	if domain.ShowsWait(w) {
		p.update(id, func(row *domain.PanelRow) { row.Waiting = domain.NewRetryWait(w) })
	}
}

func (p *agentPanel) snapshotLocked() panelSnapshot {
	p.seq++
	return panelSnapshot{seq: p.seq, progress: p.progress.Clone()}
}

type panelSnapshot struct {
	seq      int
	progress domain.PanelProgress
}

func (p *agentPanel) emit(s panelSnapshot) {
	p.emitMu.Lock()
	defer p.emitMu.Unlock()
	if s.seq <= p.emitted {
		return
	}
	p.emitted = s.seq
	if err := p.rn.emit(domain.Event{Kind: domain.EventPanel, Panel: s.progress}); err != nil {
		p.fail(fmt.Errorf("writing output: %w", err))
	}
}

func (p *agentPanel) fail(err error) {
	p.mu.Lock()
	if p.err == nil {
		p.err = err
	}
	p.mu.Unlock()
	p.stopAll()
}

func (p *agentPanel) usage(id int, u conversation.Usage) {
	rn := p.rn
	p.mu.Lock()
	if err := rn.recordUsage(u); err != nil && p.err == nil {
		p.err = err
	}
	rn.usageMu.Lock()
	rn.budget.AddCost(u)
	total, over := rn.budget.Spent(), rn.budget.OverCost()
	notice := hasPriceNotice(u, rn.budget.LimitsCost()) && !rn.priceNoticeShown
	rn.priceNoticeShown = rn.priceNoticeShown || notice
	rn.usageMu.Unlock()
	row := &p.progress.Rows[id-1]
	row.Cost = row.Cost.Add(u.Spent())
	hit := over && p.limit == domain.LimitNone
	if hit {
		p.limit = domain.LimitCost
	}
	failed := p.err != nil
	snap := p.snapshotLocked()
	p.mu.Unlock()
	p.emitMu.Lock()
	err := rn.emit(domain.Event{Kind: domain.EventUsage, Usage: u, UsageAside: true, RunCost: total})
	if err == nil && notice {
		err = rn.emit(domain.Event{Kind: domain.EventNotice, Text: unpricedNotice(u, rn.budget.LimitsCost())})
	}
	p.emitMu.Unlock()
	p.emit(snap)
	if err != nil {
		p.fail(fmt.Errorf("writing output: %w", err))
	}
	if hit || failed {
		p.stopAll()
	}
}

func (p *agentPanel) guardedAgent(id int, system, brief string, findings *findingsIntake, turn agentTurn) (res agentResult) {
	defer func() {
		if crash := recover(); crash != nil {
			res = agentResult{end: domain.RunEnd{Reason: domain.EndError, Message: fmt.Sprintf("it crashed: %v", crash)}}
		}
	}()
	return p.agent(id, system, brief, findings, turn)
}

func (p *agentPanel) agent(id int, system, brief string, findings *findingsIntake, turn agentTurn) agentResult {
	ctx, cancel := context.WithCancel(p.ctx)
	defer cancel()
	rn := p.rn
	p.mu.Lock()
	p.cancels[id] = cancel
	if p.stopped[id] {
		cancel()
	}
	rn.usageMu.Lock()
	limits := rn.budget.HelperLimits()
	rn.usageMu.Unlock()
	p.mu.Unlock()
	limits.MaxRunCostMicroUSD = 0
	sink := &rowSink{p: p, id: id, findings: findings}
	h := p.helper
	h.approver = labelledApprover{inner: rn.deps.Approver, label: p.label}
	h.sink, h.system, h.limits, h.findings, h.answerBegun = sink, system, limits, findings, turn.begun
	h.parentCallID = p.calls + strconv.Itoa(id)
	h.savedOutput, h.toolRecords = true, true
	inner := rn.helper(h)
	p.await(ctx, id, turn)
	end := inner.Run(ctx, domain.Prompt{Text: brief})
	p.countUnasked(end)
	if end.Reason == domain.EndFinished && findings.missing() {
		findings.reminded = true
		p.update(id, func(row *domain.PanelRow) { row.Doing = domain.DoingThinking })
		findings.reminderEnd = inner.Run(ctx, domain.Prompt{Text: domain.FindingsMissingPrompt()})
		p.countUnasked(findings.reminderEnd)
	}
	return agentResult{text: sink.answer, end: end, limits: limits}
}

type agentTurn struct {
	after <-chan struct{}
	begun func()
}

func (p *agentPanel) await(ctx context.Context, id int, turn agentTurn) {
	if turn.after == nil {
		return
	}
	select {
	case <-turn.after:
		p.update(id, func(row *domain.PanelRow) { row.Doing = domain.DoingThinking })
	case <-ctx.Done():
	}
}

type agentResult struct {
	text   string
	end    domain.RunEnd
	limits domain.Limits
}

func (p *agentPanel) finishAgent(id int, res agentResult, done func(*domain.PanelRow)) {
	p.mu.Lock()
	p.texts[id] = res.text
	stopped := p.stopped[id]
	limited := p.limit != domain.LimitNone
	p.mu.Unlock()
	p.update(id, func(row *domain.PanelRow) {
		row.Ended, row.Doing = time.Now(), ""
		switch {
		case stopped:
			row.State = domain.RowStopped
		case res.end.Reason == domain.EndCancelled && limited:
			row.State, row.Why = domain.RowStopped, "stopped at the run's spending limit"
		case res.end.Reason == domain.EndCancelled:
			row.State = domain.RowStopped
		case res.end.Reason == domain.EndFinished || (res.end.Reason == domain.EndLimit && strings.TrimSpace(res.text) != ""):
			row.State = domain.RowDone
			if res.end.Reason == domain.EndLimit {
				row.Why = "it stopped at " + domain.HelperLimitName(res.end.Limit, res.limits) + ", so its " + row.Kind.Writes() + " is the summary it wrote then"
			}
			done(row)
		case res.end.Reason == domain.EndLimit:
			row.State, row.Why = domain.RowFailed, "stopped at "+domain.HelperLimitName(res.end.Limit, res.limits)
		default:
			row.State, row.Why = domain.RowFailed, res.end.Message
		}
	})
}

func (p *agentPanel) rows() []domain.PanelRow {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.progress.Rows)
}

func (p *agentPanel) countUnasked(end domain.RunEnd) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ran = domain.MergeUnasked(p.ran, end.Unasked)
}

func (p *agentPanel) refuse(call domain.RefusedCall) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.denied = append(p.denied, call)
}

func (p *agentPanel) refused() []domain.RefusedCall {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.denied)
}

func (p *agentPanel) tally(end *domain.PanelEnd) {
	p.mu.Lock()
	defer p.mu.Unlock()
	end.Denied, end.Ran = domain.NeededAnswer(p.denied), p.ran
}

type rowSink struct {
	p        *agentPanel
	id       int
	findings *findingsIntake
	answer   string
	typing   bool
}

func (s *rowSink) Emit(ev domain.Event) error {
	switch ev.Kind {
	case domain.EventUsage:
		s.p.usage(s.id, ev.Usage)
	case domain.EventActionRequested:
		s.typing = false
		asking := "asking to " + requestedCall(ev.Action)
		s.p.update(s.id, func(row *domain.PanelRow) { row.Doing, row.Asking = asking, true })
	case domain.EventDecision:
		s.decided(ev.Action, ev.Decision)
	case domain.EventActionResult:
		s.settled(domain.DoingThinking)
	case domain.EventTextDelta:
		if !s.typing && ev.Text != "" {
			s.typing = true
			s.settled(domain.DoingWriting)
		}
	case domain.EventAssistantText:
		s.answer = s.findings.report(s.answer, ev.Text)
	case domain.EventWaiting:
		s.p.waiting(s.id, ev.Wait)
	}
	return nil
}

func (s *rowSink) decided(a permission.Action, d permission.Decision) {
	switch d.Source {
	case permission.SourceNoChannel, permission.SourceReview:
		if !d.Allowed {
			s.p.refuse(domain.RefusedCall{Call: refusedCall(a), Why: d.Detail})
		}
	case permission.SourceDenyRule:
		s.p.refuse(domain.RefusedCall{Call: refusedCall(a), Why: domain.DeniedBy(d.Detail), ByRule: true})
	}
	switch {
	case d.Allowed:
		if a.Kind == permission.ActionCommand {
			s.p.commandRan()
		}
		s.settled(doingCall(a))
	case d.Source != permission.SourceCancelled:
		text := "asked to " + requestedCall(a) + ": denied (" + string(d.Source) + ")"
		if d.Detail != "" {
			text += ": " + d.Detail
		}
		s.settled(text)
	}
}

func (s *rowSink) settled(doing string) {
	s.p.update(s.id, func(row *domain.PanelRow) { row.Doing, row.Asking = doing, false })
}

func requestedCall(a permission.Action) string {
	switch a.Kind {
	case permission.ActionRead:
		return "read " + a.Read.Shown
	case permission.ActionSearch:
		return "search " + a.Search.Describe(a.Read.Shown)
	case permission.ActionCommand:
		return "run " + a.Command
	}
	return "use " + a.Tool
}

func refusedCall(a permission.Action) string {
	if a.Kind == permission.ActionCommand {
		return a.Command
	}
	return doingCall(a)
}

func doingCall(a permission.Action) string {
	switch a.Kind {
	case permission.ActionRead:
		return "reading " + a.Read.Shown
	case permission.ActionSearch:
		return "searching " + a.Search.Describe(a.Read.Shown)
	case permission.ActionCommand:
		return "running " + a.Command
	}
	return "using " + a.Tool
}

type labelledApprover struct {
	inner permissionports.Approver
	label func(*permission.ApprovalRequest)
}

func (a labelledApprover) Decide(ctx context.Context, req permission.ApprovalRequest) (permission.Decision, error) {
	a.label(&req)
	if later := req.Later; later != nil {
		req.Later = func() []permission.ApprovalRequest {
			out := later()
			for i := range out {
				a.label(&out[i])
			}
			return out
		}
	}
	return a.inner.Decide(ctx, req)
}
