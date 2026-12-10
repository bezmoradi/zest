package services

import (
	"context"
	"errors"
	"fmt"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
	"github.com/bezmoradi/zest/internal/core/permission/ports"
)

const (
	detailNoChannel       = "approval is unavailable: no terminal to ask on and no --yes"
	detailRepeat          = "approval is unavailable: this action repeats one whose outcome is unknown after a crash, so it needs a person's approval even under --yes, and there is no terminal to ask on"
	detailCancelled       = "the approval prompt was cancelled"
	DetailAcceptEditsFlag = "--accept-edits"
	DetailAcceptEditsMode = "accept edits is on"
)

type PolicyConfig struct {
	Yes        bool
	Allowlist  ports.AllowlistStore
	Classifier ports.Classifier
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
	if req.Action.Kind == domain.ActionCommand && p.cfg.Classifier != nil {
		req.Shell = p.cfg.Classifier.Classify(req.Action.Command, req.SessionRoot)
	}
	if !req.OutcomeUnknownRepeat {
		if p.cfg.Yes {
			return domain.Decision{Allowed: true, Source: domain.SourceYesFlag}, nil
		}
		if d, ok := p.automatic(req); ok {
			return d, nil
		}
	}
	return p.ask(ctx, req)
}

func (p *Policy) automatic(req domain.ApprovalRequest) (domain.Decision, bool) {
	switch req.Action.Kind {
	case domain.ActionCommand:
		if !req.Shell.Simple || req.Shell.PathTrap != "" || p.cfg.Allowlist == nil {
			return domain.Decision{}, false
		}
		entry, ok := p.cfg.Allowlist.Current().Match(req.Shell.Words)
		if !ok {
			return domain.Decision{}, false
		}
		return domain.Decision{Allowed: true, Source: domain.SourceAllowlist, Detail: entry.String()}, true
	case domain.ActionEdit:
		if req.Action.Edit.Location != domain.LocationInside {
			return domain.Decision{}, false
		}
		switch req.EditMode {
		case domain.EditModeAcceptFlag:
			return domain.Decision{Allowed: true, Source: domain.SourceAcceptEdits, Detail: DetailAcceptEditsFlag}, true
		case domain.EditModeAccept:
			return domain.Decision{Allowed: true, Source: domain.SourceAcceptEdits, Detail: DetailAcceptEditsMode}, true
		}
	}
	return domain.Decision{}, false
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
	case domain.ChoiceAllowOnce, domain.ChoiceAlwaysAllow, domain.ChoiceAcceptEdits:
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
