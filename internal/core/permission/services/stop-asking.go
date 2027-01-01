package services

import (
	"context"
	"errors"
	"fmt"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
	"github.com/bezmoradi/zest/internal/core/permission/domain/asks"
)

func (p *Policy) stopAsking(ctx context.Context, req domain.ApprovalRequest) (domain.Decision, error) {
	kind := req.Offer.StopAsking
	if kind == (asks.Kind{}) {
		return domain.Decision{}, errStopNotOffered
	}
	effect := domain.Effect{Kind: domain.EffectAskingStopped, Asking: kind, Path: p.cfg.AskKinds.Path()}
	if err := p.cfg.AskKinds.StopAsking(ctx, kind); err != nil {
		effect.Kind, effect.Err = domain.EffectAskingGoesOn, err
	}
	err := p.prompter.Report(ctx, effect)
	if effect.Err == nil {
		err = errors.Join(err, p.record(ctx, domain.PolicyChange{Trigger: domain.TriggerStopAsking, Autopilot: p.Autopilot()}))
	}
	if err != nil {
		return domain.Decision{}, fmt.Errorf("asking for approval: %w", err)
	}
	if effect.Err != nil {
		return userDecision(true, req.Reason), nil
	}
	return p.decideAgain(ctx, req)
}

func (p *Policy) decideAgain(ctx context.Context, req domain.ApprovalRequest) (domain.Decision, error) {
	reason := req.Reason
	req.Shell, req.Offer, req.Notice, req.Reason, req.Batch = domain.Survey{}, domain.Offer{}, "", "", nil
	decision, err := p.judge(ctx, req)
	if err != nil || decision.Prompted || !decision.Allowed {
		return decision, err
	}
	allowed := userDecision(true, reason)
	allowed.HardenGit = decision.HardenGit
	return allowed, nil
}
