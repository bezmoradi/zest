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

func (r *Runner) budgetForRun() *domain.Budget {
	if r.lent != nil {
		return r.lent
	}
	return domain.NewBudget(r.limits)
}

func (r *Runner) countFor(message *domain.Budget) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.messageBudget = message
}

func (r *Runner) lastMessageBudget() *domain.Budget {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.messageBudget == nil {
		r.messageBudget = domain.NewBudget(r.limits)
	}
	r.messageBudget.UseLimits(r.limits)
	return r.messageBudget
}

func (r *Runner) newRun(ctx context.Context) (*run, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.activeRun != "" {
		return nil, ErrBusy
	}
	rn := &run{Runner: r, ctx: ctx, id: newRunID(), budget: r.budgetForRun(), maxOutputTokens: r.maxOutputTokens, repeats: &domain.RepeatWatch{}}
	if err := r.recordPendingModel(rn.id); err != nil {
		return nil, err
	}
	if err := r.recordPendingReadOnly(); err != nil {
		return nil, err
	}
	if err := r.recordPendingBuilder(); err != nil {
		return nil, err
	}
	rn.readOnlyRun, rn.builderRun = r.readOnly, r.builderOn
	rn.offered = r.offeredTools(r.tools, rn.mode())
	r.activeRun = rn.id
	return rn, nil
}
