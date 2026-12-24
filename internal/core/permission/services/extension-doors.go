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
	if hold := p.hold(req); hold != "" {
		return p.holdReason(req, hold)
	}
	if p.autopilotApplies(req) {
		return ""
	}
	if req.Action.Edit.Location == domain.LocationProtected {
		return domain.AsksProtected
	}
	return ""
}

func (p *Policy) autopilotApplies(req domain.ApprovalRequest) bool {
	return req.Autopilot && !p.cfg.RootHoldsHome
}

func (p *Policy) holdReason(req domain.ApprovalRequest, hold string) string {
	if p.autopilotApplies(req) {
		return hold
	}
	return domain.AsksWithoutAutopilot(hold)
}

func (p *Policy) extensionOpen(ctx context.Context, req domain.ApprovalRequest) (domain.Decision, error) {
	if !req.ModelDriven || !req.Action.Read.Secret() {
		return domain.Decision{Allowed: true, Source: domain.SourceExtension, Detail: detailExtensionOpen}, nil
	}
	if req.Reason == "" {
		req.Reason = domain.AsksSecret
		if p.autopilotApplies(req) {
			req.Reason = p.hold(req)
		}
	}
	return p.askForExtension(ctx, req)
}

func (p *Policy) askForExtension(ctx context.Context, req domain.ApprovalRequest) (domain.Decision, error) {
	if req.OverLimit != "" {
		return domain.Decision{Allowed: false, Source: domain.SourceExtension, Detail: req.OverLimit, Reason: req.Reason}, nil
	}
	return p.askAboutExtension(ctx, req)
}

func (p *Policy) askAboutExtension(ctx context.Context, req domain.ApprovalRequest) (domain.Decision, error) {
	if p.cfg.NeverAsks != "" {
		return domain.Decision{Allowed: false, Source: domain.SourceNoChannel, Detail: detailNobodyAnswers, Reason: req.Reason}, nil
	}
	d, err := p.ask(ctx, req)
	if d.Source == domain.SourceNoChannel {
		d.Detail = detailNobodyAnswers
	}
	return d, err
}
