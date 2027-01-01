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
	decision domain.Decision
	action   domain.Action
	pathTrap string
}

type reply struct {
	id     string
	byCall map[string]grant
}

type grants struct {
	mu      sync.Mutex
	byAgent map[string]reply
}

func (g *grants) take(req domain.ApprovalRequest) (grant, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	byCall := g.of(req)
	found, ok := byCall[req.CallID]
	delete(byCall, req.CallID)
	return found, ok
}

func (g *grants) has(req domain.ApprovalRequest, callID string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	_, ok := g.of(req)[callID]
	return ok
}

func (g *grants) add(req domain.ApprovalRequest, more map[string]grant) {
	g.mu.Lock()
	defer g.mu.Unlock()
	maps.Copy(g.of(req), more)
}

func (g *grants) of(req domain.ApprovalRequest) map[string]grant {
	if g.byAgent == nil {
		g.byAgent = map[string]reply{}
	}
	if now, ok := g.byAgent[req.Agent]; !ok || now.id != req.Reply {
		g.byAgent[req.Agent] = reply{id: req.Reply, byCall: map[string]grant{}}
	}
	return g.byAgent[req.Agent].byCall
}

func (p *Policy) granted(req *domain.ApprovalRequest) (domain.Decision, bool) {
	found, ok := p.grants.take(*req)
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
		if !p.batchable(other) || alwaysAsks(other) || p.grants.has(req, other.CallID) {
			continue
		}
		if _, auto := p.automatic(ctx, &other); auto || p.autopilotRuns(other) {
			continue
		}
		if p.autopilotApplies(other) {
			other.Reason = p.hold(other).String()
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
		more[other.CallID] = grant{decision: kept, action: other.Action, pathTrap: other.Shell.PathTrap}
	}
	p.grants.add(req, more)
	decision.Reason = req.Reason
	return decision
}
