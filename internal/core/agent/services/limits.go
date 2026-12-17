package services

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
)

func (r *Runner) SetLimits(maxOutputTokens int, limits domain.Limits) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.maxOutputTokens = maxOutputTokens
	r.limits = limits
}

func (r *Runner) SetRunCostLimit(microUSD int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.limits.MaxRunCostMicroUSD = microUSD
}

func (r *Runner) newRun(ctx context.Context) (*run, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.activeRun != "" {
		return nil, ErrBusy
	}
	id, err := newRunID()
	if err != nil {
		return nil, err
	}
	rn := &run{Runner: r, ctx: ctx, id: id, budget: domain.NewBudget(r.limits), maxOutputTokens: r.maxOutputTokens}
	if r.cfg.StopRepeats {
		rn.repeats = &domain.RepeatWatch{}
	}
	if err := r.recordPendingModel(rn.id); err != nil {
		return nil, err
	}
	if err := r.recordPendingReadOnly(); err != nil {
		return nil, err
	}
	rn.readOnlyRun = r.readOnly
	rn.offered = domain.OfferedTools(r.tools, r.readOnly)
	r.activeRun = rn.id
	return rn, nil
}
