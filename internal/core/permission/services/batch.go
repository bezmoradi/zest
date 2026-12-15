package services

import (
	"context"
	"maps"
	"sync"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
)

type grant struct {
	decision domain.Decision
	action   domain.Action
	pathTrap string
}

type grants struct {
	mu     sync.Mutex
	byCall map[string]grant
}

func (g *grants) take(callID string) (grant, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	found, ok := g.byCall[callID]
	delete(g.byCall, callID)
	return found, ok
}

func (g *grants) has(callID string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	_, ok := g.byCall[callID]
	return ok
}

func (g *grants) add(more map[string]grant) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.byCall == nil {
		g.byCall = make(map[string]grant, len(more))
	}
	maps.Copy(g.byCall, more)
}

func (p *Policy) granted(req *domain.ApprovalRequest) (domain.Decision, bool) {
	found, ok := p.grants.take(req.CallID)
	if !ok {
		return domain.Decision{}, false
	}
	if !found.decision.Allowed {
		return found.decision, true
	}
	if found.action == req.Action && found.pathTrap == req.Shell.PathTrap && req.Batchable() {
		return found.decision, true
	}
	req.Notice = domain.BatchChangedNotice
	return domain.Decision{}, false
}

func (p *Policy) batch(ctx context.Context, req domain.ApprovalRequest) []domain.ApprovalRequest {
	if !req.Batchable() || req.Later == nil {
		return nil
	}
	var out []domain.ApprovalRequest
	for _, other := range req.Later() {
		if other.Action.Kind == domain.ActionCommand && p.cfg.Classifier != nil {
			other.Shell = p.cfg.Classifier.Classify(domain.Script{Text: other.Action.Command}, other.SessionRoot)
		}
		other.Offer, other.Notice, other.Later, other.Batch = domain.Offer{}, "", nil, nil
		if !other.Batchable() || p.grants.has(other.CallID) {
			continue
		}
		if _, auto := p.automatic(ctx, &other); auto || p.autopilotRuns(other) {
			continue
		}
		out = append(out, other)
	}
	return out
}

func (p *Policy) answerBatch(req domain.ApprovalRequest, allowed bool) domain.Decision {
	decision := domain.Decision{Allowed: allowed, Source: domain.SourceUser, Detail: domain.BatchDetail(allowed, len(req.Batch)+1)}
	more := make(map[string]grant, len(req.Batch))
	for _, other := range req.Batch {
		more[other.CallID] = grant{decision: decision, action: other.Action, pathTrap: other.Shell.PathTrap}
	}
	p.grants.add(more)
	return decision
}
