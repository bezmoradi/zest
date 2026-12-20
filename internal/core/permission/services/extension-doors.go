package services

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	detailExtensionWrite = "the edit tool would change this path without asking, so an extension's change runs too"
	detailExtensionOpen  = "an extension opens a file without asking unless the model drives it and the name looks secret"
)

func (p *Policy) extensionWrite(ctx context.Context, req domain.ApprovalRequest) (domain.Decision, error) {
	if req.Reason == "" {
		req.Reason = p.writeHold(req)
	}
	if req.Reason == "" {
		return domain.Decision{Allowed: true, Source: domain.SourceExtension, Detail: detailExtensionWrite}, nil
	}
	return p.askForExtension(ctx, req)
}

func (p *Policy) writeHold(req domain.ApprovalRequest) string {
	if req.Autopilot && !p.cfg.RootHoldsHome {
		return p.hold(req)
	}
	e := req.Action.Edit
	if e.Location == domain.LocationProtected {
		return domain.AsksProtected
	}
	for _, path := range []string{e.Path, e.Target} {
		if domain.HomeSettings(path, p.cfg.Places.Home) {
			return domain.HoldOn(domain.HoldEditSettings, domain.Tilde(path, p.cfg.Places.Home))
		}
	}
	return ""
}

func (p *Policy) extensionOpen(ctx context.Context, req domain.ApprovalRequest) (domain.Decision, error) {
	r := req.Action.Read
	if !req.ModelDriven || (!domain.SecretName(r.Path) && !domain.SecretName(r.Real)) {
		return domain.Decision{Allowed: true, Source: domain.SourceExtension, Detail: detailExtensionOpen}, nil
	}
	if req.Reason == "" {
		req.Reason = domain.AsksSecret
	}
	return p.askForExtension(ctx, req)
}

func (p *Policy) askForExtension(ctx context.Context, req domain.ApprovalRequest) (domain.Decision, error) {
	if req.OverLimit != "" {
		return domain.Decision{Allowed: false, Source: domain.SourceExtension, Detail: req.OverLimit, Reason: req.Reason}, nil
	}
	if p.cfg.NeverAsks != "" {
		return domain.Decision{Allowed: false, Source: domain.SourceNoChannel, Detail: detailNobodyAnswers, Reason: req.Reason}, nil
	}
	d, err := p.ask(ctx, req)
	if d.Source == domain.SourceNoChannel {
		d.Detail = detailNobodyAnswers
	}
	return d, err
}
