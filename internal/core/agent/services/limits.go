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

func (r *Runner) newRun(ctx context.Context) (*run, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.activeRun != "" {
		return nil, ErrBusy
	}
	rn := &run{Runner: r, ctx: ctx, id: newRunID(), budget: domain.NewBudget(r.limits), maxOutputTokens: r.maxOutputTokens}
	if r.cfg.StopRepeats {
		rn.repeats = &domain.RepeatWatch{}
	}
	if err := r.recordPendingModel(rn.id); err != nil {
		return nil, err
	}
	r.activeRun = rn.id
	return rn, nil
}
