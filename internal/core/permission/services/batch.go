package services

import (
	"context"
	"maps"
	"sync"
	"time"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
)

const batchJudging = 2 * time.Second

type grant struct {
	reply    string
	decision domain.Decision
	action   domain.Action
	pathTrap string
}

type grants struct {
	mu     sync.Mutex
	byCall map[string]grant
}

func (g *grants) take(reply, callID string) (grant, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.dropOthers(reply)
	found, ok := g.byCall[callID]
	delete(g.byCall, callID)
	return found, ok
}

func (g *grants) has(reply, callID string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.dropOthers(reply)
	_, ok := g.byCall[callID]
	return ok
}

func (g *grants) add(reply string, more map[string]grant) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.dropOthers(reply)
	if g.byCall == nil {
		g.byCall = make(map[string]grant, len(more))
	}
	maps.Copy(g.byCall, more)
}

func (g *grants) dropOthers(reply string) {
	maps.DeleteFunc(g.byCall, func(_ string, found grant) bool { return found.reply != reply })
}

func (p *Policy) granted(req *domain.ApprovalRequest) (domain.Decision, bool) {
	found, ok := p.grants.take(req.Reply, req.CallID)
	if !ok {
		return domain.Decision{}, false
	}
	if !found.decision.Allowed {
		return found.decision, true
	}
	if found.action == req.Action && found.pathTrap == req.Shell.PathTrap && p.batchable(*req) {
		return found.decision, true
	}
	req.Notice = domain.BatchChangedNotice
	return domain.Decision{}, false
}

func (p *Policy) batch(ctx context.Context, req domain.ApprovalRequest) []domain.ApprovalRequest {
	if !p.batchable(req) || req.Later == nil || alwaysAsks(req) {
		return nil
	}
	judging, stop := context.WithTimeout(ctx, batchJudging)
	defer stop()
	var out []domain.ApprovalRequest
	for _, other := range req.Later() {
		other.Shell = p.classify(judging, other)
		if judging.Err() != nil {
			break
		}
		other.Offer, other.Notice, other.Reason, other.Later, other.Batch = domain.Offer{}, "", "", nil, nil
		if !p.batchable(other) || alwaysAsks(other) || p.grants.has(req.Reply, other.CallID) {
			continue
		}
		if _, auto := p.automatic(ctx, &other); auto || p.autopilotRuns(other) {
			continue
		}
		if other.Autopilot && !p.cfg.RootHoldsHome {
			other.Reason = p.hold(other)
		}
		if other.Reason == "" {
			other.Reason = p.reason(other)
		}
		other.Reason = p.namingWhatRunsIt(judging, other)
		out = append(out, other)
	}
	return out
}

func (p *Policy) answerBatch(req domain.ApprovalRequest, allowed bool) domain.Decision {
	decision := domain.Decision{Allowed: allowed, Source: domain.SourceUser, Detail: domain.BatchDetail(allowed, len(req.Batch)+1)}
	more := make(map[string]grant, len(req.Batch))
	for _, other := range req.Batch {
		kept := decision
		kept.Reason = other.Reason
		more[other.CallID] = grant{reply: req.Reply, decision: kept, action: other.Action, pathTrap: other.Shell.PathTrap}
	}
	p.grants.add(req.Reply, more)
	decision.Reason = req.Reason
	return decision
}
