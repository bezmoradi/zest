package services

import (
	"context"
	"fmt"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
)

func (p *Policy) askForHooks(ctx context.Context, req domain.ApprovalRequest, allowed domain.Decision) (domain.Decision, error) {
	if req.Review != domain.NoReview {
		return refusedInReview(req.HookQuestion()), nil
	}
	if p.cfg.NeverAsks != "" {
		return domain.Decision{Allowed: false, Source: domain.SourceNoChannel, Detail: p.cfg.NeverAsks}, nil
	}
	req.Shell = p.classify(ctx, req)
	req.Reason = p.changedReason(req)
	if d, ok := p.cannotAsk(ctx, req); ok {
		return d, nil
	}
	answered := func(_ context.Context, req domain.ApprovalRequest, answer domain.Answer) (domain.Decision, error) {
		switch answer.Choice {
		case domain.ChoiceAllowOnce:
			decision := userDecision(true, req.Reason)
			decision.HardenGit = allowed.HardenGit
			return decision, nil
		case domain.ChoiceDeny:
			return userDecision(false, req.Reason), nil
		}
		return domain.Decision{}, fmt.Errorf("asking for approval: choice %d wasn't offered for a hook's question", answer.Choice)
	}
	return p.inTurn(ctx, req, func(req domain.ApprovalRequest) (domain.Decision, error) {
		return p.prompt(ctx, req, answered)
	})
}

func (p *Policy) changedReason(req domain.ApprovalRequest) string {
	if req.ToolChange != domain.ToolUnchanged {
		return domain.AsksToolChanged(req.Action.Tool, req.ToolChange)
	}
	if changed, _ := p.changedTool(req.Action); changed != "" {
		return domain.AsksBecause(changed)
	}
	return ""
}
