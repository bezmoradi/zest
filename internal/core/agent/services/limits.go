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

func (r *Runner) newRun(ctx context.Context) *run {
	r.mu.Lock()
	defer r.mu.Unlock()
	return &run{Runner: r, ctx: ctx, id: newRunID(), budget: domain.NewBudget(r.limits), maxOutputTokens: r.maxOutputTokens}
}
