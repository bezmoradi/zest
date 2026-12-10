package services

import (
	"context"
	"errors"
	"fmt"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
	"github.com/bezmoradi/zest/internal/core/permission/ports"
)

const (
	detailNoChannel = "approval is unavailable: no terminal to ask on and no --yes"
	detailRepeat    = "approval is unavailable: this action repeats one whose outcome is unknown after a crash, so it needs a person's approval even under --yes, and there is no terminal to ask on"
	detailCancelled = "the approval prompt was cancelled"
)

type PolicyConfig struct {
	Yes bool
}

type Policy struct {
	cfg      PolicyConfig
	prompter ports.Prompter
}

var _ ports.Approver = (*Policy)(nil)

func NewPolicy(cfg PolicyConfig, prompter ports.Prompter) *Policy {
	return &Policy{cfg: cfg, prompter: prompter}
}

func (p *Policy) Decide(ctx context.Context, req domain.ApprovalRequest) (domain.Decision, error) {
	if p.cfg.Yes && !req.OutcomeUnknownRepeat {
		return domain.Decision{Allowed: true, Source: domain.SourceYesFlag}, nil
	}
	return p.ask(ctx, req)
}

func (p *Policy) ask(ctx context.Context, req domain.ApprovalRequest) (domain.Decision, error) {
	if ctx.Err() != nil {
		return cancelled(), nil
	}
	if p.prompter == nil {
		return noChannel(req), nil
	}
	answer, err := p.prompter.Ask(ctx, req)
	switch {
	case ctx.Err() != nil, errors.Is(err, domain.ErrPromptCancelled):
		return cancelled(), nil
	case errors.Is(err, domain.ErrNoChannel):
		return noChannel(req), nil
	case err != nil:
		return domain.Decision{}, fmt.Errorf("ask for approval of call %s: %w", req.CallID, err)
	}
	switch answer.Choice {
	case domain.ChoiceAllowOnce:
		return domain.Decision{Allowed: true, Source: domain.SourceUser}, nil
	case domain.ChoiceDeny:
		return domain.Decision{Allowed: false, Source: domain.SourceUser}, nil
	}
	return domain.Decision{}, fmt.Errorf("ask for approval of call %s: unknown choice %d", req.CallID, answer.Choice)
}

func cancelled() domain.Decision {
	return domain.Decision{Allowed: false, Source: domain.SourceCancelled, Detail: detailCancelled}
}

func noChannel(req domain.ApprovalRequest) domain.Decision {
	if req.OutcomeUnknownRepeat {
		return domain.Decision{Allowed: false, Source: domain.SourceNoChannel, Detail: detailRepeat}
	}
	return domain.Decision{Allowed: false, Source: domain.SourceNoChannel, Detail: detailNoChannel}
}
